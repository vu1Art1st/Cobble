package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func testEngine(t *testing.T, mutate func(*Config)) *Engine {
	t.Helper()
	dir := t.TempDir()
	bb, err := blackboard.Open(filepath.Join(dir, "cobble.db"))
	if err != nil {
		t.Fatalf("open board: %v", err)
	}
	t.Cleanup(func() { _ = bb.Close() })
	cfg := Config{
		Board: bb, SessionsDir: filepath.Join(dir, "sessions"), RepoRoot: ".",
		MaxTurns: 8, MaxDuration: 30 * time.Second, MaxTokens: 512,
		MaxOutputChars: 30000, ContextTokens: 32000,
		ShellTimeout: 5 * time.Second, ShellMemMB: 512, ShellCPUSec: 20,
		ApprovalTimeout: 20 * time.Second, EnableFake: true,
		Model: "fake", ModelFormat: "openai", ModelBaseURL: "fake",
	}
	if mutate != nil {
		mutate(&cfg)
	}
	engine, err := NewEngine(cfg, nil)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	return engine
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// runFinishedEvents filters the terminal run.finished events for one run.
func runFinishedEvents(events []blackboard.AgentEvent, runID string) []blackboard.AgentEvent {
	var out []blackboard.AgentEvent
	for _, ev := range events {
		if ev.Type == "run.finished" && ev.RunID == runID {
			out = append(out, ev)
		}
	}
	return out
}

// requireRunFinishedPersisted checks the terminal-visibility invariant at the
// instant a caller observes run.EndedAt > 0: run.finished must already be
// persisted, exactly once, and match the terminal run row. It reads the event
// table immediately once and never polls for the event, so a regression in
// write ordering fails the test instead of being masked by a later wait.
func requireRunFinishedPersisted(t *testing.T, e *Engine, sessionID string, run blackboard.AgentRun) {
	t.Helper()
	events, err := e.board.ListAgentEvents(sessionID, 0, 5000)
	if err != nil {
		t.Fatalf("list events after run %s became terminal: %v", run.ID, err)
	}
	finished := runFinishedEvents(events, run.ID)
	if len(finished) == 0 {
		t.Fatalf("run %s was observed terminal (status=%s terminal_reason=%s ended_at=%d) before its run.finished event was persisted", run.ID, run.Status, run.TerminalReason, run.EndedAt)
	}
	if len(finished) > 1 {
		t.Fatalf("run %s persisted %d run.finished events, want exactly 1", run.ID, len(finished))
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(finished[0].PayloadJSON), &payload); err != nil {
		t.Fatalf("run.finished payload for %s is not JSON: %v", run.ID, err)
	}
	if got, _ := payload["run_id"].(string); got != run.ID {
		t.Fatalf("run.finished payload run_id=%v want %q", payload["run_id"], run.ID)
	}
	if got, _ := payload["status"].(string); got != run.Status {
		t.Fatalf("run.finished payload status=%v want terminal run status %q", payload["status"], run.Status)
	}
	if got, _ := payload["terminal_reason"].(string); got != run.TerminalReason {
		t.Fatalf("run.finished payload terminal_reason=%v want %q", payload["terminal_reason"], run.TerminalReason)
	}
}

// waitRunTerminalObserved polls until the run row exposes ended_at and then
// immediately verifies that run.finished was already persisted. It deliberately
// does not wait for the event separately.
func waitRunTerminalObserved(t *testing.T, e *Engine, sessionID, runID string, timeout time.Duration) blackboard.AgentRun {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		run, ok, err := e.board.GetAgentRun(runID)
		if err != nil {
			t.Fatalf("get run %s: %v", runID, err)
		}
		if ok && run.EndedAt > 0 {
			requireRunFinishedPersisted(t, e, sessionID, run)
			return run
		}
		time.Sleep(25 * time.Millisecond)
	}
	run, _, _ := e.board.GetAgentRun(runID)
	t.Fatalf("run %s did not reach terminal state in %s (status=%s ended_at=%d)", runID, timeout, run.Status, run.EndedAt)
	return run
}

func runCall(t *testing.T, e *Engine, sessionID, tool, input string) ToolOutcome {
	t.Helper()
	out, err := e.broker.Execute(t.Context(), ToolCall{
		SessionID: sessionID, RunID: "run-test", TurnID: "turn-test",
		ToolUseID: newID("use"), ToolName: tool, Input: json.RawMessage(input),
	})
	if err != nil {
		t.Fatalf("execute %s: %v", tool, err)
	}
	return out
}

