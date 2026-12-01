package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
	"cobble/internal/state"
)

// Phase 4 flag-write policy errors. They are deliberately distinct so the BFF
// can publish one stable API code per failure instead of guessing from a string.
var (
	ErrUnknownCandidate        = errors.New("workbench: unknown candidate")
	ErrCandidateSourceRequired = errors.New("workbench: candidate source fact required")
	ErrCandidateNotGroundable  = errors.New("workbench: candidate is not grounded")
	ErrCandidateRejected       = errors.New("workbench: candidate was rejected")
	ErrCandidateAlreadyDecided = errors.New("workbench: candidate was already decided")
	ErrSubmissionDuplicate     = errors.New("workbench: submission already has a definitive outcome")
	ErrSubmissionUnavailable   = errors.New("workbench: no submission provider is configured")
)

// Event types for the flag write path. Payloads carry the literal's hash, never
// the literal: the ledger read is the operator-facing surface.
const (
	EventCandidateCreated   = "candidate.created"
	EventCandidateGrounded  = "candidate.grounded"
	EventCandidateRejected  = "candidate.rejected"
	EventSubmissionRecorded = "submission.recorded"

	maxFlagLiteralBytes      = 1024
	maxCandidateDetailLength = 1000
)

// Submitter is the narrow platform seam the Workbench submission path needs.
// *platform.Client satisfies it; tests inject a recorder.
type Submitter interface {
	SubmitFlag(ctx context.Context, pid, flag string) (*platform.SubmitResult, error)
}

// GetCandidate reads one candidate by its durable row id.
func (s *Service) GetCandidate(challengeID string, candidateID int64) (Candidate, error) {
	candidate, err := s.candidateRow(challengeID, candidateID)
	if err != nil {
		return Candidate{}, err
	}
	derivations, err := s.store.ListFlagDerivationsByCandidate(candidate.ID, 100)
	if err != nil {
		return Candidate{}, err
	}
	if derivations == nil {
		derivations = []blackboard.FlagDerivation{}
	}
	return Candidate{FlagCandidate: candidate, Derivations: derivations}, nil
}

// CreateCandidate records an operator-proposed flag literal.
//
// The candidate must name the fact it came from: a flag with no provenance is
// not a candidate, it is a guess. Re-creating the same literal for the same
// challenge is an idempotent replay and reports created=false.
func (s *Service) CreateCandidate(challengeID string, sourceFactID int64, flag, body string) (Candidate, bool, error) {
	challenge, err := s.challengeRow(challengeID)
	if err != nil {
		return Candidate{}, false, err
	}
	if sourceFactID <= 0 {
		return Candidate{}, false, fmt.Errorf("%w: source_fact_id must identify the fact the literal came from", ErrCandidateSourceRequired)
	}
	trimmedFlag := strings.TrimSpace(flag)
	if err := validateFlagLiteral(trimmedFlag); err != nil {
		return Candidate{}, false, err
	}
	trimmedBody := strings.TrimSpace(body)
	if len(trimmedBody) > maxCandidateDetailLength {
		return Candidate{}, false, fmt.Errorf("%w: body exceeds %d bytes", ErrInvalidInput, maxCandidateDetailLength)
	}
	if existing, found, err := s.store.GetFlagCandidate(challenge.ID, trimmedFlag); err != nil {
		return Candidate{}, false, err
	} else if found {
		candidate, err := s.GetCandidate(challenge.ID, existing.ID)
		return candidate, false, err
	}
	id, err := s.store.AddFlagCandidate(blackboard.FlagCandidate{
		ChallengeID:  challenge.ID,
		SourceFactID: sourceFactID,
		Flag:         trimmedFlag,
		Body:         trimmedBody,
		Status:       "persisted",
	})
	if err != nil {
		return Candidate{}, false, err
	}
	if _, err := s.emitCandidateEvent(EventCandidateCreated, challenge, id, sourceFactID, map[string]any{
		"status": "persisted",
	}); err != nil {
		return Candidate{}, false, err
	}
	candidate, err := s.GetCandidate(challenge.ID, id)
	if err != nil {
		return Candidate{}, false, err
	}
	return candidate, true, nil
}

