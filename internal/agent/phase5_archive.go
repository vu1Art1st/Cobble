package agent

// Phase 5 automatic session archives. A root run that reaches the configured
// duration threshold (default 4h) or ends by timeout is packaged into a safe,
// bounded ZIP under core-owned storage. Only allowlisted session materials are
// included; hidden dirs, .research/.git, node_modules, raw internal transcript
// state, credentials and keys are excluded. Since phase 6 the archive format is
// v2 (transcript messages/events, tool-step summaries, turns/usage, outcome,
// research state) and can be restored into a brand-new session; v1 archives
// remain downloadable and are restored on a best-effort basis.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

const (
	archiveMaxItems     = 2000
	archiveMaxFileBytes = 8 << 20
	archiveMaxTotal     = 64 << 20

	archiveFormatV1 = "cobble-agent-archive-v1"
	archiveFormatV2 = "cobble-agent-archive-v2"

	archiveMaxTranscriptMessages   = 2000
	archiveMaxTranscriptEvents     = 5000
	archiveMaxTranscriptBytes      = 6 << 20
	archiveMaxMessageBlocksBytes   = 512 << 10
	archiveMaxEventPayloadBytes    = 32 << 10
	archiveMaxToolRuns             = 500
	archiveMaxToolRunsBytes        = 2 << 20
	archiveMaxTurns                = 500
	archiveMaxTurnsBytes           = 2 << 20
	archiveMaxResearchEntries      = 200
	archiveMaxResearchObservations = 500
	archiveMaxMetadataBytes        = 8 << 20
)

// archiveTranscriptEventTypes is the allowlist of historical events copied into
// a v2 archive for read-only transcript replay. Internal lifecycle events
// (session.created/updated, archive.*, delegation.*, side questions) are not
// restored; delegation children do not exist in the restored session.
var archiveTranscriptEventTypes = map[string]bool{
	"message.user": true, "run.started": true, "run.finished": true, "run.interrupted": true,
	"run.usage": true, "assistant.thinking_delta": true, "assistant.text_delta": true,
	"tool.progress": true, "tool.requested": true, "tool.started": true, "tool.result": true,
	"approval.requested": true, "approval.resolved": true, "outcome.updated": true,
	"research.state": true, "research.recorded": true, "research.experiment": true,
	"research.continuation": true, "model.fallback": true, "model.attempt_failed": true,
	"prompt.template_error": true,
}

var archiveAllowedRoots = map[string]bool{
	"workspace": true, "uploads": true, "artifacts": true, "evidence": true,
}

func archiveSkipName(rel string, isDir bool) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return true
		}
		if strings.HasPrefix(part, ".") && part != "." {
			return true
		}
		switch part {
		case "node_modules", "__pycache__", "transcript", "tmp", "home", ".git", ".ssh", ".cobble", ".research":
			return true
		}
	}
	base := parts[len(parts)-1]
	if strings.HasPrefix(base, ".env") || base == "cobble.env" || base == "cookies.json" || base == "master.key" {
		return true
	}
	if strings.HasPrefix(base, "credentials") || strings.HasPrefix(base, "secret") || strings.HasPrefix(base, "id_rsa") || strings.HasPrefix(base, "id_ed25519") {
		return true
	}
	for _, suffix := range []string{".key", ".pem", ".p12", ".pfx", ".log"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

func archiveRootFileAllowed(name string) bool {
	if archiveSkipName(name, false) {
		return false
	}
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "WRITEUP") || strings.HasPrefix(upper, "EXP") || strings.HasPrefix(upper, "REPORT") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(name), ".md")
}

func (e *Engine) archiveDir() string {
	if strings.TrimSpace(e.cfg.ArchiveDir) != "" {
		return e.cfg.ArchiveDir
	}
	if e.cfg.SessionsDir != "" {
		return filepath.Join(filepath.Dir(strings.TrimSuffix(e.cfg.SessionsDir, string(os.PathSeparator))), "archives")
	}
	return filepath.Join("var", "data", "archives")
}

func (e *Engine) autoArchiveThreshold() time.Duration {
	if e.cfg.ArchiveThreshold > 0 {
		return e.cfg.ArchiveThreshold
	}
	return 0
}

func autoArchiveReason(status, terminalReason string) string {
	lower := strings.ToLower(status + " " + terminalReason)
	for _, marker := range []string{"timeout", "deadline", "max_duration", "timed_out"} {
		if strings.Contains(lower, marker) {
			return "timeout"
		}
	}
	return ""
}

// maybeAutoArchive is called when a root run finishes. It creates an archive
// when the run hit a timeout reason or ran for at least the configured
// threshold. The caller passes explicit start/end times so tests can simulate
// a 4h run without waiting.
func (e *Engine) maybeAutoArchive(sessionID, status, terminalReason string, started, ended time.Time) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	threshold := e.autoArchiveThreshold()
	reason := autoArchiveReason(status, terminalReason)
	if reason == "" && threshold > 0 && ended.Sub(started) >= threshold {
		reason = "duration"
	}
	if reason == "" {
		return
	}
	e.archiveMu.Lock()
	if last, ok := e.lastArchive[sessionID]; ok && e.now().Unix()-last < 60 {
		e.archiveMu.Unlock()
		return
	}
	e.archiveMu.Unlock()
	archive, err := e.CreateArchive(sessionID, reason)
	if err != nil {
		e.emitEvent(sessionID, "", "", "archive.failed", map[string]any{"reason": reason, "error": truncateText(RedactResearchText(err.Error()), 300)})
		return
	}
	e.archiveMu.Lock()
	e.lastArchive[sessionID] = e.now().Unix()
	e.archiveMu.Unlock()
	e.emitEvent(sessionID, "", "", "archive.created", map[string]any{
		"archive_id": archive.ID, "reason": archive.Reason, "filename": archive.Filename,
		"size_bytes": archive.SizeBytes, "item_count": archive.ItemCount,
	})
	_ = e.board.AppendAgentAudit(sessionID, "runtime", "archive.created", archive.ID, mustJSON(map[string]any{
		"reason": archive.Reason, "filename": archive.Filename, "size_bytes": archive.SizeBytes,
		"sha256": archive.SHA256, "item_count": archive.ItemCount,
	}))
}

