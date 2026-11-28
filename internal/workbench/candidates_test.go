package workbench

import (
	"errors"
	"testing"

	"cobble/internal/blackboard"
)

func TestCandidatesReadsTheFlagLedgerForOneChallenge(t *testing.T) {
	service, board := newService(t)

	candidateID, err := board.AddFlagCandidate(blackboard.FlagCandidate{
		ChallengeID: "chal_1", SourceFactID: 7, Flag: "flag{heap_notes}",
		Body: "derived from the verifier", Status: "persisted", DirectVerified: false,
	})
	if err != nil {
		t.Fatalf("add candidate: %v", err)
	}
	if _, err := board.AddFlagCandidate(blackboard.FlagCandidate{
		ChallengeID: "chal_1", SourceFactID: 8, Flag: "flag{second}",
		Body: "b", Status: "persisted",
	}); err != nil {
		t.Fatalf("add second candidate: %v", err)
	}
	// A different challenge must not leak into this ledger.
	if _, err := board.AddFlagCandidate(blackboard.FlagCandidate{
		ChallengeID: "chal_2", SourceFactID: 9, Flag: "flag{other}", Body: "o",
	}); err != nil {
		t.Fatalf("add other candidate: %v", err)
	}
	if _, err := board.AddFlagDerivation(blackboard.FlagDerivation{
		ChallengeID: "chal_1", CandidateID: candidateID, FactID: 7,
		ArtifactID: "art_1", Mode: "python_script", Status: "verified",
		ScriptSHA256: "a", InputSHA256: "b", OutputSHA256: "c",
	}); err != nil {
		t.Fatalf("add derivation: %v", err)
	}
	if _, err := board.AddSubmission("chal_1", "flag{heap_notes}"); err != nil {
		t.Fatalf("add submission: %v", err)
	}

	ledger, err := service.Candidates("chal_1", 50)
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}

	if ledger.ChallengeID != "chal_1" {
		t.Fatalf("challenge id = %q", ledger.ChallengeID)
	}
	if len(ledger.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(ledger.Candidates))
	}
	// ListFlagCandidates returns newest first.
	if ledger.Candidates[0].Flag != "flag{second}" {
		t.Fatalf("first candidate = %q", ledger.Candidates[0].Flag)
	}
	grounded := ledger.Candidates[1]
	if grounded.Flag != "flag{heap_notes}" {
		t.Fatalf("grounded candidate = %q", grounded.Flag)
	}
	if len(grounded.Derivations) != 1 {
		t.Fatalf("derivations = %d, want 1", len(grounded.Derivations))
	}
	if grounded.Derivations[0].Status != "verified" {
		t.Fatalf("derivation status = %q", grounded.Derivations[0].Status)
	}
	// A candidate with no derivation reports an empty list, never nil.
	if ledger.Candidates[0].Derivations == nil {
		t.Fatal("derivations must be an empty list, not nil")
	}
	if len(ledger.Submissions) != 1 || ledger.Submissions[0].Flag != "flag{heap_notes}" {
		t.Fatalf("submissions = %+v", ledger.Submissions)
	}
}

func TestCandidatesRefusesAMissingChallengeID(t *testing.T) {
	service, _ := newService(t)

	for _, challengeID := range []string{"", "   "} {
		_, err := service.Candidates(challengeID, 10)
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("Candidates(%q) error = %v, want ErrInvalidInput", challengeID, err)
		}
	}
}

func TestCandidatesOnAnUnknownChallengeIsAnEmptyLedger(t *testing.T) {
	service, _ := newService(t)

	ledger, err := service.Candidates("chal_missing", 10)
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}

	if len(ledger.Candidates) != 0 {
		t.Fatalf("candidates = %d, want 0", len(ledger.Candidates))
	}
	if ledger.Candidates == nil || ledger.Submissions == nil {
		t.Fatal("an empty ledger must use empty slices so JSON has no nulls")
	}
}
