package agent

// Phase 6 archive restore. A v2 archive (or a legacy v1 archive) is restored
// into a brand-new Agent session without touching the source session. Files are
// extracted with strict source checks (DB record, archive root, filename, size,
// SHA-256), path traversal/absolute/symlink/zip-bomb/entry-count rejection and
// credential filtering. Transcript history is restored as read-only messages and
// events; model usage, turns, tool-run counters, budgets and internal runtime
// transcript state are never replayed, so usage and budgets cannot be
// double-counted. Research memory is rebuilt from the archived summary/state
// through the safe core writer (never by copying raw .research paths).

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"cobble/internal/blackboard"
)

var (
	ErrArchiveNotFound = errors.New("agent: archive not found")
	ErrArchiveMissing  = errors.New("agent: archive file is missing")
	ErrArchiveBusy     = errors.New("agent: archive restore is already in progress")
	ErrArchiveInvalid  = errors.New("agent: invalid archive")
)

type archiveInvalidError struct{ reason string }

func (e *archiveInvalidError) Error() string { return "agent: invalid archive: " + e.reason }
func (e *archiveInvalidError) Unwrap() error { return ErrArchiveInvalid }

func invalidArchive(format string, args ...any) error {
	return &archiveInvalidError{reason: fmt.Sprintf(format, args...)}
}

// archiveRestoreInFlight serializes restores of one archive across engines.
// Sequential restores remain allowed and each creates an independent session.
var archiveRestoreInFlight sync.Map

var archiveRestoreIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

const (
	archiveRestoreMaxZipBytes      = 128 << 20
	archiveRestoreMaxTotalBytes    = 96 << 20
	archiveRestoreMaxEntries       = 4000
	archiveRestoreMaxPathLen       = 512
	archiveRestoreMaxPathDepth     = 32
	archiveRestoreMaxManifestBytes = 2 << 20
	archiveRestoreMaxSummaryBytes  = 2 << 20
)

// ---- archive record types (shared with phase5_archive.go creation) ----

type archiveMessageRecord struct {
	ID        int64           `json:"id,omitempty"`
	TurnID    string          `json:"turn_id,omitempty"`
	RunID     string          `json:"run_id,omitempty"`
	Role      string          `json:"role"`
	Blocks    json.RawMessage `json:"blocks"`
	Usage     json.RawMessage `json:"usage,omitempty"`
	CreatedAt int64           `json:"created_at,omitempty"`
}

type archiveEventRecord struct {
	Type      string          `json:"type"`
	RunID     string          `json:"run_id,omitempty"`
	TurnID    string          `json:"turn_id,omitempty"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt int64           `json:"created_at,omitempty"`
}

type archiveToolRunRecord struct {
	ID            string          `json:"id"`
	RunID         string          `json:"run_id,omitempty"`
	TurnID        string          `json:"turn_id,omitempty"`
	ToolUseID     string          `json:"tool_use_id,omitempty"`
	ToolName      string          `json:"tool_name"`
	Input         json.RawMessage `json:"input,omitempty"`
	OutputPreview string          `json:"output_preview,omitempty"`
	Status        string          `json:"status,omitempty"`
	Policy        string          `json:"policy,omitempty"`
	ApprovalID    string          `json:"approval_id,omitempty"`
	ArtifactID    string          `json:"artifact_id,omitempty"`
	EvidenceID    string          `json:"evidence_id,omitempty"`
	ExitCode      int             `json:"exit_code,omitempty"`
	DurationMS    int64           `json:"duration_ms,omitempty"`
	BytesOut      int64           `json:"bytes_out,omitempty"`
	SHA256        string          `json:"sha256,omitempty"`
	Error         string          `json:"error,omitempty"`
	CreatedAt     int64           `json:"created_at,omitempty"`
	UpdatedAt     int64           `json:"updated_at,omitempty"`
}

type archiveTurnRecord struct {
	ID          string          `json:"id"`
	Seq         int             `json:"seq"`
	UserInput   string          `json:"user_input"`
	Attachments json.RawMessage `json:"attachments,omitempty"`
	Status      string          `json:"status,omitempty"`
	RunID       string          `json:"run_id,omitempty"`
	Model       string          `json:"model,omitempty"`
	Usage       json.RawMessage `json:"usage,omitempty"`
	Error       string          `json:"error,omitempty"`
	CreatedAt   int64           `json:"created_at,omitempty"`
	UpdatedAt   int64           `json:"updated_at,omitempty"`
}

// ---- restore API ----

type archiveRestoreInput struct {
	Title    string `json:"title"`
	AgentKey string `json:"agent_key"`
}

type archiveRestoredFile struct {
	targetRel string
	sha256    string
	bytes     int64
}

type archiveRestoreFile struct {
	z          *zip.File
	arcName    string
	root       string
	rel        string
	rootDoc    bool
	digest     string
	size       int64
	skip       bool
	skipReason string
}

type archiveRestorePlan struct {
	archive          blackboard.AgentArchive
	format           string
	manifest         map[string]any
	summary          string
	sourceTitle      string
	sourceRole       string
	sourceModel      string
	archivedAt       int64
	files            []archiveRestoreFile
	skipped          []map[string]any
	messages         []archiveMessageRecord
	events           []archiveEventRecord
	toolRuns         []archiveToolRunRecord
	turns            []archiveTurnRecord
	usage            map[string]any
	outcome          map[string]any
	researchState    *ResearchMemoryState
	researchOverview map[string]any
	hasOutcome       bool
	hasResearchState bool
	hasTranscript    bool
	hasEvents        bool
}

func (s *Server) handleRestoreArchive(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var in archiveRestoreInput
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in, 64*1024) {
			return
		}
	}
	result, err := s.engine.RestoreArchive(r.Context(), id, in)
	if err != nil {
		writeArchiveRestoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func writeArchiveRestoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrArchiveNotFound):
		writeError(w, http.StatusNotFound, "agent.archive_not_found", "archive not found")
	case errors.Is(err, ErrArchiveMissing):
		writeError(w, http.StatusNotFound, "agent.archive_missing", "archive file is missing")
	case errors.Is(err, ErrArchiveBusy):
		writeError(w, http.StatusConflict, "agent.archive_busy", "该归档正在恢复中，请稍后重试")
	case errors.Is(err, ErrSessionBusy):
		writeError(w, http.StatusConflict, "agent.session_busy", "源会话正在运行中，请先停止当前回复再恢复归档")
	case errors.Is(err, ErrArchiveInvalid):
		writeError(w, http.StatusBadRequest, "agent.invalid_archive", archiveClip(err.Error(), 500))
	case errors.Is(err, ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
	default:
		apiError(w, err)
	}
}

func (s *Server) handleGetArchiveRestore(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(id); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.engine.sessionDir(id), "restore.json"))
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, http.StatusOK, map[string]any{"session_id": id, "restored": false})
		return
	}
	if err != nil {
		apiError(w, err)
		return
	}
	var meta struct {
		RestoredFrom any `json:"restored_from"`
		Report       any `json:"report"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		writeError(w, http.StatusInternalServerError, "agent.restore_meta_invalid", "restore metadata is invalid")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": id, "restored": true, "restored_from": meta.RestoredFrom, "report": meta.Report})
}