type archiveStructuredEntry struct {
	name string
	data []byte
}

type archiveV2Data struct {
	entries          []archiveStructuredEntry
	usage            map[string]int
	outcome          any
	researchOverview map[string]any
	counts           map[string]any
}

func archiveUsageZero() map[string]int {
	return map[string]int{"input_tokens": 0, "output_tokens": 0, "cache_read_tokens": 0, "cache_write_tokens": 0}
}

// archiveClip returns at most max bytes of s (valid UTF-8 boundary) and adds a
// truncation marker while staying within the byte budget.
func archiveClip(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	marker := "…[truncated]"
	if max <= len(marker) {
		return s[:max]
	}
	cut := max - len(marker)
	for cut > 0 && cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + marker
}

// archiveSafeText redacts recognizable credentials and rejects text that still
// matches a credential pattern after redaction.
func archiveSafeText(raw string, max int) (string, bool) {
	s := strings.TrimSpace(RedactResearchText(raw))
	for i := 0; i < 3 && researchContainsSecret(s); i++ {
		s = RedactResearchText(s)
	}
	if researchContainsSecret(s) {
		return "", false
	}
	if max > 0 {
		s = archiveClip(s, max)
	}
	return s, true
}

func archiveSafeTitle(raw string) string {
	s := strings.TrimSpace(RedactResearchText(raw))
	for i := 0; i < 3 && researchContainsSecret(s); i++ {
		s = RedactResearchText(s)
	}
	if researchContainsSecret(s) {
		s = "新对话"
	}
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" {
		return "新对话"
	}
	return archiveClip(s, 120)
}

// archiveRedactValue mirrors researchRedactJSON but keeps JSON numbers exact by
// decoding with UseNumber.
func archiveRedactValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			key := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(k, "_", ""), "-", ""))
			switch key {
			case "password", "passwd", "pwd", "apikey", "token", "accesstoken", "refreshtoken", "secret", "secretkey", "clientsecret", "cookie", "authorization", "proxyauthorization":
				x[k] = "[REDACTED_CREDENTIAL]"
			default:
				x[k] = archiveRedactValue(val)
			}
		}
		return x
	case []any:
		for i := range x {
			x[i] = archiveRedactValue(x[i])
		}
		return x
	case string:
		return RedactResearchText(x)
	default:
		return x
	}
}

// archiveSafeJSONText parses raw JSON, redacts credentials while preserving
// structure, and re-encodes it within maxBytes.
func archiveSafeJSONText(raw string, maxBytes int) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || (maxBytes > 0 && len(raw) > maxBytes*8) {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", false
	}
	b, err := json.Marshal(archiveRedactValue(v))
	if err != nil {
		return "", false
	}
	if maxBytes > 0 && len(b) > maxBytes {
		return "", false
	}
	s := string(b)
	if researchContainsSecret(s) {
		return "", false
	}
	return s, true
}

func archiveSafeRelPath(p string, maxLen int) bool {
	if p == "" || len(p) > maxLen || strings.ContainsAny(p, "\\\x00:") || strings.HasPrefix(p, "/") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return false
		}
	}
	return true
}

func archiveNextIDFromState(st ResearchMemoryState) uint64 {
	next := st.NextID
	consider := func(id string) {
		for _, prefix := range []string{"r", "t"} {
			if !strings.HasPrefix(id, prefix) {
				continue
			}
			n, err := strconv.ParseUint(strings.TrimPrefix(id, prefix), 10, 64)
			if err == nil && n >= next {
				next = n + 1
			}
		}
	}
	for _, e := range st.Entries {
		consider(e.ID)
	}
	for _, o := range st.Observations {
		consider(o.ID)
	}
	if next == 0 {
		next = 1
	}
	return next
}

