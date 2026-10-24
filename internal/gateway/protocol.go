package gateway

import "encoding/json"

// ToolCall is a provider-neutral model-proposed tool invocation. Provider
// adapters can map native function/tool calls or structured JSON decisions into
// this shape without leaking provider-specific fields into the orchestrator.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ToolResult is the provider-neutral observation returned after Cobble executes
// one tool call. Summary is model-visible; ArtifactRefs and Diagnostics point the
// model at exact evidence or actionable failure details without embedding every
// raw output byte in the conversation.
type ToolResult struct {
	CallID       string         `json:"call_id"`
	Name         string         `json:"name,omitempty"`
	Status       string         `json:"status"`
	Summary      string         `json:"summary,omitempty"`
	ArtifactRefs []string       `json:"artifact_refs,omitempty"`
	Error        string         `json:"error,omitempty"`
	Diagnostics  map[string]any `json:"diagnostics,omitempty"`
}

// StepDecision is the internal shape of one model turn in stepwise mode: either
// propose independent tool calls, or report a terminal judgement for the active
// challenge.
type StepDecision struct {
	Summary        string     `json:"summary,omitempty"`
	ToolCalls      []ToolCall `json:"tool_calls,omitempty"`
	Verdict        string     `json:"verdict,omitempty"`
	CandidateFlags []string   `json:"candidate_flags,omitempty"`
	Reason         string     `json:"reason,omitempty"`
}