// RestoreArchive validates an archive and restores it into a new session. It
// never writes to the source session, never executes archive content and never
// creates model runs.
func (e *Engine) RestoreArchive(ctx context.Context, archiveID string, in archiveRestoreInput) (map[string]any, error) {
	archiveID = strings.TrimSpace(archiveID)
	if !archiveRestoreIDPattern.MatchString(archiveID) || strings.Contains(archiveID, "..") {
		return nil, ErrArchiveNotFound
	}
	archive, ok, err := e.board.GetAgentArchive(archiveID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrArchiveNotFound
	}
	if _, loaded := archiveRestoreInFlight.LoadOrStore(archive.ID, struct{}{}); loaded {
		return nil, ErrArchiveBusy
	}
	defer archiveRestoreInFlight.Delete(archive.ID)

	// Busy source sessions are rejected: the archive snapshot must be stable and
	// restoring a live run could interleave with its writes.
	sourcePresent := false
	if src, srcOK, err := e.board.GetAgentSession(archive.SessionID); err != nil {
		return nil, err
	} else if srcOK {
		sourcePresent = true
		rootID := src.RootSessionID
		if rootID == "" {
			rootID = src.ID
		}
		if e.isActive(src.ID) || e.isActive(rootID) || src.Status == "running" {
			return nil, ErrSessionBusy
		}
	}

	plan, zr, err := e.prepareArchiveRestore(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	now := time.Now().Unix()
	warnings := []string{}
	if !sourcePresent {
		warnings = append(warnings, "源会话记录已不存在；归档仍按数据库记录恢复为只读历史")
	}
	roleKey := strings.TrimSpace(in.AgentKey)
	if roleKey != "" {
		role, ok, err := e.board.GetAgentRole(roleKey)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w: unknown agent role %q", ErrInvalidInput, roleKey)
		}
		if !role.Enabled {
			return nil, fmt.Errorf("%w: agent role %q is disabled", ErrInvalidInput, roleKey)
		}
	} else {
		roleKey = strings.TrimSpace(plan.sourceRole)
		if roleKey == "" {
			roleKey = "triage"
		}
		role, ok, err := e.board.GetAgentRole(roleKey)
		if err != nil {
			return nil, err
		}
		if !ok || !role.Enabled {
			warnings = append(warnings, fmt.Sprintf("归档角色 %q 不可用，已回退为 triage", roleKey))
			roleKey = "triage"
		}
	}
	title := archiveRestoreTitle(in.Title, plan.sourceTitle)
	modelProfileID := strings.TrimSpace(plan.sourceModel)
	if modelProfileID != "" && modelProfileID != "default" {
		if err := e.validateModelProfile(modelProfileID); err != nil {
			warnings = append(warnings, fmt.Sprintf("归档模型 profile %q 不可用，已回退为 default", modelProfileID))
			modelProfileID = "default"
		}
	}
	if modelProfileID == "" {
		modelProfileID = "default"
	}
	newSess, err := e.CreateSessionWithRole(title, modelProfileID, roleKey)
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = e.DeleteSession(newSess.ID) }
	sessionDir := e.sessionDir(newSess.ID)

	// ---- files ----
	restoredFiles := map[string]archiveRestoredFile{}
	restoredPaths := []string{}
	pathMappings := []map[string]string{}
	bytesRestored := int64(0)
	for i := range plan.files {
		f := &plan.files[i]
		if f.skip {
			continue
		}
		data, err := archiveReadZipEntry(f.z, archiveMaxFileBytes)
		if err != nil {
			cleanup()
			return nil, invalidArchive("entry %q could not be read", f.arcName)
		}
		if len(data) > 0 && e.isLikelySecretFile(f.arcName, data) {
			plan.skipped = append(plan.skipped, map[string]any{"path": f.arcName, "reason": "credential_content"})
			continue
		}
		dstRoot := filepath.Join(sessionDir, f.root)
		written, err := archiveWriteFileNoFollow(dstRoot, f.rel, data)
		if err != nil {
			cleanup()
			return nil, err
		}
		if !written {
			plan.skipped = append(plan.skipped, map[string]any{"path": f.arcName, "reason": "exists"})
			continue
		}
		targetRel := f.root + "/" + f.rel
		restoredFiles[f.arcName] = archiveRestoredFile{targetRel: targetRel, sha256: f.digest, bytes: int64(len(data))}
		restoredPaths = append(restoredPaths, targetRel)
		if f.rootDoc {
			pathMappings = append(pathMappings, map[string]string{"from": f.arcName, "to": targetRel})
		}
		bytesRestored += int64(len(data))
	}

	// ---- read-only transcript messages (never turns/tool-run/usage rows) ----
	messagesRestored, messagesSkipped := 0, 0
	restoredMessages := make([]archiveMessageRecord, 0, len(plan.messages))
	for idx, rec := range plan.messages {
		role := strings.TrimSpace(rec.Role)
		if role != "user" && role != "assistant" && role != "tool" {
			messagesSkipped++
			plan.skipped = append(plan.skipped, map[string]any{"path": fmt.Sprintf("transcript/messages.jsonl#%d", idx+1), "reason": "invalid_role"})
			continue
		}
		blocks, ok := archiveRestoreSafeJSON(rec.Blocks, archiveMaxMessageBlocksBytes)
		if !ok {
			messagesSkipped++
			plan.skipped = append(plan.skipped, map[string]any{"path": fmt.Sprintf("transcript/messages.jsonl#%d", idx+1), "reason": "blocks_rejected"})
			continue
		}
		var arr []json.RawMessage
		if json.Unmarshal([]byte(blocks), &arr) != nil {
			messagesSkipped++
			plan.skipped = append(plan.skipped, map[string]any{"path": fmt.Sprintf("transcript/messages.jsonl#%d", idx+1), "reason": "invalid_blocks"})
			continue
		}
		usage := archiveRestoreMessageUsage(rec.Usage)
		createdAt := rec.CreatedAt
		if createdAt <= 0 {
			createdAt = now
		}
		if _, err := e.board.AddAgentMessage(blackboard.AgentMessage{
			SessionID: newSess.ID, TurnID: archiveSafeRecordID(rec.TurnID), RunID: archiveSafeRecordID(rec.RunID),
			Role: role, BlocksJSON: blocks, UsageJSON: usage, CreatedAt: createdAt,
		}); err != nil {
			cleanup()
			return nil, err
		}
		restoredMessages = append(restoredMessages, rec)
		messagesRestored++
	}

	// ---- read-only event history (replayed by the workbench transcript) ----
	eventsRestored, eventsSkipped := 0, 0
	runStarted := map[string]bool{}
	runFinished := map[string]bool{}
	for idx, rec := range plan.events {
		typ := strings.TrimSpace(rec.Type)
		if !archiveTranscriptEventTypes[typ] {
			eventsSkipped++
			continue
		}
		payload, ok := archiveRestoreSafeJSON(rec.Payload, archiveMaxEventPayloadBytes)
		if !ok || !archiveJSONIsObject(payload) {
			eventsSkipped++
			plan.skipped = append(plan.skipped, map[string]any{"path": fmt.Sprintf("transcript/events.jsonl#%d", idx+1), "reason": "payload_rejected"})
			continue
		}
		runID := archiveSafeRecordID(rec.RunID)
		turnID := archiveSafeRecordID(rec.TurnID)
		createdAt := rec.CreatedAt
		if createdAt <= 0 {
			createdAt = now
		}
		if _, err := e.board.AddAgentEvent(blackboard.AgentEvent{
			SessionID: newSess.ID, RunID: runID, TurnID: turnID, Type: typ, PayloadJSON: payload, CreatedAt: createdAt,
		}); err != nil {
			cleanup()
			return nil, err
		}
		eventsRestored++
		switch typ {
		case "run.started":
			runStarted[runID] = true
		case "run.finished", "run.interrupted":
			runFinished[runID] = true
		}
	}
	// Close historical runs that have no archived terminal event so the UI does
	// not treat a restored session as permanently running.
	runsClosed := 0
	startedIDs := make([]string, 0, len(runStarted))
	for id := range runStarted {
		if !runFinished[id] {
			startedIDs = append(startedIDs, id)
		}
	}
	sort.Strings(startedIDs)
	for _, runID := range startedIDs {
		payload := mustJSON(map[string]any{"run_id": runID, "status": "interrupted", "terminal_reason": "archive_restore", "restored": true})
		if _, err := e.board.AddAgentEvent(blackboard.AgentEvent{SessionID: newSess.ID, RunID: runID, Type: "run.finished", PayloadJSON: payload, CreatedAt: now}); err != nil {
			cleanup()
			return nil, err
		}
		runsClosed++
	}

	// A v2 archive normally carries events; when only messages are present (or
	// all events were rejected) synthesize a minimal text transcript for the UI.
	eventsSynthesized := 0
	if eventsRestored == 0 && messagesRestored > 0 {
		for _, rec := range restoredMessages {
			role := strings.TrimSpace(rec.Role)
			if role != "user" && role != "assistant" {
				continue
			}
			text := archiveMessageText(rec.Blocks)
			if strings.TrimSpace(text) == "" {
				continue
			}
			text = archiveClip(text, 8000)
			createdAt := rec.CreatedAt
			if createdAt <= 0 {
				createdAt = now
			}
			runID := archiveSafeRecordID(rec.RunID)
			turnID := archiveSafeRecordID(rec.TurnID)
			var typ string
			var payload map[string]any
			if role == "user" {
				typ = "message.user"
				payload = map[string]any{"text": text, "attachments": []any{}, "created_at": createdAt}
			} else {
				typ = "assistant.text_delta"
				payload = map[string]any{"text": text}
			}
			if _, err := e.board.AddAgentEvent(blackboard.AgentEvent{SessionID: newSess.ID, RunID: runID, TurnID: turnID, Type: typ, PayloadJSON: mustJSON(payload), CreatedAt: createdAt}); err != nil {
				cleanup()
				return nil, err
			}
			eventsSynthesized++
		}
	}

	// ---- outcome (read-only history; evidence/artifacts keep historical refs) ----
	outcomeRestored := false
	if plan.hasOutcome && plan.outcome != nil {
		row, ok := archiveRestoreOutcome(plan.outcome, newSess.ID, now)
		if ok {
			if err := e.board.InsertAgentOutcome(row); err != nil {
				cleanup()
				return nil, err
			}
			outcomeRestored = true
		} else {
			warnings = append(warnings, "归档 outcome 含敏感或无效内容，未恢复")
		}
	}

	// ---- research memory (safe rebuild, never raw .research copy) ----
	researchReport := e.archiveRestoreResearch(ctx, newSess.ID, plan, restoredFiles, now)

	if len(plan.skipped) == 0 {
		plan.skipped = []map[string]any{}
	}
	if len(pathMappings) == 0 {
		pathMappings = []map[string]string{}
	}

	restoredFrom := map[string]any{
		"archive_id": archive.ID, "source_session_id": archive.SessionID, "source_root_session_id": archive.RootSessionID,
		"archive_format": plan.format, "archive_sha256": archive.SHA256, "archived_at": plan.archivedAt,
		"restored_at": now, "restored_by": "operator", "restored_session_id": newSess.ID,
	}
	unavailable := []string{"internal_transcript_state", "model_usage_rows", "budget_counters", "credentials"}
	notes := []string{
		"恢复的是只读历史：messages/events 可供工作台展示，但不会重放为模型上下文，也不恢复内部 transcript 状态；新消息以新的运行上下文继续。",
		"不恢复模型用量、turn 与 tool-run 计数及预算；新会话用量从 0 重新计算。",
		"凭据、隐藏文件、符号链接与 .research 内部证据不恢复；研究摘要按安全规则重建，无法验证的条目会跳过并记录。",
		"Outcome 的 evidence/artifacts 引用保持历史编号，仅作只读审计，不代表新会话中存在对应工具证据。",
		"源会话保持不变；恢复动作记录在新会话的审计与 archive.restored 事件中。",
	}
	if !plan.hasTranscript && !plan.hasEvents {
		notes = append(notes, "该归档（通常为 v1）不含 transcript/messages 或事件历史；仅恢复文件、Outcome 与研究摘要。")
	}
	report := map[string]any{
		"format": plan.format, "archive_format": plan.format, "restored_at": now,
		"title": title, "agent_key": roleKey, "model_profile_id": newSess.ModelProfileID,
		"files_restored": len(restoredPaths), "bytes_restored": bytesRestored, "files": restoredPaths,
		"path_mappings":     pathMappings,
		"messages_restored": messagesRestored, "messages_skipped": messagesSkipped,
		"events_restored": eventsRestored, "events_synthesized": eventsSynthesized, "events_skipped": eventsSkipped,
		"runs_closed":    runsClosed,
		"turns_archived": len(plan.turns), "tool_runs_archived": len(plan.toolRuns),
		"usage_archived":               plan.usage,
		"outcome_restored":             outcomeRestored,
		"research":                     researchReport,
		"transcript_available":         plan.hasTranscript || plan.hasEvents,
		"transcript_internal_restored": false,
		"skipped":                      plan.skipped, "warnings": warnings, "unavailable": unavailable, "notes": notes,
		"limits": map[string]any{
			"max_zip_bytes": archiveRestoreMaxZipBytes, "max_total_uncompressed_bytes": archiveRestoreMaxTotalBytes,
			"max_entries": archiveRestoreMaxEntries, "max_file_bytes": archiveMaxFileBytes,
			"max_messages": archiveMaxTranscriptMessages, "max_events": archiveMaxTranscriptEvents,
		},
	}

	meta := map[string]any{"restored_from": restoredFrom, "restore": report}
	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "restore.json"), metaBytes, 0o600); err != nil {
		cleanup()
		return nil, err
	}

	auditPayload := map[string]any{
		"archive_id": archive.ID, "source_session_id": archive.SessionID, "source_root_session_id": archive.RootSessionID,
		"archive_format": plan.format, "archive_sha256": archive.SHA256, "restored_session_id": newSess.ID,
		"files_restored": len(restoredPaths), "bytes_restored": bytesRestored,
		"messages_restored": messagesRestored, "events_restored": eventsRestored, "events_synthesized": eventsSynthesized,
		"outcome_restored": outcomeRestored, "research_restored": researchReport["restored"],
		"skipped_count": len(plan.skipped), "warnings": warnings,
	}
	if err := e.board.AppendAgentAudit(newSess.ID, "operator", "archive.restored", archive.ID, mustJSON(auditPayload)); err != nil {
		cleanup()
		return nil, err
	}
	e.emitEvent(newSess.ID, "", "", "archive.restored", auditPayload)

	sessResp := sessionResponse(newSess)
	sessResp["restored_from"] = restoredFrom
	return map[string]any{"session": sessResp, "restored_from": restoredFrom, "restore": report}, nil
}

