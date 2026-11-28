package workbench

import (
	"fmt"
	"strings"

	"cobble/internal/blackboard"
)

// Candidate is one proposed flag literal together with the reproducible evidence
// paths that ground it. Cobble core owns both records; this view only reads them.
type Candidate struct {
	blackboard.FlagCandidate
	Derivations []blackboard.FlagDerivation `json:"derivations"`
}

// CandidateLedger is the read-only flag view for one challenge: the candidate
// flags core persisted, their grounding derivations, and the submission ledger.
type CandidateLedger struct {
	ChallengeID string                  `json:"challenge_id"`
	Candidates  []Candidate             `json:"candidates"`
	Submissions []blackboard.Submission `json:"submissions"`
}

// Candidates reads the flag ledger for one Challenge.
//
// The flag literals are returned verbatim: this is the operator-facing workbench
// read, and a candidate the operator cannot read is one they cannot submit. The
// core event stream deliberately carries only the flag hash.
func (s *Service) Candidates(challengeID string, limit int) (CandidateLedger, error) {
	trimmed := strings.TrimSpace(challengeID)
	if trimmed == "" {
		return CandidateLedger{}, fmt.Errorf("%w: challenge id is required", ErrInvalidInput)
	}
	candidates, err := s.store.ListFlagCandidates(trimmed, limit)
	if err != nil {
		return CandidateLedger{}, err
	}
	submissions, err := s.store.ListSubmissions(trimmed, limit)
	if err != nil {
		return CandidateLedger{}, err
	}
	ledger := CandidateLedger{
		ChallengeID: trimmed,
		Candidates:  make([]Candidate, 0, len(candidates)),
		Submissions: submissions,
	}
	if ledger.Submissions == nil {
		ledger.Submissions = []blackboard.Submission{}
	}
	for _, candidate := range candidates {
		derivations, err := s.store.ListFlagDerivationsByCandidate(candidate.ID, limit)
		if err != nil {
			return CandidateLedger{}, err
		}
		if derivations == nil {
			derivations = []blackboard.FlagDerivation{}
		}
		ledger.Candidates = append(ledger.Candidates, Candidate{
			FlagCandidate: candidate,
			Derivations:   derivations,
		})
	}
	return ledger, nil
}