func archiveManifest(e *Engine, sess blackboard.AgentSession, data *archiveV2Data) map[string]any {
	role := e.roleFor(sess)
	rootID := sess.RootSessionID
	if rootID == "" {
		rootID = sess.ID
	}
	usage := archiveUsageZero()
	outcome := any(nil)
	research := e.ResearchOverview(sess.ID)
	counts := map[string]any{}
	if data != nil {
		for k, v := range data.usage {
			usage[k] = v
		}
		if data.outcome != nil {
			outcome = data.outcome
		}
		if data.researchOverview != nil {
			research = data.researchOverview
		}
		for k, v := range data.counts {
			counts[k] = v
		}
	}
	return map[string]any{
		"format": archiveFormatV2,
		"session": map[string]any{
			"id": sess.ID, "title": archiveSafeTitle(sess.Title), "agent_key": role.Key, "model_profile_id": sess.ModelProfileID,
			"parent_session_id": sess.ParentSessionID, "root_session_id": rootID, "created_at": sess.CreatedAt,
		},
		"archived_at": time.Now().Unix(),
		"usage":       usage,
		"outcome":     outcome,
		"research":    research,
		"transcript":  counts,
		"limits": map[string]any{
			"max_items": archiveMaxItems, "max_file_bytes": archiveMaxFileBytes, "max_total_bytes": archiveMaxTotal,
			"max_messages": archiveMaxTranscriptMessages, "max_events": archiveMaxTranscriptEvents,
			"max_tool_runs": archiveMaxToolRuns, "max_turns": archiveMaxTurns,
			"max_research_entries": archiveMaxResearchEntries, "max_research_observations": archiveMaxResearchObservations,
		},
		"excluded":          []string{".research", ".git", ".ssh", "node_modules", "__pycache__", "transcript", "tmp", "home", "credentials", "environment files", "private keys", "symlinks", "raw internal transcript state"},
		"restore":           "supported since phase 6: POST /api/v1/agent/archives/{id}/restore creates a new session from this archive (read-only history; internal transcript state, model usage rows and credentials are not replayed)",
		"restore_supported": true,
		"contents":          []string{"manifest.json", "SUMMARY.md", "transcript/messages.jsonl", "transcript/events.jsonl", "transcript/tool-runs.jsonl", "transcript/turns.jsonl", "usage.json", "outcome.json", "research/state.json", "workspace/*", "uploads/*", "artifacts/*", "evidence/*"},
	}
}

type archiveEntry struct {
	abs string
	rel string
}

func (e *Engine) collectArchiveFiles(sessionID string) []archiveEntry {
	base := e.sessionDir(sessionID)
	var entries []archiveEntry
	add := func(abs, rel string) {
		if archiveSkipName(rel, false) {
			return
		}
		info, err := os.Lstat(abs)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return
		}
		entries = append(entries, archiveEntry{abs: abs, rel: filepath.ToSlash(rel)})
	}
	// Root-level reports/writeups.
	if root, err := os.ReadDir(base); err == nil {
		for _, item := range root {
			if !item.IsDir() && archiveRootFileAllowed(item.Name()) {
				add(filepath.Join(base, item.Name()), item.Name())
			}
		}
	}
	for _, top := range []string{"workspace", "uploads", "artifacts", "evidence"} {
		root := filepath.Join(base, top)
		if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, rerr := filepath.Rel(base, path)
			if rerr != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if archiveSkipName(rel, d.IsDir()) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			add(path, rel)
			return nil
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	return entries
}

func (e *Engine) archiveTranscriptMessages(sessionID string) ([]byte, int, int, bool) {
	var buf bytes.Buffer
	total, kept, skipped := 0, 0, 0
	after := int64(0)
	truncated := false
	for kept < archiveMaxTranscriptMessages {
		msgs, err := e.board.ListAgentMessages(sessionID, after, 500)
		if err != nil || len(msgs) == 0 {
			break
		}
		for _, m := range msgs {
			after = m.ID
			if kept >= archiveMaxTranscriptMessages {
				truncated = true
				break
			}
			switch m.Role {
			case "user", "assistant", "tool":
			default:
				skipped++
				continue
			}
			blocks, ok := archiveSafeJSONText(m.BlocksJSON, archiveMaxMessageBlocksBytes)
			if !ok {
				skipped++
				continue
			}
			var arr []json.RawMessage
			if json.Unmarshal([]byte(blocks), &arr) != nil {
				skipped++
				continue
			}
			usage := "{}"
			if s, ok := archiveSafeJSONText(m.UsageJSON, 8<<10); ok {
				usage = s
			}
			rec := archiveMessageRecord{
				ID: m.ID, TurnID: m.TurnID, RunID: m.RunID, Role: m.Role,
				Blocks: json.RawMessage(blocks), Usage: json.RawMessage(usage), CreatedAt: m.CreatedAt,
			}
			line, err := json.Marshal(rec)
			if err != nil {
				skipped++
				continue
			}
			if total+len(line)+1 > archiveMaxTranscriptBytes {
				truncated = true
				break
			}
			buf.Write(line)
			buf.WriteByte('\n')
			total += len(line) + 1
			kept++
		}
		if truncated || len(msgs) < 500 {
			break
		}
	}
	return buf.Bytes(), kept, skipped, truncated
}

func (e *Engine) archiveTranscriptEvents(sessionID string) ([]byte, int, int, bool) {
	var buf bytes.Buffer
	total, kept, skipped := 0, 0, 0
	after := int64(0)
	truncated := false
	for kept < archiveMaxTranscriptEvents {
		events, err := e.board.ListAgentEvents(sessionID, after, 1000)
		if err != nil || len(events) == 0 {
			break
		}
		for _, ev := range events {
			after = ev.Seq
			if kept >= archiveMaxTranscriptEvents {
				truncated = true
				break
			}
			if !archiveTranscriptEventTypes[ev.Type] {
				skipped++
				continue
			}
			payload, ok := archiveSafeJSONText(ev.PayloadJSON, archiveMaxEventPayloadBytes)
			if !ok {
				skipped++
				continue
			}
			var obj map[string]json.RawMessage
			if json.Unmarshal([]byte(payload), &obj) != nil {
				skipped++
				continue
			}
			rec := archiveEventRecord{Type: ev.Type, RunID: ev.RunID, TurnID: ev.TurnID, Payload: json.RawMessage(payload), CreatedAt: ev.CreatedAt}
			line, err := json.Marshal(rec)
			if err != nil {
				skipped++
				continue
			}
			if total+len(line)+1 > archiveMaxTranscriptBytes {
				truncated = true
				break
			}
			buf.Write(line)
			buf.WriteByte('\n')
			total += len(line) + 1
			kept++
		}
		if truncated || len(events) < 1000 {
			break
		}
	}
	return buf.Bytes(), kept, skipped, truncated
}

