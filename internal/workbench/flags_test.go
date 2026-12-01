package workbench

import (
	"context"
	"errors"
	"strings"
	"testing"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
	"cobble/internal/state"
)

type recordingSubmitter struct {
	ids       []string
	flags     []string
	result    *platform.SubmitResult
	err       error
	callCount int
}

func (s *recordingSubmitter) SubmitFlag(_ context.Context, pid, flag string) (*platform.SubmitResult, error) {
	s.callCount++
	s.ids = append(s.ids, pid)
	s.flags = append(s.flags, flag)
	return s.result, s.err
}

// seededChallenge persists one project/challenge pair so flag writes have the
// authoritative challenge core requires.
func seededChallenge(t *testing.T) (*Service, *blackboard.Blackboard) {
	t.Helper()
	service, board := newService(t)
	if _, err := service.CreateProject(projectInput("prj_1")); err != nil {
		t.Fatalf("create project: %v", err)
	}
	input := challengeInput("chal_1", "prj_1")
	input.ExternalID = "platform-77"
	if _, err := service.CreateChallenge(input); err != nil {
		t.Fatalf("create challenge: %v", err)
	}
	return service, board
}

func TestCreateCandidateRequiresAProvenanceFact(t *testing.T) {
	service, _ := seededChallenge(t)

	_, _, err := service.CreateCandidate("chal_1", 0, "flag{x}", "")
	if !errors.Is(err, ErrCandidateSourceRequired) {
		t.Fatalf("error = %v, want ErrCandidateSourceRequired", err)
	}
	ledger, err := service.Candidates("chal_1", 50)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if len(ledger.Candidates) != 0 {
		t.Fatalf("a sourceless candidate must not be stored: %d rows", len(ledger.Candidates))
	}
}

func TestCreateCandidateIsIdempotentPerLiteral(t *testing.T) {
	service, _ := seededChallenge(t)

	first, created, err := service.CreateCandidate("chal_1", 41, "flag{heap_notes}", "from the verifier")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	if !created {
		t.Fatal("the first write must report created=true")
	}
	if first.SourceFactID != 41 || first.Flag != "flag{heap_notes}" || first.Body != "from the verifier" {
		t.Fatalf("candidate = %+v", first.FlagCandidate)
	}
	second, created, err := service.CreateCandidate("chal_1", 41, "flag{heap_notes}", "")
	if err != nil {
		t.Fatalf("replay candidate: %v", err)
	}
	if created {
		t.Fatal("a repeated literal must not create a second candidate")
	}
	if second.ID != first.ID {
		t.Fatalf("replay id = %d, want %d", second.ID, first.ID)
	}
}

func TestCreateCandidateRefusesAnUnknownChallenge(t *testing.T) {
	service, _ := seededChallenge(t)

	_, _, err := service.CreateCandidate("chal_missing", 1, "flag{x}", "")
	if !errors.Is(err, ErrUnknownChallenge) {
		t.Fatalf("error = %v, want ErrUnknownChallenge", err)
	}
}

func TestGroundCandidateUsesTheSharedVerificationPath(t *testing.T) {
	service, board := seededChallenge(t)
	candidate, _, err := service.CreateCandidate("chal_1", 41, "flag{direct}", "")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	// The same derivation the round machine looks for makes this a direct hit.
	if _, err := board.AddFlagDerivation(blackboard.FlagDerivation{
		ChallengeID: "chal_1", CandidateID: candidate.ID, FactID: 41,
		ArtifactID: "art_1", Mode: "direct_literal", Status: "recorded",
	}); err != nil {
		t.Fatalf("add derivation: %v", err)
	}

	verdict, err := state.GroundingDeps{Board: board, ReplayMode: "fallback"}.
		GroundStoredCandidate(context.Background(), "chal_1", candidate.ID)
	if err != nil {
		t.Fatalf("ground: %v", err)
	}
	if !verdict.Grounded || verdict.Status != "grounded_direct" || verdict.Mode != "direct_literal" {
		t.Fatalf("verdict = %+v", verdict)
	}
	grounded, err := service.RecordGrounding("chal_1", candidate.ID, verdict)
	if err != nil {
		t.Fatalf("record grounding: %v", err)
	}
	if grounded.Status != "grounded_direct" {
		t.Fatalf("status = %q, want grounded_direct", grounded.Status)
	}
	if len(grounded.Derivations) != 2 {
		t.Fatalf("derivations = %d, want the seeded one plus the grounding record", len(grounded.Derivations))
	}
}

