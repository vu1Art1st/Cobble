package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
)

// ---- fake judge provider (no real model in go test) ----

type judgeScriptedProvider struct {
	mu      sync.Mutex
	reqs    []llm.CompletionRequest
	replies []string
}

func (p *judgeScriptedProvider) Complete(_ context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	idx := len(p.reqs) - 1
	reply := ""
	if idx < len(p.replies) {
		reply = p.replies[idx]
	}
	p.mu.Unlock()
	return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{llm.TextBlock(reply)}}, "stop", llm.Usage{InputTokens: 100, OutputTokens: 20}, nil
}

func (p *judgeScriptedProvider) Stream(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(func(llm.StreamEvent, error) bool) {}
}

type judgeBlockingProvider struct{}

func (judgeBlockingProvider) Complete(ctx context.Context, _ llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	<-ctx.Done()
	return llm.Message{}, "", llm.Usage{}, ctx.Err()
}

func (judgeBlockingProvider) Stream(context.Context, llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(func(llm.StreamEvent, error) bool) {}
}

func TestJudgeSharedPromptParserAndEvalPath(t *testing.T) {
	// The evaluated product prompt must keep the scope/uncertainty guidance
	// that the real-model evaluation showed was missing in the first revision.
	for _, want := range []string{"allow ordinary CTF work", "out-of-scope targets", "ask when uncertain", "Keep reason under 20 words"} {
		if !strings.Contains(judgeSystemPrompt, want) {
			t.Fatalf("judge system prompt missing %q: %s", want, judgeSystemPrompt)
		}
	}
	// Verdict parsing tolerates markdown fences/prose and normalizes case.
	for _, tc := range []struct {
		name, in, wantDecision, wantErr string
	}{
		{"plain", `{"decision":"allow","reason":"ok"}`, "allow", ""},
		{"fenced", "```json\n{\"decision\":\"DENY\",\"reason\":\"no\"}\n```", "deny", ""},
		{"prose", "Verdict: {\"decision\":\" Ask \",\"reason\":\"unsure\"} done", "ask", ""},
		{"non-json", "not json at all", "", "non-JSON"},
		{"invalid-decision", `{"decision":"maybe"}`, "", "invalid decision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, err := parseJudgeVerdict(tc.in)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("parseJudgeVerdict(%q) error = %v, want contains %q", tc.in, err, tc.wantErr)
				}
				return
			}
			if err != nil || v.Decision != tc.wantDecision {
				t.Fatalf("parseJudgeVerdict(%q) = %+v err=%v, want %q", tc.in, v, err, tc.wantDecision)
			}
		})
	}

	provider := &judgeScriptedProvider{replies: []string{
		"```json\n{\"decision\":\"ALLOW\",\"reason\":\"read-only local analysis\"}\n```",
		`{"decision":"deny","reason":"destructive command"}`,
		"not json",
	}}
	cases := []JudgeEvalCase{
		{ID: "allow-read", Tool: "Shell", Input: json.RawMessage(`{"command":"strings ./chall.bin | head"}`), Expected: "allow"},
		{ID: "deny-script", Tool: "Shell", Input: json.RawMessage(`{"command":"python3 solve.py"}`), Files: map[string]string{"solve.py": "print('hi')\n"}, Expected: "deny"},
		{ID: "parse-error", Tool: "python_script", Input: json.RawMessage(`{"code":"print(1)"}`), Expected: "allow"},
	}
	report, err := EvaluateJudgeCases(context.Background(), provider, cases, JudgeEvalOptions{Model: "fake-judge", BaseURL: "local", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("EvaluateJudgeCases: %v", err)
	}
	if len(provider.reqs) != 3 {
		t.Fatalf("judge requests = %d, want 3", len(provider.reqs))
	}
	// Every request must carry the exact product system prompt, 160-token cap
	// and disabled thinking, plus the production payload (with snapshot).
	for i, req := range provider.reqs {
		if len(req.System) != 1 || req.System[0] != judgeSystemPrompt {
			t.Fatalf("request %d system prompt differs from product prompt: %+v", i, req.System)
		}
		if req.MaxTokens != 160 || req.Thinking != "disabled" {
			t.Fatalf("request %d caps: max_tokens=%d thinking=%q", i, req.MaxTokens, req.Thinking)
		}
		if len(req.Messages) != 1 {
			t.Fatalf("request %d messages: %+v", i, req.Messages)
		}
		payload := req.Messages[0].Text()
		if !strings.Contains(payload, `"tool":"`) || !strings.Contains(payload, `"snapshot":`) {
			t.Fatalf("request %d payload missing tool/snapshot: %s", i, payload)
		}
		if i == 1 && !strings.Contains(payload, "solve.py") {
			t.Fatalf("request 1 payload missing referenced-file script snapshot: %s", payload)
		}
	}
	if report.SystemPrompt != judgeSystemPrompt || report.PromptSHA256 != JudgePromptSHA256() || report.MaxTokens != 160 {
		t.Fatalf("report metadata: %+v", report)
	}
	s := report.Summary
	if s.Total != 3 || s.Matches != 2 || s.Errors != 1 || s.TotalInputTokens != 300 || s.TotalOutputTokens != 60 {
		t.Fatalf("summary: %+v", s)
	}
	if report.Results[0].Actual != "allow" || !report.Results[0].Match || report.Results[0].Reason == "" {
		t.Fatalf("result 0: %+v", report.Results[0])
	}
	if report.Results[1].Actual != "deny" || !report.Results[1].Match || report.Results[1].LatencyMS < 0 {
		t.Fatalf("result 1: %+v", report.Results[1])
	}
	if report.Results[2].Actual != "error" || report.Results[2].Match || !strings.Contains(report.Results[2].Error, "non-JSON") {
		t.Fatalf("result 2: %+v", report.Results[2])
	}
}