func (e *Engine) archiveTranscriptToolRuns(sessionID string) ([]byte, int, int, bool) {
	runs, _ := e.board.ListAgentToolRuns(sessionID, 500)
	var buf bytes.Buffer
	total, kept, skipped := 0, 0, 0
	truncated := false
	for _, r := range runs {
		if kept >= archiveMaxToolRuns {
			truncated = true
			break
		}
		input := "{}"
		if s, ok := archiveSafeJSONText(r.InputJSON, 32<<10); ok {
			input = s
		}
		preview, _ := archiveSafeText(archiveClip(r.Output, 2000), 2000)
		errText, _ := archiveSafeText(archiveClip(r.Error, 500), 500)
		rec := archiveToolRunRecord{
			ID: r.ID, RunID: r.RunID, TurnID: r.TurnID, ToolUseID: r.ToolUseID, ToolName: r.ToolName,
			Input: json.RawMessage(input), OutputPreview: preview, Status: r.Status, Policy: r.Policy,
			ApprovalID: r.ApprovalID, ArtifactID: r.ArtifactID, EvidenceID: r.EvidenceID,
			ExitCode: r.ExitCode, DurationMS: r.DurationMS, BytesOut: r.BytesOut, SHA256: r.SHA256,
			Error: errText, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}
		line, err := json.Marshal(rec)
		if err != nil {
			skipped++
			continue
		}
		if total+len(line)+1 > archiveMaxToolRunsBytes {
			truncated = true
			break
		}
		buf.Write(line)
		buf.WriteByte('\n')
		total += len(line) + 1
		kept++
	}
	return buf.Bytes(), kept, skipped, truncated
}

func (e *Engine) archiveTranscriptTurns(turns []blackboard.AgentTurn) ([]byte, int, int, bool) {
	var buf bytes.Buffer
	total, kept, skipped := 0, 0, 0
	truncated := false
	for _, t := range turns {
		if kept >= archiveMaxTurns {
			truncated = true
			break
		}
		input, ok := archiveSafeText(t.UserInput, 10000)
		if !ok {
			skipped++
			continue
		}
		attachments := "[]"
		if s, ok := archiveSafeJSONText(t.AttachmentsJSON, 16<<10); ok {
			attachments = s
		}
		usage := "{}"
		if s, ok := archiveSafeJSONText(t.UsageJSON, 8<<10); ok {
			usage = s
		}
		errText, _ := archiveSafeText(t.Error, 500)
		rec := archiveTurnRecord{
			ID: t.ID, Seq: t.Seq, UserInput: input, Attachments: json.RawMessage(attachments),
			Status: t.Status, RunID: t.RunID, Model: t.Model, Usage: json.RawMessage(usage),
			Error: errText, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		}
		line, err := json.Marshal(rec)
		if err != nil {
			skipped++
			continue
		}
		if total+len(line)+1 > archiveMaxTurnsBytes {
			truncated = true
			break
		}
		buf.Write(line)
		buf.WriteByte('\n')
		total += len(line) + 1
		kept++
	}
	return buf.Bytes(), kept, skipped, truncated
}

func (e *Engine) archiveOutcome(sessionID string) ([]byte, any, bool) {
	o, ok, err := e.board.GetLatestAgentOutcome(sessionID)
	if err != nil || !ok {
		return nil, nil, false
	}
	raw, err := json.Marshal(outcomeResponse(o))
	if err != nil {
		return nil, nil, false
	}
	s, ok := archiveSafeJSONText(string(raw), 256<<10)
	if !ok {
		return nil, nil, false
	}
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil, nil, false
	}
	return []byte(s), v, true
}

