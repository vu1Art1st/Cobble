package agent

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

type p6ZipEntry struct {
	name string
	data []byte
	mode os.FileMode
}

func p6ZipBytes(t *testing.T, entries []p6ZipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip create %s: %v", e.name, err)
		}
		if _, err := w.Write(e.data); err != nil {
			t.Fatalf("zip write %s: %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func p6JSONMap(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func p6Manifest(sessionID, rootID, title, role, model string) map[string]any {
	root := rootID
	if root == "" {
		root = sessionID
	}
	return map[string]any{
		"format": archiveFormatV2,
		"session": map[string]any{
			"id": sessionID, "title": title, "agent_key": role, "model_profile_id": model,
			"parent_session_id": "", "root_session_id": root, "created_at": time.Now().Unix(),
		},
		"archived_at": time.Now().Unix(), "usage": map[string]any{"input_tokens": 0, "output_tokens": 0},
		"outcome": nil, "research": map[string]any{}, "session_id": sessionID, "reason": "test", "skipped": []any{},
	}
}

func p6WriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func p6InsertArchive(t *testing.T, e *Engine, id, sessionID, rootID, filename string, data []byte, shaOverride string) blackboard.AgentArchive {
	t.Helper()
	if filename == "" {
		filename = id + ".zip"
	}
	if err := os.MkdirAll(e.archiveDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if data != nil {
		if err := os.WriteFile(filepath.Join(e.archiveDir(), filename), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if shaOverride != "" {
		sha = shaOverride
	}
	if rootID == "" {
		rootID = sessionID
	}
	a := blackboard.AgentArchive{
		ID: id, SessionID: sessionID, RootSessionID: rootID, Reason: "test", Filename: filename,
		SizeBytes: int64(len(data)), SHA256: sha, ItemCount: 1, CreatedAt: time.Now().Unix(),
	}
	if err := e.board.InsertAgentArchive(a); err != nil {
		t.Fatalf("insert archive: %v", err)
	}
	return a
}

func p6RestoreHTTP(t *testing.T, baseURL, archiveID string, body map[string]any) (int, map[string]any) {
	t.Helper()
	code, resp, _ := phase4JSON(t, http.MethodPost, baseURL+"/api/v1/agent/archives/"+archiveID+"/restore", body)
	return code, resp
}

func p6SessionCount(t *testing.T, e *Engine) int {
	t.Helper()
	sessions, err := e.board.ListAgentSessions(500)
	if err != nil {
		t.Fatal(err)
	}
	return len(sessions)
}

func p6SkippedReasons(report map[string]any) map[string]string {
	out := map[string]string{}
	list, _ := report["skipped"].([]any)
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		path, _ := m["path"].(string)
		reason, _ := m["reason"].(string)
		out[path] = reason
	}
	return out
}

func p6ReadZipContents(t *testing.T, path string) map[string][]byte {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		out[f.Name] = data
	}
	return out
}

func TestPhase6ArchiveRestoreV2RoundTrip(t *testing.T) {
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	sess, err := e.CreateSessionWithRole("原始归档会话", "fake", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	base := e.sessionDir(sess.ID)
	p6WriteFile(t, filepath.Join(base, "workspace/hello.txt"), "hello archive")
	p6WriteFile(t, filepath.Join(base, "workspace/sub/notes.md"), "sub notes")
	p6WriteFile(t, filepath.Join(base, "uploads/challenge.bin"), "upload-bytes")
	p6WriteFile(t, filepath.Join(base, "artifacts/report.png"), "artifact-bytes")
	p6WriteFile(t, filepath.Join(base, "workspace/evidence.txt"), "evidence-line")
	p6WriteFile(t, filepath.Join(base, "workspace/WRITEUP.md"), "# workspace writeup")
	p6WriteFile(t, filepath.Join(base, "WRITEUP.md"), "# root writeup")
	p6WriteFile(t, filepath.Join(base, "REPORT.md"), "# root report")
	p6WriteFile(t, filepath.Join(base, "workspace/leak.txt"), "api_key: sk-1234567890abcdef")
	p6WriteFile(t, filepath.Join(base, ".env"), "API_KEY=sk-1234567890abcdef")
	p6WriteFile(t, filepath.Join(base, "workspace/.hidden"), "hidden")
	p6WriteFile(t, filepath.Join(base, "workspace/node_modules/pkg/index.js"), "node")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "workspace", "link.txt")); err != nil {
		t.Fatal(err)
	}

	// Research memory: objective, criteria, hypothesis, fact with a real local
	// evidence file, decision backed by a tool observation, and a fact whose only
	// evidence lives under .research (must be skipped on restore).
	mem, err := NewResearchMemory(base)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	objective := "获取 flag 并记录证据"
	criteria := []string{"提交 flag"}
	steps := []string{"检查工作区证据"}
	if _, err := mem.Record(ctx, ResearchRecordInput{Objective: &objective, CompletionCriteria: &criteria, NextSteps: &steps}); err != nil {
		t.Fatalf("record objective: %v", err)
	}
	obsID, err := mem.ObserveToolContext(ctx, "Shell", json.RawMessage(`{"command":"echo obs"}`), "obs-result-flag-ish", false)
	if err != nil || obsID == "" {
		t.Fatalf("observe: %q %v", obsID, err)
	}
	p6WriteFile(t, filepath.Join(base, ".research", "evidence", "manual.txt"), "manual evidence")
	if _, err := mem.Record(ctx, ResearchRecordInput{Entry: &ResearchEntryInput{Kind: "hypothesis", Summary: "假设：flag 位于工作区"}}); err != nil {
		t.Fatalf("record hypothesis: %v", err)
	}
	if _, err := mem.Record(ctx, ResearchRecordInput{Entry: &ResearchEntryInput{Kind: "fact", Summary: "事实：证据文件包含 evidence-line", Evidence: []ResearchEvidenceInput{{Path: "workspace/evidence.txt", Description: "本地证据"}}}}); err != nil {
		t.Fatalf("record fact: %v", err)
	}
	if _, err := mem.Record(ctx, ResearchRecordInput{Entry: &ResearchEntryInput{Kind: "decision", Summary: "决策：依据工具观察继续", EvidenceIDs: []string{obsID}}}); err != nil {
		t.Fatalf("record decision: %v", err)
	}
	if _, err := mem.Record(ctx, ResearchRecordInput{Entry: &ResearchEntryInput{Kind: "fact", Summary: "事实：仅存在于 .research 内部证据", Evidence: []ResearchEvidenceInput{{Path: ".research/evidence/manual.txt"}}}}); err != nil {
		t.Fatalf("record missing fact: %v", err)
	}

	// A realistic fake run yields messages, tool events, tool runs and turns.
	turn, runID := makeFakeRun(e, t, sess.ID, "请分析这道 CTF 题目")
	secretBlocks := `[{"type":"text","text":"token=sk-1234567890abcdef"}]`
	if _, err := e.board.AddAgentMessage(blackboard.AgentMessage{
		SessionID: sess.ID, TurnID: turn.ID, RunID: runID, Role: "user", BlocksJSON: secretBlocks, UsageJSON: `{"input_tokens":7}`,
	}); err != nil {
		t.Fatalf("add secret message: %v", err)
	}
	now := time.Now().Unix()
	if err := e.board.InsertAgentOutcome(blackboard.AgentOutcome{
		ID: newID("out"), SessionID: sess.ID, RunID: runID, TurnID: turn.ID,
		Status: "partial", Confidence: "observed", State: "partial", VerificationLevel: "observed",
		Summary: "已定位关键线索", Criterion: "获取 flag", Verification: "工作区证据文件已核对",
		EvidenceJSON: "[]", ArtifactsJSON: `["workspace/evidence.txt"]`, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("insert outcome: %v", err)
	}

	archive, err := e.CreateArchive(sess.ID, "explicit")
	if err != nil {
		t.Fatalf("create archive: %v", err)
	}
	contents := p6ReadZipContents(t, filepath.Join(e.archiveDir(), archive.Filename))
	for _, want := range []string{
		"manifest.json", "SUMMARY.md", "transcript/messages.jsonl", "transcript/events.jsonl",
		"transcript/tool-runs.jsonl", "transcript/turns.jsonl", "usage.json", "outcome.json", "research/state.json",
		"workspace/hello.txt", "workspace/sub/notes.md", "uploads/challenge.bin", "artifacts/report.png",
		"workspace/evidence.txt", "workspace/WRITEUP.md", "WRITEUP.md", "REPORT.md",
	} {
		if _, ok := contents[want]; !ok {
			t.Fatalf("archive missing %s; entries=%v", want, p6ZipNames(contents))
		}
	}
	for _, banned := range []string{".env", "workspace/.hidden", "workspace/leak.txt", "workspace/node_modules/pkg/index.js", "workspace/link.txt", "transcript/main.jsonl", ".research/state.json"} {
		if _, ok := contents[banned]; ok {
			t.Fatalf("archive included excluded path %s", banned)
		}
	}
	var manifest map[string]any
	if err := json.Unmarshal(contents["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest["format"] != archiveFormatV2 {
		t.Fatalf("manifest format = %v", manifest["format"])
	}
	for name, data := range contents {
		if bytes.Contains(data, []byte("sk-1234567890abcdef")) {
			t.Fatalf("archive entry %s leaked a credential", name)
		}
	}
	skipReport := string(contents["archive-skipped.json"])
	if !strings.Contains(skipReport, "workspace/leak.txt") || !strings.Contains(skipReport, "credential_content") {
		t.Fatalf("archive-skipped.json did not report credential file: %s", skipReport)
	}

	// Snapshot source state after archiving; restore must not touch it.
	srcMsgsBefore, _ := e.board.ListAgentMessages(sess.ID, 0, 1000)
	srcEventsBefore, _ := e.board.ListAgentEvents(sess.ID, 0, 5000)
	srcTurnsBefore, _ := e.board.ListAgentTurns(sess.ID, 100)
	srcOutcomeBefore, _, _ := e.board.GetLatestAgentOutcome(sess.ID)
	srcResearchBefore, _ := os.ReadFile(filepath.Join(base, ".research", "state.json"))
	srcHelloBefore, _ := os.ReadFile(filepath.Join(base, "workspace", "hello.txt"))
	srcAuditBefore, _ := e.board.ListAgentAudit(sess.ID, 200)

	code, resp := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("restore status=%d body=%v", code, resp)
	}
	session := resp["session"].(map[string]any)
	newSessID, _ := session["id"].(string)
	if newSessID == "" || newSessID == sess.ID {
		t.Fatalf("new session id = %q (source %q)", newSessID, sess.ID)
	}
	if session["title"] != "[restored] 原始归档会话" {
		t.Fatalf("restored title = %v", session["title"])
	}
	if session["agent_key"] != "writeup" {
		t.Fatalf("restored agent_key = %v", session["agent_key"])
	}
	if session["root_session_id"] != newSessID || session["parent_session_id"] != "" {
		t.Fatalf("restored session lineage: %v", session)
	}
	rf, _ := resp["restored_from"].(map[string]any)
	if rf["archive_id"] != archive.ID || rf["source_session_id"] != sess.ID || rf["restored_session_id"] != newSessID {
		t.Fatalf("restored_from = %v", rf)
	}
	if session["restored_from"] == nil {
		t.Fatalf("session.restored_from missing: %v", session)
	}
	report := resp["restore"].(map[string]any)
	if report["format"] != archiveFormatV2 {
		t.Fatalf("restore format = %v", report["format"])
	}
	if report["messages_restored"].(float64) == 0 || report["events_restored"].(float64) == 0 {
		t.Fatalf("transcript not restored: %v", report)
	}
	if report["turns_archived"].(float64) == 0 || report["tool_runs_archived"].(float64) == 0 {
		t.Fatalf("turns/tool runs not archived: %v", report)
	}
	if report["outcome_restored"] != true {
		t.Fatalf("outcome not restored: %v", report)
	}
	researchReport := report["research"].(map[string]any)
	if researchReport["restored"] != true || researchReport["entries_restored"].(float64) != 3 {
		t.Fatalf("research restore report: %v", researchReport)
	}
	skips := p6SkippedReasons(report)
	if skips["WRITEUP.md"] != "target_conflict" {
		t.Fatalf("root doc conflict not reported: %v", skips)
	}

	newBase := e.sessionDir(newSessID)
	readNew := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(newBase, rel))
		if err != nil {
			t.Fatalf("read restored %s: %v", rel, err)
		}
		return string(data)
	}
	if got := readNew("workspace/hello.txt"); got != "hello archive" {
		t.Fatalf("hello.txt = %q", got)
	}
	if got := readNew("workspace/sub/notes.md"); got != "sub notes" {
		t.Fatalf("notes.md = %q", got)
	}
	if got := readNew("uploads/challenge.bin"); got != "upload-bytes" {
		t.Fatalf("challenge.bin = %q", got)
	}
	if got := readNew("artifacts/report.png"); got != "artifact-bytes" {
		t.Fatalf("report.png = %q", got)
	}
	if got := readNew("workspace/evidence.txt"); got != "evidence-line" {
		t.Fatalf("evidence.txt = %q", got)
	}
	if got := readNew("workspace/WRITEUP.md"); got != "# workspace writeup" {
		t.Fatalf("workspace/WRITEUP.md = %q", got)
	}
	if got := readNew("workspace/REPORT.md"); got != "# root report" {
		t.Fatalf("workspace/REPORT.md = %q", got)
	}
	for _, absent := range []string{"WRITEUP.md", "workspace/leak.txt", ".env", "workspace/link.txt", "workspace/.hidden", "transcript/main.jsonl", ".research/evidence/manual.txt"} {
		if _, err := os.Stat(filepath.Join(newBase, absent)); !os.IsNotExist(err) {
			t.Fatalf("restored unexpected path %s (err=%v)", absent, err)
		}
	}
	// Research memory was rebuilt safely: no observations, evidence path remapped,
	// missing-evidence fact skipped.
	restoredMem, err := NewResearchMemory(newBase)
	if err != nil {
		t.Fatalf("restored research memory unreadable: %v", err)
	}
	rst, err := restoredMem.Snapshot()
	if err != nil {
		t.Fatalf("restored research snapshot: %v", err)
	}
	if rst.Objective != objective || len(rst.Observations) != 0 {
		t.Fatalf("restored research objective/obs: %+v", rst)
	}
	if len(rst.CompletionCriteria) != 1 || rst.CompletionCriteria[0] != "提交 flag" || len(rst.NextSteps) != 1 {
		t.Fatalf("restored research criteria/steps: %+v", rst)
	}
	if len(rst.Entries) != 3 {
		t.Fatalf("restored research entries = %d: %+v", len(rst.Entries), rst.Entries)
	}
	var sawFactEvidence, sawDecision bool
	for _, en := range rst.Entries {
		switch en.Kind {
		case "fact":
			if len(en.Evidence) != 1 || en.Evidence[0].Path != "workspace/evidence.txt" || en.Evidence[0].SHA256 != sha256HexBytes([]byte("evidence-line")) {
				t.Fatalf("restored fact evidence: %+v", en)
			}
			sawFactEvidence = true
		case "decision":
			if len(en.EvidenceIDs) != 0 || en.Support != "unverified" {
				t.Fatalf("restored decision should drop unavailable tool evidence: %+v", en)
			}
			sawDecision = true
		}
	}
	if !sawFactEvidence || !sawDecision {
		t.Fatalf("restored research entries missing fact/decision: %+v", rst.Entries)
	}
	skippedEntries, _ := researchReport["skipped_entries"].([]any)
	if len(skippedEntries) != 1 || !strings.Contains(fmt.Sprint(skippedEntries[0]), "missing_evidence") {
		t.Fatalf("research skipped entries: %v", researchReport["skipped_entries"])
	}

	// Restore metadata + audit + event association.
	restoreMetaRaw, err := os.ReadFile(filepath.Join(newBase, "restore.json"))
	if err != nil || !strings.Contains(string(restoreMetaRaw), archive.ID) {
		t.Fatalf("restore.json: %v %s", err, restoreMetaRaw)
	}
	code, metaResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/restore", nil, "")
	if code != 200 || metaResp["restored"] != true || fmt.Sprint(metaResp["restored_from"]) == "" {
		t.Fatalf("GET restore meta: %d %v", code, metaResp)
	}
	newAudit, _ := e.board.ListAgentAudit(newSessID, 200)
	var sawRestoredAudit bool
	for _, entry := range newAudit {
		if entry.Action == "archive.restored" && entry.Subject == archive.ID && strings.Contains(entry.PayloadJSON, archive.ID) {
			sawRestoredAudit = true
		}
	}
	if !sawRestoredAudit {
		t.Fatalf("missing archive.restored audit: %+v", newAudit)
	}
	newEvents, _ := e.board.ListAgentEvents(newSessID, 0, 5000)
	var sawRestoredEvent bool
	for _, ev := range newEvents {
		if ev.Type == "archive.restored" {
			sawRestoredEvent = true
		}
	}
	if !sawRestoredEvent {
		t.Fatal("missing archive.restored event")
	}
	if okAudit, broken, err := e.board.VerifyAgentAudit(); err != nil || !okAudit {
		t.Fatalf("audit chain broken at %d: %v", broken, err)
	}

	// API views: messages, events, outcome and research are readable in the new session.
	code, msgsResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/messages", nil, "")
	if code != 200 {
		t.Fatalf("messages status=%d", code)
	}
	messages := msgsResp["messages"].([]any)
	if len(messages) != int(report["messages_restored"].(float64)) || len(messages) == 0 {
		t.Fatalf("messages len=%d report=%v", len(messages), report["messages_restored"])
	}
	msgBlob, _ := json.Marshal(messages)
	if bytes.Contains(msgBlob, []byte("sk-1234567890abcdef")) {
		t.Fatalf("restored messages leaked credential: %s", msgBlob)
	}
	if !bytes.Contains(msgBlob, []byte("已完成阶段 1 伪模型演练")) {
		t.Fatalf("restored messages missing assistant history: %s", msgBlob)
	}
	code, evResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/events?limit=5000", nil, "")
	if code != 200 {
		t.Fatalf("events status=%d", code)
	}
	events := evResp["events"].([]any)
	types := map[string]int{}
	for _, item := range events {
		ev := item.(map[string]any)
		types[ev["type"].(string)]++
	}
	for _, want := range []string{"message.user", "run.started", "run.finished", "assistant.text_delta", "tool.requested", "tool.result", "archive.restored"} {
		if types[want] == 0 {
			t.Fatalf("restored events missing %s: %v", want, types)
		}
	}
	if types["run.started"] != types["run.finished"] {
		t.Fatalf("restored run events unbalanced: %v", types)
	}
	code, outResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/outcomes", nil, "")
	if code != 200 {
		t.Fatalf("outcomes status=%d", code)
	}
	latestOutcome, _ := outResp["latest"].(map[string]any)
	if latestOutcome == nil || latestOutcome["state"] != "partial" || latestOutcome["summary"] != "已定位关键线索" {
		t.Fatalf("restored outcome: %v", outResp)
	}
	code, resResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/research", nil, "")
	if code != 200 {
		t.Fatalf("research status=%d", code)
	}
	researchView := resResp["research"].(map[string]any)
	if researchView["objective"] != objective {
		t.Fatalf("research view objective: %v", researchView)
	}
	if viewEntries, _ := researchView["entries"].([]any); len(viewEntries) != 3 {
		t.Fatalf("research view entries: %v", researchView)
	}

	// Source session is byte-for-byte unchanged (messages/events/turns/outcome/research/files/audit).
	srcMsgsAfter, _ := e.board.ListAgentMessages(sess.ID, 0, 1000)
	srcEventsAfter, _ := e.board.ListAgentEvents(sess.ID, 0, 5000)
	srcTurnsAfter, _ := e.board.ListAgentTurns(sess.ID, 100)
	srcOutcomeAfter, _, _ := e.board.GetLatestAgentOutcome(sess.ID)
	srcResearchAfter, _ := os.ReadFile(filepath.Join(base, ".research", "state.json"))
	srcHelloAfter, _ := os.ReadFile(filepath.Join(base, "workspace", "hello.txt"))
	srcAuditAfter, _ := e.board.ListAgentAudit(sess.ID, 200)
	if fmt.Sprint(srcMsgsBefore) != fmt.Sprint(srcMsgsAfter) || fmt.Sprint(srcEventsBefore) != fmt.Sprint(srcEventsAfter) || fmt.Sprint(srcTurnsBefore) != fmt.Sprint(srcTurnsAfter) {
		t.Fatal("source transcript/turns changed during restore")
	}
	if srcOutcomeBefore.Summary != srcOutcomeAfter.Summary || string(srcResearchBefore) != string(srcResearchAfter) || string(srcHelloBefore) != string(srcHelloAfter) {
		t.Fatal("source outcome/research/files changed during restore")
	}
	if fmt.Sprint(srcAuditBefore) != fmt.Sprint(srcAuditAfter) {
		t.Fatal("source audit changed during restore")
	}

	// Usage/budget isolation: restore replays no turn/tool-run/model-usage rows.
	code, usageNew, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/usage?session_id="+newSessID, nil, "")
	if code != 200 {
		t.Fatalf("new usage status=%d", code)
	}
	newTotals := usageNew["totals"].(map[string]any)
	if newTotals["input_tokens"].(float64) != 0 || newTotals["output_tokens"].(float64) != 0 || newTotals["turns"].(float64) != 0 || newTotals["tool_runs"].(float64) != 0 {
		t.Fatalf("restored session must start with zero usage/turns/tool-runs: %v", newTotals)
	}
	code, modelUsageNew, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/model-usage?session_id="+newSessID, nil, "")
	newUsageRows, _ := modelUsageNew["usage"].([]any)
	if code != 200 || len(newUsageRows) != 0 {
		t.Fatalf("restored session must not copy model usage rows: %d %v", code, modelUsageNew)
	}
	code, turnsResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/turns", nil, "")
	if code != 200 || len(turnsResp["turns"].([]any)) != 0 {
		t.Fatalf("restored session must not copy turn/usage rows: %d %v", code, turnsResp)
	}
	code, toolRunsResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/tool-runs", nil, "")
	if code != 200 || len(toolRunsResp["tool_runs"].([]any)) != 0 {
		t.Fatalf("restored session must not copy tool-run/usage rows: %d %v", code, toolRunsResp)
	}
	code, usageSrc, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/usage?session_id="+sess.ID, nil, "")
	srcInputBefore := usageSrc["totals"].(map[string]any)["input_tokens"].(float64)
	if srcInputBefore <= 0 {
		t.Fatalf("source usage missing: %v", usageSrc)
	}
	code, usageAll, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/usage", nil, "")
	globalInputBefore := usageAll["totals"].(map[string]any)["input_tokens"].(float64)
	if globalInputBefore != srcInputBefore {
		t.Fatalf("restore double-counted usage: global=%v source=%v", globalInputBefore, srcInputBefore)
	}

	// The new session can continue the conversation; only the new run adds usage.
	_, newRunID := makeFakeRun(e, t, newSessID, "继续分析恢复后的会话")
	if newRunID == "" {
		t.Fatal("new run did not start")
	}
	code, usageNewAfter, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/usage?session_id="+newSessID, nil, "")
	if code != 200 {
		t.Fatalf("new usage after status=%d", code)
	}
	newInputAfter := usageNewAfter["totals"].(map[string]any)["input_tokens"].(float64)
	if newInputAfter <= 0 {
		t.Fatalf("new run usage not recorded: %v", usageNewAfter)
	}
	code, usageSrcAfter, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/usage?session_id="+sess.ID, nil, "")
	if usageSrcAfter["totals"].(map[string]any)["input_tokens"].(float64) != srcInputBefore {
		t.Fatalf("source usage changed after continuing restored session: %v", usageSrcAfter)
	}
	code, usageAllAfter, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/usage", nil, "")
	globalInputAfter := usageAllAfter["totals"].(map[string]any)["input_tokens"].(float64)
	if globalInputAfter != srcInputBefore+newInputAfter {
		t.Fatalf("global usage not additive: global=%v source=%v new=%v", globalInputAfter, srcInputBefore, newInputAfter)
	}
	code, msgsAfter, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newSessID+"/messages", nil, "")
	if code != 200 || len(msgsAfter["messages"].([]any)) <= len(messages) {
		t.Fatalf("continued session transcript did not grow: %d vs %d", len(msgsAfter["messages"].([]any)), len(messages))
	}

	// Repeated restores create fresh sessions; optional title/agent_key override applies.
	code, resp2 := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{"title": "复盘", "agent_key": "triage"})
	if code != http.StatusCreated {
		t.Fatalf("second restore status=%d body=%v", code, resp2)
	}
	sess2 := resp2["session"].(map[string]any)
	if sess2["id"] == newSessID || sess2["id"] == sess.ID {
		t.Fatalf("repeated restore reused session id: %v", sess2["id"])
	}
	if sess2["title"] != "[restored] 复盘" || sess2["agent_key"] != "triage" {
		t.Fatalf("override restore session: %v", sess2)
	}
	if got, _ := os.ReadFile(filepath.Join(e.sessionDir(sess2["id"].(string)), "workspace", "hello.txt")); string(got) != "hello archive" {
		t.Fatalf("second restore files: %q", got)
	}
	code, resp3 := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("third restore status=%d body=%v", code, resp3)
	}
	if resp3["session"].(map[string]any)["title"] != "[restored] 原始归档会话" {
		t.Fatalf("default restored title: %v", resp3["session"])
	}

	// Archive remains downloadable and listed after restore.
	respDownload, err := http.Get(srv.URL + "/api/v1/agent/archives/" + archive.ID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(respDownload.Body)
	_ = respDownload.Body.Close()
	if respDownload.StatusCode != 200 || len(body) == 0 {
		t.Fatalf("download after restore: %d bytes=%d", respDownload.StatusCode, len(body))
	}
	code, listed, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/archives?session_id="+sess.ID, nil, "")
	if code != 200 || len(listed["archives"].([]any)) != 1 {
		t.Fatalf("archive list after restore: %d %v", code, listed)
	}
}