// ---- archive opening and validation ----

func archiveEntryPath(name string) (clean string, isDir bool, err error) {
	if name == "" || len(name) > archiveRestoreMaxPathLen {
		return "", false, fmt.Errorf("entry name is empty or too long")
	}
	if strings.ContainsAny(name, "\\\x00:") {
		return "", false, fmt.Errorf("entry name contains an illegal character")
	}
	if strings.HasPrefix(name, "/") {
		return "", false, fmt.Errorf("absolute entry path is not allowed")
	}
	isDir = strings.HasSuffix(name, "/")
	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" {
		return "", false, fmt.Errorf("entry name is invalid")
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) > archiveRestoreMaxPathDepth {
		return "", false, fmt.Errorf("entry path is too deep")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 255 {
			return "", false, fmt.Errorf("entry path component is invalid")
		}
	}
	return trimmed, isDir, nil
}

func archiveClassifyFileEntry(clean string) (root, rel string, rootDoc, ok bool) {
	top, rest, hasSlash := strings.Cut(clean, "/")
	if hasSlash {
		switch top {
		case "workspace", "uploads", "artifacts", "evidence":
			if rest == "" || !archiveSafeRelPath(rest, archiveRestoreMaxPathLen) {
				return "", "", false, false
			}
			return top, rest, false, true
		}
		return "", "", false, false
	}
	if archiveRootFileAllowed(clean) && archiveSafeRelPath(clean, archiveRestoreMaxPathLen) {
		return "workspace", clean, true, true
	}
	return "", "", false, false
}

