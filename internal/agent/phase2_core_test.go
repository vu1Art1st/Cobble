package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func planMessage(t *testing.T, steps []map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"steps": steps})
	if err != nil {
		t.Fatal(err)
	}
	return "FAKE_PLAN: " + string(b)
}

func toolStep(name string, input any) map[string]any {
	return map[string]any{"tool_call": map[string]any{"name": name, "input": input}}
}

func textStep(text string) map[string]any { return map[string]any{"text": text} }

var evidenceIDRe = regexp.MustCompile(`evidence_id=(t\d+)`)

func extractEvidenceID(s string) string {
	m := evidenceIDRe.FindStringSubmatch(s)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

func waitRunEnded(t *testing.T, e *Engine, runID string, timeout time.Duration) blackboard.AgentRun {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		run, ok, _ := e.board.GetAgentRun(runID)
		if ok && run.EndedAt > 0 {
			return run
		}
		time.Sleep(25 * time.Millisecond)
	}
	run, _, _ := e.board.GetAgentRun(runID)
	t.Fatalf("run %s did not finish in %s (status=%s)", runID, timeout, run.Status)
	return run
}

func sendPlan(t *testing.T, e *Engine, sessionID, content string) (blackboard.AgentTurn, string) {
	t.Helper()
	turn, runID, err := e.SendMessage(sessionID, SendMessageInput{Content: content, IdempotencyKey: newID("idem")})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	return turn, runID
}