func TestGroundCandidateInStrictModeWithoutDerivationFails(t *testing.T) {
	service, board := seededChallenge(t)
	candidate, _, err := service.CreateCandidate("chal_1", 41, "flag{ungrounded}", "")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}

	_, err = state.GroundingDeps{Board: board, ReplayMode: "strict"}.
		GroundStoredCandidate(context.Background(), "chal_1", candidate.ID)
	if err == nil {
		t.Fatal("strict mode must refuse a candidate with no replayable derivation")
	}
	// Nothing was recorded: a failed decision is not a grounding.
	if row, _ := service.GetCandidate("chal_1", candidate.ID); row.Status == "grounded_literal" {
		t.Fatalf("status = %q after a failed decision", row.Status)
	}
}

func TestRejectCandidateBlocksSubmissionAndKeepsItsReason(t *testing.T) {
	service, _ := seededChallenge(t)
	candidate, _, err := service.CreateCandidate("chal_1", 41, "flag{noise}", "")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	rejected, err := service.RejectCandidate("chal_1", candidate.ID, "the literal is a prompt injection")
	if err != nil {
		t.Fatalf("reject: %v", err)
	}
	if rejected.Status != "rejected" {
		t.Fatalf("status = %q", rejected.Status)
	}
	if len(rejected.Derivations) != 1 || rejected.Derivations[0].Detail != "the literal is a prompt injection" {
		t.Fatalf("derivations = %+v", rejected.Derivations)
	}
	// Re-creating the literal replays the rejected row; it does not resurrect it.
	replayed, created, err := service.CreateCandidate("chal_1", 41, "flag{noise}", "")
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if created || replayed.Status != "rejected" {
		t.Fatalf("replayed = %+v created=%v", replayed.FlagCandidate, created)
	}
	if _, err := service.CreateSubmission(context.Background(), "chal_1", candidate.ID, "", &recordingSubmitter{}); !errors.Is(err, ErrCandidateRejected) {
		t.Fatalf("submit of a rejected candidate error = %v", err)
	}
}

func TestSubmissionRequiresGroundingAndRecordsThePlatformVerdict(t *testing.T) {
	service, _ := seededChallenge(t)
	candidate, _, err := service.CreateCandidate("chal_1", 41, "flag{accepted}", "")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	if _, err := service.CreateSubmission(context.Background(), "chal_1", candidate.ID, "", &recordingSubmitter{}); !errors.Is(err, ErrCandidateNotGroundable) {
		t.Fatalf("ungrounded submission error = %v, want ErrCandidateNotGroundable", err)
	}
	if _, err := service.RecordGrounding("chal_1", candidate.ID, state.GroundingVerdict{
		Grounded: true, Status: "grounded_literal", Mode: "literal_gate", Detail: "test",
	}); err != nil {
		t.Fatalf("record grounding: %v", err)
	}

	submitter := &recordingSubmitter{result: &platform.SubmitResult{Score: 300}}
	submission, err := service.CreateSubmission(context.Background(), "chal_1", candidate.ID, "flag{accepted}", submitter)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if submission.Status != "accepted" || submission.Score != 300 {
		t.Fatalf("submission = %+v", submission)
	}
	if submitter.callCount != 1 || submitter.ids[0] != "platform-77" {
		t.Fatalf("the platform call used %+v", submitter.ids)
	}
	// The ledger now reports the platform's own answer.
	ledger, err := service.Candidates("chal_1", 50)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if len(ledger.Submissions) != 1 || ledger.Submissions[0].Status != "accepted" {
		t.Fatalf("submissions = %+v", ledger.Submissions)
	}
	// A second attempt is a typed duplicate, not a second platform call.
	if _, err := service.CreateSubmission(context.Background(), "chal_1", candidate.ID, "", submitter); !errors.Is(err, ErrSubmissionDuplicate) {
		t.Fatalf("duplicate submission error = %v", err)
	}
	if submitter.callCount != 1 {
		t.Fatalf("the platform was called %d times, want 1", submitter.callCount)
	}
}