func p6ZipNames(contents map[string][]byte) []string {
	out := make([]string, 0, len(contents))
	for name := range contents {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func TestPhase6ArchiveRestoreV1Compatibility(t *testing.T) {
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	sess, err := e.CreateSessionWithRole("v1 会话", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"format": archiveFormatV1,
		"session": map[string]any{
			"id": sess.ID, "title": "v1 会话", "agent_key": "solver", "model_profile_id": "fake",
			"parent_session_id": "", "root_session_id": sess.ID, "created_at": time.Now().Unix(),
		},
		"archived_at": time.Now().Unix(),
		"usage":       map[string]any{"input_tokens": 1280, "output_tokens": 192},
		"outcome": map[string]any{
			"state": "partial", "verification_level": "observed", "summary": "v1 outcome summary",
			"criterion": "flag", "verification": "manual verification", "evidence": []any{}, "artifacts": []any{},
		},
		"research": map[string]any{
			"objective": "v1 目标", "completion_criteria": []any{"标准一"}, "next_steps": []any{"步骤一"},
			"entries": []any{
				map[string]any{"id": "r000001", "kind": "hypothesis", "summary": "v1 假设", "created_at": "2025-01-01T00:00:00Z"},
				map[string]any{"id": "r000002", "kind": "fact", "summary": "v1 事实缺证据", "evidence_ids": []any{"t000001"}, "created_at": "2025-01-01T00:00:00Z"},
			},
		},
		"session_id": sess.ID, "reason": "explicit", "skipped": []any{},
		"limits":   map[string]any{"max_items": archiveMaxItems, "max_file_bytes": archiveMaxFileBytes, "max_total_bytes": archiveMaxTotal},
		"excluded": []string{".research", ".git", "credentials"},
	}
	data := p6ZipBytes(t, []p6ZipEntry{
		{name: "manifest.json", data: p6JSONMap(t, manifest)},
		{name: "SUMMARY.md", data: []byte("# v1 summary")},
		{name: "workspace/hello.txt", data: []byte("v1 hello")},
		{name: "uploads/u.txt", data: []byte("v1 upload")},
		{name: "artifacts/a.txt", data: []byte("v1 artifact")},
		{name: "REPORT.md", data: []byte("# v1 report")},
	})
	archive := p6InsertArchive(t, e, "arc-v1-restore", sess.ID, sess.ID, "", data, "")

	code, resp := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("v1 restore status=%d body=%v", code, resp)
	}
	session := resp["session"].(map[string]any)
	newID := session["id"].(string)
	if session["title"] != "[restored] v1 会话" || session["agent_key"] != "solver" || session["model_profile_id"] != "fake" {
		t.Fatalf("v1 restored session: %v", session)
	}
	report := resp["restore"].(map[string]any)
	if report["format"] != archiveFormatV1 || report["transcript_available"] != false {
		t.Fatalf("v1 report: %v", report)
	}
	if report["messages_restored"].(float64) != 0 || report["events_restored"].(float64) != 0 {
		t.Fatalf("v1 must not invent transcript: %v", report)
	}
	if report["outcome_restored"] != true {
		t.Fatalf("v1 outcome not restored: %v", report)
	}
	researchReport := report["research"].(map[string]any)
	if researchReport["restored"] != true || researchReport["entries_restored"].(float64) != 1 || researchReport["entries_skipped"].(float64) != 1 {
		t.Fatalf("v1 research report: %v", researchReport)
	}
	newBase := e.sessionDir(newID)
	for rel, want := range map[string]string{
		"workspace/hello.txt": "v1 hello", "uploads/u.txt": "v1 upload", "artifacts/a.txt": "v1 artifact", "workspace/REPORT.md": "# v1 report",
	} {
		got, err := os.ReadFile(filepath.Join(newBase, rel))
		if err != nil || string(got) != want {
			t.Fatalf("v1 restored %s = %q err=%v", rel, got, err)
		}
	}
	mem, err := NewResearchMemory(newBase)
	if err != nil {
		t.Fatalf("v1 research memory: %v", err)
	}
	rst, err := mem.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if rst.Objective != "v1 目标" || len(rst.Entries) != 1 || rst.Entries[0].ID != "r000001" || len(rst.Observations) != 0 {
		t.Fatalf("v1 research state: %+v", rst)
	}
	code, outResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+newID+"/outcomes", nil, "")
	if code != 200 || outResp["latest"].(map[string]any)["summary"] != "v1 outcome summary" {
		t.Fatalf("v1 outcome API: %d %v", code, outResp)
	}
	respDownload, err := http.Get(srv.URL + "/api/v1/agent/archives/" + archive.ID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(respDownload.Body)
	_ = respDownload.Body.Close()
	if respDownload.StatusCode != 200 || len(body) == 0 {
		t.Fatalf("v1 download: %d bytes=%d", respDownload.StatusCode, len(body))
	}

	// A minimal v1 archive without outcome/research still restores its files.
	manifest2 := map[string]any{
		"format":     archiveFormatV1,
		"session":    map[string]any{"id": sess.ID, "title": "v1 最小", "agent_key": "triage", "root_session_id": sess.ID},
		"session_id": sess.ID, "reason": "explicit",
	}
	data2 := p6ZipBytes(t, []p6ZipEntry{
		{name: "manifest.json", data: p6JSONMap(t, manifest2)},
		{name: "workspace/min.txt", data: []byte("v1 min")},
	})
	archive2 := p6InsertArchive(t, e, "arc-v1-minimal", sess.ID, sess.ID, "", data2, "")
	code, resp2 := p6RestoreHTTP(t, srv.URL, archive2.ID, map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("minimal v1 restore status=%d body=%v", code, resp2)
	}
	report2 := resp2["restore"].(map[string]any)
	if report2["outcome_restored"] != false || report2["research"].(map[string]any)["restored"] != false {
		t.Fatalf("minimal v1 should not invent outcome/research: %v", report2)
	}
	minID := resp2["session"].(map[string]any)["id"].(string)
	if got, err := os.ReadFile(filepath.Join(e.sessionDir(minID), "workspace", "min.txt")); err != nil || string(got) != "v1 min" {
		t.Fatalf("minimal v1 file: %q err=%v", got, err)
	}
}

func p6ErrCode(resp map[string]any) string {
	if e, ok := resp["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}

func TestPhase6ArchiveRestoreRejectsMaliciousArchives(t *testing.T) {
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	sess, err := e.CreateSessionWithRole("恶意归档目标", "fake", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	baseManifest := func() map[string]any {
		return p6Manifest(sess.ID, sess.ID, "evil", "writeup", "fake")
	}
	withBase := func(entries []p6ZipEntry) []p6ZipEntry {
		all := []p6ZipEntry{{name: "manifest.json", data: p6JSONMap(t, baseManifest())}, {name: "workspace/ok.txt", data: []byte("ok")}}
		return append(all, entries...)
	}
	zipOf := func(entries []p6ZipEntry) []byte { return p6ZipBytes(t, entries) }
	absEscape := filepath.Join(t.TempDir(), "abs-escape.txt")
	zeros := make([]byte, archiveMaxFileBytes)
	many := make([]p6ZipEntry, 0, 2001)
	for i := 0; i < 2001; i++ {
		many = append(many, p6ZipEntry{name: fmt.Sprintf("workspace/f-%04d.txt", i), data: []byte("x")})
	}
	bombs := make([]p6ZipEntry, 0, 13)
	for i := 0; i < 13; i++ {
		bombs = append(bombs, p6ZipEntry{name: fmt.Sprintf("workspace/bomb-%02d.bin", i), data: zeros})
	}
	bigManifest := []byte(`{"format":"cobble-agent-archive-v2","pad":"` + strings.Repeat("a", 2<<20) + `"}`)
	type testCase struct {
		name     string
		entries  []p6ZipEntry
		raw      []byte
		filename string
		sha      string
		nilData  bool
		wantCode int
		wantErr  string
	}
	cases := []testCase{
		{name: "zip-slip", entries: withBase([]p6ZipEntry{{name: "workspace/../../p6-escape.txt", data: []byte("x")}, {name: "../p6-escape2.txt", data: []byte("x")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "absolute-path", entries: withBase([]p6ZipEntry{{name: absEscape, data: []byte("x")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "backslash-path", entries: withBase([]p6ZipEntry{{name: `workspace\..\p6-escape3.txt`, data: []byte("x")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "dot-segment", entries: withBase([]p6ZipEntry{{name: "workspace/./dot.txt", data: []byte("x")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "empty-segment", entries: withBase([]p6ZipEntry{{name: "workspace//empty.txt", data: []byte("x")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "symlink-entry", entries: withBase([]p6ZipEntry{{name: "workspace/link", data: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "non-regular-entry", entries: withBase([]p6ZipEntry{{name: "workspace/fifo", data: []byte("x"), mode: os.ModeNamedPipe | 0o600}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "oversized-file", entries: withBase([]p6ZipEntry{{name: "workspace/big.bin", data: bytes.Repeat([]byte("A"), archiveMaxFileBytes+1)}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "zip-bomb-total", entries: withBase(bombs), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "too-many-files", entries: withBase(many), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "duplicate-entry", entries: withBase([]p6ZipEntry{{name: "workspace/dup.txt", data: []byte("a")}, {name: "workspace/dup.txt", data: []byte("b")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "dot-research-entry", entries: withBase([]p6ZipEntry{{name: ".research/state.json", data: []byte("{}")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "raw-transcript-entry", entries: withBase([]p6ZipEntry{{name: "transcript/main.jsonl", data: []byte("{}")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "unknown-root-entry", entries: withBase([]p6ZipEntry{{name: "evil/notes.txt", data: []byte("x")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "malformed-manifest", raw: zipOf([]p6ZipEntry{{name: "manifest.json", data: []byte("{bad")}, {name: "workspace/ok.txt", data: []byte("ok")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "missing-manifest", raw: zipOf([]p6ZipEntry{{name: "workspace/ok.txt", data: []byte("ok")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "oversized-manifest", raw: zipOf([]p6ZipEntry{{name: "manifest.json", data: bigManifest}, {name: "workspace/ok.txt", data: []byte("ok")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "unsupported-format", raw: func() []byte {
			m := baseManifest()
			m["format"] = "cobble-agent-archive-v99"
			return zipOf([]p6ZipEntry{{name: "manifest.json", data: p6JSONMap(t, m)}, {name: "workspace/ok.txt", data: []byte("ok")}})
		}(), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "session-mismatch", raw: func() []byte {
			m := baseManifest()
			m["session"].(map[string]any)["id"] = "s-mismatch"
			return zipOf([]p6ZipEntry{{name: "manifest.json", data: p6JSONMap(t, m)}, {name: "workspace/ok.txt", data: []byte("ok")}})
		}(), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "tampered-checksum", entries: withBase(nil), sha: strings.Repeat("0", 64), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "filename-mismatch", entries: withBase(nil), filename: "other.zip", wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "missing-file", nilData: true, wantCode: 404, wantErr: "agent.archive_missing"},
		{name: "corrupt-zip", raw: []byte("not a zip archive"), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "malformed-messages", entries: withBase([]p6ZipEntry{{name: "transcript/messages.jsonl", data: []byte("{bad\n")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "malformed-outcome", entries: withBase([]p6ZipEntry{{name: "outcome.json", data: []byte("not-json")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
		{name: "invalid-research-state", entries: withBase([]p6ZipEntry{{name: "research/state.json", data: []byte("{}")}}), wantCode: 400, wantErr: "agent.invalid_archive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := "arc-evil-" + strings.ReplaceAll(tc.name, "_", "-")
			data := tc.raw
			if data == nil && !tc.nilData {
				data = zipOf(tc.entries)
			}
			if tc.nilData {
				data = nil
			}
			p6InsertArchive(t, e, id, sess.ID, sess.ID, tc.filename, data, tc.sha)
			before := p6SessionCount(t, e)
			code, resp := p6RestoreHTTP(t, srv.URL, id, map[string]any{})
			if code != tc.wantCode {
				t.Fatalf("status=%d want=%d body=%v", code, tc.wantCode, resp)
			}
			if got := p6ErrCode(resp); got != tc.wantErr {
				t.Fatalf("error code=%q want=%q body=%v", got, tc.wantErr, resp)
			}
			if after := p6SessionCount(t, e); after != before {
				t.Fatalf("rejected restore created sessions: before=%d after=%d", before, after)
			}
			for _, escape := range []string{
				filepath.Join(e.cfg.SessionsDir, "p6-escape.txt"),
				filepath.Join(filepath.Dir(e.cfg.SessionsDir), "p6-escape.txt"),
				filepath.Join(e.cfg.SessionsDir, "p6-escape2.txt"),
				filepath.Join(filepath.Dir(e.cfg.SessionsDir), "p6-escape2.txt"),
				absEscape,
			} {
				if _, err := os.Stat(escape); !os.IsNotExist(err) {
					t.Fatalf("malicious archive wrote escape file %s (err=%v)", escape, err)
				}
			}
		})
	}
	// Unknown archive id and path-like ids are 404; no session is created.
	before := p6SessionCount(t, e)
	code, resp := p6RestoreHTTP(t, srv.URL, "arc-does-not-exist", map[string]any{})
	if code != 404 || p6ErrCode(resp) != "agent.archive_not_found" {
		t.Fatalf("unknown archive: %d %v", code, resp)
	}
	if _, err := e.RestoreArchive(context.Background(), "../../etc/passwd", archiveRestoreInput{}); !errors.Is(err, ErrArchiveNotFound) {
		t.Fatalf("path-like archive id: %v", err)
	}
	if after := p6SessionCount(t, e); after != before {
		t.Fatalf("unknown archive restore created sessions: %d -> %d", before, after)
	}
}

func TestPhase6ArchiveRestoreFiltersCredentials(t *testing.T) {
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	sess, err := e.CreateSessionWithRole("凭据过滤目标", "fake", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	data := p6ZipBytes(t, []p6ZipEntry{
		{name: "manifest.json", data: p6JSONMap(t, p6Manifest(sess.ID, sess.ID, "cred", "writeup", "fake"))},
		{name: "workspace/normal.txt", data: []byte("normal content")},
		{name: "uploads/ok.bin", data: []byte("binary content")},
		{name: "workspace/leak.md", data: []byte("api_key: sk-1234567890abcdef")},
		{name: "workspace/.env", data: []byte("API_KEY=sk-1234567890abcdef")},
		{name: "workspace/credentials.json", data: []byte(`{"token":"sk-1234567890abcdef"}`)},
		{name: "workspace/secret-notes.txt", data: []byte("benign")},
	})
	archive := p6InsertArchive(t, e, "arc-cred-filter", sess.ID, sess.ID, "", data, "")
	code, resp := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{})
	if code != http.StatusCreated {
		t.Fatalf("status=%d body=%v", code, resp)
	}
	report := resp["restore"].(map[string]any)
	if report["files_restored"].(float64) != 2 {
		t.Fatalf("files_restored=%v skipped=%v", report["files_restored"], report["skipped"])
	}
	skips := p6SkippedReasons(report)
	for path, reason := range map[string]string{
		"workspace/leak.md": "credential_content", "workspace/.env": "excluded_name",
		"workspace/credentials.json": "excluded_name", "workspace/secret-notes.txt": "excluded_name",
	} {
		if skips[path] != reason {
			t.Fatalf("skip[%s]=%q want=%q all=%v", path, skips[path], reason, skips)
		}
	}
	newID := resp["session"].(map[string]any)["id"].(string)
	newBase := e.sessionDir(newID)
	if got, err := os.ReadFile(filepath.Join(newBase, "workspace", "normal.txt")); err != nil || string(got) != "normal content" {
		t.Fatalf("normal file: %q %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(newBase, "uploads", "ok.bin")); err != nil || string(got) != "binary content" {
		t.Fatalf("upload file: %q %v", got, err)
	}
	for _, absent := range []string{"workspace/leak.md", "workspace/.env", "workspace/credentials.json", "workspace/secret-notes.txt"} {
		if _, err := os.Stat(filepath.Join(newBase, absent)); !os.IsNotExist(err) {
			t.Fatalf("sensitive file was restored: %s", absent)
		}
	}
	// No restored byte anywhere in the new session may contain the credential.
	_ = filepath.WalkDir(newBase, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(path)
		if bytes.Contains(b, []byte("sk-1234567890abcdef")) {
			t.Fatalf("restored file %s contains credential", path)
		}
		return nil
	})
}

func TestPhase6ArchiveRestoreBusyConcurrencyAndPermissions(t *testing.T) {
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	sess, err := e.CreateSessionWithRole("并发目标", "fake", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	p6WriteFile(t, filepath.Join(e.sessionDir(sess.ID), "workspace", "hello.txt"), "hello")
	for i := 0; i < 60; i++ {
		p6WriteFile(t, filepath.Join(e.sessionDir(sess.ID), "workspace", fmt.Sprintf("pad-%02d.txt", i)), strings.Repeat("pad", 2048))
	}
	archive, err := e.CreateArchive(sess.ID, "explicit")
	if err != nil {
		t.Fatal(err)
	}
	assertBusy := func(name string, wantStatus int, wantCode string) {
		t.Helper()
		before := p6SessionCount(t, e)
		code, resp := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{})
		if code != wantStatus || p6ErrCode(resp) != wantCode {
			t.Fatalf("%s: status=%d want=%d body=%v", name, code, wantStatus, resp)
		}
		if after := p6SessionCount(t, e); after != before {
			t.Fatalf("%s: busy restore created sessions: %d -> %d", name, before, after)
		}
	}

	// (1) Active source run rejects restore.
	e.mu.Lock()
	e.active[sess.ID] = &activeRun{runID: "r-busy-test", sessionID: sess.ID, done: make(chan struct{})}
	e.mu.Unlock()
	assertBusy("active source", http.StatusConflict, "agent.session_busy")
	e.mu.Lock()
	delete(e.active, sess.ID)
	e.mu.Unlock()

	// (2) Stale running status also rejects restore.
	if err := e.board.TouchAgentSession(sess.ID, "running"); err != nil {
		t.Fatal(err)
	}
	assertBusy("running status", http.StatusConflict, "agent.session_busy")
	if err := e.board.TouchAgentSession(sess.ID, "idle"); err != nil {
		t.Fatal(err)
	}

	// (3) An in-flight restore of the same archive is rejected.
	archiveRestoreInFlight.Store(archive.ID, struct{}{})
	assertBusy("in-flight archive", http.StatusConflict, "agent.archive_busy")
	archiveRestoreInFlight.Delete(archive.ID)

	// (4) Concurrent restores of the same archive never overlap: one gets busy,
	// or both succeed sequentially as independent sessions. Either way no partial
	// or shared session may appear.
	before := p6SessionCount(t, e)
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]map[string]any, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = e.RestoreArchive(context.Background(), archive.ID, archiveRestoreInput{})
		}(i)
	}
	close(start)
	wg.Wait()
	successes := 0
	busy := 0
	ids := map[string]bool{}
	for i := 0; i < 2; i++ {
		if errs[i] == nil {
			successes++
			id := results[i]["session"].(map[string]any)["id"].(string)
			if ids[id] {
				t.Fatalf("concurrent restore reused session id %s", id)
			}
			ids[id] = true
			if got, err := os.ReadFile(filepath.Join(e.sessionDir(id), "workspace", "hello.txt")); err != nil || string(got) != "hello" {
				t.Fatalf("concurrent restored session %s missing file: %q %v", id, got, err)
			}
			continue
		}
		if errors.Is(errs[i], ErrArchiveBusy) {
			busy++
			continue
		}
		t.Fatalf("concurrent restore unexpected error: %v", errs[i])
	}
	if successes == 0 || successes+busy != 2 {
		t.Fatalf("concurrent restore outcomes: successes=%d busy=%d", successes, busy)
	}
	if after := p6SessionCount(t, e); after != before+successes {
		t.Fatalf("concurrent restore session count: before=%d after=%d successes=%d", before, after, successes)
	}
	remaining := 0
	archiveRestoreInFlight.Range(func(_, _ any) bool { remaining++; return true })
	if remaining != 0 {
		t.Fatalf("archive restore in-flight marker leaked: %d", remaining)
	}

	// (5) Repeated restore after the lock is released works and yields a new session.
	code, resp := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{"title": "重复恢复"})
	if code != http.StatusCreated {
		t.Fatalf("repeat restore status=%d body=%v", code, resp)
	}
	repeatID := resp["session"].(map[string]any)["id"].(string)
	if ids[repeatID] {
		t.Fatalf("repeat restore reused a concurrent session id: %s", repeatID)
	}
	if resp["session"].(map[string]any)["title"] != "[restored] 重复恢复" {
		t.Fatalf("override title: %v", resp["session"])
	}

	// (6) Request validation / ownership boundaries: only archive ids known to the
	// DB are accepted; invalid roles are rejected; unknown/foreign ids are 404.
	before = p6SessionCount(t, e)
	code, badRole := p6RestoreHTTP(t, srv.URL, archive.ID, map[string]any{"agent_key": "not-a-role"})
	if code != http.StatusBadRequest || p6ErrCode(badRole) != "agent.invalid_input" {
		t.Fatalf("invalid role: %d %v", code, badRole)
	}
	code, unknown := p6RestoreHTTP(t, srv.URL, "arc-foreign-0000", map[string]any{})
	if code != http.StatusNotFound || p6ErrCode(unknown) != "agent.archive_not_found" {
		t.Fatalf("unknown archive: %d %v", code, unknown)
	}
	if after := p6SessionCount(t, e); after != before {
		t.Fatalf("validation failures created sessions: %d -> %d", before, after)
	}
	// Source session can still be opened and has no restore marker.
	code, srcResp, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+sess.ID+"/restore", nil, "")
	if code != 200 || srcResp["restored"] != false {
		t.Fatalf("source session restore marker: %d %v", code, srcResp)
	}
}
