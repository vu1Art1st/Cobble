// Package state writes the liveness heartbeat file (state.json).
package state

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// State is the heartbeat document written atomically on every phase change.
type State struct {
	Version   string `json:"version"`
	Pid       int    `json:"pid"`
	StartedAt string `json:"started_at"`
	UpdatedAt string `json:"updated_at"`
	Phase     string `json:"phase"` // idle | running
	IntentID  int64  `json:"intent_id,omitempty"`
}

// Heartbeat serializes state.json writes.
type Heartbeat struct {
	mu   sync.Mutex
	path string
	st   State
}

// New creates a heartbeat writer for the given file path.
func New(path, version string) *Heartbeat {
	return &Heartbeat{
		path: path,
		st: State{
			Version:   version,
			Pid:       os.Getpid(),
			StartedAt: time.Now().UTC().Format(time.RFC3339),
			Phase:     "starting",
		},
	}
}

// Beat records the current phase and intended ID, then rewrites state.json.
func (h *Heartbeat) Beat(phase string, intentID int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Phase = phase
	h.st.IntentID = intentID
	h.st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return writeAtomic(h.path, h.st)
}

func writeAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
