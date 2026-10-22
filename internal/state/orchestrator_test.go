package state

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/gateway"
)

// fakeModel returns a canned plan and counts calls.
type fakeModel struct {
	calls int
	plan  string
	err   error
}

func (f *fakeModel) Chat(ctx context.Context, system, user string, maxTokens int) (string, gateway.Usage, error) {
	f.calls++
	if f.err != nil {
		return "", gateway.Usage{}, f.err
	}
	return f.plan, gateway.Usage{TotalTokens: 100}, nil
}

const goodPlan = `{"reasoning":"triage all four","challenges":[
 {"pid":"65711f4e2b1c3d4e5f607182","verdict":"continue","new_intents":[
   {"direction":"explore","kind":"run_tool","payload":{"tool":"file"},"rationale":"identify binary"}]},
 {"pid":"65711f4e2b1c3d4e5f607183","verdict":"solved","candidate_flags":["flag{done}"]},
 {"pid":"65711f4e2b1c3d4e5f607184","verdict":"abandon","reason":"traffic too large for budget"},
 {"pid":"65711f4e2b1c3d4e5f607185","verdict":"continue","new_intents":[]}
]}`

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
func TestBootstrapTinyBudgetAbandonsInsteadOfLooping(t *testing.T) {
	model := &fakeModel{plan: goodPlan}
	o := newTestOrchestrator(t, gateway.NewBudget(10), model) // 10 tokens total

	err := o.Bootstrap(context.Background(), testChallenges)
	if !gateway.IsBudgetExhausted(err) {
		t.Fatalf("want budget exhaustion, got %v", err)
	}
	if model.calls != 0 {
		t.Fatalf("model must not be called when budget is exhausted, calls=%d", model.calls)
	}
	for _, ch := range testChallenges {
		rows, err := o.Board.ListChallengesByStatus("abandoned")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, c := range rows {
			if c.PID == ch.PID {
				found = true
				if !strings.Contains(c.AbandonReason, "budget exhausted") {
					t.Fatalf("pid %s abandon reason missing budget: %q", ch.PID, c.AbandonReason)
				}
			}
		}
		if !found {
			t.Fatalf("pid %s not marked abandoned", ch.PID)
		}
	}
}

func TestBootstrapCreatesIntentsAndVerdicts(t *testing.T) {
	model := &fakeModel{plan: goodPlan}
	o := newTestOrchestrator(t, gateway.NewBudget(100000), model)

	if err := o.Bootstrap(context.Background(), testChallenges); err != nil {
		t.Fatal(err)
	}
	if model.calls != 1 {
		t.Fatalf("bootstrap must be ONE model call, got %d", model.calls)
	}
	intents, err := o.Board.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 || intents[0].ChallengeID != "65711f4e2b1c3d4e5f607182" || intents[0].Direction != "explore" {
		t.Fatalf("unexpected intents: %+v", intents)
	}
	solved, _ := o.Board.ListChallengesByStatus("solved")
	if len(solved) != 1 || solved[0].PID != "65711f4e2b1c3d4e5f607183" {
		t.Fatalf("unexpected solved: %+v", solved)
	}
	abandoned, _ := o.Board.ListChallengesByStatus("abandoned")
	if len(abandoned) != 1 || !strings.Contains(abandoned[0].AbandonReason, "traffic too large") {
		t.Fatalf("unexpected abandoned: %+v", abandoned)
	}
	facts, _ := o.Board.ListFacts("65711f4e2b1c3d4e5f607183", 10)
	if len(facts) == 0 {
		t.Fatal("solved challenge must record candidate flag fact")
	}
}

func TestReasonRespectsChallengeBudget(t *testing.T) {
	model := &fakeModel{plan: goodPlan}
	budget := gateway.NewBudget(100000)
	budget.SetChallengeLimit("65711f4e2b1c3d4e5f607182", 50)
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
	if len(abandoned) != 1 || abandoned[0].PID != "65711f4e2b1c3d4e5f607182" {
		t.Fatalf("challenge not abandoned: %+v", abandoned)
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