func archiveReadZipEntry(f *zip.File, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = archiveMaxFileBytes
	}
	if f.UncompressedSize64 > uint64(limit) {
		return nil, invalidArchive("entry %q exceeds the size limit", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, invalidArchive("entry %q cannot be read", f.Name)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, invalidArchive("entry %q is corrupt", f.Name)
	}
	if int64(len(data)) > limit {
		return nil, invalidArchive("entry %q exceeds the size limit", f.Name)
	}
	if uint64(len(data)) != f.UncompressedSize64 {
		return nil, invalidArchive("entry %q size does not match its header", f.Name)
	}
	return data, nil
}

func archiveFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (e *Engine) prepareArchiveRestore(archive blackboard.AgentArchive) (*archiveRestorePlan, *zip.ReadCloser, error) {
	if !archiveRestoreIDPattern.MatchString(archive.ID) || strings.Contains(archive.ID, "..") {
		return nil, nil, invalidArchive("archive record id is invalid")
	}
	if archive.Filename == "" || filepath.Base(archive.Filename) != archive.Filename || strings.ContainsAny(archive.Filename, "/\\\x00") {
		return nil, nil, invalidArchive("archive record filename is invalid")
	}
	if archive.Filename != archive.ID+".zip" {
		return nil, nil, invalidArchive("archive filename does not match the archive record")
	}
	dir := e.archiveDir()
	target := filepath.Join(dir, archive.Filename)
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, nil, err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return nil, nil, err
	}
	if !withinRoot(absDir, absTarget) {
		return nil, nil, invalidArchive("archive path escapes the archive root")
	}
	info, err := os.Lstat(absTarget)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, ErrArchiveMissing
	}
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, ErrArchiveMissing
	}
	if info.Size() <= 0 {
		return nil, nil, invalidArchive("archive file is empty")
	}
	if info.Size() > archiveRestoreMaxZipBytes {
		return nil, nil, invalidArchive("archive file exceeds the restore size limit")
	}
	if archive.SizeBytes > 0 && info.Size() != archive.SizeBytes {
		return nil, nil, invalidArchive("archive file size does not match the database record")
	}
	sha, err := archiveFileSHA256(absTarget)
	if err != nil {
		return nil, nil, err
	}
	if archive.SHA256 == "" || !strings.EqualFold(sha, archive.SHA256) {
		return nil, nil, invalidArchive("archive checksum does not match the database record")
	}
	zr, err := zip.OpenReader(absTarget)
	if err != nil {
		return nil, nil, invalidArchive("archive is not a valid zip file")
	}
	fail := func(err error) (*archiveRestorePlan, *zip.ReadCloser, error) {
		_ = zr.Close()
		return nil, nil, err
	}
	plan := &archiveRestorePlan{archive: archive, skipped: []map[string]any{}}
	if len(zr.File) > archiveRestoreMaxEntries {
		return fail(invalidArchive("archive has too many entries"))
	}
	meta := map[string][]byte{}
	seen := map[string]bool{}
	declaredTotal := uint64(0)
	actualTotal := int64(0)
	fileEntries := 0
	for _, f := range zr.File {
		clean, isDir, err := archiveEntryPath(f.Name)
		if err != nil {
			return fail(invalidArchive("%v", err))
		}
		if seen[clean] {
			return fail(invalidArchive("duplicate archive entry %q", clean))
		}
		seen[clean] = true
		if isDir || f.Mode().IsDir() {
			// Directory entries carry no data; parents are created while writing files.
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fail(invalidArchive("symlink entry %q is not allowed", clean))
		}
		if !f.Mode().IsRegular() {
			return fail(invalidArchive("entry %q is not a regular file", clean))
		}
		if f.Method != zip.Store && f.Method != zip.Deflate {
			return fail(invalidArchive("entry %q uses an unsupported compression method", clean))
		}
		if f.Flags&0x1 != 0 {
			return fail(invalidArchive("encrypted entry %q is not allowed", clean))
		}
		if f.UncompressedSize64 > archiveMaxFileBytes {
			return fail(invalidArchive("entry %q exceeds the per-file size limit", clean))
		}
		declaredTotal += f.UncompressedSize64
		if declaredTotal > archiveRestoreMaxTotalBytes {
			return fail(invalidArchive("archive expands beyond the restore size limit"))
		}
		readBounded := func(limit int64) ([]byte, error) {
			data, err := archiveReadZipEntry(f, limit)
			if err != nil {
				return nil, err
			}
			actualTotal += int64(len(data))
			if actualTotal > archiveRestoreMaxTotalBytes {
				return nil, invalidArchive("archive expands beyond the restore size limit")
			}
			return data, nil
		}
		switch clean {
		case "manifest.json":
			data, err := readBounded(archiveRestoreMaxManifestBytes)
			if err != nil {
				return fail(err)
			}
			meta[clean] = data
		case "SUMMARY.md":
			data, err := readBounded(archiveRestoreMaxSummaryBytes)
			if err != nil {
				return fail(err)
			}
			plan.summary = string(data)
		case "archive-skipped.json":
			if _, err := readBounded(archiveMaxFileBytes); err != nil {
				return fail(err)
			}
		case "transcript/messages.jsonl", "transcript/events.jsonl", "transcript/tool-runs.jsonl", "transcript/turns.jsonl", "usage.json", "outcome.json", "research/state.json":
			data, err := readBounded(archiveMaxFileBytes)
			if err != nil {
				return fail(err)
			}
			meta[clean] = data
		default:
			root, rel, rootDoc, ok := archiveClassifyFileEntry(clean)
			if !ok {
				return fail(invalidArchive("unexpected archive entry %q", clean))
			}
			fileEntries++
			if fileEntries > archiveMaxItems {
				return fail(invalidArchive("archive has too many file entries"))
			}
			fe := archiveRestoreFile{z: f, arcName: clean, root: root, rel: rel, rootDoc: rootDoc, size: int64(f.UncompressedSize64)}
			if archiveSkipName(clean, false) {
				fe.skip = true
				fe.skipReason = "excluded_name"
				plan.files = append(plan.files, fe)
				continue
			}
			data, err := readBounded(archiveMaxFileBytes)
			if err != nil {
				return fail(err)
			}
			fe.digest = sha256HexBytes(data)
			if len(data) > 0 && e.isLikelySecretFile(clean, data) {
				fe.skip = true
				fe.skipReason = "credential_content"
			}
			plan.files = append(plan.files, fe)
		}
	}
	manifestRaw, ok := meta["manifest.json"]
	if !ok {
		return fail(invalidArchive("manifest.json is missing"))
	}
	format, manifest, err := archiveParseManifest(manifestRaw, archive)
	if err != nil {
		return fail(err)
	}
	plan.format = format
	plan.manifest = manifest
	plan.sourceTitle, plan.sourceRole, plan.sourceModel, plan.archivedAt = archiveManifestSession(manifest)

	// Resolve target collisions: files inside workspace/uploads/artifacts/evidence
	// win over root-level reports mapped into workspace/.
	nonDoc := map[string]bool{}
	for i := range plan.files {
		f := &plan.files[i]
		if f.skip || f.rootDoc {
			continue
		}
		key := f.root + "/" + f.rel
		nonDoc[key] = true
	}
	claimed := map[string]bool{}
	for i := range plan.files {
		f := &plan.files[i]
		if f.skip {
			plan.skipped = append(plan.skipped, map[string]any{"path": f.arcName, "reason": f.skipReason})
			continue
		}
		key := f.root + "/" + f.rel
		if f.rootDoc && nonDoc[key] {
			f.skip = true
			plan.skipped = append(plan.skipped, map[string]any{"path": f.arcName, "reason": "target_conflict"})
			continue
		}
		if claimed[key] {
			f.skip = true
			plan.skipped = append(plan.skipped, map[string]any{"path": f.arcName, "reason": "target_conflict"})
			continue
		}
		claimed[key] = true
	}
	// A target path may not be both a file and a parent directory of another file.
	for key := range claimed {
		parts := strings.Split(key, "/")
		for i := 1; i < len(parts); i++ {
			if claimed[strings.Join(parts[:i], "/")] {
				return fail(invalidArchive("archive contains conflicting file and directory paths"))
			}
		}
	}

	if format == archiveFormatV2 {
		if raw, ok := meta["transcript/messages.jsonl"]; ok {
			msgs, err := archiveParseMessages(raw)
			if err != nil {
				return fail(err)
			}
			plan.messages = msgs
			plan.hasTranscript = len(msgs) > 0
		}
		if raw, ok := meta["transcript/events.jsonl"]; ok {
			events, err := archiveParseEvents(raw)
			if err != nil {
				return fail(err)
			}
			plan.events = events
			plan.hasEvents = len(events) > 0
		}
		if raw, ok := meta["transcript/tool-runs.jsonl"]; ok {
			runs, err := archiveParseToolRuns(raw)
			if err != nil {
				return fail(err)
			}
			plan.toolRuns = runs
		}
		if raw, ok := meta["transcript/turns.jsonl"]; ok {
			turns, err := archiveParseTurns(raw)
			if err != nil {
				return fail(err)
			}
			plan.turns = turns
		}
		if raw, ok := meta["usage.json"]; ok {
			var u map[string]any
			if err := json.Unmarshal(raw, &u); err != nil || u == nil {
				return fail(invalidArchive("usage.json is malformed"))
			}
			plan.usage = u
		}
		if raw, ok := meta["outcome.json"]; ok {
			var o map[string]any
			if err := json.Unmarshal(raw, &o); err != nil || o == nil {
				return fail(invalidArchive("outcome.json is malformed"))
			}
			plan.outcome = o
			plan.hasOutcome = true
		}
		if raw, ok := meta["research/state.json"]; ok {
			var st ResearchMemoryState
			if err := strictResearchJSON(raw, &st); err != nil {
				return fail(invalidArchive("research/state.json is malformed"))
			}
			if st.Version != researchMemoryVersion || st.NextID == 0 || len(st.Entries) > researchMaxEntries || len(st.Observations) > researchMaxObservations {
				return fail(invalidArchive("research/state.json has an invalid version or capacity"))
			}
			if err := validateResearchState(st); err != nil {
				return fail(invalidArchive("research/state.json violates research state invariants"))
			}
			plan.researchState = &st
			plan.hasResearchState = true
		}
	}
	if !plan.hasOutcome {
		if o, ok := manifest["outcome"].(map[string]any); ok && o != nil {
			plan.outcome = o
			plan.hasOutcome = true
		}
	}
	if res, ok := manifest["research"].(map[string]any); ok {
		plan.researchOverview = res
	}
	return plan, zr, nil
}