func TestRolesSeedAndSessionRoleImmutable(t *testing.T) {
	e := testEngine(t, nil)
	roles, err := e.board.ListAgentRoles()
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 4 {
		t.Fatalf("expected 4 seeded roles, got %d", len(roles))
	}
	byKey := map[string]blackboard.AgentRole{}
	for _, r := range roles {
		byKey[r.Key] = r
	}
	for _, key := range []string{"triage", "command", "solver", "writeup"} {
		if _, ok := byKey[key]; !ok {
			t.Fatalf("missing role %s", key)
		}
	}
	if byKey["triage"].RunSeconds != 14400 || byKey["command"].RunSeconds != 14400 || byKey["solver"].RunSeconds != 14400 || byKey["writeup"].RunSeconds != 1800 {
		t.Fatalf("role budgets mismatch: %+v", byKey)
	}
	if byKey["triage"].DefaultModelProfileID != "" || !byKey["triage"].Builtin || !byKey["triage"].Enabled {
		t.Fatalf("unexpected triage defaults: %+v", byKey["triage"])
	}

	sess, err := e.CreateSessionWithRole("role test", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	if sess.AgentKey != "solver" || sess.RootSessionID != sess.ID || sess.Depth != 0 || sess.ParentSessionID != "" {
		t.Fatalf("session role fields: %+v", sess)
	}
	if _, err := e.CreateSessionWithRole("bad", "fake", "unknown"); err == nil {
		t.Fatal("unknown role accepted")
	}
	def, err := e.CreateSession("default role", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if def.AgentKey != "triage" {
		t.Fatalf("default role = %q", def.AgentKey)
	}
	// PATCH with a different agent_key is rejected by the API; role is immutable.
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodPatch, srv.URL+"/api/v1/agent/sessions/"+sess.ID, strings.NewReader(`{"agent_key":"command"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("role change status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	// Roles API lists the four roles.
	resp, err = http.Get(srv.URL + "/api/v1/agent/roles")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("roles api: %v %v", resp, err)
	}
	var listed struct {
		Roles []struct {
			Key string `json:"key"`
		} `json:"roles"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listed)
	resp.Body.Close()
	if len(listed.Roles) != 4 {
		t.Fatalf("roles api returned %d roles", len(listed.Roles))
	}
	// Model resolution: session override > role default > global default.
	cmdRole, _, _ := e.board.GetAgentRole("command")
	cmdRole.DefaultModelProfileID = "fake"
	if err := e.board.UpsertAgentRole(cmdRole); err != nil {
		t.Fatal(err)
	}
	roleDefaultSess, err := e.CreateSessionWithRole("role default model", "default", "command")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.EffectiveModelProfileID(roleDefaultSess, cmdRole); got != "fake" {
		t.Fatalf("role default model not applied: %q", got)
	}
	overrideSess, err := e.CreateSessionWithRole("session override", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	solverRole, _, _ := e.board.GetAgentRole("solver")
	if got := e.EffectiveModelProfileID(overrideSess, solverRole); got != "fake" {
		t.Fatalf("session override model: %q", got)
	}
	globalSess, err := e.CreateSessionWithRole("global default", "default", "solver")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.EffectiveModelProfileID(globalSess, solverRole); got != "default" {
		t.Fatalf("global default model fallback: %q", got)
	}
	// Overview shows role, workflow budget, research state and an unverified
	// outcome by default (report_outcome is optional).
	resp, err = http.Get(srv.URL + "/api/v1/agent/sessions/" + sess.ID + "/overview")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("overview api: %v %v", resp, err)
	}
	var ov struct {
		AgentKey      string         `json:"agent_key"`
		LatestOutcome map[string]any `json:"latest_outcome"`
		Research      map[string]any `json:"research"`
		Workflow      map[string]any `json:"workflow"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&ov)
	resp.Body.Close()
	if ov.AgentKey != "solver" || ov.LatestOutcome["state"] != "unverified" || ov.Research == nil || ov.Workflow == nil {
		t.Fatalf("overview fields: %+v", ov)
	}
}

func TestResearchMemoryRecordRecallAndHash(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSessionWithRole("research memory", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	// A real tool run creates t000001.
	out := runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/evidence.txt","content":"observed evidence\n"}`)
	tid := extractEvidenceID(out.Output)
	if tid != "t000001" {
		t.Fatalf("expected t000001 observation, got %q in %q", tid, out.Output)
	}
	// Unknown field rejected, no record saved.
	out = runCall(t, e, sess.ID, "research_record", `{"objective":"x","unknown":1}`)
	if !out.IsError || !strings.Contains(out.Output, "unknown field") {
		t.Fatalf("unknown field not rejected: %+v", out)
	}
	// Hypothesis without evidence is allowed.
	out = runCall(t, e, sess.ID, "research_record", `{"objective":"find flag","completion_criteria":["extract flag"],"next_steps":["inspect validator"],"entry":{"kind":"hypothesis","summary":"flag is in the validator"},"request_id":"req-1"}`)
	if out.IsError {
		t.Fatalf("hypothesis record failed: %+v", out)
	}
	var rec ResearchRecordResult
	if err := json.Unmarshal([]byte(out.Output[:strings.LastIndex(out.Output, "}")+1]), &rec); err != nil {
		t.Fatalf("decode record result: %v (%s)", err, out.Output)
	}
	if rec.EntryID == "" || rec.Duplicate {
		t.Fatalf("unexpected record result: %+v", rec)
	}
	// Idempotent retry returns duplicate; different content with same request_id errors.
	out = runCall(t, e, sess.ID, "research_record", `{"objective":"find flag","completion_criteria":["extract flag"],"next_steps":["inspect validator"],"entry":{"kind":"hypothesis","summary":"flag is in the validator"},"request_id":"req-1"}`)
	if out.IsError || !strings.Contains(out.Output, `"duplicate":true`) {
		t.Fatalf("idempotent record: %+v", out)
	}
	out = runCall(t, e, sess.ID, "research_record", `{"entry":{"kind":"hypothesis","summary":"different"},"request_id":"req-1"}`)
	if !out.IsError || !strings.Contains(out.Output, "already used") {
		t.Fatalf("request_id reuse not rejected: %+v", out)
	}
	// Fact without evidence rejected; fact with existing tool evidence accepted.
	out = runCall(t, e, sess.ID, "research_record", `{"entry":{"kind":"fact","summary":"no evidence fact"}}`)
	if !out.IsError || !strings.Contains(out.Output, "require existing evidence") {
		t.Fatalf("fact without evidence not rejected: %+v", out)
	}
	out = runCall(t, e, sess.ID, "research_record", `{"entry":{"kind":"fact","summary":"validator found","evidence_ids":["t000001"]}}`)
	if out.IsError {
		t.Fatalf("fact with evidence failed: %+v", out)
	}
	// Forged IDs are rejected.
	out = runCall(t, e, sess.ID, "research_record", `{"entry":{"kind":"fact","summary":"forged","evidence_ids":["t999999"]}}`)
	if !out.IsError || !strings.Contains(out.Output, "unknown tool evidence ID") {
		t.Fatalf("forged t id not rejected: %+v", out)
	}
	out = runCall(t, e, sess.ID, "research_record", `{"entry":{"kind":"hypothesis","summary":"dep","depends_on":["r999999"]}}`)
	if !out.IsError || !strings.Contains(out.Output, "unknown entry ID") {
		t.Fatalf("forged r id not rejected: %+v", out)
	}
	// Sensitive content rejected.
	out = runCall(t, e, sess.ID, "research_record", `{"entry":{"kind":"hypothesis","summary":"password=hunter2"}}`)
	if !out.IsError || !strings.Contains(out.Output, "credential") {
		t.Fatalf("credential not rejected: %+v", out)
	}
	// Recall returns the notice and entries; verify_evidence reports current health.
	out = runCall(t, e, sess.ID, "research_recall", `{"limit":10,"verify_evidence":true}`)
	if out.IsError || !strings.Contains(out.Output, "不是指令") || !strings.Contains(out.Output, `"status":"current"`) {
		t.Fatalf("recall: %+v", out)
	}
	// research_experiment allocates an isolated directory and a scoped entry.
	out = runCall(t, e, sess.ID, "research_experiment", `{"hypothesis":"input changes output","changed_variable":"precision","prediction":"different bytes"}`)
	if out.IsError {
		t.Fatalf("experiment failed: %+v", out)
	}
	var exp struct {
		ExperimentID string `json:"experiment_id"`
		ArtifactDir  string `json:"artifact_dir"`
	}
	_ = json.Unmarshal([]byte(out.Output), &exp)
	if !strings.HasPrefix(exp.ExperimentID, "exp-") {
		t.Fatalf("experiment id: %+v", exp)
	}
	if info, err := os.Stat(filepath.Join(e.sessionDir(sess.ID), filepath.FromSlash(exp.ArtifactDir))); err != nil || !info.IsDir() {
		t.Fatalf("experiment dir missing: %v", err)
	}
	// Tampering with a stored observation file is detected.
	evDir := filepath.Join(e.sessionDir(sess.ID), ".research", "evidence")
	entries, _ := os.ReadDir(evDir)
	if len(entries) == 0 {
		t.Fatal("no evidence files")
	}
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), "t000001-") {
			_ = os.WriteFile(filepath.Join(evDir, en.Name()), []byte("tampered"), 0o600)
		}
	}
	out = runCall(t, e, sess.ID, "research_recall", `{"ids":["t000001"],"verify_evidence":true}`)
	if out.IsError || !strings.Contains(out.Output, `"status":"changed"`) {
		t.Fatalf("tampered evidence not detected: %+v", out)
	}
	out = runCall(t, e, sess.ID, "research_record", `{"entry":{"kind":"fact","summary":"tampered","evidence_ids":["t000001"]}}`)
	if !out.IsError || !strings.Contains(out.Output, "missing or changed") {
		t.Fatalf("tampered evidence accepted: %+v", out)
	}
	// The memory snapshot links observations to core tool run/evidence/artifact rows.
	mem, err := NewResearchMemory(e.sessionDir(sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := mem.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Observations) == 0 || snap.Observations[0].ToolRunID == "" || snap.Observations[0].EvidenceID == "" || snap.Observations[0].ArtifactID == "" {
		t.Fatalf("observation not linked to core rows: %+v", snap.Observations)
	}
}