func (e *Engine) archiveResearchOverview(sessionID string) map[string]any {
	ov := e.ResearchOverview(sessionID)
	raw, err := json.Marshal(ov)
	if err != nil {
		return map[string]any{}
	}
	s, ok := archiveSafeJSONText(string(raw), 1<<20)
	if !ok {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal([]byte(s), &out) != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func (e *Engine) archiveResearchState(sessionID string, counts map[string]any) []byte {
	mem, err := NewResearchMemory(e.sessionDir(sessionID))
	if err != nil {
		return nil
	}
	st, err := mem.Snapshot()
	if err != nil {
		return nil
	}
	out := ResearchMemoryState{
		Version: researchMemoryVersion, Revision: st.Revision, UpdatedAt: st.UpdatedAt,
		Entries: []ResearchMemoryEntry{}, Observations: []ResearchToolEvidence{},
	}
	if s, ok := archiveSafeText(st.Objective, 3000); ok {
		out.Objective = s
	}
	for _, c := range st.CompletionCriteria {
		if len(out.CompletionCriteria) >= 16 {
			break
		}
		if s, ok := archiveSafeText(c, 800); ok && s != "" {
			out.CompletionCriteria = append(out.CompletionCriteria, s)
		}
	}
	for _, c := range st.NextSteps {
		if len(out.NextSteps) >= 16 {
			break
		}
		if s, ok := archiveSafeText(c, 800); ok && s != "" {
			out.NextSteps = append(out.NextSteps, s)
		}
	}
	obsIDs := map[string]bool{}
	for _, ob := range st.Observations {
		if len(out.Observations) >= archiveMaxResearchObservations {
			counts["research_observations_truncated"] = true
			break
		}
		if !researchIDPattern.MatchString(ob.ID) || !strings.HasPrefix(ob.ID, "t") || obsIDs[ob.ID] {
			continue
		}
		if !researchIDPattern.MatchString(ob.Tool) || !researchHashPattern.MatchString(ob.SHA256) || !researchHashPattern.MatchString(ob.ResultSHA256) {
			continue
		}
		if ob.Bytes < 0 || ob.Bytes > researchMaxCaptureBytes || !strings.HasPrefix(ob.Path, ".research/evidence/") || len(ob.Path) > 500 {
			continue
		}
		summary, ok := archiveSafeText(ob.Summary, 700)
		if !ok || summary == "" {
			continue
		}
		ob.Summary = summary
		out.Observations = append(out.Observations, ob)
		obsIDs[ob.ID] = true
	}
	type pendingEntry struct {
		entry      ResearchMemoryEntry
		deps       []string
		supersedes []string
	}
	entryIDs := map[string]bool{}
	var pending []pendingEntry
	for _, en := range st.Entries {
		if len(pending) >= archiveMaxResearchEntries {
			counts["research_entries_truncated"] = true
			break
		}
		if !researchIDPattern.MatchString(en.ID) || !strings.HasPrefix(en.ID, "r") || entryIDs[en.ID] || !researchKind(en.Kind) {
			continue
		}
		summary, ok := archiveSafeText(en.Summary, 3000)
		if !ok || summary == "" {
			continue
		}
		scope, ok := archiveSafeText(en.Scope, 1200)
		if !ok {
			continue
		}
		support := en.Support
		if support != "unverified" && support != "local_file_evidence" && support != "observed_tool_evidence" {
			support = "unverified"
		}
		ne := ResearchMemoryEntry{ID: en.ID, Kind: en.Kind, Summary: summary, Scope: scope, Support: support, CreatedAt: en.CreatedAt}
		for _, ev := range en.Evidence {
			if len(ne.Evidence) >= 8 {
				break
			}
			if !archiveSafeRelPath(ev.Path, 500) || !researchHashPattern.MatchString(ev.SHA256) || ev.Bytes < 0 || ev.Bytes > researchMaxEvidenceBytes {
				continue
			}
			desc, ok := archiveSafeText(ev.Description, 1000)
			if !ok {
				continue
			}
			ne.Evidence = append(ne.Evidence, ResearchEvidence{Path: ev.Path, Description: desc, SHA256: ev.SHA256, Bytes: ev.Bytes})
		}
		for _, id := range en.EvidenceIDs {
			if len(ne.EvidenceIDs) >= 8 {
				break
			}
			if obsIDs[id] && !stringInSlice(id, ne.EvidenceIDs) {
				ne.EvidenceIDs = append(ne.EvidenceIDs, id)
			}
		}
		for _, ref := range en.CredentialRefs {
			if len(ne.CredentialRefs) >= 8 {
				break
			}
			if strings.HasPrefix(ref, "cred:") && researchIDPattern.MatchString(strings.TrimPrefix(ref, "cred:")) {
				ne.CredentialRefs = append(ne.CredentialRefs, ref)
			}
		}
		pending = append(pending, pendingEntry{entry: ne, deps: append([]string{}, en.DependsOn...), supersedes: append([]string{}, en.Supersedes...)})
		entryIDs[en.ID] = true
	}
	for _, p := range pending {
		en := p.entry
		for _, id := range p.deps {
			if len(en.DependsOn) >= 16 {
				break
			}
			if entryIDs[id] && id != en.ID && !stringInSlice(id, en.DependsOn) {
				en.DependsOn = append(en.DependsOn, id)
			}
		}
		for _, id := range p.supersedes {
			if len(en.Supersedes) >= 8 {
				break
			}
			if entryIDs[id] && id != en.ID && !stringInSlice(id, en.Supersedes) {
				en.Supersedes = append(en.Supersedes, id)
			}
		}
		out.Entries = append(out.Entries, en)
	}
	out.NextID = archiveNextIDFromState(st)
	if err := validateResearchState(out); err != nil {
		return nil
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil || len(b) > archiveMaxMetadataBytes {
		return nil
	}
	if researchContainsSecret(string(b)) {
		return nil
	}
	counts["research_entries_archived"] = len(out.Entries)
	counts["research_observations_archived"] = len(out.Observations)
	return b
}

func stringInSlice(needle string, list []string) bool {
	for _, v := range list {
		if v == needle {
			return true
		}
	}
	return false
}

func (e *Engine) collectArchiveV2(sess blackboard.AgentSession) *archiveV2Data {
	data := &archiveV2Data{usage: archiveUsageZero(), researchOverview: map[string]any{}, counts: map[string]any{
		"messages_archived": 0, "events_archived": 0, "tool_runs_archived": 0, "turns_archived": 0,
		"outcome_archived": false, "research_entries_archived": 0, "research_observations_archived": 0,
		"research_state_archived": false,
	}}
	turns, _ := e.board.ListAgentTurns(sess.ID, 1000)
	for _, t := range turns {
		var u map[string]any
		if json.Unmarshal([]byte(t.UsageJSON), &u) == nil {
			data.usage["input_tokens"] += intFromAny(u["input_tokens"])
			data.usage["output_tokens"] += intFromAny(u["output_tokens"])
			data.usage["cache_read_tokens"] += intFromAny(u["cache_read_tokens"])
			data.usage["cache_write_tokens"] += intFromAny(u["cache_write_tokens"])
		}
	}
	data.counts["turns_total"] = len(turns)
	if msgBytes, kept, skipped, truncated := e.archiveTranscriptMessages(sess.ID); kept > 0 || len(msgBytes) > 0 {
		data.entries = append(data.entries, archiveStructuredEntry{name: "transcript/messages.jsonl", data: msgBytes})
		data.counts["messages_archived"] = kept
		data.counts["messages_skipped"] = skipped
		data.counts["messages_truncated"] = truncated
	}
	if evBytes, kept, skipped, truncated := e.archiveTranscriptEvents(sess.ID); kept > 0 || len(evBytes) > 0 {
		data.entries = append(data.entries, archiveStructuredEntry{name: "transcript/events.jsonl", data: evBytes})
		data.counts["events_archived"] = kept
		data.counts["events_skipped"] = skipped
		data.counts["events_truncated"] = truncated
	}
	if trBytes, kept, skipped, truncated := e.archiveTranscriptToolRuns(sess.ID); kept > 0 || len(trBytes) > 0 {
		data.entries = append(data.entries, archiveStructuredEntry{name: "transcript/tool-runs.jsonl", data: trBytes})
		data.counts["tool_runs_archived"] = kept
		data.counts["tool_runs_skipped"] = skipped
		data.counts["tool_runs_truncated"] = truncated
	}
	if turnBytes, kept, skipped, truncated := e.archiveTranscriptTurns(turns); kept > 0 || len(turnBytes) > 0 {
		data.entries = append(data.entries, archiveStructuredEntry{name: "transcript/turns.jsonl", data: turnBytes})
		data.counts["turns_archived"] = kept
		data.counts["turns_skipped"] = skipped
		data.counts["turns_truncated"] = truncated
	}
	if outcomeBytes, outcomeVal, ok := e.archiveOutcome(sess.ID); ok {
		data.entries = append(data.entries, archiveStructuredEntry{name: "outcome.json", data: outcomeBytes})
		data.outcome = outcomeVal
		data.counts["outcome_archived"] = true
	} else {
		data.counts["outcome_archived"] = false
	}
	data.researchOverview = e.archiveResearchOverview(sess.ID)
	if stateBytes := e.archiveResearchState(sess.ID, data.counts); len(stateBytes) > 0 {
		data.entries = append(data.entries, archiveStructuredEntry{name: "research/state.json", data: stateBytes})
		data.counts["research_state_archived"] = true
	} else {
		data.counts["research_state_archived"] = false
	}
	usageDoc := map[string]any{
		"input_tokens": data.usage["input_tokens"], "output_tokens": data.usage["output_tokens"],
		"cache_read_tokens": data.usage["cache_read_tokens"], "cache_write_tokens": data.usage["cache_write_tokens"],
		"turns": len(turns),
	}
	for k, v := range data.counts {
		usageDoc[k] = v
	}
	if modelUsage, err := e.board.ListAgentModelUsage(sess.ID, 1000); err == nil {
		mu := map[string]any{"calls": len(modelUsage), "input_tokens": 0, "output_tokens": 0, "cache_read_tokens": 0, "cache_write_tokens": 0, "reasoning_tokens": 0, "failures": 0}
		for _, row := range modelUsage {
			mu["input_tokens"] = mu["input_tokens"].(int) + row.InputTokens
			mu["output_tokens"] = mu["output_tokens"].(int) + row.OutputTokens
			mu["cache_read_tokens"] = mu["cache_read_tokens"].(int) + row.CacheReadTokens
			mu["cache_write_tokens"] = mu["cache_write_tokens"].(int) + row.CacheWriteTokens
			mu["reasoning_tokens"] = mu["reasoning_tokens"].(int) + row.ReasoningTokens
			if row.Status != "ok" && row.Status != "completed" && row.Status != "success" {
				mu["failures"] = mu["failures"].(int) + 1
			}
		}
		usageDoc["model_usage"] = mu
	}
	if usageBytes, err := json.MarshalIndent(usageDoc, "", "  "); err == nil {
		data.entries = append(data.entries, archiveStructuredEntry{name: "usage.json", data: usageBytes})
	}
	return data
}

// CreateArchive packages the session into a safe bounded ZIP and stores it under
// the core-owned archive directory. It is the explicit trigger used by the API
// and by automatic threshold/timeout archiving.
func (e *Engine) CreateArchive(sessionID, reason string) (blackboard.AgentArchive, error) {
	sess, ok, err := e.board.GetAgentSession(sessionID)
	if err != nil {
		return blackboard.AgentArchive{}, err
	}
	if !ok {
		return blackboard.AgentArchive{}, ErrUnknownSession
	}
	if strings.TrimSpace(reason) == "" {
		reason = "explicit"
	}
	dir := e.archiveDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return blackboard.AgentArchive{}, err
	}
	id := newID("arc")
	filename := id + ".zip"
	finalPath := filepath.Join(dir, filename)
	tmp, err := os.CreateTemp(dir, ".archive-*.tmp")
	if err != nil {
		return blackboard.AgentArchive{}, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	zw := zip.NewWriter(tmp)
	itemCount := 0
	totalBytes := int64(0)
	skipped := []map[string]any{}
	writeBytes := func(name string, data []byte, method uint16) error {
		if len(data) > archiveMaxFileBytes {
			skipped = append(skipped, map[string]any{"path": name, "reason": "file_too_large"})
			return nil
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	data := e.collectArchiveV2(sess)
	if data == nil {
		data = &archiveV2Data{usage: archiveUsageZero(), counts: map[string]any{}, researchOverview: map[string]any{}}
	}
	manifest := archiveManifest(e, sess, data)
	manifest["session_id"] = sess.ID
	manifest["reason"] = reason
	manifest["skipped"] = skipped
	manifest["skipped_report"] = "archive-skipped.json"
	// Re-encode after adding reason/session.
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")
	if err := writeBytes("manifest.json", manifestBytes, zip.Deflate); err != nil {
		_ = tmp.Close()
		return blackboard.AgentArchive{}, err
	}
	var summary strings.Builder
	fmt.Fprintf(&summary, "# Cobble 会话归档\n\n- 会话：%s\n- 标题：%s\n- 角色：%s\n- 归档原因：%s\n- 归档时间：%s\n- 归档格式：%s\n",
		sess.ID, archiveSafeTitle(sess.Title), e.roleFor(sess).Key, reason, time.Now().Format(time.RFC3339), archiveFormatV2)
	if o, ok, _ := e.board.GetLatestAgentOutcome(sess.ID); ok {
		state, _ := archiveSafeText(o.State, 40)
		level, _ := archiveSafeText(o.VerificationLevel, 40)
		sum, _ := archiveSafeText(archiveClip(o.Summary, 4000), 4000)
		fmt.Fprintf(&summary, "\n## Outcome\n\n- 状态：%s\n- 验证等级：%s\n- 摘要：%s\n", state, level, sum)
	}
	fmt.Fprintf(&summary, "\n## 归档内容\n\n- 消息：%v 条\n- 历史事件：%v 条\n- 工具步骤摘要：%v 条\n- 轮次：%v 条\n- Outcome：%v\n- 研究条目：%v 条，观察：%v 条\n- 会话文件：workspace / uploads / artifacts / evidence 及根级报告\n",
		data.counts["messages_archived"], data.counts["events_archived"], data.counts["tool_runs_archived"], data.counts["turns_archived"],
		data.counts["outcome_archived"], data.counts["research_entries_archived"], data.counts["research_observations_archived"])
	summary.WriteString("\n## 说明\n\n归档包含 manifest、摘要、消息/事件/工具步骤摘要、轮次用量、Outcome、研究记忆摘要与会话材料；不含 `.research` 内部证据文件、`.git`、凭据/密钥、隐藏文件、符号链接与原始内部 transcript 状态。\n")
	summary.WriteString("\n## 恢复说明\n\n自 phase 6 起支持通过 `POST /api/v1/agent/archives/{id}/restore` 恢复为新会话：恢复只读历史（messages/events）、Outcome、按安全规则重建的研究摘要与会话文件；不重放模型用量、轮次与工具运行计数，不覆盖原会话。\n")
	if err := writeBytes("SUMMARY.md", []byte(summary.String()), zip.Deflate); err != nil {
		_ = tmp.Close()
		return blackboard.AgentArchive{}, err
	}
	for _, entry := range data.entries {
		if len(entry.data) > archiveMaxFileBytes {
			skipped = append(skipped, map[string]any{"path": entry.name, "reason": "file_too_large"})
			continue
		}
		if totalBytes+int64(len(entry.data)) > archiveMaxTotal {
			skipped = append(skipped, map[string]any{"path": entry.name, "reason": "total_limit"})
			continue
		}
		w, cerr := zw.CreateHeader(&zip.FileHeader{Name: entry.name, Method: zip.Deflate, Modified: time.Now()})
		if cerr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, cerr
		}
		if _, werr := w.Write(entry.data); werr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, werr
		}
		totalBytes += int64(len(entry.data))
	}
	for _, entry := range e.collectArchiveFiles(sessionID) {
		if itemCount >= archiveMaxItems {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "item_limit"})
			break
		}
		info, serr := os.Lstat(entry.abs)
		if serr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if info.Size() > archiveMaxFileBytes {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "file_too_large"})
			continue
		}
		if totalBytes+info.Size() > archiveMaxTotal {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "total_limit"})
			continue
		}
		f, oerr := os.Open(entry.abs)
		if oerr != nil {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "unreadable"})
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(f, archiveMaxFileBytes+1))
		_ = f.Close()
		if rerr != nil || len(data) > archiveMaxFileBytes {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "file_too_large"})
			continue
		}
		if len(data) > 0 && e.isLikelySecretFile(entry.rel, data) {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "credential_content"})
			continue
		}
		w, cerr := zw.CreateHeader(&zip.FileHeader{Name: entry.rel, Method: zip.Deflate, Modified: info.ModTime()})
		if cerr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, cerr
		}
		if _, werr := w.Write(data); werr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, werr
		}
		itemCount++
		totalBytes += int64(len(data))
	}
	// Rewrite manifest with skipped entries (the first entry is replaced by
	// writing a final manifest at the end; duplicate names are read as last-wins
	// by most tools, so avoid duplicates instead by rewriting the stream is
	// complex. Keep skipped inside SUMMARY note is not enough; include a
	// separate skip report when non-empty).
	if len(skipped) > 0 {
		skipBytes, _ := json.MarshalIndent(map[string]any{"skipped": skipped}, "", "  ")
		w, werr := zw.CreateHeader(&zip.FileHeader{Name: "archive-skipped.json", Method: zip.Deflate, Modified: time.Now()})
		if werr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, werr
		}
		if _, werr := w.Write(skipBytes); werr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, werr
		}
	}
	if err := zw.Close(); err != nil {
		_ = tmp.Close()
		return blackboard.AgentArchive{}, err
	}
	if err := tmp.Close(); err != nil {
		return blackboard.AgentArchive{}, err
	}
	if err := os.Rename(tmpName, finalPath); err != nil {
		return blackboard.AgentArchive{}, err
	}
	f, err := os.Open(finalPath)
	if err != nil {
		return blackboard.AgentArchive{}, err
	}
	h := sha256.New()
	size, _ := io.Copy(h, f)
	_ = f.Close()
	archive := blackboard.AgentArchive{
		ID: id, SessionID: sess.ID, RootSessionID: func() string {
			if sess.RootSessionID != "" {
				return sess.RootSessionID
			}
			return sess.ID
		}(), Reason: reason, Filename: filename, SizeBytes: size,
		SHA256: hex.EncodeToString(h.Sum(nil)), ItemCount: itemCount, CreatedAt: time.Now().Unix(),
	}
	if err := e.board.InsertAgentArchive(archive); err != nil {
		_ = os.Remove(finalPath)
		return blackboard.AgentArchive{}, err
	}
	return archive, nil
}

