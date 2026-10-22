package agents

import "testing"

func TestCoordinatorOrdersPlannerWorkerVerifier(t *testing.T) {
	c := New()
	if err := c.Submit(Task{ID: "p", Role: Planner, Input: "plan"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Submit(Task{ID: "w", Role: Worker, Input: "work", DependsOn: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Submit(Task{ID: "v", Role: Verifier, Input: "verify", DependsOn: "w"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Claim(Worker); ok {
		t.Fatal("worker must wait for planner")
	}
	p, ok := c.Claim(Planner)
	if !ok || p.ID != "p" {
		t.Fatalf("planner claim = %+v ok=%v", p, ok)
	}
	if err := c.Complete("p", "planned"); err != nil {
		t.Fatal(err)
	}
	w, ok := c.Claim(Worker)
	if !ok || w.ID != "w" {
		t.Fatalf("worker claim = %+v ok=%v", w, ok)
	}
	if err := c.Complete("w", "done"); err != nil {
		t.Fatal(err)
	}
	v, ok := c.Claim(Verifier)
	if !ok || v.ID != "v" {
		t.Fatalf("verifier claim = %+v ok=%v", v, ok)
	}
}