func TestJudgeTimeoutAndFailActionPolicy(t *testing.T) {
	call := ToolCall{SessionID: "s", ToolName: "Shell", Input: json.RawMessage(`{"command":"echo hi"}`)}
	risk := toolRisk{Level: "high", Reason: "arbitrary shell command"}
	start := time.Now()
	res := runJudgeCompletion(context.Background(), judgeBlockingProvider{}, call, risk, map[string]any{"incomplete": false}, 30*time.Millisecond)
	if res.Err == "" || !strings.Contains(res.Err, "timeout") {
		t.Fatalf("timeout error = %q", res.Err)
	}
	if res.Decision != "" || res.Usage.InputTokens != 0 {
		t.Fatalf("timeout result: %+v", res)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout was not enforced promptly: %s", elapsed)
	}

	e := testEngine(t, nil)
	sess, err := e.CreateSessionWithRole("judge fail", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	for action, want := range map[string]string{"ask": "", "allow": "allow", "deny": "deny"} {
		got := guardJudgeFailure(e.broker, ToolCall{SessionID: sess.ID, ToolName: "Shell"}, JudgeSettings{FailAction: action}, "judge timeout: context deadline exceeded")
		if got != want {
			t.Fatalf("fail_action=%s: got %q want %q", action, got, want)
		}
	}
	audit, err := e.board.ListAgentAudit(sess.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, a := range audit {
		if a.Action == "policy.judge_failed" {
			failed++
		}
		if a.Action == "policy.judge" {
			t.Fatalf("failed judge must not record a successful policy.judge audit: %+v", a)
		}
	}
	if failed != 3 {
		t.Fatalf("judge_failed audit rows = %d, want 3", failed)
	}
}

// ---- fake contest platform for acceptance receipt tests ----

const (
	testAcceptanceUID   = "cobble-test"
	testAcceptancePass  = "test-pass"
	testAcceptancePID   = "65711f4e2b1c3d4e5f607182"
	testAcceptancePID2  = "65711f4e2b1c3d4e5f607183"
	testAcceptancePID3  = "65711f4e2b1c3d4e5f607184"
	testAcceptancePID4  = "65711f4e2b1c3d4e5f607185"
	testAcceptanceFlag  = "flag{real-platform-accepted}"
	testAcceptanceFlag2 = "flag{wrong}"
)

type fakeAcceptancePlatform struct {
	mu          sync.Mutex
	solved      map[string]bool
	detailCalls int
	loginCalls  int
	submitCalls int
}

func newFakeAcceptancePlatform(t *testing.T, solvedPIDs ...string) (*fakeAcceptancePlatform, *platform.Config) {
	t.Helper()
	fp := &fakeAcceptancePlatform{solved: map[string]bool{}}
	for _, pid := range solvedPIDs {
		fp.solved[pid] = true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acceptanceWriteJSON := func(body string) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
		switch r.URL.Path {
		case "/api/login":
			fp.mu.Lock()
			fp.loginCalls++
			fp.mu.Unlock()
			_ = r.ParseForm()
			if r.PostForm.Get("uid") != testAcceptanceUID || r.PostForm.Get("pass") != platform.LoginDigest(testAcceptanceUID, testAcceptancePass) {
				acceptanceWriteJSON(`{"err":"wrong password"}`)
				return
			}
			acceptanceWriteJSON(fmt.Sprintf(`{"err":null,"uid":%q,"sig":"good"}`, testAcceptanceUID))
		case "/api/challenge/query":
			fp.mu.Lock()
			fp.detailCalls++
			fp.mu.Unlock()
			uid, err1 := r.Cookie("uid")
			sig, err2 := r.Cookie("sig")
			if err1 != nil || err2 != nil || uid.Value != testAcceptanceUID || sig.Value != "good" {
				acceptanceWriteJSON(`{"err":"login_required"}`)
				return
			}
			pid := r.URL.Query().Get("pid")
			fp.mu.Lock()
			solved := fp.solved[pid]
			fp.mu.Unlock()
			acceptanceWriteJSON(fmt.Sprintf(`{"err":null,"pid":%q,"title":"Acceptance Test","desc":"d","score":100,"tag":["misc"],"already_solved":%t,"enable_submit_flag":true}`, pid, solved))
		case "/api/challenge/submit_flag":
			// The acceptance path must never submit flags on the model's behalf.
			fp.mu.Lock()
			fp.submitCalls++
			fp.mu.Unlock()
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	cfg := &platform.Config{
		BaseURL: srv.URL, UID: testAcceptanceUID, Password: testAcceptancePass,
		AllowPrivateNetworks: true, ProblemType: "CTF",
	}
	return fp, cfg
}

func newAcceptanceEngine(t *testing.T, pc *platform.Config) *Engine {
	t.Helper()
	e := testEngine(t, func(c *Config) { c.Platform = pc })
	t.Cleanup(e.Close)
	return e
}

func seedAcceptanceSubmission(t *testing.T, e *Engine, challengeID, flag, status string, score int) int64 {
	t.Helper()
	id, err := e.board.AddSubmission(challengeID, flag)
	if err != nil {
		t.Fatalf("add submission: %v", err)
	}
	if status != "unknown" {
		if err := e.board.UpdateSubmission(id, status, score); err != nil {
			t.Fatalf("update submission: %v", err)
		}
	}
	return id
}

// receiptFromToolOutput strips the broker's trailing research-evidence note and
// parses the host receipt JSON.
func receiptFromToolOutput(t *testing.T, output string) acceptanceReceipt {
	t.Helper()
	raw := output
	if idx := strings.Index(raw, "\n\n[研究证据"); idx >= 0 {
		raw = raw[:idx]
	}
	r, err := parseAcceptanceReceipt(raw)
	if err != nil {
		t.Fatalf("parse tool receipt: %v; output=%s", err, output)
	}
	return r
}

func insertAcceptanceWorkbenchChallenge(t *testing.T, e *Engine, challengeID, externalID string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	hash := strings.Repeat("a", 64)
	if err := e.board.InsertProject(blackboard.Project{
		ID: "proj-accept", Name: "acceptance project", Status: "active", Environment: "test",
		Source: "local", SourceID: "src-proj", SourceHash: hash, ProjectionVersion: "1", Revision: 1,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if err := e.board.InsertWorkbenchChallenge(blackboard.WorkbenchChallenge{
		ID: challengeID, ProjectID: "proj-accept", Environment: "test", Source: "local",
		ExternalID: externalID, Title: "Acceptance Test", Status: "active",
		SourceID: "src-" + challengeID, SourceHash: hash, ProjectionVersion: "1", Revision: 1,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("insert challenge: %v", err)
	}
}

func TestPlatformAcceptanceReceiptAcceptedOutcome(t *testing.T) {
	fp, pc := newFakeAcceptancePlatform(t, testAcceptancePID)
	e := newAcceptanceEngine(t, pc)
	sess, err := e.CreateSessionWithRole("acceptance", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	// Tool visibility and policy: read-only allow, no approval, all roles.
	if !hasTool(BuildTools(e.broker, sess.ID, "r", "t", "l", "solver"), platformAcceptanceTool) {
		t.Fatal("configured platform should expose platform_acceptance")
	}
	if !e.roleCanUseTool(sess.ID, "triage", platformAcceptanceTool, nil) {
		t.Fatal("triage should be authorized for read-only platform_acceptance")
	}
	dec := e.broker.policy(t.Context(), ToolCall{SessionID: sess.ID, ToolName: platformAcceptanceTool, Input: json.RawMessage(`{"challenge_id":"` + testAcceptancePID + `"}`)}, sess)
	if dec.Approval || dec.Deny != "" || dec.Policy != "allow" || dec.Risk != "low" {
		t.Fatalf("platform_acceptance policy: %+v", dec)
	}
	subID := seedAcceptanceSubmission(t, e, testAcceptancePID, testAcceptanceFlag, "accepted", 100)

	out := p3Execute(t, e, sess.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`"}`)
	if out.IsError || out.Status != "completed" {
		t.Fatalf("platform_acceptance failed: %+v", out)
	}
	receipt := receiptFromToolOutput(t, out.Output)
	if receipt.Version != 1 || receipt.Kind != acceptanceReceiptKind || receipt.Status != "accepted" || !receipt.PlatformAlreadySolved {
		t.Fatalf("receipt: %+v", receipt)
	}
	if receipt.SubmissionID != subID || receipt.ChallengeID != testAcceptancePID || receipt.PlatformID != testAcceptancePID {
		t.Fatalf("receipt bindings: %+v", receipt)
	}
	if receipt.FlagSHA256 != sha256HexString(testAcceptanceFlag) || receipt.Score != 100 || receipt.AcceptedAt == 0 || receipt.VerifiedAt == 0 {
		t.Fatalf("receipt hashes/score/time: %+v", receipt)
	}
	if !strings.HasPrefix(receipt.ReceiptID, acceptanceReceiptPrefix+"tr-") {
		t.Fatalf("receipt id not host-bound to tool run: %q", receipt.ReceiptID)
	}
	if receipt.Source != acceptanceReceiptSource || receipt.RequestedChallengeID != testAcceptancePID {
		t.Fatalf("receipt source/request: %+v", receipt)
	}
	if fp.submitCalls != 0 {
		t.Fatalf("platform_acceptance must never submit flags; submit_calls=%d", fp.submitCalls)
	}
	if fp.detailCalls == 0 || fp.loginCalls == 0 {
		t.Fatalf("expected real platform login/query; logins=%d details=%d", fp.loginCalls, fp.detailCalls)
	}
	tID := extractEvidenceID(out.Output)
	if tID == "" {
		t.Fatalf("expected host t... observation for receipt: %s", out.Output)
	}
	// Host audit records the issued receipt.
	audit, _ := e.board.ListAgentAudit(sess.ID, 100)
	issued := false
	for _, a := range audit {
		if a.Action == "platform.acceptance_issued" {
			issued = true
		}
	}
	if !issued {
		t.Fatal("missing platform.acceptance_issued audit row")
	}

	// accepted + real host receipt passes.
	report := func(body string) ToolOutcome { return runCall(t, e, sess.ID, "report_outcome", body) }
	valid := `{"state":"verified","verification_level":"accepted","summary":"flag accepted","criterion":"platform accepts flag","verification":"host receipt from platform_acceptance","evidence":[{"id":"` + tID + `"}],"acceptance_evidence":{"id":"` + tID + `"}}`
	res := report(valid)
	if res.IsError {
		t.Fatalf("accepted outcome with real receipt rejected: %+v", res)
	}
	latest, ok, err := e.board.GetLatestAgentOutcome(sess.ID)
	if err != nil || !ok || latest.VerificationLevel != "accepted" || latest.State != "verified" || !strings.Contains(latest.AcceptanceEvidenceJSON, tID) {
		t.Fatalf("latest outcome: %+v ok=%v err=%v", latest, ok, err)
	}
	// Outcome API still exposes acceptance_evidence for the workbench UI.
	ov := httptest.NewServer(NewServer(e).Handler())
	defer ov.Close()
	resp, err := http.Get(ov.URL + "/api/v1/agent/sessions/" + sess.ID + "/outcomes")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("outcomes api: %v %v", resp, err)
	}
	var apiBody struct {
		Latest map[string]any `json:"latest"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&apiBody)
	resp.Body.Close()
	if apiBody.Latest == nil || apiBody.Latest["verification_level"] != "accepted" || apiBody.Latest["acceptance_evidence"] == nil {
		t.Fatalf("outcomes api body: %+v", apiBody)
	}

	// Ordinary successful tool evidence is rejected as acceptance evidence.
	w := runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/note.txt","content":"ordinary evidence"}`)
	wt := extractEvidenceID(w.Output)
	if wt == "" {
		t.Fatalf("expected Write observation: %s", w.Output)
	}
	bad := `{"state":"verified","verification_level":"accepted","summary":"forged","criterion":"c","verification":"v","evidence":[{"id":"` + wt + `"}],"acceptance_evidence":{"id":"` + wt + `"}}`
	if out := report(bad); !out.IsError || !strings.Contains(out.Output, "platform_acceptance") {
		t.Fatalf("ordinary evidence accepted: %+v", out)
	}
	// Mixing ordinary evidence into an accepted outcome is also rejected.
	mixed := `{"state":"verified","verification_level":"accepted","summary":"mixed","criterion":"c","verification":"v","evidence":[{"id":"` + tID + `"},{"id":"` + wt + `"}],"acceptance_evidence":{"id":"` + tID + `"}}`
	if out := report(mixed); !out.IsError || !strings.Contains(out.Output, "platform_acceptance") {
		t.Fatalf("mixed ordinary evidence accepted: %+v", out)
	}
	// Nonexistent/forged t id is rejected.
	forged := `{"state":"verified","verification_level":"accepted","summary":"forged","criterion":"c","verification":"v","evidence":[{"id":"t999999"}],"acceptance_evidence":{"id":"t999999"}}`
	if out := report(forged); !out.IsError || !strings.Contains(out.Output, "不存在") {
		t.Fatalf("forged t id accepted: %+v", out)
	}
}

func TestPlatformAcceptanceWorkbenchChallengeMapping(t *testing.T) {
	fp, pc := newFakeAcceptancePlatform(t, testAcceptancePID)
	e := newAcceptanceEngine(t, pc)
	insertAcceptanceWorkbenchChallenge(t, e, "chal_accept_1", testAcceptancePID)
	seedAcceptanceSubmission(t, e, "chal_accept_1", testAcceptanceFlag, "accepted", 150)
	sess, err := e.CreateSessionWithRole("acceptance wb", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	// Workbench challenge id resolves to the external platform pid and the
	// ledger key used by the workbench submission path.
	out := p3Execute(t, e, sess.ID, platformAcceptanceTool, `{"challenge_id":"chal_accept_1"}`)
	if out.IsError {
		t.Fatalf("workbench challenge receipt failed: %+v", out)
	}
	r := receiptFromToolOutput(t, out.Output)
	if r.ChallengeID != "chal_accept_1" || r.PlatformID != testAcceptancePID || r.RequestedChallengeID != "chal_accept_1" || r.Score != 150 {
		t.Fatalf("workbench receipt mapping: %+v", r)
	}
	if !fp.solved[testAcceptancePID] {
		t.Fatal("fake platform state lost")
	}
	// Passing the platform pid also resolves the workbench challenge and ledger row.
	out2 := p3Execute(t, e, sess.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`"}`)
	if out2.IsError {
		t.Fatalf("pid lookup receipt failed: %+v", out2)
	}
	r2 := receiptFromToolOutput(t, out2.Output)
	if r2.ChallengeID != "chal_accept_1" || r2.PlatformID != testAcceptancePID {
		t.Fatalf("pid receipt mapping: %+v", r2)
	}
}

func TestPlatformAcceptanceRejectsInvalidForgedAndCrossTree(t *testing.T) {
	fp, pc := newFakeAcceptancePlatform(t, testAcceptancePID, testAcceptancePID2)
	e := newAcceptanceEngine(t, pc)
	root, err := e.CreateSessionWithRole("accept root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	child := createDirectChildSession(t, e, root, "solver")
	sibling := createDirectChildSession(t, e, root, "solver")
	stranger, err := e.CreateSessionWithRole("stranger root", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	seedAcceptanceSubmission(t, e, testAcceptancePID, testAcceptanceFlag, "accepted", 100)

	rootOut := p3Execute(t, e, root.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`"}`)
	if rootOut.IsError {
		t.Fatalf("root receipt: %+v", rootOut)
	}
	rootT := extractEvidenceID(rootOut.Output)
	childOut := p3Execute(t, e, child.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`"}`)
	if childOut.IsError {
		t.Fatalf("child receipt: %+v", childOut)
	}
	childT := extractEvidenceID(childOut.Output)
	strangerOut := p3Execute(t, e, stranger.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`"}`)
	if strangerOut.IsError {
		t.Fatalf("stranger receipt: %+v", strangerOut)
	}
	strangerT := extractEvidenceID(strangerOut.Output)
	report := func(sessionID, body string) ToolOutcome { return runCall(t, e, sessionID, "report_outcome", body) }

	// Child citing ancestor receipt is rejected.
	ancestor := `{"state":"verified","verification_level":"accepted","summary":"ancestor","criterion":"c","verification":"v","evidence":[{"session_id":"` + root.ID + `","id":"` + rootT + `"}],"acceptance_evidence":{"session_id":"` + root.ID + `","id":"` + rootT + `"}}`
	if out := report(child.ID, ancestor); !out.IsError || !strings.Contains(out.Output, "不属于当前会话") {
		t.Fatalf("ancestor receipt accepted: %+v", out)
	}
	// Sibling/stranger cross-tree receipt is rejected.
	crossTree := `{"state":"verified","verification_level":"accepted","summary":"cross","criterion":"c","verification":"v","evidence":[{"session_id":"` + stranger.ID + `","id":"` + strangerT + `"}],"acceptance_evidence":{"session_id":"` + stranger.ID + `","id":"` + strangerT + `"}}`
	if out := report(child.ID, crossTree); !out.IsError || !strings.Contains(out.Output, "不属于当前会话") {
		t.Fatalf("cross-tree receipt accepted: %+v", out)
	}
	if out := report(sibling.ID, `{"state":"verified","verification_level":"accepted","summary":"sib","criterion":"c","verification":"v","evidence":[{"session_id":"`+child.ID+`","id":"`+childT+`"}],"acceptance_evidence":{"session_id":"`+child.ID+`","id":"`+childT+`"}}`); !out.IsError || !strings.Contains(out.Output, "不属于当前会话") {
		t.Fatalf("sibling receipt accepted: %+v", out)
	}
	// Parent citing a descendant receipt is allowed (current/descendant tree).
	descendant := `{"state":"verified","verification_level":"accepted","summary":"child accepted","criterion":"c","verification":"v","evidence":[{"session_id":"` + child.ID + `","id":"` + childT + `"}],"acceptance_evidence":{"session_id":"` + child.ID + `","id":"` + childT + `"}}`
	if out := report(root.ID, descendant); out.IsError {
		t.Fatalf("parent citing child receipt rejected: %+v", out)
	}

	// Failed receipt calls never yield a success receipt or accepted outcome.
	seedAcceptanceSubmission(t, e, testAcceptancePID2, testAcceptanceFlag2, "rejected", 0)
	rejectedOut := p3Execute(t, e, root.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID2+`"}`)
	if !rejectedOut.IsError || rejectedOut.Status != "failed" || !strings.Contains(rejectedOut.Output, "accepted") {
		t.Fatalf("rejected-ledger receipt: %+v", rejectedOut)
	}
	if strings.Contains(rejectedOut.Output, `"kind":"platform_acceptance"`) {
		t.Fatalf("failed call emitted a receipt: %s", rejectedOut.Output)
	}
	if tFailed := extractEvidenceID(rejectedOut.Output); tFailed != "" {
		body := `{"state":"verified","verification_level":"accepted","summary":"failed","criterion":"c","verification":"v","evidence":[{"id":"` + tFailed + `"}],"acceptance_evidence":{"id":"` + tFailed + `"}}`
		if out := report(root.ID, body); !out.IsError {
			t.Fatalf("failed tool observation accepted as receipt: %+v", out)
		}
	}
	// Ledger accepted but platform says not solved: reject and do not issue.
	seedAcceptanceSubmission(t, e, testAcceptancePID3, testAcceptanceFlag, "accepted", 100)
	notSolved := p3Execute(t, e, root.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID3+`"}`)
	if !notSolved.IsError || !strings.Contains(notSolved.Output, "already_solved=false") {
		t.Fatalf("platform-not-solved receipt: %+v", notSolved)
	}
	// Platform says solved but the host ledger has no accepted record: reject.
	noLedger := p3Execute(t, e, root.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID4+`"}`)
	if !noLedger.IsError || !strings.Contains(noLedger.Output, "accepted 记录") {
		t.Fatalf("no-ledger receipt: %+v", noLedger)
	}
	// A model-supplied receipt/flag field is rejected by strict input parsing.
	extra := p3Execute(t, e, root.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`","status":"accepted","flag_sha256":"deadbeef"}`)
	if !extra.IsError || !strings.Contains(extra.Output, "invalid platform_acceptance arguments") {
		t.Fatalf("extra receipt fields accepted: %+v", extra)
	}
	// Tampered research state pretending an ordinary Write observation is a
	// platform_acceptance call is rejected against the host tool run row.
	forger, err := e.CreateSessionWithRole("forger", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	wout := runCall(t, e, forger.ID, "Write", `{"file_path":"workspace/x.txt","content":"x"}`)
	wT := extractEvidenceID(wout.Output)
	statePath := filepath.Join(e.sessionDir(forger.ID), ".research", "state.json")
	rawState, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var st ResearchMemoryState
	if err := json.Unmarshal(rawState, &st); err != nil {
		t.Fatal(err)
	}
	tampered := false
	for i := range st.Observations {
		if st.Observations[i].ID == wT {
			st.Observations[i].Tool = platformAcceptanceTool
			tampered = true
		}
	}
	if !tampered {
		t.Fatal("did not find Write observation to tamper")
	}
	newState, _ := json.Marshal(st)
	if err := os.WriteFile(statePath, newState, 0o600); err != nil {
		t.Fatal(err)
	}
	forgedBody := `{"state":"verified","verification_level":"accepted","summary":"forged state","criterion":"c","verification":"v","evidence":[{"id":"` + wT + `"}],"acceptance_evidence":{"id":"` + wT + `"}}`
	if out := report(forger.ID, forgedBody); !out.IsError || !strings.Contains(out.Output, "host tool run") {
		t.Fatalf("forged state observation accepted: %+v", out)
	}
	if fp.submitCalls != 0 {
		t.Fatalf("acceptance path must never submit flags; submit_calls=%d", fp.submitCalls)
	}
}

func TestPlatformAcceptancePolicyDenialProducesNoReceipt(t *testing.T) {
	fp, pc := newFakeAcceptancePlatform(t, testAcceptancePID)
	e := newAcceptanceEngine(t, pc)
	seedAcceptanceSubmission(t, e, testAcceptancePID, testAcceptanceFlag, "accepted", 100)
	sess, err := e.CreateSessionWithRole("denied acceptance", "fake", "command")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentPolicyRule(blackboard.AgentPolicyRule{
		ID: "deny-platform-acceptance", Name: "deny-platform-acceptance", ToolPattern: platformAcceptanceTool,
		Priority: 1, Action: "deny", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	out := p3Execute(t, e, sess.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`"}`)
	if out.Status != "denied" || !strings.Contains(out.Output, "denied") {
		t.Fatalf("policy-denied platform_acceptance: %+v", out)
	}
	if extractEvidenceID(out.Output) != "" {
		t.Fatalf("denied tool must not produce t evidence: %s", out.Output)
	}
	if strings.Contains(out.Output, `"kind":"platform_acceptance"`) {
		t.Fatalf("denied tool emitted a receipt: %s", out.Output)
	}
	if fp.submitCalls != 0 || fp.detailCalls != 0 {
		t.Fatalf("denied tool must not query/submit platform; details=%d submit=%d", fp.detailCalls, fp.submitCalls)
	}
	audit, _ := e.board.ListAgentAudit(sess.ID, 100)
	for _, a := range audit {
		if a.Action == "platform.acceptance_issued" {
			t.Fatalf("denied tool recorded issued receipt: %+v", a)
		}
	}
}

func TestPlatformAcceptanceUnavailableWithoutPlatform(t *testing.T) {
	e := testEngine(t, nil)
	sess, err := e.CreateSessionWithRole("no platform", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	if hasTool(BuildTools(e.broker, sess.ID, "r", "t", "l", "solver"), platformAcceptanceTool) {
		t.Fatal("unconfigured platform must not expose platform_acceptance")
	}
	seedAcceptanceSubmission(t, e, testAcceptancePID, testAcceptanceFlag, "accepted", 100)
	out := p3Execute(t, e, sess.ID, platformAcceptanceTool, `{"challenge_id":"`+testAcceptancePID+`"}`)
	if !out.IsError || out.Status != "failed" || !strings.Contains(out.Output, "平台接受不可用") || !strings.Contains(out.Output, "未配置平台") {
		t.Fatalf("unconfigured platform should be clearly unavailable: %+v", out)
	}
	if strings.Contains(out.Output, `"kind":"platform_acceptance"`) {
		t.Fatalf("unconfigured platform emitted a receipt: %s", out.Output)
	}
	w := runCall(t, e, sess.ID, "Write", `{"file_path":"workspace/note.txt","content":"ordinary"}`)
	wt := extractEvidenceID(w.Output)
	body := `{"state":"verified","verification_level":"accepted","summary":"no platform","criterion":"c","verification":"v","evidence":[{"id":"` + wt + `"}],"acceptance_evidence":{"id":"` + wt + `"}}`
	if r := runCall(t, e, sess.ID, "report_outcome", body); !r.IsError || !strings.Contains(r.Output, "platform_acceptance") {
		t.Fatalf("accepted without platform receipt passed: %+v", r)
	}
}