func (e *Engine) isLikelySecretFile(name string, data []byte) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".env") || lower == ".env" || lower == "cobble.env" || lower == "cookies.json" {
		return true
	}
	if strings.Contains(lower, "id_rsa") || strings.Contains(lower, "private key") || strings.HasPrefix(strings.ToLower(filepath.Base(name)), "secret") {
		return true
	}
	text := string(data)
	if len(data) < 4<<20 && researchContainsSecret(text) {
		// Content-level credential detection catches copied API keys even in
		// innocuous filenames (e.g. notes.md).
		return true
	}
	return false
}

func (e *Engine) removeArchiveFile(a blackboard.AgentArchive) {
	dir := e.archiveDir()
	target := filepath.Join(dir, a.Filename)
	if withinRoot(dir, target) {
		_ = os.Remove(target)
	}
}

func (e *Engine) DeleteArchive(id string) (bool, error) {
	a, ok, err := e.board.GetAgentArchive(id)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	e.removeArchiveFile(a)
	if err := e.board.DeleteAgentArchive(id); err != nil {
		return false, err
	}
	_ = e.board.AppendAgentAudit(a.SessionID, "operator", "archive.deleted", id, mustJSON(map[string]any{"id": id}))
	return true, nil
}

func (e *Engine) CleanupArchives(retain time.Duration) (int, error) {
	if retain <= 0 {
		retain = 30 * 24 * time.Hour
	}
	cutoff := time.Now().Add(-retain).Unix()
	archives, err := e.board.ListAgentArchives("")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range archives {
		if a.CreatedAt < cutoff {
			e.removeArchiveFile(a)
			if err := e.board.DeleteAgentArchive(a.ID); err == nil {
				n++
			}
		}
	}
	return n, nil
}

