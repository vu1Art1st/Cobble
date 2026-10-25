// Package state writes the liveness heartbeat file (state.json).
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Counters is the bounded runtime signal set exposed to the self-heal
// supervisor. They are intentionally cheap to read from state.json.
type Counters struct {
	IntentsDone    int64  `json:"intents_done"`
	IntentsFailed  int64  `json:"intents_failed"`
	ToolErrors     int64  `json:"tool_errors"`
	ToolWarnings   int64  `json:"tool_warnings"`
	ModelErrors    int64  `json:"model_errors"`
	PlatformErrors int64  `json:"platform_errors"`
	LastError      string `json:"last_error,omitempty"`
}

// State is the heartbeat document written atomically on every phase change.
type State struct {
	Version       string   `json:"version"`
	Pid           int      `json:"pid"`
	StartedAt     string   `json:"started_at"`
	UpdatedAt     string   `json:"updated_at"`
	ProgressAt    string   `json:"progress_at,omitempty"`
	Phase         string   `json:"phase"` // starting | waiting_challenges | fetch | bootstrap | execute | reason | submit | wrapup | ended
	IntentID      int64    `json:"intent_id,omitempty"`
	RoundDeadline string   `json:"round_deadline,omitempty"`
	Armed         bool     `json:"armed"`
	HasWork       bool     `json:"has_work"`
	Counters      Counters `json:"counters"`
}

// Heartbeat serializes state.json writes.
type Heartbeat struct {
	mu   sync.Mutex
	path string
	st   State
}

// New creates a heartbeat writer for the given file path.
func New(path, version string) *Heartbeat {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return &Heartbeat{
		path: path,
		st: State{
			Version:    version,
			Pid:        os.Getpid(),
			StartedAt:  now,
			ProgressAt: now,
			Phase:      "starting",
			Armed:      false,
			HasWork:    true,
		},
	}
}

// Beat records the current phase and intended ID, then rewrites state.json.
func (h *Heartbeat) Beat(phase string, intentID int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	changed := h.st.Phase != phase || h.st.IntentID != intentID
	h.st.Phase = phase
	h.st.IntentID = intentID
	now := time.Now().UTC().Format(time.RFC3339Nano)
	h.st.UpdatedAt = now
	if changed {
		h.st.ProgressAt = now
	}
	return writeAtomic(h.path, h.st)
}

// SetRoundDeadline pins the current round's hard deadline.
func (h *Heartbeat) SetRoundDeadline(deadline time.Time) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.RoundDeadline = deadline.UTC().Format(time.RFC3339Nano)
	h.st.Armed = true
	h.st.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return writeAtomic(h.path, h.st)
}

// ClearRoundDeadline marks the process as waiting for the contest platform to
// publish challenges. It intentionally removes any stale deadline from a
// previous run so the supervisor does not stop while the agent is unarmed.
func (h *Heartbeat) ClearRoundDeadline() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.RoundDeadline = ""
	h.st.Armed = false
	h.st.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return writeAtomic(h.path, h.st)
}

// SetWork reports whether the machine still has actionable work. It is used
// by the stall detector to avoid treating an idle/solved round as a hang.
func (h *Heartbeat) SetWork(hasWork bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.HasWork = hasWork
	h.st.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return writeAtomic(h.path, h.st)
}

// AddCounters atomically adds runtime counters and records the latest error.
func (h *Heartbeat) AddCounters(delta Counters) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Counters.IntentsDone += delta.IntentsDone
	h.st.Counters.IntentsFailed += delta.IntentsFailed
	h.st.Counters.ToolErrors += delta.ToolErrors
	h.st.Counters.ToolWarnings += delta.ToolWarnings
	h.st.Counters.ModelErrors += delta.ModelErrors
	h.st.Counters.PlatformErrors += delta.PlatformErrors
	if delta.LastError != "" {
		h.st.Counters.LastError = delta.LastError
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	h.st.UpdatedAt = now
	h.st.ProgressAt = now
	return writeAtomic(h.path, h.st)
}

// Progress marks user-visible model or tool activity without changing phase.
// It keeps long, healthy streaming calls from being classified as stalls.
func (h *Heartbeat) Progress() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	h.st.UpdatedAt = now
	h.st.ProgressAt = now
	return writeAtomic(h.path, h.st)
}

// Snapshot returns a copy of the current heartbeat state.
func (h *Heartbeat) Snapshot() State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.st
}

func writeAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
