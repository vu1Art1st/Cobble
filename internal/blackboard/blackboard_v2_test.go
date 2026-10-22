package blackboard

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestChallengeFactIntentLifecycle(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()

	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "rev1", Type: "reverse", Score: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file"}`, "identify"); err != nil {
		t.Fatal(err)
	}
	if err := b.AddFact(pid, "ELF64 binary", "intent#1", 0.8); err != nil {
		t.Fatal(err)
	}

	intents, err := b.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 || intents[0].ChallengeID != pid || intents[0].Direction != "explore" {
		t.Fatalf("unexpected intent: %+v", intents[0])
	}
	facts, err := b.ListFacts(pid, 10)
	if err != nil || len(facts) == 0 {
		t.Fatalf("facts=%+v err=%v", facts, err)
	}
	found := false
	for _, f := range facts {
		if f.Content == "ELF64 binary" {
			found = true
		}
	}
	if !found {
		t.Fatalf("ELF64 fact missing: %+v", facts)
	}

	if err := b.MarkChallenge(pid, "abandoned", "token budget exhausted"); err != nil {
		t.Fatal(err)
	}
	if err := b.AbandonChallengeIntents(pid, "challenge abandoned"); err != nil {
		t.Fatal(err)
	}
	abandoned, _ := b.ListChallengesByStatus("abandoned")
	if len(abandoned) != 1 || !strings.Contains(abandoned[0].AbandonReason, "budget") {
		t.Fatalf("abandoned=%+v", abandoned)
	}
	intents, _ = b.ListIntents()
	if intents[0].Status != "abandoned" {
		t.Fatalf("intent status=%s", intents[0].Status)
	}

	if err := b.RecordToolRun(ToolRun{ChallengeID: pid, IntentID: intents[0].ID, Tool: "file", ExitCode: 0, StdoutBytes: 100, DurationMS: 12}); err != nil {
		t.Fatal(err)
	}
}

func TestExpireRoundStopsPendingIntents(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.AddIntent("boom", "{}")
	b.AddIntent("echo", "{}")
	if err := b.ExpireRound(); err != nil {
		t.Fatal(err)
	}
	intents, _ := b.ListIntents()
	for _, it := range intents {
		if it.Status != "expired" {
			t.Fatalf("intent %d status=%s want expired", it.ID, it.Status)
		}
	}
}
