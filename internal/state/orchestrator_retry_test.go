package state

import (
	"context"
	"strings"
	"testing"
)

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