func (s *Server) phase5ArchiveRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/agent/archives", s.handleListArchives)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/archive", s.handleCreateArchive)
	m.HandleFunc("GET /api/v1/agent/archives/{id}/download", s.handleDownloadArchive)
	m.HandleFunc("POST /api/v1/agent/archives/{id}/restore", s.handleRestoreArchive)
	m.HandleFunc("DELETE /api/v1/agent/archives/{id}", s.handleDeleteArchive)
	m.HandleFunc("POST /api/v1/agent/archives/cleanup", s.handleCleanupArchives)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/restore", s.handleGetArchiveRestore)
}

func (s *Server) handleListArchives(w http.ResponseWriter, r *http.Request) {
	archives, err := s.engine.board.ListAgentArchives(r.URL.Query().Get("session_id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if archives == nil {
		archives = []blackboard.AgentArchive{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"archives": archives})
}

func (s *Server) handleCreateArchive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in, 32*1024) {
			return
		}
	}
	archive, err := s.engine.CreateArchive(r.PathValue("id"), in.Reason)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit(archive.SessionID, "operator", "archive.created", archive.ID, mustJSON(map[string]any{
		"reason": archive.Reason, "filename": archive.Filename, "size_bytes": archive.SizeBytes,
		"sha256": archive.SHA256, "item_count": archive.ItemCount,
	}))
	s.engine.emitEvent(archive.SessionID, "", "", "archive.created", map[string]any{
		"archive_id": archive.ID, "reason": archive.Reason, "filename": archive.Filename,
		"size_bytes": archive.SizeBytes, "item_count": archive.ItemCount,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"archive": archive})
}

func (s *Server) handleDownloadArchive(w http.ResponseWriter, r *http.Request) {
	archive, ok, err := s.engine.board.GetAgentArchive(r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.archive_not_found", "archive not found")
		return
	}
	dir := s.engine.archiveDir()
	target := filepath.Join(dir, archive.Filename)
	if !withinRoot(dir, target) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid archive path")
		return
	}
	f, err := os.Open(target)
	if err != nil {
		writeError(w, http.StatusNotFound, "agent.archive_missing", "archive file is missing")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "agent.archive_missing", "archive file is missing")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", archive.Filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, archive.Filename, info.ModTime(), f)
}

func (s *Server) handleDeleteArchive(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.engine.DeleteArchive(r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "agent.archive_not_found", "archive not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleCleanupArchives(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RetainSeconds int64 `json:"retain_seconds"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in, 32*1024) {
			return
		}
	}
	retain := time.Duration(in.RetainSeconds) * time.Second
	if retain <= 0 {
		retain = 30 * 24 * time.Hour
	}
	n, err := s.engine.CleanupArchives(retain)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}