func pendingApprovalFor(t *testing.T, e *Engine, sessionID string) blackboard.AgentApproval {
	t.Helper()
	var found blackboard.AgentApproval
	waitFor(t, 5*time.Second, "pending approval", func() bool {
		approvals, err := e.board.ListAgentApprovals(sessionID, 100)
		if err != nil {
			return false
		}
		for _, a := range approvals {
			if a.Status == "pending" {
				found = a
				return true
			}
		}
		return false
	})
	return found
}

func TestBrokerFileToolsAndSandbox(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSession("file test", "fake")
	if err != nil {
		t.Fatal(err)
	}
	// Write + Read
	out := runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/hello.txt","content":"hello\nworld\n"}`)
	if out.IsError || out.ArtifactID == "" || out.EvidenceID == "" || out.ToolRunID == "" {
		t.Fatalf("write outcome: %+v", out)
	}
	out = runCall(t, e, sess.ID, "Read", `{"file_path":"workspace/hello.txt"}`)
	if out.IsError || !strings.Contains(out.Output, "1\thello") || !strings.Contains(out.Output, "2\tworld") {
		t.Fatalf("read outcome: %+v", out)
	}
	// Edit
	out = runCall(t, e, sess.ID, "Edit", `{"file_path":"workspace/hello.txt","old_string":"world","new_string":"cobble"}`)
	if out.IsError || !strings.Contains(out.Output, "applied 1 edit") {
		t.Fatalf("edit outcome: %+v", out)
	}
	// MultiEdit
	out = runCall(t, e, sess.ID, "MultiEdit", `{"file_path":"workspace/hello.txt","edits":[{"old_string":"hello","new_string":"hi"},{"old_string":"cobble","new_string":"rock"}]}`)
	if out.IsError || !strings.Contains(out.Output, "applied 2 edit") {
		t.Fatalf("multiedit outcome: %+v", out)
	}
	out = runCall(t, e, sess.ID, "Read", `{"file_path":"workspace/hello.txt"}`)
	if !strings.Contains(out.Output, "hi") || !strings.Contains(out.Output, "rock") {
		t.Fatalf("post-edit read: %+v", out)
	}
	// LS / Glob / Grep
	out = runCall(t, e, sess.ID, "LS", `{"path":"workspace"}`)
	if out.IsError || !strings.Contains(out.Output, "hello.txt") {
		t.Fatalf("ls outcome: %+v", out)
	}
	out = runCall(t, e, sess.ID, "Glob", `{"pattern":"**/*.txt","path":"workspace"}`)
	if out.IsError || !strings.Contains(out.Output, "hello.txt") {
		t.Fatalf("glob outcome: %+v", out)
	}
	out = runCall(t, e, sess.ID, "Grep", `{"pattern":"rock","path":"workspace"}`)
	if out.IsError || !strings.Contains(out.Output, "hello.txt:2") {
		t.Fatalf("grep outcome: %+v", out)
	}
	// Sandbox escapes
	cases := []struct{ tool, input string }{
		{"Read", `{"file_path":"../../etc/passwd"}`},
		{"Write", `{"file_path":"../escape.txt","content":"nope"}`},
		{"Write", `{"file_path":"/etc/cobble-escape","content":"nope"}`},
		{"Write", `{"file_path":"uploads/x.txt","content":"nope"}`},
		{"Write", `{"file_path":"artifacts/x.txt","content":"nope"}`},
		{"Write", `{"file_path":"workspace/../uploads/y.txt","content":"nope"}`},
	}
	for _, tc := range cases {
		out := runCall(t, e, sess.ID, tc.tool, tc.input)
		if !out.IsError {
			t.Fatalf("expected sandbox error for %s %s, got %+v", tc.tool, tc.input, out)
		}
	}
	// symlink escape
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(e.sessionDir(sess.ID), "workspace", "link")); err != nil {
		t.Fatal(err)
	}
	out = runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/link/escape.txt","content":"nope"}`)
	if !out.IsError {
		t.Fatalf("expected symlink escape rejection, got %+v", out)
	}
	if _, err := os.Stat(filepath.Join(outside, "escape.txt")); err == nil {
		t.Fatal("symlink escape wrote outside the workspace")
	}
	ok, broken, err := e.board.VerifyAgentAudit()
	if err != nil || !ok {
		t.Fatalf("audit chain invalid: ok=%v broken=%d err=%v", ok, broken, err)
	}
}

