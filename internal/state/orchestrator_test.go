package state

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/gateway"
	"cobble/internal/platform"
	"cobble/internal/skills"
	"cobble/internal/tools"
	"cobble/internal/worker"
)

// fakeModel returns a canned plan and counts calls.
type fakeModel struct {
	calls    int
	plan     string
	planFunc func(system, user string) string
	err      error
}

func (f *fakeModel) Chat(ctx context.Context, system, user string, maxTokens int) (string, gateway.Usage, error) {
	f.calls++
	if f.err != nil {
		return "", gateway.Usage{}, f.err
	}
	if f.planFunc != nil {
		return f.planFunc(system, user), gateway.Usage{TotalTokens: 100}, nil
	}
	return f.plan, gateway.Usage{TotalTokens: 100}, nil
}

type solvedPlatform struct{}

func (solvedPlatform) ListChallenges(context.Context) ([]platform.Problem, error) {
	return []platform.Problem{{PID: "65711f4e2b1c3d4e5f607182", Title: "solved", Score: 100, AlreadySolved: true}}, nil
}

func (solvedPlatform) ChallengeDetail(_ context.Context, _ string) (*platform.ChallengeDetail, error) {
	return &platform.ChallengeDetail{
		PID: "65711f4e2b1c3d4e5f607182", Title: "solved", Score: 100,
		EnableSubmitFlag: true, AlreadySolved: true,
	}, nil
}

func (solvedPlatform) DownloadAttachment(_ context.Context, _, _ string) (string, error) {
	return "", errors.New("unexpected download")
}

func (solvedPlatform) SubmitFlag(_ context.Context, _, _ string) (*platform.SubmitResult, error) {
	return nil, errors.New("unexpected submit")
}

type staleRoundPlatform struct {
	calls int
}

func (p *staleRoundPlatform) ListChallenges(context.Context) ([]platform.Problem, error) {
	p.calls++
	return []platform.Problem{{PID: "65711f4e2b1c3d4e5f607182", Title: "previous", Score: 100}}, nil
}

func (p *staleRoundPlatform) ChallengeDetail(context.Context, string) (*platform.ChallengeDetail, error) {
	return nil, errors.New("unexpected detail during wait")
}

func (p *staleRoundPlatform) DownloadAttachment(context.Context, string, string) (string, error) {
	return "", errors.New("unexpected download during wait")
}

func (p *staleRoundPlatform) SubmitFlag(context.Context, string, string) (*platform.SubmitResult, error) {
	return nil, errors.New("unexpected submit during wait")
}

type changingRoundPlatform struct {
	calls        int
	problems     []platform.Problem
	keepPrevious bool
}

func (p *changingRoundPlatform) ListChallenges(context.Context) ([]platform.Problem, error) {
	p.calls++
	if p.keepPrevious || p.calls <= 2 {
		return []platform.Problem{{PID: "65711f4e2b1c3d4e5f607182", Title: "previous", Score: 100}}, nil
	}
	return p.problems, nil
}

func (p *changingRoundPlatform) ChallengeDetail(context.Context, string) (*platform.ChallengeDetail, error) {
	return nil, errors.New("unexpected detail during wait")
}

func (p *changingRoundPlatform) DownloadAttachment(context.Context, string, string) (string, error) {
	return "", errors.New("unexpected download during wait")
}

func (p *changingRoundPlatform) SubmitFlag(context.Context, string, string) (*platform.SubmitResult, error) {
	return nil, errors.New("unexpected submit during wait")
}

type detailFailurePlatform struct{}

func (detailFailurePlatform) ListChallenges(context.Context) ([]platform.Problem, error) {
	return []platform.Problem{{PID: "65711f4e2b1c3d4e5f607182", Title: "detail failure", Score: 100}}, nil
}

func (detailFailurePlatform) ChallengeDetail(_ context.Context, _ string) (*platform.ChallengeDetail, error) {
	return nil, errors.New("detail unavailable")
}

func (detailFailurePlatform) DownloadAttachment(_ context.Context, _, _ string) (string, error) {
	return "", errors.New("unexpected download")
}

func (detailFailurePlatform) SubmitFlag(_ context.Context, _, _ string) (*platform.SubmitResult, error) {
	return nil, errors.New("unexpected submit")
}

type stagedChallengePlatform struct {
	calls      int
	emptyPolls int
	problems   []platform.Problem
}

func (p *stagedChallengePlatform) ListChallenges(context.Context) ([]platform.Problem, error) {
	p.calls++
	if p.calls <= p.emptyPolls {
		return nil, nil
	}
	return p.problems, nil
}

func (p *stagedChallengePlatform) ChallengeDetail(context.Context, string) (*platform.ChallengeDetail, error) {
	return nil, errors.New("unexpected detail")
}

func (p *stagedChallengePlatform) DownloadAttachment(context.Context, string, string) (string, error) {
	return "", errors.New("unexpected download")
}

func (p *stagedChallengePlatform) SubmitFlag(context.Context, string, string) (*platform.SubmitResult, error) {
	return nil, errors.New("unexpected submit")
}

const goodPlan = `{"reasoning":"triage all four","challenges":[
 {"pid":"65711f4e2b1c3d4e5f607182","verdict":"continue","new_intents":[
   {"direction":"explore","kind":"run_tool","payload":{"tool":"file","params":{}},"rationale":"identify binary"}]},
 {"pid":"65711f4e2b1c3d4e5f607183","verdict":"solved","candidate_flags":["flag{done}"]},
 {"pid":"65711f4e2b1c3d4e5f607184","verdict":"abandon","reason":"traffic too large for budget"},
 {"pid":"65711f4e2b1c3d4e5f607185","verdict":"continue","new_intents":[]}
]}`

func perChallengeGoodPlan(_ string, user string) string {
	switch {
	case strings.Contains(user, testChallenges[0].PID):
		return `{"reasoning":"triage binary","challenges":[{"pid":"65711f4e2b1c3d4e5f607182","verdict":"continue","new_intents":[{"direction":"explore","kind":"run_tool","payload":{"tool":"file","params":{}},"rationale":"identify binary"}]}]}`
	case strings.Contains(user, testChallenges[1].PID):
		return `{"reasoning":"crypto solved","challenges":[{"pid":"65711f4e2b1c3d4e5f607183","verdict":"solved","candidate_flags":["flag{done}"]}]}`
	case strings.Contains(user, testChallenges[2].PID):
		return `{"reasoning":"traffic too large","challenges":[{"pid":"65711f4e2b1c3d4e5f607184","verdict":"abandon","reason":"traffic too large for budget"}]}`
	case strings.Contains(user, testChallenges[3].PID):
		return `{"reasoning":"continue without action","challenges":[{"pid":"65711f4e2b1c3d4e5f607185","verdict":"continue","new_intents":[]}]}`
	default:
		return `{"reasoning":"unknown","challenges":[]}`
	}
}