// ---- manifest / structured payload parsing ----

func archiveMapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func archiveMapInt64(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}

func archiveAnyString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func archiveAnyStringSlice(v any) []string {
	var out []string
	switch list := v.(type) {
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, list...)
	}
	return out
}

func archiveParseManifest(raw []byte, archive blackboard.AgentArchive) (string, map[string]any, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return "", nil, invalidArchive("manifest.json is malformed")
	}
	format := archiveMapString(m, "format")
	if format != archiveFormatV1 && format != archiveFormatV2 {
		return "", nil, invalidArchive("unsupported archive format")
	}
	sess, _ := m["session"].(map[string]any)
	if sess == nil {
		return "", nil, invalidArchive("manifest is missing session metadata")
	}
	mid := archiveMapString(sess, "id")
	sid := archiveMapString(m, "session_id")
	if mid == "" && sid == "" {
		return "", nil, invalidArchive("manifest does not identify a source session")
	}
	if mid != "" && mid != archive.SessionID {
		return "", nil, invalidArchive("manifest session does not match the archive record")
	}
	if sid != "" && sid != archive.SessionID {
		return "", nil, invalidArchive("manifest session_id does not match the archive record")
	}
	root := archiveMapString(sess, "root_session_id")
	if root != "" && archive.RootSessionID != "" && root != archive.RootSessionID {
		return "", nil, invalidArchive("manifest root session does not match the archive record")
	}
	return format, m, nil
}