func TestShellRequiresApprovalAndRecords(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSession("shell test", "fake")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan ToolOutcome, 1)
	go func() {
		out, _ := e.broker.Execute(t.Context(), ToolCall{
			SessionID: sess.ID, RunID: "r", TurnID: "t", ToolUseID: "shell-1",
			ToolName: "Shell", Input: json.RawMessage(`{"command":"echo hello-shell && pwd"}`),
		})
		done <- out
	}()
	app := pendingApprovalFor(t, e, sess.ID)
	if app.ToolName != "Shell" || app.InputSHA256 == "" {
		t.Fatalf("unexpected approval: %+v", app)
	}
	if _, err := e.DecideApproval(app.ID, "approve", "tester", "ok"); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if out.IsError || out.ExitCode != 0 || !strings.Contains(out.Output, "hello-shell") {
		t.Fatalf("shell outcome: %+v", out)
	}
	if !strings.Contains(out.Output, filepath.Join(e.sessionDir(sess.ID), "workspace")) {
		t.Fatalf("shell did not run in session workspace: %s", out.Output)
	}
	// Second decision on the same approval is rejected.
	if _, err := e.DecideApproval(app.ID, "approve", "tester", "again"); err == nil {
		t.Fatal("expected already-resolved error")
	}
	// Reject flow
	done2 := make(chan ToolOutcome, 1)
	go func() {
		out, _ := e.broker.Execute(t.Context(), ToolCall{
			SessionID: sess.ID, RunID: "r", TurnID: "t", ToolUseID: "shell-2",
			ToolName: "Shell", Input: json.RawMessage(`{"command":"echo rejected"}`),
		})
		done2 <- out
	}()
	app2 := pendingApprovalFor(t, e, sess.ID)
	if _, err := e.DecideApproval(app2.ID, "reject", "tester", "no"); err != nil {
		t.Fatal(err)
	}
	out2 := <-done2
	if !out2.IsError || out2.Status != "denied" {
		t.Fatalf("reject outcome: %+v", out2)
	}
	// Catastrophic commands are denied by policy without asking for approval.
	before, _ := e.board.ListAgentApprovals(sess.ID, 100)
	out3 := runCall(t, e, sess.ID, "Shell", `{"command":"rm -rf /"}`)
	if !out3.IsError || out3.Status != "denied" {
		t.Fatalf("catastrophic outcome: %+v", out3)
	}
	after, _ := e.board.ListAgentApprovals(sess.ID, 100)
	if len(after) != len(before) {
		t.Fatal("catastrophic command created an approval request")
	}
	runs, _ := e.board.ListAgentToolRuns(sess.ID, 100)
	if len(runs) < 3 {
		t.Fatalf("expected tool runs recorded, got %d", len(runs))
	}
	evidence, _ := e.board.ListAgentEvidence(sess.ID, 100)
	if len(evidence) < 2 {
		t.Fatalf("expected evidence rows, got %d", len(evidence))
	}
	ok, broken, _ := e.board.VerifyAgentAudit()
	if !ok {
		t.Fatalf("audit chain broken at %d", broken)
	}
}

func TestShellEnvSanitizedAndTimeout(t *testing.T) {
	t.Setenv("COBBLE_MODEL_API_KEY", "super-secret-key")
	e := testEngine(t, func(c *Config) {
		c.AutoApproveShell = true
		c.ShellTimeout = 400 * time.Millisecond
	})
	sess, err := e.CreateSession("env test", "fake")
	if err != nil {
		t.Fatal(err)
	}
	out := runCall(t, e, sess.ID, "Shell", `{"command":"echo KEY=[$COBBLE_MODEL_API_KEY] SESSION=[$COBBLE_SESSION_DIR]"}`)
	if out.IsError {
		t.Fatalf("shell env probe failed: %+v", out)
	}
	if strings.Contains(out.Output, "super-secret-key") {
		t.Fatalf("secret leaked into shell env: %s", out.Output)
	}
	if !strings.Contains(out.Output, "KEY=[]") || !strings.Contains(out.Output, e.sessionDir(sess.ID)) {
		t.Fatalf("unexpected env output: %s", out.Output)
	}
	start := time.Now()
	out = runCall(t, e, sess.ID, "Shell", `{"command":"sleep 5"}`)
	if !out.IsError || !strings.Contains(out.Output, "timed_out: true") {
		t.Fatalf("expected timeout: %+v", out)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatalf("timeout was not enforced promptly: %s", time.Since(start))
	}
}

