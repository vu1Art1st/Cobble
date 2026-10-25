package state

import (
	"context"
	"errors"
	"strings"
	"testing"

	"cobble/internal/gateway"
)

type truncationThenPlanModel struct {
	calls int
}

func (m *truncationThenPlanModel) Chat(_ context.Context, system, _ string, _ int) (string, gateway.Usage, error) {
	m.calls++
	if m.calls == 1 {
		return `{"reasoning":"partial`, gateway.Usage{CompletionTokens: 24576}, gateway.ErrTruncated
	}
	if !strings.Contains(system, "Output-limit recovery") {
		return "", gateway.Usage{}, context.Canceled
	}
	return `{"reasoning":"compact","challenges":[{"pid":"p1","verdict":"continue","new_intents":[]}]}`, gateway.Usage{TotalTokens: 100}, nil
}

func TestPlanAfterChatRetriesTruncatedResponseCompactly(t *testing.T) {
	model := &truncationThenPlanModel{}
	o := &Orchestrator{Model: model, MaxOutputTokens: 32768, ReasonMaxOutputTokens: 24576}
	partial, _, callErr := o.chat(context.Background(), "p1", "reason", "system", "user", 24576)
	if !errors.Is(callErr, gateway.ErrTruncated) {
		t.Fatalf("initial call error=%v want ErrTruncated", callErr)
	}
	plan, err := o.parsePlanAfterChat(
		context.Background(), "p1", "reason", "system", "user",
		partial, 24576, callErr,
	)
	if err != nil {
		t.Fatalf("truncated plan retry failed: %v", err)
	}
	if model.calls != 2 {
		t.Fatalf("model calls=%d want 2", model.calls)
	}
	if plan.Reasoning != "compact" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}

func TestParsePlanWithRetryRepairsInvalidJSON(t *testing.T) {
	t.Setenv("COBBLE_HARNESS_PARSE_RETRY", "1")
	model := &fakeModel{planFunc: func(system, user string) string {
		if strings.Contains(system, "JSON repair task") {
			return `{"reasoning":"repair","challenges":[{"pid":"p1","verdict":"continue","new_intents":[]}]}`
		}
		return `{"reasoning":"broken","challenges":[`
	}}
	o := &Orchestrator{Model: model, MaxOutputTokens: 1024}
	plan, err := o.parsePlanWithRetry(context.Background(), "p1", "reason", "system", "user", `{"reasoning":"broken","challenges":[`, 1024)
	if err != nil {
		t.Fatalf("parse repair failed: %v", err)
	}
	if plan.Reasoning != "repair" || len(plan.Challenges) != 1 {
		t.Fatalf("unexpected repaired plan: %+v", plan)
	}
}

func TestParsePlanWithRetryCanBeDisabled(t *testing.T) {
	t.Setenv("COBBLE_HARNESS_PARSE_RETRY", "0")
	model := &fakeModel{plan: `{"reasoning":"repair","challenges":[{"pid":"p1","verdict":"continue"}]}`}
	o := &Orchestrator{Model: model, MaxOutputTokens: 1024}
	_, err := o.parsePlanWithRetry(context.Background(), "p1", "reason", "system", "user", `{"reasoning":"broken"`, 1024)
	if err == nil {
		t.Fatal("expected parse error when retry is disabled")
	}
}