func archiveManifestSession(m map[string]any) (title, role, model string, archivedAt int64) {
	sess, _ := m["session"].(map[string]any)
	title = archiveSafeTitle(archiveMapString(sess, "title"))
	role = archiveMapString(sess, "agent_key")
	if len(role) > 64 || strings.ContainsAny(role, " \t\r\n") {
		role = ""
	}
	model = archiveMapString(sess, "model_profile_id")
	if len(model) > 128 || strings.ContainsAny(model, "\x00\r\n") {
		model = ""
	}
	archivedAt = archiveMapInt64(m, "archived_at")
	return
}

func archiveJSONLines(raw []byte, max int, each func([]byte) error) error {
	count := 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		count++
		if count > max {
			return invalidArchive("structured archive file has too many records")
		}
		if err := each([]byte(line)); err != nil {
			return err
		}
	}
	return nil
}

func archiveParseMessages(raw []byte) ([]archiveMessageRecord, error) {
	var out []archiveMessageRecord
	err := archiveJSONLines(raw, archiveMaxTranscriptMessages, func(line []byte) error {
		var rec archiveMessageRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return invalidArchive("transcript/messages.jsonl is malformed")
		}
		if len(rec.Blocks) == 0 || len(rec.Blocks) > archiveMaxMessageBlocksBytes {
			return invalidArchive("transcript/messages.jsonl has an invalid blocks payload")
		}
		var arr []json.RawMessage
		if json.Unmarshal(rec.Blocks, &arr) != nil {
			return invalidArchive("transcript/messages.jsonl has a non-array blocks payload")
		}
		out = append(out, rec)
		return nil
	})
	return out, err
}

func archiveParseEvents(raw []byte) ([]archiveEventRecord, error) {
	var out []archiveEventRecord
	err := archiveJSONLines(raw, archiveMaxTranscriptEvents, func(line []byte) error {
		var rec archiveEventRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return invalidArchive("transcript/events.jsonl is malformed")
		}
		typ := strings.TrimSpace(rec.Type)
		if typ == "" || len(rec.Payload) == 0 || len(rec.Payload) > archiveMaxEventPayloadBytes {
			return invalidArchive("transcript/events.jsonl has an invalid event record")
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(rec.Payload, &obj) != nil {
			return invalidArchive("transcript/events.jsonl has a non-object payload")
		}
		if archiveTranscriptEventTypes[typ] {
			rec.Type = typ
			out = append(out, rec)
		}
		return nil
	})
	return out, err
}

func archiveParseToolRuns(raw []byte) ([]archiveToolRunRecord, error) {
	var out []archiveToolRunRecord
	err := archiveJSONLines(raw, archiveMaxToolRuns, func(line []byte) error {
		var rec archiveToolRunRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return invalidArchive("transcript/tool-runs.jsonl is malformed")
		}
		if strings.TrimSpace(rec.ID) == "" || strings.TrimSpace(rec.ToolName) == "" {
			return invalidArchive("transcript/tool-runs.jsonl has an incomplete tool run")
		}
		if len(rec.Input) > 0 && !json.Valid(rec.Input) {
			return invalidArchive("transcript/tool-runs.jsonl has an invalid input payload")
		}
		out = append(out, rec)
		return nil
	})
	return out, err
}

func archiveParseTurns(raw []byte) ([]archiveTurnRecord, error) {
	var out []archiveTurnRecord
	err := archiveJSONLines(raw, archiveMaxTurns, func(line []byte) error {
		var rec archiveTurnRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return invalidArchive("transcript/turns.jsonl is malformed")
		}
		if strings.TrimSpace(rec.ID) == "" {
			return invalidArchive("transcript/turns.jsonl has an incomplete turn")
		}
		if len(rec.Attachments) > 0 && !json.Valid(rec.Attachments) {
			return invalidArchive("transcript/turns.jsonl has an invalid attachments payload")
		}
		if len(rec.Usage) > 0 && !json.Valid(rec.Usage) {
			return invalidArchive("transcript/turns.jsonl has an invalid usage payload")
		}
		out = append(out, rec)
		return nil
	})
	return out, err
}

// ---- restore helpers ----

func archiveRestoreTitle(requested, source string) string {
	base := strings.TrimSpace(requested)
	if base == "" {
		base = strings.TrimSpace(source)
	}
	base = strings.TrimSpace(RedactResearchText(base))
	for i := 0; i < 3 && researchContainsSecret(base); i++ {
		base = RedactResearchText(base)
	}
	if researchContainsSecret(base) || base == "" {
		base = "新对话"
	}
	base = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, base)
	base = strings.TrimSpace(base)
	if base == "" {
		base = "新对话"
	}
	title := base
	if !strings.HasPrefix(title, "[restored] ") {
		title = "[restored] " + base
	}
	runes := []rune(title)
	if len(runes) > 120 {
		title = string(runes[:120])
	}
	return title
}

