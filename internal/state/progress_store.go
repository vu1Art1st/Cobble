package state

import (
	"encoding/json"
	"fmt"

	"cobble/internal/blackboard"
	"cobble/internal/harness"
)

// ProgressStore adapts the blackboard's generic snapshot row to harness state.
type ProgressStore struct {
	Board *blackboard.Blackboard
}

func (s *ProgressStore) LoadProgress(pid string) (harness.ProgressState, bool, error) {
	raw, firstEvidenceAt, lastEvidenceAt, ok, err := s.Board.LoadProgressState(pid)
	if err != nil || !ok {
		return harness.ProgressState{}, ok, err
	}
	var state harness.ProgressState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return harness.ProgressState{}, false, fmt.Errorf("decode progress for %s: %w", pid, err)
	}
	state.FirstEvidenceAt = firstEvidenceAt
	state.LastEvidenceAt = lastEvidenceAt
	return state, true, nil
}

func (s *ProgressStore) SaveProgress(pid string, state harness.ProgressState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return s.Board.SaveProgressState(pid, string(raw), state.FirstEvidenceAt, state.LastEvidenceAt)
}
