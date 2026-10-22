package blackboard

import (
	"path/filepath"
	"testing"
)

func TestClaimRequeueFinishLifecycle(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	id, err := b.AddIntent("echo", `{"x":1}`)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	it, ok, err := b.ClaimPending()
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if it.ID != id || it.Attempts != 1 || it.Status != "running" {
		t.Fatalf("unexpected claimed intent: %+v", it)
	}
	if _, ok, err := b.ClaimPending(); err != nil || ok {
		t.Fatalf("double claim: ok=%v err=%v", ok, err)
	}
	if err := b.RequeueIntent(id); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	it, ok, err = b.ClaimPending()
	if err != nil || !ok || it.Attempts != 2 {
		t.Fatalf("reclaim: ok=%v err=%v it=%+v", ok, err, it)
	}
	if err := b.FinishIntent(id, `{"ok":true}`); err != nil {
		t.Fatalf("finish: %v", err)
	}
	intents, err := b.ListIntents()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(intents) != 1 || intents[0].Status != "done" || intents[0].Result != `{"ok":true}` {
		t.Fatalf("unexpected final state: %+v", intents)
	}
}

func TestFailIntent(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	id, _ := b.AddIntent("boom", `{}`)
	if _, ok, err := b.ClaimPending(); err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if err := b.FailIntent(id, "timeout"); err != nil {
		t.Fatalf("fail: %v", err)
	}
	intents, _ := b.ListIntents()
	if intents[0].Status != "failed" || intents[0].Error != "timeout" {
		t.Fatalf("unexpected state: %+v", intents[0])
	}
}
