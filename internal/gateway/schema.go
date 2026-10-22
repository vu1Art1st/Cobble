package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// ModelPlan is the strict JSON schema every model call must return. It is
// used by both the bootstrap (initial intents for 4 challenges) and the
// reason loop (new intents after fact changes).
type ModelPlan struct {
	Reasoning  string             `json:"reasoning"`
	Challenges []ChallengeVerdict `json:"challenges"`
}

// ChallengeVerdict is the model's decision for one challenge.
type ChallengeVerdict struct {
	PID            string          `json:"pid"`
	Verdict        string          `json:"verdict"` // continue | solved | abandon
	Reason         string          `json:"reason,omitempty"`
	CandidateFlags []string        `json:"candidate_flags,omitempty"`
	NewIntents     []PlannedIntent `json:"new_intents,omitempty"`
}

// PlannedIntent is one model-proposed intent.
type PlannedIntent struct {
	Direction string          `json:"direction"` // explore | reason | submit
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	Rationale string          `json:"rationale,omitempty"`
}

var validVerdicts = map[string]bool{"continue": true, "solved": true, "abandon": true}
var validDirections = map[string]bool{"explore": true, "reason": true, "submit": true}

// ParsePlan decodes a model response under the strict schema: unknown fields
// and invalid enum values are rejected so bad outputs never silently poison
// the blackboard.
func ParsePlan(data []byte) (*ModelPlan, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var plan ModelPlan
	if err := dec.Decode(&plan); err != nil {
		return nil, fmt.Errorf("gateway: plan json: %w", err)
	}
	if plan.Reasoning == "" {
		return nil, fmt.Errorf("gateway: plan missing reasoning")
	}
	if len(plan.Challenges) == 0 {
		return nil, fmt.Errorf("gateway: plan has no challenges")
	}
	for i, cv := range plan.Challenges {
		if cv.PID == "" {
			return nil, fmt.Errorf("gateway: challenge[%d] missing pid", i)
		}
		if !validVerdicts[cv.Verdict] {
			return nil, fmt.Errorf("gateway: challenge[%d] bad verdict %q", i, cv.Verdict)
		}
		if cv.Verdict == "abandon" && cv.Reason == "" {
			return nil, fmt.Errorf("gateway: challenge[%d] abandon without reason", i)
		}
		for j, pi := range cv.NewIntents {
			if !validDirections[pi.Direction] {
				return nil, fmt.Errorf("gateway: challenge[%d].intent[%d] bad direction %q", i, j, pi.Direction)
			}
			if pi.Kind == "" {
				return nil, fmt.Errorf("gateway: challenge[%d].intent[%d] missing kind", i, j)
			}
			if len(pi.Payload) == 0 {
				pi.Payload = json.RawMessage("{}")
				cv.NewIntents[j] = pi
			}
		}
	}
	return &plan, nil
}