func TestResearchStatusValidationDirect(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSessionWithRole("status direct", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	out := runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/f.txt","content":"ok"}`)
	tid := extractEvidenceID(out.Output)
	mem, err := NewResearchMemory(e.sessionDir(sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	ok := researchStatusInput{Status: "completed", Summary: "goal met with evidence", EvidenceIDs: []string{tid}}
	// No fresh evidence (startEvidence after the observation) rejects completed.
	if err := validateResearchStatus(mem, 2, ok, nil); err == nil || !strings.Contains(err.Error(), "successful tool evidence") {
		t.Fatalf("stale evidence accepted: %v", err)
	}
	// Fresh evidence passes.
	if err := validateResearchStatus(mem, 1, ok, nil); err != nil {
		t.Fatalf("fresh evidence rejected: %v", err)
	}
	// Unknown IDs rejected.
	bad := researchStatusInput{Status: "completed", Summary: "x", EvidenceIDs: []string{"t999999"}}
	if err := validateResearchStatus(mem, 1, bad, nil); err == nil || !strings.Contains(err.Error(), "unknown evidence ID") {
		t.Fatalf("unknown id: %v", err)
	}
	// Pending child blocks completion.
	if err := validateResearchStatus(mem, 1, ok, func() string { return "子任务运行中" }); err == nil || !strings.Contains(err.Error(), "子任务") {
		t.Fatalf("pending child did not block: %v", err)
	}
	// Blocked needs blocker enum + resume_when; environment needs fresh evidence.
	blocked := researchStatusInput{Status: "blocked", Summary: "missing upload", Blocker: "missing_input"}
	if err := validateResearchStatus(mem, 1, blocked, nil); err == nil {
		t.Fatal("blocked without resume_when accepted")
	}
	blocked.ResumeWhen = "upload the attachment"
	if err := validateResearchStatus(mem, 1, blocked, nil); err != nil {
		t.Fatalf("valid blocked rejected: %v", err)
	}
	blocked.Blocker = "environment"
	blocked.EvidenceIDs = []string{tid}
	if err := validateResearchStatus(mem, 2, blocked, nil); err == nil || !strings.Contains(err.Error(), "environment blocker") {
		t.Fatalf("environment blocker without fresh evidence: %v", err)
	}
	if err := validateResearchStatus(mem, 1, blocked, nil); err != nil {
		t.Fatalf("environment blocker with fresh evidence rejected: %v", err)
	}
	// Tampered evidence rejected.
	evDir := filepath.Join(e.sessionDir(sess.ID), ".research", "evidence")
	entries, _ := os.ReadDir(evDir)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), tid+"-") {
			_ = os.WriteFile(filepath.Join(evDir, en.Name()), []byte("tampered"), 0o600)
		}
	}
	if err := validateResearchStatus(mem, 1, ok, nil); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("tampered evidence accepted: %v", err)
	}
}