var testChallenges = []ChallengeInput{
	{PID: "65711f4e2b1c3d4e5f607182", Title: "rev1", Type: "reverse", Score: 100, Tags: []string{"binary", "reverse"}},
	{PID: "65711f4e2b1c3d4e5f607183", Title: "crypto1", Type: "crypto", Score: 200, Tags: []string{"crypto"}},
	{PID: "65711f4e2b1c3d4e5f607184", Title: "pcap1", Type: "traffic", Score: 150, Tags: []string{"pcap"}},
	{PID: "65711f4e2b1c3d4e5f607185", Title: "log1", Type: "log", Score: 100, Tags: []string{"log"}},
}

func newTestOrchestrator(t *testing.T, budget *gateway.Budget, model ModelClient) *Orchestrator {
	t.Helper()
	b, err := blackboard.Open(filepath.Join(t.TempDir(), "bb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return &Orchestrator{
		Board:  b,
		Model:  model,
		Budget: budget,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// M2 acceptance: with the token budget set impossibly low, bootstrap abandons
// every challenge with a recorded reason and never calls the model.
func TestSystemPromptIncludesRunToolContractAndCatalog(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(1000), &fakeModel{})
	o.Tools = &tools.Manifest{Tools: []tools.Tool{{
		Name: "tshark", Category: "network", Tags: []string{"pcap"},
		InputSchema: json.RawMessage(`{"type":"object","required":["path","mode"]}`),
	}}}
	prompt := o.systemPrompt()
	if !strings.Contains(prompt, "Allowed new_intent kinds: run_tool") {
		t.Fatalf("prompt does not enforce run_tool: %s", prompt)
	}
	if !strings.Contains(prompt, "tshark") || !strings.Contains(prompt, "tshark") {
		t.Fatalf("prompt missing tool catalog: %s", prompt)
	}
}

func TestSystemPromptUsesToolMetadataInsteadOfGlobalHeavyPolicy(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(1000), &fakeModel{})
	o.Tools = &tools.Manifest{Tools: []tools.Tool{
		{Name: "objdump", Category: "binary", Tags: []string{"pe", "disassembly", "lightweight"}, InputSchema: json.RawMessage(`{"type":"object","required":["path","mode"]}`)},
		{Name: "ghidra", Category: "binary-fallback", Tags: []string{"fallback", "heavy"}, InputSchema: json.RawMessage(`{"type":"object","required":["path","functions"]}`)},
	}}
	prompt := o.systemPrompt()
	for _, notWant := range []string{
		"Prefer the lightest available action",
		"For heavy or fallback tools",
	} {
		if strings.Contains(prompt, notWant) {
			t.Fatalf("prompt still hardcodes strategy %q:\n%s", notWant, prompt)
		}
	}
	for _, want := range []string{
		"input_schema=",
		"objdump (binary)",
		"cost=heavy-fallback",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestSystemPromptStepwiseModeRequiresSingleAction(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(1000), &fakeModel{})
	o.StepwiseTools = true
	o.Tools = &tools.Manifest{Tools: []tools.Tool{{
		Name: "file", Category: "general",
		InputSchema: json.RawMessage(`{"type":"object","required":["path"],"properties":{"path":{"type":"string"}}}`),
	}}}
	prompt := o.systemPrompt()
	for _, want := range []string{
		"Stepwise mode",
		"at most 1 executable new_intent(s)",
		"returns the observation before the next decision",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("stepwise prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestHintsAndGraphContextAreInjectedIntoReasonPrompt(t *testing.T) {
	var system, user string
	pid := testChallenges[0].PID
	plan := `{"reasoning":"ok","challenges":[{"pid":"` + pid + `","verdict":"continue","new_intents":[]}]}`
	model := &fakeModel{planFunc: func(sys, usr string) string {
		system, user = sys, usr
		return plan
	}}
	o := newTestOrchestrator(t, gateway.NewBudget(100000), model)
	now := blackboard.WorkbenchNow()
	if err := o.Board.InsertProject(blackboard.Project{
		ID: "prj_prompt", Name: "Prompt", Status: "active", Environment: "production",
		Source: "local", SourceID: "src-prompt", SourceHash: strings.Repeat("a", 64),
		ProjectionVersion: "1", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := o.Board.InsertWorkbenchChallenge(blackboard.WorkbenchChallenge{
		ID: "chal_prompt", ProjectID: "prj_prompt", Environment: "production", Source: "local",
		ExternalID: pid, Title: "Prompt challenge", Description: "goal", Status: "active",
		SourceID: "src-chal-prompt", SourceHash: strings.Repeat("b", 64),
		ProjectionVersion: "1", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Board.AddHint("chal_prompt", "operator hint: inspect the footer", "operator"); err != nil {
		t.Fatal(err)
	}
	if err := o.Board.AddFact(pid, "graph-visible fact", "model", 0.9); err != nil {
		t.Fatal(err)
	}
	if err := o.Reason(context.Background(), testChallenges[0]); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(system, "## Hints") || !strings.Contains(system, "inspect the footer") {
		t.Fatalf("hint was not injected on the system side:\n%s", system)
	}
	if !strings.Contains(user, "## Graph") || !strings.Contains(user, "graph-visible fact") {
		t.Fatalf("graph summary was not injected on the user side:\n%s", user)
	}
}

func TestRecentObservationBlockIncludesLatestToolResult(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "p1"}); err != nil {
		t.Fatal(err)
	}
	id, err := o.Board.AddChallengeIntent("p1", "explore", "run_tool", `{"tool":"file","params":{"path":"x"}}`, "identify")
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := o.Board.ClaimPending()
	if err != nil {
		t.Fatal(err)
	}
	if !ok || claimed.ID != id {
		t.Fatalf("claim pending = %+v ok=%v, want id=%d", claimed, ok, id)
	}
	if err := o.Board.FinishIntent(id, `{"tool":"file","status":"ok","summary":["flag{obs}"]}`); err != nil {
		t.Fatal(err)
	}
	block := o.recentObservationBlock("p1")
	for _, want := range []string{
		"## Recent tool observations",
		"intent#",
		"kind=run_tool status=done",
		"flag{obs}",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("observation block missing %q:\n%s", want, block)
		}
	}
}

func TestStepwisePlanDefersAdditionalIntents(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	o.StepwiseTools = true
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "p1"}); err != nil {
		t.Fatal(err)
	}
	plan, err := gateway.ParsePlan([]byte(`{"reasoning":"two steps","challenges":[{"pid":"p1","verdict":"continue","new_intents":[{"id":"a","kind":"run_tool","payload":{"tool":"file","params":{"path":"x"}}},{"id":"b","kind":"read_evidence","payload":{"query":"flag"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlanFor("p1", plan); err != nil {
		t.Fatal(err)
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 {
		t.Fatalf("stepwise mode queued %d intents, want 1: %+v", len(intents), intents)
	}
	facts, err := o.Board.ListFacts("p1", 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fact := range facts {
		if strings.Contains(fact.Content, "stepwise mode deferred 1 additional planned intent") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing stepwise deferral fact: %+v", facts)
	}
}

func TestStepwisePlanAllowsIndependentActionsWithinLimit(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	o.StepwiseTools = true
	o.StepwiseMaxActions = 2
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "p1"}); err != nil {
		t.Fatal(err)
	}
	plan, err := gateway.ParsePlan([]byte(`{"reasoning":"independent","challenges":[{"pid":"p1","verdict":"continue","new_intents":[{"id":"a","kind":"run_tool","payload":{"tool":"file","params":{"path":"x"}}},{"id":"b","kind":"read_evidence","payload":{"query":"flag"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlanFor("p1", plan); err != nil {
		t.Fatal(err)
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 2 {
		t.Fatalf("stepwise mode queued %d intents, want 2: %+v", len(intents), intents)
	}
	if prompt := o.systemPrompt(); !strings.Contains(prompt, "at most 2 executable new_intent(s)") {
		t.Fatalf("prompt does not expose stepwise limit:\n%s", prompt)
	}
}

func TestStepwisePlanSerializesDependentActions(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	o.StepwiseTools = true
	o.StepwiseMaxActions = 2
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "p1"}); err != nil {
		t.Fatal(err)
	}
	plan, err := gateway.ParsePlan([]byte(`{"reasoning":"dependent","challenges":[{"pid":"p1","verdict":"continue","new_intents":[{"id":"a","kind":"run_tool","payload":{"tool":"file","params":{"path":"x"}}},{"id":"b","depends_on":["a"],"kind":"read_evidence","payload":{"query":"flag"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlanFor("p1", plan); err != nil {
		t.Fatal(err)
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 {
		t.Fatalf("dependent stepwise plan queued %d intents, want 1: %+v", len(intents), intents)
	}
}

func TestStepwisePlanIgnoresUnknownDependencies(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	o.StepwiseTools = true
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "p1"}); err != nil {
		t.Fatal(err)
	}
	plan, err := gateway.ParsePlan([]byte(`{"reasoning":"cross-turn dependency label","challenges":[{"pid":"p1","verdict":"continue","new_intents":[{"id":"b","depends_on":["a-from-prior-turn"],"kind":"read_evidence","payload":{"query":"flag"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlanFor("p1", plan); err != nil {
		t.Fatal(err)
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 {
		t.Fatalf("stepwise unknown dependency queued %d intents, want 1: %+v", len(intents), intents)
	}
}

func TestBudgetBlockReportsChallengeUsage(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	o.Budget.SetChallengeLimit("p1", 1000)
	o.Budget.Commit("p1", gateway.Usage{TotalTokens: 345})
	block := o.budgetBlock("p1")
	for _, want := range []string{
		"## Runtime budget",
		"total tokens spent=345",
		"challenge tokens spent=345",
		"soft_limit=1000",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("budget block missing %q:\n%s", want, block)
		}
	}
}

func TestBootstrapHardBudgetDoesNotAbandon(t *testing.T) {
	model := &fakeModel{planFunc: perChallengeGoodPlan}
	budget := gateway.NewBudget(10)
	budget.SetTotalHardLimit(10)
	o := newTestOrchestrator(t, budget, model)

	err := o.Bootstrap(context.Background(), testChallenges)
	if !gateway.IsBudgetExhausted(err) {
		t.Fatalf("want budget exhaustion, got %v", err)
	}
	if model.calls != 0 {
		t.Fatalf("model must not be called when hard budget is exhausted, calls=%d", model.calls)
	}
	abandoned, err := o.Board.ListChallengesByStatus("abandoned")
	if err != nil {
		t.Fatal(err)
	}
	if len(abandoned) != 0 {
		t.Fatalf("hard budget must not abandon challenges: %+v", abandoned)
	}
}

func TestBootstrapCreatesIntentsAndVerdicts(t *testing.T) {
	model := &fakeModel{planFunc: perChallengeGoodPlan}
	o := newTestOrchestrator(t, gateway.NewBudget(100000), model)

	if err := o.Bootstrap(context.Background(), testChallenges); err != nil {
		t.Fatal(err)
	}
	if model.calls != len(testChallenges) {
		t.Fatalf("bootstrap must isolate one model call per challenge, got %d", model.calls)
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 || intents[0].ChallengeID != "65711f4e2b1c3d4e5f607182" || intents[0].Direction != "explore" {
		t.Fatalf("unexpected intents: %+v", intents)
	}
	solved, _ := o.Board.ListChallengesByStatus("solved")
	if len(solved) != 0 {
		t.Fatalf("model-only verdict must not mark solved: %+v", solved)
	}
	abandoned, _ := o.Board.ListChallengesByStatus("abandoned")
	if len(abandoned) != 1 {
		t.Fatalf("unexpected abandoned count: %+v", abandoned)
	}
	if abandoned[0].PID != "65711f4e2b1c3d4e5f607184" || !strings.Contains(abandoned[0].AbandonReason, "traffic too large") {
		t.Fatalf("unexpected abandoned challenge: %+v", abandoned[0])
	}
	active, _ := o.Board.ListChallengesByStatus("active")
	foundEmptyContinue := false
	for _, challenge := range active {
		if challenge.PID == "65711f4e2b1c3d4e5f607185" {
			foundEmptyContinue = true
		}
	}
	if !foundEmptyContinue {
		t.Fatalf("empty continue should remain active: %+v", active)
	}
	facts, _ := o.Board.ListFacts("65711f4e2b1c3d4e5f607183", 10)
	if len(facts) == 0 {
		t.Fatal("solved challenge must record candidate flag fact")
	}
}

func TestContinueCandidateIsPersistedWithoutIntent(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(10000), &fakeModel{})
	pid := "65711f4e2b1c3d4e5f607182"
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "fan", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	plan, err := gateway.ParsePlan([]byte(`{"reasoning":"full payload","challenges":[{"pid":"65711f4e2b1c3d4e5f607182","verdict":"continue","candidate_flags":["flag{4d0000000006010600000bb8}"],"new_intents":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlanFor(pid, plan); err != nil {
		t.Fatal(err)
	}
	facts, err := o.Board.ListFacts(pid, 20)
	if err != nil {
		t.Fatal(err)
	}
	foundCandidate := false
	for _, fact := range facts {
		if fact.Content == "candidate flag: flag{4d0000000006010600000bb8}" {
			foundCandidate = true
		}
		if strings.Contains(fact.Content, "continue without an executable intent") {
			t.Fatalf("candidate-only continue was misclassified as a lost plan: %s", fact.Content)
		}
	}
	if !foundCandidate {
		t.Fatalf("candidate fact missing: %+v", facts)
	}
	candidates, err := o.Board.ListFlagCandidates(pid, 10)
	if err != nil || len(candidates) != 1 || candidates[0].Flag != "flag{4d0000000006010600000bb8}" {
		t.Fatalf("candidate ledger missing: %+v err=%v", candidates, err)
	}
}

func TestBootstrapUsesIsolatedChallengePrompts(t *testing.T) {
	var mu sync.Mutex
	var prompts []string
	model := &fakeModel{planFunc: func(_ string, user string) string {
		mu.Lock()
		prompts = append(prompts, user)
		mu.Unlock()
		return perChallengeGoodPlan("", user)
	}}
	o := newTestOrchestrator(t, gateway.NewBudget(100000), model)

	if err := o.Bootstrap(context.Background(), testChallenges); err != nil {
		t.Fatal(err)
	}
	if len(prompts) != len(testChallenges) {
		t.Fatalf("prompts=%d want %d", len(prompts), len(testChallenges))
	}
	for i, prompt := range prompts {
		if strings.Count(prompt, "## Challenge ") != 1 {
			t.Fatalf("prompt %d must contain exactly one challenge: %s", i, prompt)
		}
		for _, ch := range testChallenges {
			if strings.Contains(prompt, ch.PID) {
				continue
			}
			if strings.Contains(prompt, "## Challenge ") && !strings.Contains(prompt, ch.PID) {
				// A prompt belongs to exactly one challenge; only verify that no
				// other challenge PID leaks once its own PID is identified.
				continue
			}
		}
		own := 0
		for _, ch := range testChallenges {
			if strings.Contains(prompt, ch.PID) {
				own++
			}
		}
		if own != 1 {
			t.Fatalf("prompt %d contains %d challenge pids: %s", i, own, prompt)
		}
	}
}

func TestReasonRespectsChallengeBudgetWithoutPrematureAbandon(t *testing.T) {
	model := &fakeModel{plan: goodPlan}
	budget := gateway.NewBudget(100000)
	budget.SetChallengeHardLimit("65711f4e2b1c3d4e5f607182", 50)
	budget.Commit("65711f4e2b1c3d4e5f607182", gateway.Usage{TotalTokens: 40})
	o := newTestOrchestrator(t, budget, model)

	err := o.Reason(context.Background(), testChallenges[0])
	if !gateway.IsBudgetExhausted(err) {
		t.Fatalf("want challenge budget exhaustion, got %v", err)
	}
	if model.calls != 0 {
		t.Fatalf("model must not be called past budget, calls=%d", model.calls)
	}
	abandoned, _ := o.Board.ListChallengesByStatus("abandoned")
	if len(abandoned) != 0 {
		t.Fatalf("budget exhaustion must defer to recovery instead of abandoning: %+v", abandoned)
	}
}

func TestRecoveryReasonAllowsGeneralPythonScript(t *testing.T) {
	plan := `{"reasoning":"switch to deterministic transform","challenges":[{"pid":"65711f4e2b1c3d4e5f607182","verdict":"continue","new_intents":[{"direction":"reason","kind":"run_tool","payload":{"tool":"python_script","params":{"code":"print(1)"}},"rationale":"transform existing evidence"}]}]}`
	model := &fakeModel{plan: plan}
	budget := gateway.NewBudget(100000)
	pid := "65711f4e2b1c3d4e5f607182"
	budget.SetChallengeHardLimit(pid, 50)
	budget.Commit(pid, gateway.Usage{TotalTokens: 40})
	budget.SetRecoveryLimit(pid, 5000)
	o := newTestOrchestrator(t, budget, model)

	if err := o.RecoveryReason(context.Background(), testChallenges[0], "normal budget exhausted"); err != nil {
		t.Fatal(err)
	}
	if model.calls != 1 {
		t.Fatalf("recovery model calls=%d want 1", model.calls)
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 || intents[0].ChallengeID != pid {
		t.Fatalf("recovery did not create a python_script intent: %+v", intents)
	}
	var payload struct {
		Tool string `json:"tool"`
	}
	if err := json.Unmarshal([]byte(intents[0].Payload), &payload); err != nil || payload.Tool != "python_script" {
		t.Fatalf("bad recovery intent payload: %s", intents[0].Payload)
	}
	abandoned, _ := o.Board.ListChallengesByStatus("abandoned")
	if len(abandoned) != 0 {
		t.Fatalf("successful recovery must not abandon: %+v", abandoned)
	}
}

func TestRoundClockPhases(t *testing.T) {
	c := &RoundClock{Start: time.Now(), Duration: 90 * time.Minute, WrapUpLead: 5 * time.Minute}
	if p := c.PhaseAt(time.Now()); p != PhaseRunning {
		t.Fatalf("phase=%s want running", p)
	}
	if p := c.PhaseAt(c.Start.Add(86 * time.Minute)); p != PhaseWrapUp {
		t.Fatalf("phase=%s want wrapup", p)
	}
	if p := c.PhaseAt(c.Start.Add(90 * time.Minute)); p != PhaseEnded {
		t.Fatalf("phase=%s want ended", p)
	}
	if r := c.Remaining(c.Start.Add(89 * time.Minute)); r != time.Minute {
		t.Fatalf("remaining=%s want 1m", r)
	}
}

func TestRoundClockUsesFixedDeadlineAcrossRestart(t *testing.T) {
	deadline := time.Now().Add(40 * time.Minute)
	c := NewRoundClockUntil(deadline, 90*time.Minute, 5*time.Minute)
	if !c.Deadline.Equal(deadline) {
		t.Fatalf("deadline=%s want %s", c.Deadline, deadline)
	}
	if got := c.Remaining(deadline.Add(-10 * time.Minute)); got != 10*time.Minute {
		t.Fatalf("remaining=%s want 10m", got)
	}
	if p := c.PhaseAt(deadline.Add(-4 * time.Minute)); p != PhaseWrapUp {
		t.Fatalf("phase=%s want wrapup", p)
	}
	if p := c.PhaseAt(deadline); p != PhaseEnded {
		t.Fatalf("phase=%s want ended", p)
	}
}

func TestSleepCtxReturnsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	if err := sleepCtx(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("cancel took too long: %s", elapsed)
	}
}

func TestChallengeBlockSelectsSkillsFromCanonicalType(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(1000), &fakeModel{})
	o.Skills = &skills.Manifest{
		Policy: skills.Policy{MaxCardsPerChallenge: 6, MaxInjectedSummaryBytes: 2048},
		Skills: []skills.Card{{ID: "binary-reverse", Title: "ELF/PE first-pass reverse", Tags: []string{"reverse", "binary"}, Priority: 90}},
	}
	block := o.challengeBlock(ChallengeInput{PID: "p1", Type: "reverse", Tags: []string{"\u9006\u5411\u5206\u6790"}, Summary: "crackme"})
	if !strings.Contains(block, "binary-reverse") {
		t.Fatalf("canonical type did not select skill card:\n%s", block)
	}
}

func TestChallengeBlockIncludesExplicitFlagFormat(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(1000), &fakeModel{})
	ch := ChallengeInput{PID: "p1", Title: "poa", Type: "misc", Summary: "solve it", FlagRules: "Use exactly this submission format: poa::xxxx"}
	if block := o.challengeBlock(ch); !strings.Contains(block, "Authoritative flag format\nUse exactly this submission format: poa::xxxx") {
		t.Fatalf("challenge block missing flag format: %s", block)
	}
}

func TestClassifyLabelsProducesPrimarySecondaryAndConfidence(t *testing.T) {
	labels := classifyLabels([]string{"web", "crypto"}, "SQL injection portal", "JWT and RSA clues")
	if labels.Primary != "web" {
		t.Fatalf("primary=%q want web", labels.Primary)
	}
	if len(labels.Secondary) == 0 || labels.Secondary[0] != "crypto" {
		t.Fatalf("secondary=%v want crypto first", labels.Secondary)
	}
	if labels.Confidence <= 0.5 || labels.Confidence > 0.95 {
		t.Fatalf("confidence=%f", labels.Confidence)
	}
	mobile := classifyLabels([]string{"android"}, "APK analysis", "mobile reversing")
	if mobile.Primary != "mobile" || mobile.Confidence <= 0.5 {
		t.Fatalf("mobile labels=%+v", mobile)
	}
	reverse := classifyLabels([]string{"\u9006\u5411\u5206\u6790"}, "ming", "")
	if reverse.Primary != "reverse" || reverse.Confidence <= 0.5 {
		t.Fatalf("Chinese reverse labels=%+v", reverse)
	}
	traffic := classifyLabels([]string{"\u6d41\u91cf\u5206\u6790"}, "\u6293\u5305", "")
	if traffic.Primary != "traffic" || traffic.Confidence <= 0.5 {
		t.Fatalf("Chinese traffic labels=%+v", traffic)
	}
}

func TestReasonMaxTokensAdaptsToEvidenceState(t *testing.T) {
	o := &Orchestrator{MaxOutputTokens: 131072, ReasonMaxOutputTokens: 65536}
	if got := o.reasonMaxTokensFor("p1", nil); got != 16384 {
		t.Fatalf("empty facts effort=%d want 16384", got)
	}
	oneCandidate := []blackboard.Fact{
		{Content: "candidate flag: flag{x}"},
		{Content: "candidate flag: flag{x}"},
	}
	if got := o.reasonMaxTokensFor("p1", oneCandidate); got != 32768 {
		t.Fatalf("duplicate candidate effort=%d want 32768", got)
	}
	twoCandidates := []blackboard.Fact{
		{Content: "candidate flag: flag{x}"},
		{Content: "candidate flag: flag{y}"},
	}
	if got := o.reasonMaxTokensFor("p1", twoCandidates); got != 65536 {
		t.Fatalf("conflicting candidates effort=%d want 65536", got)
	}
}

func TestDeepReasoningTriggerUsesDistinctCandidates(t *testing.T) {
	o := &Orchestrator{DeepReasoning: true}
	duplicate := []blackboard.Fact{{Content: "candidate flag: flag{x}"}, {Content: "candidate flag: flag{x}"}}
	if o.shouldDeepReason("p1", duplicate) {
		t.Fatal("duplicate candidate must not trigger deep reasoning")
	}
	distinct := []blackboard.Fact{{Content: "candidate flag: flag{x}"}, {Content: "candidate flag: flag{y}"}}
	if !o.shouldDeepReason("p1", distinct) {
		t.Fatal("distinct candidates should trigger deep reasoning")
	}
	withCheckpoint := append(distinct, blackboard.Fact{Content: "reasoning checkpoint: done", Source: "deep-reason"})
	if o.shouldDeepReason("p1", withCheckpoint) {
		t.Fatal("recent checkpoint should suppress repeated deep reasoning")
	}
}

func TestDeepReasonRunsAsSeparateCheckpointCall(t *testing.T) {
	model := &fakeModel{planFunc: func(system, _ string) string {
		if strings.Contains(system, "Deep analysis mode") {
			return `{"analysis":"verified hypothesis","evidence":["artifact-1"]}`
		}
		return `{"reasoning":"unexpected"}`
	}}
	o := newTestOrchestrator(t, gateway.NewBudget(100000), model)
	o.DeepReasoningMaxOutputTokens = 65536
	checkpoint, err := o.deepReason(context.Background(), "p1", "challenge and evidence", 131072)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(checkpoint, "verified hypothesis") || model.calls != 1 {
		t.Fatalf("checkpoint=%q calls=%d", checkpoint, model.calls)
	}
}

func TestContextLimitsFollowConfiguredModelWindow(t *testing.T) {
	o := &Orchestrator{ContextTokenLimit: 1048576, MaxOutputTokens: 131072}
	if got := o.promptTokenSoftLimit(); got < 900000 {
		t.Fatalf("prompt soft limit=%d, want large configured window", got)
	}
	if got := o.clipMaxTokensForPrompt("system", "user", 65536); got != 65536 {
		t.Fatalf("clipped output=%d, want 65536", got)
	}
	if got := o.contextFactsTokenLimit(); got != 262144 {
		t.Fatalf("facts limit=%d want 262144", got)
	}
	if got := o.challengeSummaryTokens(); got != 32768 {
		t.Fatalf("summary limit=%d want 32768", got)
	}
	if got := o.effectiveContextLimit("p1", nil); got != 131072 {
		t.Fatalf("base context tier=%d want 131072", got)
	}
	facts := make([]blackboard.Fact, 20)
	if got := o.effectiveContextLimit("p1", facts); got != 524288 {
		t.Fatalf("long evidence context tier=%d want 524288", got)
	}
	facts = []blackboard.Fact{{Content: "candidate flag: flag{x}"}, {Content: "candidate flag: flag{y}"}}
	if got := o.effectiveContextLimit("p1", facts); got != 1048576 {
		t.Fatalf("conflicting candidates context tier=%d want 1048576", got)
	}
}

func TestReasonConcurrencyScalesWithContextWindow(t *testing.T) {
	m := &Machine{Cfg: MachineConfig{ParallelReasons: 4}, Orch: &Orchestrator{ContextTokenLimit: 1048576}}
	if got := m.reasonConcurrencyLimit(); got != 2 {
		t.Fatalf("wide context concurrency=%d want 2", got)
	}
	m.Orch.ContextTokenLimit = 131072
	if got := m.reasonConcurrencyLimit(); got != 4 {
		t.Fatalf("narrow context concurrency=%d want 4", got)
	}
}

type fakeWorkerProcess struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeWorkerProcess) Run(_ context.Context, _ worker.Options, _ blackboard.Intent) worker.RunResult {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return worker.RunResult{Result: json.RawMessage(`{"tool":"file","status":"ok","exit_code":0,"stdout_bytes":2,"stderr_bytes":0,"max_rss_kb":1,"duration_ms":1,"summary":["ok"]}`)}
}

func (f *fakeWorkerProcess) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func TestExecuteAvailableRunsIndependentIntentsInParallel(t *testing.T) {
	board, err := blackboard.Open(filepath.Join(t.TempDir(), "parallel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer board.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := board.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file","params":{"path":"x"}}`, ""); err != nil {
			t.Fatal(err)
		}
	}
	manifest := &tools.Manifest{Tools: []tools.Tool{{
		Name: "file", Command: []string{"file"}, TimeoutS: 10, MaxMemoryMB: 50, MaxOutputBytes: 1024,
		InputSchema: json.RawMessage(`{"type":"object","required":["path"],"properties":{"path":{"type":"string"}}}`),
	}}}
	process := &fakeWorkerProcess{}
	executor := &worker.Executor{
		Opts:   worker.ExecutorOptions{Process: process, Tools: manifest, MaxAttempts: 1},
		Board:  board,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	machine := &Machine{Exec: executor, Cfg: MachineConfig{ParallelTools: 2}}
	executed, err := machine.executeAvailable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(executed) != 2 || process.count() != 2 {
		t.Fatalf("executed=%d process_calls=%d", len(executed), process.count())
	}
}

func TestAllSubmittableAccepted(t *testing.T) {
	b, err := blackboard.Open(filepath.Join(t.TempDir(), "bb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	m := &Machine{Board: b}

	details := map[string]*platform.ChallengeDetail{
		"p1": {PID: "p1", EnableSubmitFlag: true},
		"p2": {PID: "p2", EnableSubmitFlag: true},
	}
	for _, pid := range []string{"p1", "p2"} {
		if err := b.UpsertChallenge(blackboard.Challenge{PID: pid, Title: pid}); err != nil {
			t.Fatal(err)
		}
	}

	if done, err := m.allSubmittableAccepted(details); err != nil || done {
		t.Fatalf("pending challenge reported done: done=%v err=%v", done, err)
	}
	if _, err := b.AddSubmission("p1", "poa::one"); err != nil {
		t.Fatal(err)
	}
	if err := b.UpdateSubmission(1, "accepted", 100); err != nil {
		t.Fatal(err)
	}
	if done, err := m.allSubmittableAccepted(details); err != nil || done {
		t.Fatalf("one accepted/one pending reported done: done=%v err=%v", done, err)
	}
	if _, err := b.AddSubmission("p2", "poa::two"); err != nil {
		t.Fatal(err)
	}
	if err := b.UpdateSubmission(2, "accepted", 100); err != nil {
		t.Fatal(err)
	}
	if done, err := m.allSubmittableAccepted(details); err != nil || !done {
		t.Fatalf("all accepted not detected: done=%v err=%v", done, err)
	}

	empty := map[string]*platform.ChallengeDetail{"p3": {PID: "p3"}}
	if done, err := m.allSubmittableAccepted(empty); err != nil || done {
		t.Fatalf("non-submittable challenge triggered early stop: done=%v err=%v", done, err)
	}
}

func TestFetchRoundRestoresPlatformSolvedState(t *testing.T) {
	b, err := blackboard.Open(filepath.Join(t.TempDir(), "bb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	m := &Machine{Platform: solvedPlatform{}, Board: b, Cfg: MachineConfig{Workdir: t.TempDir()}}

	inputs, details, err := m.fetchRound(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pid := "65711f4e2b1c3d4e5f607182"
	if !inputs[pid].AlreadySolved || !details[pid].AlreadySolved {
		t.Fatalf("already_solved was not propagated: input=%+v detail=%+v", inputs[pid], details[pid])
	}
	accepted, err := b.HasAcceptedSubmission(pid)
	if err != nil || !accepted {
		t.Fatalf("accepted ledger not restored: accepted=%v err=%v", accepted, err)
	}
	solved, err := b.ListChallengesByStatus("solved")
	if err != nil || len(solved) != 1 || solved[0].PID != pid {
		t.Fatalf("solved challenge not restored: solved=%+v err=%v", solved, err)
	}
	if done, err := m.allSubmittableAccepted(details); err != nil || !done {
		t.Fatalf("restored solved round not terminal: done=%v err=%v", done, err)
	}
	if !m.lastFetchStats.complete() {
		t.Fatalf("complete fetch not recorded: %+v", m.lastFetchStats)
	}
}

func TestFetchRoundPersistsDetailFailure(t *testing.T) {
	b, err := blackboard.Open(filepath.Join(t.TempDir(), "bb.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	m := &Machine{
		Platform: detailFailurePlatform{}, Board: b,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Cfg:    MachineConfig{Workdir: t.TempDir()},
	}

	inputs, details, err := m.fetchRound(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pid := "65711f4e2b1c3d4e5f607182"
	if len(inputs) != 0 || len(details) != 0 {
		t.Fatalf("failed detail leaked into active inputs: inputs=%d details=%d", len(inputs), len(details))
	}
	failed, err := b.ListChallengesByStatus("detail_failed")
	if err != nil || len(failed) != 1 || failed[0].PID != pid || failed[0].AbandonReason != "detail unavailable" {
		t.Fatalf("detail failure not persisted: failed=%+v err=%v", failed, err)
	}
	if m.lastFetchStats.complete() {
		t.Fatalf("failed detail marked fetch complete: %+v", m.lastFetchStats)
	}
}

func TestWaitForInitialChallengesWaitsForChangedRound(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	platformClient := &changingRoundPlatform{problems: []platform.Problem{{PID: "65711f4e2b1c3d4e5f607183", Title: "current", Score: 100}}}
	platformClient.keepPrevious = true
	m := &Machine{
		Platform: platformClient,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Cfg: MachineConfig{
			RoundDuration:         10 * time.Minute,
			ChallengePollInterval: time.Millisecond,
			ChallengeConfirmPolls: 2,
			ChallengeWaitTimeout:  time.Hour,
			ChallengeArmPolicy:    "on_change",
		},
	}
	armed, err := m.waitForInitialChallenges(ctx)
	if armed {
		t.Fatal("unchanged debug-period list armed the round")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait error = %v", err)
	}
	if platformClient.calls < 3 {
		t.Fatalf("did not continue polling after baseline: calls=%d", platformClient.calls)
	}
}

func TestChallengeDiscoveryStopsAfterTwoCompleteFourChallengePolls(t *testing.T) {
	m := &Machine{Cfg: MachineConfig{ExpectedChallenges: 4, ChallengeConfirmPolls: 2}}
	complete := roundFetchStats{listed: 4, detailed: 4}
	m.observeChallengeFetch(complete, true)
	if m.challengeConfirms != 1 || m.challengeDiscoveryComplete() {
		t.Fatalf("first complete poll confirms=%d complete=%v", m.challengeConfirms, m.challengeDiscoveryComplete())
	}
	m.observeChallengeFetch(roundFetchStats{listed: 4, detailed: 3, detailFailures: 1}, true)
	if m.challengeConfirms != 0 || m.challengeDiscoveryComplete() {
		t.Fatalf("incomplete poll did not reset confirmation: confirms=%d complete=%v", m.challengeConfirms, m.challengeDiscoveryComplete())
	}
	m.observeChallengeFetch(complete, true)
	m.observeChallengeFetch(complete, true)
	if m.challengeConfirms != 2 || !m.challengeDiscoveryComplete() {
		t.Fatalf("second complete poll did not stop refresh: confirms=%d complete=%v", m.challengeConfirms, m.challengeDiscoveryComplete())
	}
}

func TestBootstrapKeepsFailureRetryable(t *testing.T) {
	model := &fakeModel{err: errors.New("model unavailable")}
	o := newTestOrchestrator(t, gateway.NewBudget(1000), model)
	if err := o.Bootstrap(context.Background(), testChallenges[:1]); err == nil {
		t.Fatal("bootstrap model error was swallowed")
	}
	active, err := o.Board.ListChallengesByStatus("active")
	if err != nil || len(active) != 1 || active[0].PID != testChallenges[0].PID {
		t.Fatalf("bootstrap failure should remain retryable: active=%+v err=%v", active, err)
	}
	facts, err := o.Board.ListFacts(testChallenges[0].PID, 10)
	if err != nil || len(facts) != 1 || !strings.Contains(facts[0].Content, "model unavailable") {
		t.Fatalf("bootstrap failure fact not persisted: facts=%+v err=%v", facts, err)
	}
}

func TestReasonParallelPrefersHigherScore(t *testing.T) {
	var order []string
	model := &fakeModel{planFunc: func(system, user string) string {
		for _, input := range testChallenges[:2] {
			if strings.Contains(user, input.Title) {
				order = append(order, input.PID)
				return `{"reasoning":"continue","challenges":[{"pid":"` + input.PID + `","verdict":"continue","new_intents":[]}]}`
			}
		}
		return `{"reasoning":"none","challenges":[]}`
	}}
	o := newTestOrchestrator(t, gateway.NewBudget(1000), model)
	low := testChallenges[0]
	high := testChallenges[1]
	high.Score = low.Score + 100
	for _, input := range []ChallengeInput{low, high} {
		if err := o.Board.UpsertChallenge(challengeRecord(input)); err != nil {
			t.Fatal(err)
		}
	}
	inputs := map[string]ChallengeInput{low.PID: low, high.PID: high}
	details := map[string]*platform.ChallengeDetail{
		low.PID:  {PID: low.PID, EnableSubmitFlag: true},
		high.PID: {PID: high.PID, EnableSubmitFlag: true},
	}
	m := &Machine{
		Board: o.Board, Orch: o,
		Cfg: MachineConfig{ParallelReasons: 1, MaxReasonPerRound: 2},
	}
	reasons := 0
	if _, err := m.reasonParallel(context.Background(), inputs, details, &reasons, map[string]int{}, ""); err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != high.PID || order[1] != low.PID {
		t.Fatalf("reason order=%v; want high score first", order)
	}
}

func TestParseRepairReservesBudget(t *testing.T) {
	budget := gateway.NewBudget(100)
	budget.SetTotalHardLimit(100)
	budget.Commit("65711f4e2b1c3d4e5f607182", gateway.Usage{TotalTokens: 95})
	o := &Orchestrator{Budget: budget}

	_, err := o.parsePlanWithRetry(context.Background(), "65711f4e2b1c3d4e5f607182", "reason", "system", "user", "not-json", 10)
	if !gateway.IsBudgetExhausted(err) {
		t.Fatalf("parse repair bypassed hard budget: %v", err)
	}
}

func TestSubmissionOutcomeUsesPlatformAuthority(t *testing.T) {
	status, score, err := submissionOutcome(&platform.SubmitResult{Score: 0}, nil)
	if err != nil || status != "accepted" || score != 0 {
		t.Fatalf("zero-score accept: status=%q score=%d err=%v", status, score, err)
	}
	status, _, err = submissionOutcome(nil, &platform.APIError{ErrCode: "wrong_flag"})
	if err != nil || status != "rejected" {
		t.Fatalf("wrong flag: status=%q err=%v", status, err)
	}
	status, _, err = submissionOutcome(nil, &platform.APIError{ErrCode: "already_solved"})
	if err != nil || status != "accepted" {
		t.Fatalf("already solved: status=%q err=%v", status, err)
	}
	status, _, err = submissionOutcome(nil, &platform.APIError{ErrCode: "disable"})
	if err == nil || status != "error" {
		t.Fatalf("api error: status=%q err=%v", status, err)
	}
	status, _, err = submissionOutcome(nil, context.DeadlineExceeded)
	if err == nil || status != "unknown" {
		t.Fatalf("transport error: status=%q err=%v", status, err)
	}
}

func TestHasPendingIntents(t *testing.T) {
	b, err := blackboard.Open(filepath.Join(t.TempDir(), "bb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })

	if pending, err := b.HasPendingIntents(); err != nil || pending {
		t.Fatalf("empty board reported pending: pending=%v err=%v", pending, err)
	}
	if _, err := b.AddChallengeIntent("p1", "explore", "run_tool", `{"tool":"file"}`, ""); err != nil {
		t.Fatal(err)
	}
	if pending, err := b.HasPendingIntents(); err != nil || !pending {
		t.Fatalf("pending intent not detected: pending=%v err=%v", pending, err)
	}
}

func TestTryIdleReasonCreatesIntentForActiveChallenge(t *testing.T) {
	model := &fakeModel{planFunc: perChallengeGoodPlan}
	o := newTestOrchestrator(t, gateway.NewBudget(100000), model)
	pid := testChallenges[0].PID
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "rev1", Type: "reverse"}); err != nil {
		t.Fatal(err)
	}
	reasons := 0
	m := &Machine{
		Board: o.Board, Orch: o,
		Cfg:    MachineConfig{MaxReasonPerRound: 4, MaxIdleReasonRetries: 2, ParallelReasons: 1},
		Logger: o.Logger,
	}
	details := map[string]*platform.ChallengeDetail{
		pid: {PID: pid, EnableSubmitFlag: true},
	}
	pending, err := m.tryIdleReason(context.Background(), map[string]ChallengeInput{pid: testChallenges[0]}, details, &reasons, map[string]int{})
	if err != nil {
		t.Fatal(err)
	}
	if !pending {
		t.Fatal("idle reason did not create pending work")
	}
}

func TestTryIdleReasonAbandonsAfterRetryLimit(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	pid := testChallenges[0].PID
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "rev1"}); err != nil {
		t.Fatal(err)
	}
	m := &Machine{
		Board: o.Board, Orch: o,
		Cfg:                MachineConfig{MaxReasonPerRound: 4, MaxIdleReasonRetries: 1},
		Logger:             o.Logger,
		idleReasonAttempts: map[string]int{pid: 1},
	}
	reasons := 0
	pending, err := m.tryIdleReason(context.Background(), map[string]ChallengeInput{pid: testChallenges[0]}, nil, &reasons, map[string]int{})
	if err != nil {
		t.Fatal(err)
	}
	if pending {
		t.Fatal("exhausted idle reason returned pending work")
	}
	abandoned, err := o.Board.ListChallengesByStatus("abandoned")
	if err != nil {
		t.Fatal(err)
	}
	if len(abandoned) != 1 || !strings.Contains(abandoned[0].AbandonReason, "idle reasoning") {
		t.Fatalf("unexpected abandoned state: %+v", abandoned)
	}
}

func TestContinueWithoutIntentsRecordsReplanFact(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	plan := `{"reasoning":"no action","challenges":[{"pid":"p1","verdict":"continue","new_intents":[]}]}`
	parsed, err := gateway.ParsePlan([]byte(plan))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "p1"}); err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlan(parsed); err != nil {
		t.Fatal(err)
	}
	active, err := o.Board.ListChallengesByStatus("active")
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].PID != "p1" {
		t.Fatalf("empty continue should keep challenge active: %+v", active)
	}
	facts, err := o.Board.ListFacts("p1", 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fact := range facts {
		if strings.Contains(fact.Content, "continue without an executable intent") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing replan fact: %+v", facts)
	}
}

func TestApplyPlanRejectsForeignPID(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p2", Title: "two"}); err != nil {
		t.Fatal(err)
	}
	plan, err := gateway.ParsePlan([]byte(`{"reasoning":"foreign","challenges":[{"pid":"p2","verdict":"continue","new_intents":[{"kind":"run_tool","payload":{"tool":"file","params":{}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlanFor("p1", plan); err == nil {
		t.Fatal("foreign challenge plan accepted")
	}
	intents, _ := o.Board.ListIntents()
	if len(intents) != 0 {
		t.Fatalf("foreign plan created intents: %+v", intents)
	}
}

func TestApplyPlanRejectsInactiveChallenge(t *testing.T) {
	o := newTestOrchestrator(t, gateway.NewBudget(100000), &fakeModel{})
	if err := o.Board.UpsertChallenge(blackboard.Challenge{PID: "p1", Title: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := o.Board.MarkChallenge("p1", "abandoned", "test"); err != nil {
		t.Fatal(err)
	}
	plan, err := gateway.ParsePlan([]byte(`{"reasoning":"inactive","challenges":[{"pid":"p1","verdict":"continue","new_intents":[{"kind":"run_tool","payload":{"tool":"file","params":{}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.applyPlanFor("p1", plan); err == nil {
		t.Fatal("inactive challenge plan accepted")
	}
}

func TestFoldFactsKeepsHighValueEvidenceWhenHistoryGrows(t *testing.T) {
	facts := []blackboard.Fact{{Content: "attachments: original.zip"}}
	for i := 0; i < 100; i++ {
		facts = append(facts, blackboard.Fact{Content: strings.Repeat("ordinary ", 100)})
	}
	facts = append(facts,
		blackboard.Fact{Content: "extracted files: extracted/TCP-urgent-pointer.pcapng"},
		blackboard.Fact{Content: "credential candidate: username=user password=pass"},
		blackboard.Fact{Content: "candidate flag: flag{later}"},
	)
	folded := foldFacts(facts, 12<<10)
	for _, needle := range []string{
		"attachments: original.zip",
		"extracted files: extracted/TCP-urgent-pointer.pcapng",
		"credential candidate: username=user password=pass",
		"candidate flag: flag{later}",
	} {
		if !strings.Contains(folded, needle) {
			t.Fatalf("folded facts missing %q: %s", needle, folded)
		}
	}
}

func TestWaitForInitialChallengesArmsAfterChangedStableList(t *testing.T) {
	platformClient := &changingRoundPlatform{problems: []platform.Problem{{PID: "65711f4e2b1c3d4e5f607183", Title: "current", Score: 100}}}
	m := &Machine{
		Platform: platformClient,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Cfg: MachineConfig{
			RoundDuration:         10 * time.Minute,
			ChallengePollInterval: time.Millisecond,
			ChallengeConfirmPolls: 2,
			ChallengeWaitTimeout:  time.Second,
			ChallengeArmPolicy:    "on_change",
		},
	}
	armed, err := m.waitForInitialChallenges(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !armed {
		t.Fatal("changed stable list did not arm the round")
	}
	if platformClient.calls < 4 {
		t.Fatalf("changed list was not confirmed twice: calls=%d", platformClient.calls)
	}
	if m.Cfg.RoundDeadline.IsZero() {
		t.Fatal("round deadline was not armed after a confirmed round")
	}
	if len(m.listFingerprint) != 64 {
		t.Fatalf("round fingerprint was not retained: %q", m.listFingerprint)
	}
}

func TestWaitForInitialChallengesDoesNotArmStaleDebugRound(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	platformClient := &staleRoundPlatform{}
	m := &Machine{
		Platform: platformClient,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Cfg: MachineConfig{
			RoundDuration:         10 * time.Minute,
			ChallengePollInterval: time.Millisecond,
			ChallengeConfirmPolls: 2,
			ChallengeWaitTimeout:  time.Hour,
			ChallengeArmPolicy:    "on_change",
		},
	}
	armed, err := m.waitForInitialChallenges(ctx)
	if armed {
		t.Fatal("stale debug-period list armed a round")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait error = %v", err)
	}
	if platformClient.calls < 3 {
		t.Fatalf("stale list stopped polling: calls=%d", platformClient.calls)
	}
}

func TestChallengePollBudgetSwitchesToCooldownWithoutExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	platformClient := &staleRoundPlatform{}
	m := &Machine{
		Platform: platformClient,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Cfg: MachineConfig{
			RoundDuration:             10 * time.Minute,
			ChallengePollInterval:     time.Millisecond,
			ChallengeCooldownInterval: time.Millisecond,
			ChallengeMaxPolls:         1,
			ChallengeConfirmPolls:     2,
			ChallengeWaitTimeout:      time.Hour,
			ChallengeArmPolicy:        "on_change",
		},
	}
	armed, err := m.waitForInitialChallenges(ctx)
	if armed {
		t.Fatal("poll budget exhaustion armed a round")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cooldown wait exited with %v", err)
	}
	if m.challengePolls < 2 {
		t.Fatalf("cooldown polling did not continue: polls=%d", m.challengePolls)
	}
}
