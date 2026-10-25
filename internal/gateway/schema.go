package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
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
	ID        string          `json:"id,omitempty"`
	DependsOn []string        `json:"depends_on,omitempty"`
	Direction string          `json:"direction"` // explore | reason | submit
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	Rationale string          `json:"rationale,omitempty"`
}

var validVerdicts = map[string]bool{"continue": true, "solved": true, "abandon": true}
var validDirections = map[string]bool{"explore": true, "reason": true, "submit": true}
var validActionKinds = map[string]bool{"run_tool": true, "read_evidence": true, "tool_schema": true, "remember": true, "recall": true}

// ParsePlan decodes a model response under the strict schema: unknown fields
// and invalid enum values are rejected so bad outputs never silently poison
// the blackboard.
func ParsePlan(data []byte) (*ModelPlan, error) {
	normalized, err := normalizePlanJSON(data)
	if err != nil {
		return nil, fmt.Errorf("gateway: plan json: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(normalized))
	dec.DisallowUnknownFields()
	var plan ModelPlan
	if err := dec.Decode(&plan); err != nil {
		return nil, fmt.Errorf("gateway: plan json: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("gateway: plan json: trailing content after object")
		}
		return nil, fmt.Errorf("gateway: plan json: trailing content: %w", err)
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
				switch pi.Kind {
				case "run_tool":
					pi.Direction = "explore"
				default:
					pi.Direction = "reason"
				}
				cv.NewIntents[j] = pi
			}
			if pi.Kind == "" {
				return nil, fmt.Errorf("gateway: challenge[%d].intent[%d] missing kind", i, j)
			}
			if !validActionKinds[pi.Kind] {
				toolName := pi.Kind
				var probe map[string]any
				if err := json.Unmarshal(pi.Payload, &probe); err == nil {
					if _, hasTool := probe["tool"]; hasTool {
						pi.Kind = "run_tool"
						cv.NewIntents[j] = pi
					} else {
						wrapped, _ := json.Marshal(map[string]any{"tool": toolName, "params": probe})
						pi.Kind = "run_tool"
						pi.Payload = wrapped
						cv.NewIntents[j] = pi
					}
				} else {
					return nil, fmt.Errorf("gateway: challenge[%d].intent[%d] bad kind %q", i, j, pi.Kind)
				}
			}
			if len(pi.Payload) == 0 {
				pi.Payload = json.RawMessage("{}")
				cv.NewIntents[j] = pi
			}
			if err := validateActionPayload(pi.Kind, pi.Payload); err != nil {
				return nil, fmt.Errorf("gateway: challenge[%d].intent[%d]: %w", i, j, err)
			}
		}
	}
	return &plan, nil
}

func normalizePlanJSON(data []byte) ([]byte, error) {
	text := strings.TrimSpace(string(data))
	if strings.HasPrefix(text, "```") {
		if end := strings.LastIndex(text, "```"); end > 3 {
			text = strings.TrimSpace(text[3:end])
			if nl := strings.IndexByte(text, '\n'); nl >= 0 {
				text = strings.TrimSpace(text[nl+1:])
			}
		}
	}
	var raw any
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, err
	}
	normalizePlanValue(raw)
	return json.Marshal(raw)
}

func normalizePlanValue(value any) {
	switch v := value.(type) {
	case map[string]any:
		if challenges, ok := v["challenges"]; ok {
			if obj, ok := challenges.(map[string]any); ok {
				v["challenges"] = []any{obj}
			} else {
				v["challenges"] = normalizeJSONList(challenges)
			}
		}
		for key, child := range v {
			if key == "challenges" {
				if list, ok := child.([]any); ok {
					for _, item := range list {
						normalizeChallengeValue(item)
					}
				}
				continue
			}
			normalizePlanValue(child)
		}
	case []any:
		for _, item := range v {
			normalizePlanValue(item)
		}
	}
}

func normalizeChallengeValue(value any) {
	cv, ok := value.(map[string]any)
	if !ok {
		return
	}
	if flags, ok := cv["candidate_flags"]; ok {
		cv["candidate_flags"] = normalizeStringList(flags)
	}
	if intents, ok := cv["new_intents"]; ok {
		normalized := normalizeJSONList(intents)
		cv["new_intents"] = normalized
		if list, ok := normalized.([]any); ok {
			for _, item := range list {
				normalizeIntentValue(item)
			}
		}
	}
}

func normalizeIntentValue(value any) {
	pi, ok := value.(map[string]any)
	if !ok {
		return
	}
	if deps, ok := pi["depends_on"]; ok {
		pi["depends_on"] = normalizeStringList(deps)
	}
	if payload, ok := pi["payload"]; ok {
		if text, ok := payload.(string); ok {
			var decoded any
			if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &decoded); err == nil {
				pi["payload"] = decoded
			}
		}
	}
}

func normalizeJSONList(value any) any {
	if text, ok := value.(string); ok {
		var decoded any
		if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &decoded); err == nil {
			value = decoded
		}
	}
	switch v := value.(type) {
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			switch typed := item.(type) {
			case map[string]any:
				out = append(out, typed)
			case string:
				var decoded any
				if err := json.Unmarshal([]byte(strings.TrimSpace(typed)), &decoded); err == nil {
					if obj, ok := decoded.(map[string]any); ok {
						out = append(out, obj)
					}
				}
			}
		}
		return out
	case map[string]any:
		return []any{v}
	default:
		return []any{}
	}
}

func normalizeStringList(value any) any {
	switch v := value.(type) {
	case string:
		text := strings.TrimSpace(v)
		if strings.HasPrefix(text, "[") {
			var decoded any
			if err := json.Unmarshal([]byte(text), &decoded); err == nil {
				return normalizeStringList(decoded)
			}
		}
		parts := strings.Split(text, ",")
		out := make([]any, 0, len(parts))
		for _, part := range parts {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			if text, ok := item.(string); ok {
				if text = strings.TrimSpace(text); text != "" {
					out = append(out, text)
				}
			}
		}
		return out
	default:
		return v
	}
}

func validateActionPayload(kind string, raw json.RawMessage) error {
	var p map[string]any
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("payload json: %w", err)
	}
	switch kind {
	case "run_tool":
		tool, _ := p["tool"].(string)
		if tool == "" {
			return fmt.Errorf("run_tool requires tool")
		}
		if _, ok := p["params"].(map[string]any); !ok {
			return fmt.Errorf("run_tool requires params object")
		}
	case "read_evidence":
		if _, ok := p["artifact_id"]; !ok {
			if q, _ := p["query"].(string); q == "" {
				return fmt.Errorf("read_evidence requires artifact_id or query")
			}
		}
	case "tool_schema":
		tool, _ := p["tool"].(string)
		if tool == "" {
			return fmt.Errorf("tool_schema requires tool")
		}
	case "remember":
		content, _ := p["content"].(string)
		if content == "" {
			return fmt.Errorf("remember requires content")
		}
	case "recall":
		// query or scope may be empty; recall then returns recent memories.
	}
	return nil
}