func archiveWriteFileNoFollow(baseDir, rel string, data []byte) (bool, error) {
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return false, err
	}
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(baseAbs)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("agent: restored root is unavailable")
	}
	if !archiveSafeRelPath(rel, archiveRestoreMaxPathLen) {
		return false, fmt.Errorf("agent: invalid restore path")
	}
	parts := strings.Split(rel, "/")
	current := baseAbs
	for i, part := range parts {
		current = filepath.Join(current, part)
		if !withinRoot(baseAbs, current) {
			return false, fmt.Errorf("agent: restore path escapes root")
		}
		if i == len(parts)-1 {
			f, err := os.OpenFile(current, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				if errors.Is(err, os.ErrExist) {
					return false, nil
				}
				return false, err
			}
			if _, werr := f.Write(data); werr != nil {
				_ = f.Close()
				_ = os.Remove(current)
				return false, werr
			}
			if cerr := f.Close(); cerr != nil {
				_ = os.Remove(current)
				return false, cerr
			}
			return true, nil
		}
		fi, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if merr := os.Mkdir(current, 0o755); merr != nil && !errors.Is(merr, os.ErrExist) {
				return false, merr
			}
			continue
		}
		if err != nil {
			return false, err
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return false, fmt.Errorf("agent: restore target path is unsafe")
		}
	}
	return false, nil
}

func archiveSafeRecordID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 80 {
		return ""
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return ""
	}
	return id
}

func archiveRestoreSafeJSON(raw []byte, max int) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	return archiveSafeJSONText(string(raw), max)
}

func archiveJSONIsObject(s string) bool {
	var obj map[string]json.RawMessage
	return json.Unmarshal([]byte(s), &obj) == nil && obj != nil
}

func archiveJSONIsArray(s string) bool {
	var arr []json.RawMessage
	return json.Unmarshal([]byte(s), &arr) == nil && arr != nil
}