func TestWebFetchSSRFAndObservation(t *testing.T) {
	// Default engine blocks local/private/metadata targets.
	blocked := testEngine(t, nil)
	bsess, err := blocked.CreateSession("fetch blocked", "fake")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{
		"http://127.0.0.1:1/", "http://localhost/", "http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/", "http://192.168.1.1/", "file:///etc/passwd",
	} {
		out := runCall(t, blocked, bsess.ID, "WebFetch", fmt.Sprintf(`{"url":%q}`, target))
		if !out.IsError {
			t.Fatalf("expected SSRF block for %s, got %+v", target, out)
		}
	}
	// Local test server, allowed only through the explicit test flag.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/", http.StatusFound)
		case "/escape":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><head><title>Cobble Test Page</title><script>alert('xss')</script></head><body><a href=\"/next\">next</a><form action=\"/login\" method=\"post\"><input name=\"user\"/><input name=\"pass\"/></form><p>hello observed world</p></body></html>"))
		}
	}))
	defer ts.Close()
	e := testEngine(t, func(c *Config) { c.AllowLocalFetch = true })
	sess, err := e.CreateSession("fetch allowed", "fake")
	if err != nil {
		t.Fatal(err)
	}
	out := runCall(t, e, sess.ID, "WebFetch", fmt.Sprintf(`{"url":%q}`, ts.URL+"/"))
	if out.IsError {
		t.Fatalf("webfetch failed: %+v", out)
	}
	for _, want := range []string{"status: 200", "title: Cobble Test Page", "hello observed world", "https://", "raw_artifact:", "sha256:", "forms:", "/next"} {
		// "https://" is not present in this http test; drop it.
		if want == "https://" {
			continue
		}
		if !strings.Contains(out.Output, want) {
			t.Fatalf("webfetch output missing %q:\n%s", want, out.Output)
		}
	}
	if strings.Contains(out.Output, "alert('xss')") {
		t.Fatalf("script content leaked into extracted text: %s", out.Output)
	}
	rawDir := filepath.Join(e.sessionDir(sess.ID), "artifacts", "http")
	entries, err := os.ReadDir(rawDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("raw body not saved: err=%v entries=%d", err, len(entries))
	}
	// Redirect observation
	out = runCall(t, e, sess.ID, "WebFetch", fmt.Sprintf(`{"url":%q}`, ts.URL+"/redirect"))
	if out.IsError || !strings.Contains(out.Output, "redirects:") || !strings.Contains(out.Output, "final_url: "+ts.URL+"/") {
		t.Fatalf("redirect observation: %+v", out)
	}
	// Redirect to metadata is blocked.
	out = runCall(t, e, sess.ID, "WebFetch", fmt.Sprintf(`{"url":%q}`, ts.URL+"/escape"))
	if !out.IsError {
		t.Fatalf("expected redirect-to-metadata block, got %+v", out)
	}
}