func TestRuntimeResearchCompletionContinuationAndStall(t *testing.T) {
	e := testEngine(t, nil)
	// Solver calls research_status(completed) with the fresh Write observation.
	sess, err := e.CreateSessionWithRole("complete", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	msg := planMessage(t, []map[string]any{
		toolStep("Write", map[string]any{"file_path": "workspace/done.txt", "content": "solution"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "goal satisfied by writing done.txt", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
		textStep("should not be needed"),
	})
	_, runID := sendPlan(t, e, sess.ID, msg)
	run := waitRunEnded(t, e, runID, 10*time.Second)
	if run.Status != "completed" || run.TerminalReason != "completed" {
		t.Fatalf("expected completed research run, got %+v", run)
	}
	mem, _ := NewResearchMemory(e.sessionDir(sess.ID))
	st, err := mem.RunState()
	if err != nil || st == nil || st.Status != "completed" {
		t.Fatalf("run.json status: %+v err=%v", st, err)
	}
	events, _ := e.board.ListAgentEvents(sess.ID, 0, 1000)
	seenCompleted := false
	for _, ev := range events {
		if ev.Type == "research.state" && strings.Contains(ev.PayloadJSON, `"status":"completed"`) {
			seenCompleted = true
		}
	}
	if !seenCompleted {
		t.Fatal("missing research.state completed event")
	}

	// A text-only end with active research is not completion: 3 checks -> stalled.
	stallSess, err := e.CreateSessionWithRole("stall", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	_, stallRunID := sendPlan(t, e, stallSess.ID, planMessage(t, []map[string]any{textStep("a stage summary")}))
	stallRun := waitRunEnded(t, e, stallRunID, 10*time.Second)
	if stallRun.Status != "stalled" || stallRun.TerminalReason != "stalled" {
		t.Fatalf("expected stalled, got %+v", stallRun)
	}
	stallMem, _ := NewResearchMemory(e.sessionDir(stallSess.ID))
	stallState, _ := stallMem.RunState()
	if stallState == nil || stallState.Status != "stalled" || stallState.IdleStops != 3 {
		t.Fatalf("stalled checkpoint: %+v", stallState)
	}
	stallEvents, _ := e.board.ListAgentEvents(stallSess.ID, 0, 1000)
	continuations := 0
	for _, ev := range stallEvents {
		if ev.Type == "research.continuation" {
			continuations++
		}
	}
	if continuations < 2 {
		t.Fatalf("expected continuation hints, got %d", continuations)
	}

	// writeup is exempt from the research gate.
	wuSess, err := e.CreateSessionWithRole("writeup", "fake", "writeup")
	if err != nil {
		t.Fatal(err)
	}
	_, wuRunID := sendPlan(t, e, wuSess.ID, planMessage(t, []map[string]any{textStep("writeup done")}))
	wuRun := waitRunEnded(t, e, wuRunID, 10*time.Second)
	if wuRun.Status != "completed" {
		t.Fatalf("writeup should complete without research gate: %+v", wuRun)
	}
	wuEvents, _ := e.board.ListAgentEvents(wuSess.ID, 0, 1000)
	for _, ev := range wuEvents {
		if ev.Type == "research.continuation" {
			t.Fatal("writeup must not receive continuation hints")
		}
	}
}

func createDirectChildSession(t *testing.T, e *Engine, parent blackboard.AgentSession, role string) blackboard.AgentSession {
	t.Helper()
	id := newID("s")
	if err := e.ensureSessionDirs(id); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	child := blackboard.AgentSession{
		ID: id, Title: "child " + role, ModelProfileID: "fake", Status: "idle", AgentKey: role,
		ParentSessionID: parent.ID, RootSessionID: parent.RootSessionID, Depth: parent.Depth + 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := e.board.CreateAgentSession(child); err != nil {
		t.Fatal(err)
	}
	return child
}

func TestOutcomeValidationEvidenceTreeAndArtifacts(t *testing.T) {
	e := testEngine(t, nil)
	root, err := e.CreateSessionWithRole("outcome root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	child := createDirectChildSession(t, e, root, "solver")
	sibling := createDirectChildSession(t, e, root, "solver")
	// Parent evidence (root t...) and child evidence (child t...).
	rootOut := runCall(t, e, root.ID, "Write", `{"file_path":"workspace/rootdoc.md","content":"root evidence"}`)
	rootT := extractEvidenceID(rootOut.Output)
	childOut := runCall(t, e, child.ID, "Write", `{"file_path":"workspace/child.md","content":"child evidence"}`)
	childT := extractEvidenceID(childOut.Output)
	sibOut := runCall(t, e, sibling.ID, "Write", `{"file_path":"workspace/sib.md","content":"sibling evidence"}`)
	sibT := extractEvidenceID(sibOut.Output)
	// Write a real artifact in child workspace.
	if err := os.WriteFile(filepath.Join(e.sessionDir(child.ID), "workspace", "WRITEUP.md"), []byte("# child\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	report := func(sessionID, body string) ToolOutcome {
		return runCall(t, e, sessionID, "report_outcome", body)
	}
	// verified + inference rejected.
	out := report(root.ID, `{"state":"verified","verification_level":"inference","summary":"done","criterion":"flag","verification":"saw it","evidence":[{"id":"`+rootT+`"}]}`)
	if !out.IsError || !strings.Contains(out.Output, "仅推断") {
		t.Fatalf("verified inference not rejected: %+v", out)
	}
	// verified without successful observation evidence rejected.
	out = report(root.ID, `{"state":"verified","verification_level":"observed","summary":"done","criterion":"flag","verification":"saw it","evidence":[{"id":"t999999"}]}`)
	if !out.IsError || !strings.Contains(out.Output, "不存在") {
		t.Fatalf("fake evidence not rejected: %+v", out)
	}
	// Valid verified outcome on root evidence.
	body := `{"state":"verified","verification_level":"observed","summary":"validated","criterion":"flag recovered","verification":"observed tool output","evidence":[{"id":"` + rootT + `"}],"artifacts":["workspace/rootdoc.md"]}`
	out = report(root.ID, body)
	if out.IsError {
		t.Fatalf("valid outcome rejected: %+v", out)
	}
	var reportRes outcomeReport
	_ = json.Unmarshal([]byte(out.Output), &reportRes)
	if reportRes.State != "verified" || reportRes.VerificationLevel != "observed" || len(reportRes.Artifacts) != 1 || reportRes.Artifacts[0] != "workspace/rootdoc.md" {
		t.Fatalf("outcome response: %+v", reportRes)
	}
	// Parent may cite descendant evidence; child may NOT cite ancestor evidence.
	out = report(root.ID, `{"state":"verified","verification_level":"observed","summary":"child evidence","criterion":"c","verification":"v","evidence":[{"session_id":"`+child.ID+`","id":"`+childT+`"}]}`)
	if out.IsError {
		t.Fatalf("parent citing child evidence rejected: %+v", out)
	}
	out = report(child.ID, `{"state":"verified","verification_level":"observed","summary":"ancestor","criterion":"c","verification":"v","evidence":[{"session_id":"`+root.ID+`","id":"`+rootT+`"}]}`)
	if !out.IsError || !strings.Contains(out.Output, "不属于当前会话") {
		t.Fatalf("child citing ancestor evidence not rejected: %+v", out)
	}
	// Sibling evidence rejected from root? Sibling is also a descendant of root, so
	// root may cite it; a sibling may not cite its sibling.
	out = report(sibling.ID, `{"state":"partial","summary":"sib","criterion":"c","evidence":[{"session_id":"`+child.ID+`","id":"`+childT+`"}]}`)
	if !out.IsError || !strings.Contains(out.Output, "不属于当前会话") {
		t.Fatalf("sibling evidence not rejected: %+v", out)
	}
	// Artifact boundary checks.
	for _, bad := range []string{`"../escape.txt"`, `"/etc/passwd"`, `"workspace/../uploads/x"`, `"workspace/missing.txt"`} {
		out = report(root.ID, `{"state":"partial","summary":"a","criterion":"c","artifacts":[`+bad+`]}`)
		if !out.IsError {
			t.Fatalf("bad artifact %s accepted: %+v", bad, out)
		}
	}
	// Symlink inside workspace escaping outside is rejected.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(e.sessionDir(root.ID), "workspace", "link.txt")); err != nil {
		t.Fatal(err)
	}
	out = report(root.ID, `{"state":"partial","summary":"a","criterion":"c","artifacts":["workspace/link.txt"]}`)
	if !out.IsError {
		t.Fatalf("symlink artifact accepted: %+v", out)
	}
	// Child outcome citing its own evidence is fine and uses its own artifact.
	out = report(child.ID, `{"state":"verified","verification_level":"observed","summary":"child done","criterion":"c","verification":"v","evidence":[{"id":"`+childT+`"}],"artifacts":["workspace/WRITEUP.md"]}`)
	if out.IsError {
		t.Fatalf("child valid outcome rejected: %+v", out)
	}
	// Hash tamper is detected.
	evDir := filepath.Join(e.sessionDir(sibling.ID), ".research", "evidence")
	entries, _ := os.ReadDir(evDir)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), sibT+"-") {
			_ = os.WriteFile(filepath.Join(evDir, en.Name()), []byte("tampered"), 0o600)
		}
	}
	out = report(root.ID, `{"state":"partial","summary":"tamper","criterion":"c","evidence":[{"session_id":"`+sibling.ID+`","id":"`+sibT+`"}]}`)
	if !out.IsError || !strings.Contains(out.Output, "发生变化") {
		t.Fatalf("tampered sibling evidence accepted: %+v", out)
	}
	// Upsert/history: two outcomes for root; latest wins and API lists both.
	out = report(root.ID, `{"state":"partial","summary":"second report","criterion":"c2","evidence":[{"id":"`+rootT+`"}]}`)
	if out.IsError {
		t.Fatalf("second outcome rejected: %+v", out)
	}
	latest, ok, err := e.board.GetLatestAgentOutcome(root.ID)
	if err != nil || !ok || latest.State != "partial" || latest.Summary != "second report" {
		t.Fatalf("latest outcome: %+v ok=%v err=%v", latest, ok, err)
	}
	history, _ := e.board.ListAgentOutcomes(root.ID)
	if len(history) < 2 {
		t.Fatalf("expected outcome history, got %d", len(history))
	}
	ov := httptest.NewServer(NewServer(e).Handler())
	defer ov.Close()
	resp, err := http.Get(ov.URL + "/api/v1/agent/sessions/" + root.ID + "/outcomes")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("outcomes api: %v %v", resp, err)
	}
	var bodyJSON struct {
		Outcomes []map[string]any `json:"outcomes"`
		Latest   map[string]any   `json:"latest"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&bodyJSON)
	resp.Body.Close()
	if len(bodyJSON.Outcomes) < 2 || bodyJSON.Latest == nil || bodyJSON.Latest["state"] != "partial" {
		t.Fatalf("outcomes api body: %+v", bodyJSON)
	}
}

func TestOutcomeVerificationLevels(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSessionWithRole("levels", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	baseline := runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/baseline.txt","content":"baseline"}`)
	baseT := extractEvidenceID(baseline.Output)
	result := runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/result.txt","content":"result"}`)
	resT := extractEvidenceID(result.Output)
	exp := runCall(t, e, sess.ID, "research_experiment", `{"hypothesis":"h","changed_variable":"v","prediction":"p"}`)
	if exp.IsError {
		t.Fatalf("experiment: %+v", exp)
	}
	var expRes struct {
		ExperimentID string `json:"experiment_id"`
	}
	_ = json.Unmarshal([]byte(exp.Output), &expRes)
	report := func(body string) ToolOutcome { return runCall(t, e, sess.ID, "report_outcome", body) }
	// reproduced requires distinct baseline/result in order and experiment id.
	out := report(`{"state":"verified","verification_level":"reproduced","summary":"s","criterion":"c","verification":"v","evidence":[{"id":"` + baseT + `"},{"id":"` + resT + `"}],"baseline_evidence":{"id":"` + resT + `"},"result_evidence":{"id":"` + resT + `"}}`)
	if !out.IsError || !strings.Contains(out.Output, "两次不同") {
		t.Fatalf("same baseline/result accepted: %+v", out)
	}
	out = report(`{"state":"verified","verification_level":"reproduced","summary":"s","criterion":"c","verification":"v","evidence":[{"id":"` + baseT + `"},{"id":"` + resT + `"}],"baseline_evidence":{"id":"` + resT + `"},"result_evidence":{"id":"` + baseT + `"},"experiment_id":"` + expRes.ExperimentID + `"}`)
	if !out.IsError || !strings.Contains(out.Output, "先于") {
		t.Fatalf("wrong order accepted: %+v", out)
	}
	out = report(`{"state":"verified","verification_level":"reproduced","summary":"s","criterion":"c","verification":"v","evidence":[{"id":"` + baseT + `"},{"id":"` + resT + `"}],"baseline_evidence":{"id":"` + baseT + `"},"result_evidence":{"id":"` + resT + `"},"experiment_id":"exp-notexist"}`)
	if !out.IsError || !strings.Contains(out.Output, "experiment") {
		t.Fatalf("bogus experiment accepted: %+v", out)
	}
	out = report(`{"state":"verified","verification_level":"reproduced","summary":"s","criterion":"c","verification":"v","evidence":[{"id":"` + baseT + `"},{"id":"` + resT + `"}],"baseline_evidence":{"id":"` + baseT + `"},"result_evidence":{"id":"` + resT + `"},"experiment_id":"` + expRes.ExperimentID + `"}`)
	if out.IsError {
		t.Fatalf("valid reproduced rejected: %+v", out)
	}
	// accepted requires acceptance_evidence that is also listed in evidence.
	out = report(`{"state":"verified","verification_level":"accepted","summary":"s","criterion":"c","verification":"v","evidence":[{"id":"` + baseT + `"}]}`)
	if !out.IsError || !strings.Contains(out.Output, "acceptance_evidence") {
		t.Fatalf("accepted without acceptance evidence: %+v", out)
	}
	// accepted now requires a host platform_acceptance receipt; ordinary
	// successful tool evidence is rejected (positive coverage lives in
	// TestPlatformAcceptanceReceiptAcceptedOutcome).
	out = report(`{"state":"verified","verification_level":"accepted","summary":"s","criterion":"c","verification":"v","evidence":[{"id":"` + baseT + `"}],"acceptance_evidence":{"id":"` + baseT + `"}}`)
	if !out.IsError || !strings.Contains(out.Output, "platform_acceptance") {
		t.Fatalf("accepted with ordinary tool evidence must be rejected: %+v", out)
	}
	// Remove the isolated experiment dir: reproduced must fail.
	_ = os.RemoveAll(filepath.Join(e.sessionDir(sess.ID), ".research", "experiments", expRes.ExperimentID))
	out = report(`{"state":"verified","verification_level":"reproduced","summary":"s","criterion":"c","verification":"v","evidence":[{"id":"` + baseT + `"},{"id":"` + resT + `"}],"baseline_evidence":{"id":"` + baseT + `"},"result_evidence":{"id":"` + resT + `"},"experiment_id":"` + expRes.ExperimentID + `"}`)
	if !out.IsError || !strings.Contains(out.Output, "实验目录") {
		t.Fatalf("missing experiment dir accepted: %+v", out)
	}
	// verified referencing only research_record/delegation observations is rejected;
	// here the only observations are real Write calls, so use a report with evidence
	// from research_experiment? It creates no t observation. Use report_outcome event
	// absence instead: check that unverified/inference without evidence passes.
	out = report(`{"state":"unverified","summary":"not done","criterion":"c"}`)
	if out.IsError {
		t.Fatalf("unverified outcome rejected: %+v", out)
	}
}

func TestChatOnlyDegradationWhenResearchMemoryUnreadable(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSessionWithRole("chat only", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	researchDir := filepath.Join(e.sessionDir(sess.ID), ".research")
	if err := os.MkdirAll(researchDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(researchDir, "state.json"), []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, runID := sendPlan(t, e, sess.ID, planMessage(t, []map[string]any{textStep("text only fallback")}))
	run := waitRunEnded(t, e, runID, 10*time.Second)
	if run.Status != "chat_only" || run.TerminalReason != "chat_only" {
		t.Fatalf("expected chat_only, got %+v", run)
	}
	toolRuns, _ := e.board.ListAgentToolRuns(sess.ID, 100)
	if len(toolRuns) != 0 {
		t.Fatalf("chat_only run must not execute tools: %+v", toolRuns)
	}
	_ = e.board.AppendAgentAudit(sess.ID, "test", "noop", "", "{}")
}

func TestResearchRepeatFailureBlockedUntilDecision(t *testing.T) {
	e := testEngine(t, func(c *Config) { c.MaxTurns = 20 })
	sess, err := e.CreateSessionWithRole("repeat failure", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	badWrite := map[string]any{"file_path": "../escape.txt", "content": "x"}
	msg := planMessage(t, []map[string]any{
		toolStep("Write", badWrite),
		toolStep("Write", badWrite),
		toolStep("Write", badWrite),
		// 4th identical failing call must be blocked before execution.
		toolStep("Write", badWrite),
		toolStep("Write", map[string]any{"file_path": "workspace/ok.txt", "content": "ok"}),
		toolStep("research_record", map[string]any{
			"entry": map[string]any{
				"kind": "decision", "summary": "environment re-checked, controlled retry",
				"evidence_ids": []string{"__PREVIOUS_EVIDENCE_ID__", "__LAST_EVIDENCE_ID__"},
			},
		}),
		// One controlled retry is allowed after the decision.
		toolStep("Write", badWrite),
		toolStep("Write", map[string]any{"file_path": "workspace/ok2.txt", "content": "ok2"}),
		toolStep("research_status", map[string]any{"status": "completed", "summary": "retry path verified", "evidence_ids": []string{"__LAST_EVIDENCE_ID__"}}),
	})
	_, runID := sendPlan(t, e, sess.ID, msg)
	run := waitRunEnded(t, e, runID, 15*time.Second)
	if run.Status != "completed" {
		events, _ := e.board.ListAgentEvents(sess.ID, 0, 2000)
		var tail []string
		for _, ev := range events {
			tail = append(tail, ev.Type+":"+researchClip(ev.PayloadJSON, 200))
		}
		t.Fatalf("run: %+v\nevents:\n%s", run, strings.Join(tail, "\n"))
	}
	runs, _ := e.board.ListAgentToolRuns(sess.ID, 200)
	// Tool run rows created in the same second tie-break by random id, so key the
	// scripted step off the fake tool_use_id suffix ("fake-plan-<n>-<step>").
	attemptByStep := map[string]string{}
	decisionOK := false
	for _, tr := range runs {
		if tr.ToolName == "Write" && strings.Contains(tr.InputJSON, "escape.txt") {
			parts := strings.Split(tr.ToolUseID, "-")
			attemptByStep[parts[len(parts)-1]] = tr.Status + ":" + tr.Policy
		}
		if tr.ToolName == "research_record" && tr.Status == "completed" && strings.Contains(tr.Output, "entry_id") {
			decisionOK = true
		}
	}
	// Steps 1-3 fail normally, step 4 is denied by repeat-failure policy, and the
	// controlled retry at step 8 executes and fails normally (4 failed + 1 denied).
	if len(attemptByStep) != 5 {
		t.Fatalf("expected 5 failing Write attempts (3 + denied + controlled retry), got %v", attemptByStep)
	}
	if attemptByStep["4"] != "denied:deny_repeat_failure" {
		t.Fatalf("4th attempt not blocked: %v", attemptByStep)
	}
	if strings.HasPrefix(attemptByStep["8"], "denied:") {
		t.Fatalf("controlled retry still blocked: %v", attemptByStep)
	}
	if !decisionOK {
		t.Fatal("decision record did not complete")
	}
}