func archiveRestoreMessageUsage(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return "{}"
	}
	out := map[string]any{}
	for _, k := range []string{"input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "reasoning_tokens"} {
		if n, ok := m[k].(float64); ok && n >= 0 {
			out[k] = int64(n)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func archiveMessageText(raw json.RawMessage) string {
	var blocks []map[string]any
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var sb strings.Builder
	for _, b := range blocks {
		if typ, _ := b["type"].(string); typ != "text" {
			continue
		}
		if text, _ := b["text"].(string); text != "" {
			sb.WriteString(text)
		}
	}
	return sb.String()
}

func archiveRestoreJSONField(v any, fallback string, max int) string {
	if v == nil {
		return fallback
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fallback
	}
	s, ok := archiveSafeJSONText(string(raw), max)
	if !ok || !archiveJSONIsArray(s) {
		return fallback
	}
	return s
}

func archiveRestoreOptionalObject(v any, max int) string {
	if v == nil {
		return ""
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	s, ok := archiveSafeJSONText(string(raw), max)
	if !ok || !archiveJSONIsObject(s) {
		return ""
	}
	return s
}

func archiveRestoreOutcome(m map[string]any, sessionID string, now int64) (blackboard.AgentOutcome, bool) {
	state := archiveMapString(m, "state")
	if state == "" {
		state = archiveMapString(m, "status")
	}
	switch state {
	case "unverified", "partial", "blocked", "verified":
	default:
		state = "unverified"
	}
	level := archiveMapString(m, "verification_level")
	if level == "" {
		level = archiveMapString(m, "confidence")
	}
	switch level {
	case "inference", "observed", "reproduced", "accepted":
	default:
		level = "inference"
	}
	summary, ok := archiveSafeText(archiveAnyString(m["summary"]), 4000)
	if !ok {
		return blackboard.AgentOutcome{}, false
	}
	criterion, ok := archiveSafeText(archiveAnyString(m["criterion"]), 2000)
	if !ok {
		return blackboard.AgentOutcome{}, false
	}
	verification, ok := archiveSafeText(archiveAnyString(m["verification"]), 4000)
	if !ok {
		return blackboard.AgentOutcome{}, false
	}
	experiment, _ := archiveSafeText(archiveAnyString(m["experiment_id"]), 120)
	createdAt := archiveMapInt64(m, "created_at")
	if createdAt <= 0 {
		createdAt = now
	}
	updatedAt := archiveMapInt64(m, "updated_at")
	if updatedAt <= 0 {
		updatedAt = createdAt
	}
	return blackboard.AgentOutcome{
		ID: newID("out"), SessionID: sessionID,
		RunID: archiveSafeRecordID(archiveMapString(m, "run_id")), TurnID: archiveSafeRecordID(archiveMapString(m, "turn_id")),
		Status: state, Confidence: level, State: state, VerificationLevel: level,
		Summary: summary, Criterion: criterion, Verification: verification,
		EvidenceJSON:           archiveRestoreJSONField(m["evidence"], "[]", 64<<10),
		ArtifactsJSON:          archiveRestoreJSONField(m["artifacts"], "[]", 64<<10),
		ExperimentID:           experiment,
		BaselineEvidenceJSON:   archiveRestoreOptionalObject(m["baseline_evidence"], 64<<10),
		ResultEvidenceJSON:     archiveRestoreOptionalObject(m["result_evidence"], 64<<10),
		AcceptanceEvidenceJSON: archiveRestoreOptionalObject(m["acceptance_evidence"], 64<<10),
		CreatedAt:              createdAt, UpdatedAt: updatedAt,
	}, true
}

func (e *Engine) archiveRestoreResearch(ctx context.Context, sessionID string, plan *archiveRestorePlan, restored map[string]archiveRestoredFile, now int64) map[string]any {
	report := map[string]any{
		"restored": false, "source": "none", "objective_restored": false,
		"entries_restored": 0, "entries_skipped": 0, "observations_archived": 0, "observations_restored": 0,
		"skipped_entries": []map[string]any{},
		"note":            "研究记忆按安全规则重建：观测证据文件位于 .research 且不归档/不恢复，依赖缺失证据的条目会跳过；run.json 检查点不恢复。",
	}
	reportSkipped := []map[string]any{}
	sourceEntries := []ResearchMemoryEntry{}
	sourceByID := map[string]ResearchMemoryEntry{}
	var objective string
	var criteria, nextSteps []string
	nextID := uint64(1)
	switch {
	case plan.hasResearchState && plan.researchState != nil:
		st := plan.researchState
		report["source"] = "research_state"
		report["observations_archived"] = len(st.Observations)
		objective = st.Objective
		criteria = append([]string{}, st.CompletionCriteria...)
		nextSteps = append([]string{}, st.NextSteps...)
		for _, en := range st.Entries {
			sourceEntries = append(sourceEntries, en)
			sourceByID[en.ID] = en
		}
		nextID = archiveNextIDFromState(*st)
	case len(plan.researchOverview) > 0:
		report["source"] = "manifest_overview"
		ov := plan.researchOverview
		objective = archiveAnyString(ov["objective"])
		criteria = archiveAnyStringSlice(ov["completion_criteria"])
		nextSteps = archiveAnyStringSlice(ov["next_steps"])
		if list, ok := ov["entries"].([]any); ok {
			for _, item := range list {
				em, ok := item.(map[string]any)
				if !ok {
					continue
				}
				en := ResearchMemoryEntry{
					ID: archiveAnyString(em["id"]), Kind: archiveAnyString(em["kind"]),
					Summary: archiveAnyString(em["summary"]), Scope: archiveAnyString(em["scope"]),
					Support: "unverified", CreatedAt: archiveAnyString(em["created_at"]),
				}
				sourceEntries = append(sourceEntries, en)
				sourceByID[en.ID] = en
			}
		}
		nextID = archiveNextIDFromState(ResearchMemoryState{Entries: sourceEntries})
	default:
		return report
	}
	out := ResearchMemoryState{
		Version: researchMemoryVersion, Revision: 1, UpdatedAt: time.Unix(now, 0).UTC().Format(time.RFC3339Nano),
		Entries: []ResearchMemoryEntry{}, Observations: []ResearchToolEvidence{},
	}
	if s, ok := archiveSafeText(objective, 3000); ok {
		out.Objective = s
	}
	for _, c := range criteria {
		if len(out.CompletionCriteria) >= 16 {
			break
		}
		if s, ok := archiveSafeText(c, 800); ok && s != "" {
			out.CompletionCriteria = append(out.CompletionCriteria, s)
		}
	}
	for _, c := range nextSteps {
		if len(out.NextSteps) >= 16 {
			break
		}
		if s, ok := archiveSafeText(c, 800); ok && s != "" {
			out.NextSteps = append(out.NextSteps, s)
		}
	}
	retained := map[string]bool{}
	var pending []ResearchMemoryEntry
	for _, en := range sourceEntries {
		if len(pending) >= researchMaxEntries {
			reportSkipped = append(reportSkipped, map[string]any{"id": en.ID, "kind": en.Kind, "reason": "entry_limit"})
			continue
		}
		if !researchIDPattern.MatchString(en.ID) || !strings.HasPrefix(en.ID, "r") || retained[en.ID] || !researchKind(en.Kind) {
			reportSkipped = append(reportSkipped, map[string]any{"id": en.ID, "kind": en.Kind, "reason": "invalid_entry"})
			continue
		}
		summary, ok := archiveSafeText(en.Summary, 3000)
		if !ok || summary == "" {
			reportSkipped = append(reportSkipped, map[string]any{"id": en.ID, "kind": en.Kind, "reason": "invalid_summary"})
			continue
		}
		scope, ok := archiveSafeText(en.Scope, 1200)
		if !ok {
			reportSkipped = append(reportSkipped, map[string]any{"id": en.ID, "kind": en.Kind, "reason": "invalid_scope"})
			continue
		}
		ne := ResearchMemoryEntry{ID: en.ID, Kind: en.Kind, Summary: summary, Scope: scope, Support: "unverified", CreatedAt: en.CreatedAt}
		for _, ev := range en.Evidence {
			if len(ne.Evidence) >= 8 {
				break
			}
			if !archiveSafeRelPath(ev.Path, 500) {
				continue
			}
			rf, ok := restored[ev.Path]
			if !ok {
				continue
			}
			if !researchHashPattern.MatchString(ev.SHA256) || rf.sha256 != ev.SHA256 {
				continue
			}
			if ev.Bytes > 0 && rf.bytes != ev.Bytes {
				continue
			}
			desc, ok := archiveSafeText(ev.Description, 1000)
			if !ok {
				desc = ""
			}
			ne.Evidence = append(ne.Evidence, ResearchEvidence{Path: rf.targetRel, Description: desc, SHA256: rf.sha256, Bytes: rf.bytes})
		}
		if len(ne.Evidence) > 0 {
			ne.Support = "local_file_evidence"
		}
		if (ne.Kind == "fact" || ne.Kind == "refutation" || ne.Kind == "failure") && len(ne.Evidence) == 0 {
			reportSkipped = append(reportSkipped, map[string]any{"id": en.ID, "kind": en.Kind, "reason": "missing_evidence"})
			continue
		}
		for _, ref := range sourceByID[en.ID].CredentialRefs {
			if len(ne.CredentialRefs) >= 8 {
				break
			}
			if strings.HasPrefix(ref, "cred:") && researchIDPattern.MatchString(strings.TrimPrefix(ref, "cred:")) {
				ne.CredentialRefs = append(ne.CredentialRefs, ref)
			}
		}
		retained[en.ID] = true
		pending = append(pending, ne)
	}
	for i := range pending {
		src := sourceByID[pending[i].ID]
		for _, id := range src.DependsOn {
			if len(pending[i].DependsOn) >= 16 {
				break
			}
			if retained[id] && id != pending[i].ID && !stringInSlice(id, pending[i].DependsOn) {
				pending[i].DependsOn = append(pending[i].DependsOn, id)
			}
		}
		for _, id := range src.Supersedes {
			if len(pending[i].Supersedes) >= 8 {
				break
			}
			if retained[id] && id != pending[i].ID && !stringInSlice(id, pending[i].Supersedes) {
				pending[i].Supersedes = append(pending[i].Supersedes, id)
			}
		}
	}
	out.Entries = pending
	out.NextID = nextID
	report["entries_skipped"] = len(reportSkipped)
	report["skipped_entries"] = reportSkipped
	report["objective_restored"] = out.Objective != ""
	if out.Objective == "" && len(out.CompletionCriteria) == 0 && len(out.NextSteps) == 0 && len(out.Entries) == 0 {
		report["note"] = "归档研究摘要为空或所有条目缺少可验证证据；未写入研究记忆。"
		return report
	}
	if err := validateResearchState(out); err != nil {
		report["error"] = "研究状态未通过安全校验，未写入"
		return report
	}
	if researchContainsSecret(mustJSON(out)) {
		report["error"] = "研究状态仍含敏感内容，未写入"
		return report
	}
	mem, err := NewResearchMemory(e.sessionDir(sessionID))
	if err != nil {
		report["error"] = "研究记忆不可用"
		return report
	}
	unlock, err := mem.lock(ctx)
	if err != nil {
		report["error"] = "研究记忆锁定失败"
		return report
	}
	defer unlock()
	if err := mem.save(out); err != nil {
		report["error"] = "研究记忆写入失败"
		return report
	}
	report["restored"] = true
	report["entries_restored"] = len(out.Entries)
	report["completion_criteria_restored"] = len(out.CompletionCriteria)
	report["next_steps_restored"] = len(out.NextSteps)
	return report
}