func makeFakeRun(e *Engine, t *testing.T, sessionID, content string) (blackboard.AgentTurn, string) {
	t.Helper()
	turn, runID, err := e.SendMessage(sessionID, SendMessageInput{Content: content, IdempotencyKey: newID("idem")})
	if err != nil {
		t.Fatalf("send message: %v", err)
	}
	// Approve any Shell approval that shows up.
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		approvals, _ := e.board.ListAgentApprovals(sessionID, 200)
		for _, a := range approvals {
			if a.Status == "pending" {
				if _, err := e.DecideApproval(a.ID, "approve", "tester", "ok"); err != nil && err != ErrApprovalResolved {
					t.Fatalf("approve: %v", err)
				}
			}
		}
		run, ok, _ := e.board.GetAgentRun(runID)
		if ok && run.EndedAt > 0 {
			// Observing the terminal row must imply run.finished is already
			// persisted; do not wait for a later event poll here.
			requireRunFinishedPersisted(t, e, sessionID, run)
			return turn, runID
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("run %s did not finish", runID)
	return turn, runID
}

func TestRuntimeFakeMultiStepApprovalAndHistory(t *testing.T) {
	e := testEngine(t, nil)
	// The writeup role has no research completion gate, so a natural text end
	// still completes (triage/command/solver require research_status; see the
	// phase-2 tests for continuation/stalled behavior).
	sess, err := e.CreateSessionWithRole("", "fake", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	turn, runID := makeFakeRun(e, t, sess.ID, "请分析这道 CTF 题目\n第二行说明")
	// Session title from first line.
	got, _, _ := e.board.GetAgentSession(sess.ID)
	if got.Title != "请分析这道 CTF 题目" {
		t.Fatalf("title=%q", got.Title)
	}
	run, ok, _ := e.board.GetAgentRun(runID)
	if !ok || run.Status != "completed" || run.Turns < 2 {
		t.Fatalf("run=%+v ok=%v", run, ok)
	}
	if run.UsageJSON == "{}" {
		t.Fatalf("usage not persisted: %s", run.UsageJSON)
	}
	turns, _ := e.board.ListAgentTurns(sess.ID, 10)
	if len(turns) != 1 || turns[0].ID != turn.ID || turns[0].Status != "completed" {
		t.Fatalf("turns=%+v", turns)
	}
	runs, _ := e.board.ListAgentToolRuns(sess.ID, 50)
	names := map[string]bool{}
	for _, r := range runs {
		if r.Status != "completed" {
			t.Fatalf("tool run not completed: %+v", r)
		}
		names[r.ToolName] = true
	}
	if !names["Write"] || !names["Shell"] {
		t.Fatalf("expected Write and Shell tool runs, got %v", names)
	}
	if len(runs) < 2 {
		t.Fatalf("expected >=2 tool runs, got %d", len(runs))
	}
	evidence, _ := e.board.ListAgentEvidence(sess.ID, 100)
	if len(evidence) < 2 {
		t.Fatalf("expected >=2 evidence rows, got %d", len(evidence))
	}
	events, _ := e.board.ListAgentEvents(sess.ID, 0, 1000)
	types := map[string]int{}
	for _, ev := range events {
		types[ev.Type]++
	}
	for _, want := range []string{"message.user", "run.started", "tool.requested", "approval.requested", "approval.resolved", "tool.result", "assistant.thinking_delta", "assistant.text_delta", "run.finished"} {
		if types[want] == 0 {
			t.Fatalf("missing event type %s in %v", want, types)
		}
	}
	if got := len(runFinishedEvents(events, runID)); got != 1 {
		t.Fatalf("run %s persisted %d run.finished events, want exactly 1", runID, got)
	}
	messages, _ := e.board.ListAgentMessages(sess.ID, 0, 1000)
	var hasAssistantText bool
	for _, m := range messages {
		if m.Role == "assistant" && strings.Contains(m.BlocksJSON, "已完成阶段 1 伪模型演练") {
			hasAssistantText = true
		}
	}
	if !hasAssistantText {
		t.Fatalf("assistant final message not persisted: %+v", messages)
	}
	if got.Status != "idle" {
		t.Fatalf("session status after run=%q", got.Status)
	}
	okAudit, broken, _ := e.board.VerifyAgentAudit()
	if !okAudit {
		t.Fatalf("audit chain broken at %d", broken)
	}
	// Idempotent resend returns the same turn and does not start another run.
	dup, dupRun, err := e.SendMessage(sess.ID, SendMessageInput{Content: "重复", IdempotencyKey: turns[0].IdempotencyKey})
	if err != nil {
		t.Fatalf("idempotent resend: %v", err)
	}
	if dup.ID != turn.ID || dupRun != runID {
		t.Fatalf("idempotent resend created new turn: %s %s", dup.ID, dupRun)
	}
	// A second message resumes the transcript and completes another turn.
	turn2, run2 := makeFakeRun(e, t, sess.ID, "继续分析")
	if turn2.ID == turn.ID || run2 == runID {
		t.Fatal("second message did not create a new turn/run")
	}
	turns, _ = e.board.ListAgentTurns(sess.ID, 10)
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns, got %d", len(turns))
	}
	messagesAfter, _ := e.board.ListAgentMessages(sess.ID, 0, 1000)
	if len(messagesAfter) <= len(messages) {
		t.Fatalf("transcript did not grow: before=%d after=%d", len(messages), len(messagesAfter))
	}
	recs, _ := e.board.ListAgentEvidence(sess.ID, 100)
	if len(recs) < 4 {
		t.Fatalf("expected evidence for two turns, got %d", len(recs))
	}
	eventsAfter, _ := e.board.ListAgentEvents(sess.ID, 0, 2000)
	for _, rid := range []string{runID, run2} {
		if got := len(runFinishedEvents(eventsAfter, rid)); got != 1 {
			t.Fatalf("run %s persisted %d run.finished events after second turn, want exactly 1", rid, got)
		}
	}
}

func TestRuntimeStopAndRecovery(t *testing.T) {
	e := testEngine(t, func(c *Config) { c.ShellTimeout = 10 * time.Second })
	sess, err := e.CreateSession("stop test", "fake")
	if err != nil {
		t.Fatal(err)
	}
	_, runID, err := e.SendMessage(sess.ID, SendMessageInput{
		Content: `TOOL_CALL: {"name":"Shell","input":{"command":"sleep 9"}}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	app := pendingApprovalFor(t, e, sess.ID)
	if _, err := e.DecideApproval(app.ID, "approve", "tester", "ok"); err != nil {
		t.Fatal(err)
	}
	// Wait until the shell tool run has started.
	waitFor(t, 5*time.Second, "tool run started", func() bool {
		runs, _ := e.board.ListAgentToolRuns(sess.ID, 50)
		for _, r := range runs {
			if r.ToolName == "Shell" && (r.Status == "running" || r.Status == "pending" || r.Status == "completed") {
				return true
			}
		}
		return false
	})
	time.Sleep(100 * time.Millisecond)
	stoppedRun, active, err := e.StopSession(sess.ID)
	if err != nil || !active || stoppedRun != runID {
		t.Fatalf("stop: run=%s active=%v err=%v", stoppedRun, active, err)
	}
	run := waitRunTerminalObserved(t, e, sess.ID, runID, 5*time.Second)
	if run.Status != "cancelled" {
		t.Fatalf("expected cancelled run, got %+v", run)
	}
	got, _, _ := e.board.GetAgentSession(sess.ID)
	if got.Status != "idle" {
		t.Fatalf("session should be idle after cancel, got %s", got.Status)
	}
	if activeRun := e.ActiveRunID(sess.ID); activeRun != "" {
		t.Fatalf("active run still tracked: %s", activeRun)
	}

	// Simulate a crash leaving a running run and a lease in the database.
	staleTurn, _, _ := e.board.CreateAgentTurn(blackboard.AgentTurn{ID: "t-stale", SessionID: sess.ID, UserInput: "x", Status: "running", RunID: "r-stale"})
	_ = staleTurn
	if err := e.board.CreateAgentRun(blackboard.AgentRun{ID: "r-stale", SessionID: sess.ID, TurnID: "t-stale", Status: "running", StartedAt: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	_ = e.board.TouchAgentSession(sess.ID, "running")
	e2, err := NewEngine(e.cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	run2, _, _ := e2.board.GetAgentRun("r-stale")
	if run2.Status != "interrupted" || run2.TerminalReason != "server_restart" {
		t.Fatalf("stale run not recovered: %+v", run2)
	}
	staleTurnRow, _, _ := e2.board.GetAgentTurn("t-stale")
	if staleTurnRow.Status != "interrupted" {
		t.Fatalf("stale turn not recovered: %+v", staleTurnRow)
	}
	after, _, _ := e2.board.GetAgentSession(sess.ID)
	if after.Status != "idle" {
		t.Fatalf("session not reset after recovery: %s", after.Status)
	}
}

func TestServerAPIUploadAndMessage(t *testing.T) {
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()

	// health + models
	resp, err := http.Get(srv.URL + "/api/v1/agent/health")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("health: %v %v", resp, err)
	}
	resp.Body.Close()
	// create session
	body := strings.NewReader(`{"title":"api test","model_profile_id":"fake"}`)
	resp, err = http.Post(srv.URL+"/api/v1/agent/sessions", "application/json", body)
	if err != nil || resp.StatusCode != 201 {
		t.Fatalf("create session: %v %v", resp, err)
	}
	var created struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if created.Session.ID == "" {
		t.Fatal("no session id")
	}
	// upload a file via multipart
	boundary := "cobbletestboundary"
	multipart := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"files\"; filename=\"note.txt\"\r\nContent-Type: text/plain\r\n\r\nhello upload\r\n--" + boundary + "--\r\n"
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/agent/sessions/"+created.Session.ID+"/uploads", strings.NewReader(multipart))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 201 {
		t.Fatalf("upload: %v %v", resp, err)
	}
	var uploaded struct {
		Uploads []AttachmentRef `json:"uploads"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&uploaded)
	resp.Body.Close()
	if len(uploaded.Uploads) != 1 || uploaded.Uploads[0].Size != int64(len("hello upload")) {
		t.Fatalf("upload response: %+v", uploaded)
	}
	// send with attachment
	payload, _ := json.Marshal(map[string]any{
		"content": "NO_TOOLS 请查看附件", "idempotency_key": "api-1",
		"attachments": []map[string]any{{"id": uploaded.Uploads[0].ID, "name": uploaded.Uploads[0].Name}},
	})
	resp, err = http.Post(srv.URL+"/api/v1/agent/sessions/"+created.Session.ID+"/messages", "application/json", strings.NewReader(string(payload)))
	if err != nil || resp.StatusCode != 202 {
		t.Fatalf("send: %v %v", resp, err)
	}
	var sent struct {
		RunID string `json:"run_id"`
		Turn  struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&sent); err != nil {
		t.Fatalf("decode send response: %v", err)
	}
	t.Logf("sent=%+v", sent)
	resp.Body.Close()
	waitRunTerminalObserved(t, e, created.Session.ID, sent.RunID, 5*time.Second)
	// events list + overview + session list
	resp, err = http.Get(srv.URL + "/api/v1/agent/sessions/" + created.Session.ID + "/events?after_seq=0")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("events: %v %v", resp, err)
	}
	var evs struct {
		Events []struct {
			Type string `json:"type"`
		} `json:"events"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&evs)
	resp.Body.Close()
	if len(evs.Events) == 0 {
		t.Fatal("expected events")
	}
	resp, _ = http.Get(srv.URL + "/api/v1/agent/sessions/" + created.Session.ID + "/overview")
	if resp.StatusCode != 200 {
		t.Fatalf("overview status %d", resp.StatusCode)
	}
	resp.Body.Close()
	// sending while busy returns 409 (trigger a fake run with shell approval pending)
	resp, _ = http.Post(srv.URL+"/api/v1/agent/sessions/"+created.Session.ID+"/messages", "application/json", strings.NewReader(`{"content":"请调用工具"}`))
	if resp.StatusCode != 202 {
		t.Fatalf("second send status %d", resp.StatusCode)
	}
	resp.Body.Close()
	app := pendingApprovalFor(t, e, created.Session.ID)
	resp, _ = http.Post(srv.URL+"/api/v1/agent/sessions/"+created.Session.ID+"/messages", "application/json", strings.NewReader(`{"content":"并发"}`))
	if resp.StatusCode != 409 {
		t.Fatalf("expected 409 busy, got %d", resp.StatusCode)
	}
	resp.Body.Close()
	// approve then stop to clean up
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/api/v1/agent/approvals/"+app.ID+"/decision", strings.NewReader(`{"decision":"approve"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != 200 {
		t.Fatalf("approval decision status %d", resp.StatusCode)
	}
	resp.Body.Close()
	// The second run is still finishing after approval; wait for it (approving
	// any follow-up approval) so test cleanup never closes the DB under a
	// still-running runtime goroutine.
	waitFor(t, 5*time.Second, "api background run settled", func() bool {
		approvals, _ := e.board.ListAgentApprovals(created.Session.ID, 200)
		for _, a := range approvals {
			if a.Status == "pending" {
				_, _ = e.DecideApproval(a.ID, "approve", "tester", "ok")
			}
		}
		return e.ActiveRunID(created.Session.ID) == ""
	})
}

func TestRuntimeMaxTurnsSettlement(t *testing.T) {
	e := testEngine(t, func(c *Config) {
		c.MaxTurns = 1
		c.AutoApproveShell = true
	})
	sess, err := e.CreateSession("settlement", "fake")
	if err != nil {
		t.Fatal(err)
	}
	turn, runID, err := e.SendMessage(sess.ID, SendMessageInput{Content: "请调用工具并收尾"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	run := waitRunTerminalObserved(t, e, sess.ID, runID, 8*time.Second)
	if run.Status != "max_turns" {
		t.Fatalf("expected max_turns status, got %+v", run)
	}
	msgs, _ := e.board.ListAgentMessages(sess.ID, 0, 1000)
	found := false
	for _, m := range msgs {
		if m.Role == "assistant" && strings.Contains(m.BlocksJSON, "预算收尾") {
			found = true
		}
	}
	if !found {
		t.Fatalf("settlement answer not persisted; turn=%+v msgs=%+v", turn, msgs)
	}
}
