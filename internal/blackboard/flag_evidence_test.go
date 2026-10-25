package blackboard

import (
	"path/filepath"
	"testing"
)

func TestFlagCandidateAndDerivationLifecycle(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "flag-evidence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	id, err := b.AddFlagCandidate(FlagCandidate{
		ChallengeID: "p1", SourceFactID: 7, Flag: "flag{demo}", Body: "demo", Status: "persisted",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SetFlagCandidateStatus(id, "grounded_direct", true); err != nil {
		t.Fatal(err)
	}
	got, ok, err := b.GetFlagCandidate("p1", "flag{demo}")
	if err != nil || !ok || got.ID != id || !got.DirectVerified || got.Status != "grounded_direct" {
		t.Fatalf("unexpected candidate: %+v ok=%v err=%v", got, ok, err)
	}
	if _, err := b.AddFlagDerivation(FlagDerivation{
		ChallengeID: "p1", CandidateID: id, FactID: 7, IntentID: 3, ArtifactID: "a1",
		Mode: "direct_literal", InputSHA256: "in", OutputSHA256: "out", Status: "verified",
	}); err != nil {
		t.Fatal(err)
	}
	found, err := b.FindVerifiedDerivation("p1", "", "in", "out")
	if err != nil || !found {
		t.Fatalf("verified derivation not found: found=%v err=%v", found, err)
	}
	list, err := b.ListFlagDerivationsByCandidate(id, 10)
	if err != nil || len(list) != 1 {
		t.Fatalf("unexpected derivations: %+v err=%v", list, err)
	}
}