// RecordGrounding persists the grounding decision the shared verification path
// returned and emits the matching event.
func (s *Service) RecordGrounding(challengeID string, candidateID int64, verdict state.GroundingVerdict) (Candidate, error) {
	challenge, record, err := s.challengeAndCandidate(challengeID, candidateID)
	if err != nil {
		return Candidate{}, err
	}
	if record.Status == "rejected" {
		return Candidate{}, fmt.Errorf("%w: candidate %d was rejected", ErrCandidateRejected, candidateID)
	}
	status := verdict.Status
	if status == "" {
		if verdict.Grounded {
			status = "grounded_literal"
		} else {
			status = "rejected"
		}
	}
	mode := verdict.Mode
	if mode == "" {
		mode = "literal_gate"
	}
	detail := verdict.Detail
	if detail == "" {
		if verdict.Grounded {
			detail = "candidate is grounded"
		} else {
			detail = "candidate is not grounded"
		}
	}
	if _, err := s.store.AddFlagDerivation(blackboard.FlagDerivation{
		ChallengeID: challenge.ID,
		CandidateID: record.ID,
		FactID:      record.SourceFactID,
		Mode:        mode,
		Status:      status,
		Detail:      detail,
	}); err != nil {
		return Candidate{}, err
	}
	if err := s.store.SetFlagCandidateStatus(record.ID, status, verdict.Grounded); err != nil {
		return Candidate{}, err
	}
	eventType := EventCandidateRejected
	if verdict.Grounded {
		eventType = EventCandidateGrounded
	}
	if _, err := s.emitCandidateEvent(eventType, challenge, record.ID, record.SourceFactID, map[string]any{
		"status": status, "mode": mode, "detail": detail,
	}); err != nil {
		return Candidate{}, err
	}
	return s.GetCandidate(challenge.ID, record.ID)
}

// RejectCandidate records an operator rejection with its reason. A rejected
// candidate cannot be submitted; re-proposing the same literal replays the
// rejected row rather than resurrecting it.
func (s *Service) RejectCandidate(challengeID string, candidateID int64, reason string) (Candidate, error) {
	challenge, record, err := s.challengeAndCandidate(challengeID, candidateID)
	if err != nil {
		return Candidate{}, err
	}
	if record.Status == "accepted" {
		return Candidate{}, fmt.Errorf("%w: candidate %d is already accepted", ErrCandidateAlreadyDecided, candidateID)
	}
	if record.Status == "rejected" {
		return s.GetCandidate(challenge.ID, record.ID)
	}
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		trimmedReason = "rejected by the operator"
	}
	if len(trimmedReason) > maxCandidateDetailLength {
		return Candidate{}, fmt.Errorf("%w: reason exceeds %d bytes", ErrInvalidInput, maxCandidateDetailLength)
	}
	if err := s.store.SetFlagCandidateStatus(record.ID, "rejected", false); err != nil {
		return Candidate{}, err
	}
	if _, err := s.store.AddFlagDerivation(blackboard.FlagDerivation{
		ChallengeID: challenge.ID,
		CandidateID: record.ID,
		FactID:      record.SourceFactID,
		Mode:        "operator_reject",
		Status:      "rejected",
		Detail:      trimmedReason,
	}); err != nil {
		return Candidate{}, err
	}
	if _, err := s.emitCandidateEvent(EventCandidateRejected, challenge, record.ID, record.SourceFactID, map[string]any{
		"status": "rejected", "detail": trimmedReason,
	}); err != nil {
		return Candidate{}, err
	}
	return s.GetCandidate(challenge.ID, record.ID)
}

// CreateSubmission submits one grounded candidate to the platform and records
// the platform's own verdict in the ledger. The status and score returned are
// the platform's answer, never a BFF inference.
func (s *Service) CreateSubmission(ctx context.Context, challengeID string, candidateID int64, flag string, submitter Submitter) (blackboard.Submission, error) {
	challenge, record, err := s.challengeAndCandidate(challengeID, candidateID)
	if err != nil {
		return blackboard.Submission{}, err
	}
	trimmedFlag := strings.TrimSpace(flag)
	if trimmedFlag == "" {
		trimmedFlag = record.Flag
	}
	if trimmedFlag != record.Flag {
		return blackboard.Submission{}, fmt.Errorf("%w: the submitted literal is not the candidate", ErrInvalidInput)
	}
	switch record.Status {
	case "grounded_direct", "verified_replay", "grounded_literal", "accepted":
	case "rejected":
		return blackboard.Submission{}, fmt.Errorf("%w: candidate %d was rejected", ErrCandidateRejected, candidateID)
	default:
		return blackboard.Submission{}, fmt.Errorf("%w: candidate %d has status %q", ErrCandidateNotGroundable, candidateID, record.Status)
	}
	tried, err := s.store.WasFlagSubmitted(challenge.ID, trimmedFlag)
	if err != nil {
		return blackboard.Submission{}, err
	}
	if tried {
		return blackboard.Submission{}, fmt.Errorf("%w: this literal already has an accepted or rejected outcome", ErrSubmissionDuplicate)
	}
	platformID := strings.TrimSpace(challenge.ExternalID)
	if submitter == nil || platformID == "" {
		return blackboard.Submission{}, fmt.Errorf("%w: configure the platform and the challenge external_id", ErrSubmissionUnavailable)
	}
	submissionID, err := s.store.AddSubmission(challenge.ID, trimmedFlag)
	if err != nil {
		return blackboard.Submission{}, err
	}
	result, submitErr := submitter.SubmitFlag(ctx, platformID, trimmedFlag)
	status, score, outcomeErr := state.SubmissionOutcome(result, submitErr)
	if err := s.store.UpdateSubmission(submissionID, status, score); err != nil {
		return blackboard.Submission{}, err
	}
	if status == "accepted" {
		_ = s.store.SetFlagCandidateStatus(record.ID, "accepted", true)
	}
	payload := map[string]any{
		"submission_id": submissionID, "status": status, "score": score,
	}
	if outcomeErr != nil {
		payload["detail"] = outcomeErr.Error()
	}
	if _, err := s.emitCandidateEvent(EventSubmissionRecorded, challenge, record.ID, record.SourceFactID, payload); err != nil {
		return blackboard.Submission{}, err
	}
	submission := blackboard.Submission{
		ID: submissionID, ChallengeID: challenge.ID, Flag: trimmedFlag,
		Status: status, Score: score, CreatedAt: time.Now().Unix(),
	}
	if outcomeErr != nil {
		return submission, fmt.Errorf("%w: %v", ErrSubmissionUnavailable, outcomeErr)
	}
	return submission, nil
}