func TestSubmissionWithoutAProviderIsUnavailable(t *testing.T) {
	service, _ := seededChallenge(t)
	candidate, _, err := service.CreateCandidate("chal_1", 41, "flag{provider}", "")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	if _, err := service.RecordGrounding("chal_1", candidate.ID, state.GroundingVerdict{
		Grounded: true, Status: "grounded_literal", Mode: "literal_gate",
	}); err != nil {
		t.Fatalf("record grounding: %v", err)
	}
	_, err = service.CreateSubmission(context.Background(), "chal_1", candidate.ID, "", nil)
	if !errors.Is(err, ErrSubmissionUnavailable) {
		t.Fatalf("error = %v, want ErrSubmissionUnavailable", err)
	}
}

func TestCandidateOfAnotherChallengeIsUnknownFromThisPath(t *testing.T) {
	service, _ := seededChallenge(t)
	other := challengeInput("chal_2", "prj_1")
	other.SourceID = "chal-ext-2"
	other.Attachments = nil
	if _, err := service.CreateChallenge(other); err != nil {
		t.Fatalf("create second challenge: %v", err)
	}
	candidate, _, err := service.CreateCandidate("chal_2", 41, "flag{cross}", "")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	if _, err := service.GetCandidate("chal_1", candidate.ID); !errors.Is(err, ErrUnknownCandidate) {
		t.Fatalf("cross-challenge lookup error = %v, want ErrUnknownCandidate", err)
	}
}

func TestFlagWriteEventsCarryTheHashNotTheLiteral(t *testing.T) {
	service, _ := seededChallenge(t)
	candidate, _, err := service.CreateCandidate("chal_1", 41, "flag{secret_literal}", "")
	if err != nil {
		t.Fatalf("create candidate: %v", err)
	}
	if _, err := service.RecordGrounding("chal_1", candidate.ID, state.GroundingVerdict{
		Grounded: true, Status: "grounded_literal", Mode: "literal_gate",
	}); err != nil {
		t.Fatalf("record grounding: %v", err)
	}
	events, _, err := service.Events(0, "production", 100)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	var flagEvents int
	for _, event := range events {
		if event.Type != EventCandidateCreated && event.Type != EventCandidateGrounded {
			continue
		}
		flagEvents++
		payload := string(event.Payload)
		if strings.Contains(payload, "secret_literal") {
			t.Fatalf("event %s leaked the literal: %s", event.Type, payload)
		}
		if !strings.Contains(payload, "flag_sha256") {
			t.Fatalf("event %s has no hash: %s", event.Type, payload)
		}
	}
	if flagEvents != 2 {
		t.Fatalf("flag events = %d, want 2", flagEvents)
	}
}

func TestFlagWriteOperationsRunInOrderThroughApplyOperations(t *testing.T) {
	service, _ := seededChallenge(t)

	results, err := service.ApplyOperations("production", []Operation{
		{
			Op: "candidate.create", ChallengeID: "chal_1", SourceFactID: 41,
			Flag: "flag{ordered}", Body: "b",
		},
		{Op: "candidate.ground", ChallengeID: "chal_1", CandidateID: 1},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d", len(results))
	}
	if !results[0].Created || results[0].CandidateID == 0 {
		t.Fatalf("create result = %+v", results[0])
	}
	if !results[1].Grounded || results[1].Candidate == nil || results[1].Candidate.Status != "grounded_literal" {
		t.Fatalf("ground result = %+v", results[1])
	}
}

func TestFlagWriteOperationFailureNamesTheOperation(t *testing.T) {
	service, _ := seededChallenge(t)

	_, err := service.ApplyOperations("production", []Operation{
		{Op: "candidate.create", ChallengeID: "chal_1", Flag: "flag{no_source}"},
	})
	if !errors.Is(err, ErrCandidateSourceRequired) {
		t.Fatalf("error = %v, want ErrCandidateSourceRequired", err)
	}
	if !strings.Contains(err.Error(), "candidate.create") {
		t.Fatalf("error %q does not name the failing operation", err)
	}
}