// emitCandidateEvent publishes one flag-write event. The payload always carries
// the literal's hash and never the literal itself.
func (s *Service) emitCandidateEvent(eventType string, challenge blackboard.WorkbenchChallenge, candidateID, sourceFactID int64, extra map[string]any) (blackboard.DomainEvent, error) {
	payload := map[string]any{
		"challenge_id": challenge.ID, "project_id": challenge.ProjectID,
		"candidate_id": candidateID, "source_fact_id": sourceFactID,
		"environment": challenge.Environment,
	}
	for key, value := range extra {
		payload[key] = value
	}
	if record, found, err := s.store.GetFlagCandidateByID(candidateID); err == nil && found {
		payload["flag_sha256"] = literalHash(record.Flag)
	}
	return s.emit(eventType, "challenge", challenge.ID, challenge.ProjectID, challenge.Environment, payload)
}

// challengeRow resolves the challenge a flag write addresses.
func (s *Service) challengeRow(challengeID string) (blackboard.WorkbenchChallenge, error) {
	trimmed := strings.TrimSpace(challengeID)
	if trimmed == "" {
		return blackboard.WorkbenchChallenge{}, fmt.Errorf("%w: challenge id is required", ErrInvalidInput)
	}
	challenge, found, err := s.store.GetWorkbenchChallenge(trimmed)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, err
	}
	if !found {
		return blackboard.WorkbenchChallenge{}, fmt.Errorf("%w: %s", ErrUnknownChallenge, trimmed)
	}
	return challenge, nil
}

// candidateRow loads one candidate and enforces that it belongs to the
// challenge the route names, so a candidate id from another challenge cannot be
// addressed through this challenge's path.
func (s *Service) candidateRow(challengeID string, candidateID int64) (blackboard.FlagCandidate, error) {
	_, record, err := s.challengeAndCandidate(challengeID, candidateID)
	return record, err
}

func (s *Service) challengeAndCandidate(challengeID string, candidateID int64) (blackboard.WorkbenchChallenge, blackboard.FlagCandidate, error) {
	challenge, err := s.challengeRow(challengeID)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, blackboard.FlagCandidate{}, err
	}
	if candidateID <= 0 {
		return blackboard.WorkbenchChallenge{}, blackboard.FlagCandidate{}, fmt.Errorf("%w: candidate id is required", ErrInvalidInput)
	}
	record, found, err := s.store.GetFlagCandidateByID(candidateID)
	if err != nil {
		return blackboard.WorkbenchChallenge{}, blackboard.FlagCandidate{}, err
	}
	if !found {
		return blackboard.WorkbenchChallenge{}, blackboard.FlagCandidate{}, fmt.Errorf("%w: %d", ErrUnknownCandidate, candidateID)
	}
	if record.ChallengeID != challenge.ID {
		return blackboard.WorkbenchChallenge{}, blackboard.FlagCandidate{}, fmt.Errorf(
			"%w: candidate %d belongs to challenge %q", ErrUnknownCandidate, candidateID, record.ChallengeID)
	}
	return challenge, record, nil
}

func validateFlagLiteral(flag string) error {
	if flag == "" {
		return fmt.Errorf("%w: flag literal is required", ErrInvalidInput)
	}
	if len(flag) > maxFlagLiteralBytes {
		return fmt.Errorf("%w: flag literal exceeds %d bytes", ErrInvalidInput, maxFlagLiteralBytes)
	}
	if strings.ContainsAny(flag, "\r\n\x00") {
		return fmt.Errorf("%w: flag literal must be a single line", ErrInvalidInput)
	}
	return nil
}

func literalHash(flag string) string {
	sum := sha256.Sum256([]byte(flag))
	return hex.EncodeToString(sum[:])
}
