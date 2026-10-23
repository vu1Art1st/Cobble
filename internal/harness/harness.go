// Package harness contains runtime-neutral helpers inspired by mature agent
// harnesses: append-only session events, prompt token estimation, stable
// action signatures, and progress/stagnation tracking.
package harness

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Event is one append-only model-visible/runtime event.
type Event struct {
	Seq       int64           `json:"seq"`
	Time      string          `json:"time"`
	Kind      string          `json:"kind"`
	PID       string          `json:"pid,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	PrevHash  string          `json:"prev_hash,omitempty"`
	EventHash string          `json:"event_hash"`
}

// SessionLog appends JSONL events and maintains a simple hash chain.
type SessionLog struct {
	mu       sync.Mutex
	path     string
	seq      int64
	prevHash string
	f        *os.File
}

// OpenSessionLog opens or creates an append-only session event log.
func OpenSessionLog(path string) (*SessionLog, error) {
	if path == "" {
		return nil, fmt.Errorf("harness: empty session log path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	var seq int64
	var prevHash string
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var e Event
			if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
				f.Close()
				return nil, fmt.Errorf("harness: parse existing session log: %w", err)
			}
			seq = e.Seq
			prevHash = e.EventHash
		}
		if err := sc.Err(); err != nil {
			f.Close()
			return nil, err
		}
		f.Close()
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &SessionLog{path: path, seq: seq, prevHash: prevHash, f: f}, nil
}

// Path returns the backing JSONL path.
func (s *SessionLog) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Close closes the backing file.
func (s *SessionLog) Close() error {
	if s == nil || s.f == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.f.Close()
	s.f = nil
	return err
}

// Append writes one event with monotonic sequence and hash chain.
func (s *SessionLog) Append(kind, pid string, payload any) error {
	if s == nil {
		return nil
	}
	raw := json.RawMessage("{}")
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw = b
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return fmt.Errorf("harness: session log closed")
	}
	s.seq++
	e := Event{
		Seq:      s.seq,
		Time:     time.Now().UTC().Format(time.RFC3339Nano),
		Kind:     kind,
		PID:      pid,
		Payload:  raw,
		PrevHash: s.prevHash,
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d\n%s\n%s\n%s\n%s", e.Seq, e.Kind, e.PID, e.PrevHash, raw)
	e.EventHash = hex.EncodeToString(h.Sum(nil))
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err := s.f.Write(append(line, '\n')); err != nil {
		return err
	}
	s.prevHash = e.EventHash
	return nil
}

// EstimateTokens is a conservative helper for context budgeting. Provider
// usage remains authoritative after a call.
func EstimateTokens(s string) int {
	if s == "" {
		return 0
	}
	b := len([]byte(s))
	if b <= 3 {
		return 1
	}
	return b/3 + 1
}

// StableHash returns a short stable hash for a JSON-compatible value.
func StableHash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte(fmt.Sprint(v))
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

// ActionSignature canonicalizes the action kinds Cobble currently permits.
func ActionSignature(kind, payload string) (string, error) {
	var p any
	if payload == "" {
		payload = "{}"
	}
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		return "", fmt.Errorf("action signature: %w", err)
	}
	canon, err := canonicalJSON(p)
	if err != nil {
		return "", err
	}
	return StableHash(map[string]any{"kind": kind, "payload": json.RawMessage(canon)}), nil
}

func canonicalJSON(v any) ([]byte, error) {
	return json.Marshal(v)
}

// ProgressState is per-challenge progress/stagnation state.
type ProgressState struct {
	Seen            map[string]bool `json:"seen,omitempty"`
	LooseSeen       map[string]int  `json:"loose_seen,omitempty"`
	NoYieldStreak   int             `json:"no_yield_streak"`
	DuplicateHits   int             `json:"duplicate_hits"`
	LastMessage     string          `json:"last_message,omitempty"`
	FirstEvidenceAt int64           `json:"first_evidence_at,omitempty"`
	LastEvidenceAt  int64           `json:"last_evidence_at,omitempty"`
}

// ProgressStore persists per-challenge stagnation state across restarts.
type ProgressStore interface {
	LoadProgress(pid string) (ProgressState, bool, error)
	SaveProgress(pid string, state ProgressState) error
}

// Progress tracks action duplication and evidence yield per challenge.
type Progress struct {
	mu     sync.Mutex
	states map[string]*ProgressState
	store  ProgressStore
	loaded map[string]bool
}

// NewProgress creates an empty progress tracker.
func NewProgress() *Progress {
	return &Progress{states: make(map[string]*ProgressState), loaded: make(map[string]bool)}
}

// SetStore attaches a durable store. Loading remains lazy per challenge.
func (p *Progress) SetStore(store ProgressStore) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.store = store
}

func (p *Progress) state(pid string) *ProgressState {
	if p.states == nil {
		p.states = make(map[string]*ProgressState)
	}
	if p.loaded == nil {
		p.loaded = make(map[string]bool)
	}
	if !p.loaded[pid] {
		p.loaded[pid] = true
		if p.store != nil {
			if loaded, ok, err := p.store.LoadProgress(pid); err == nil && ok {
				if loaded.Seen == nil {
					loaded.Seen = make(map[string]bool)
				}
				if loaded.LooseSeen == nil {
					loaded.LooseSeen = make(map[string]int)
				}
				p.states[pid] = &loaded
			}
		}
	}
	st := p.states[pid]
	if st == nil {
		st = &ProgressState{Seen: make(map[string]bool), LooseSeen: make(map[string]int)}
		p.states[pid] = st
	}
	return st
}

// Allow returns false for an exact duplicate action already planned/executed.
// Non-duplicate actions are marked as seen immediately so duplicate batches are
// suppressed before they reach the executor.
func (p *Progress) Allow(pid, kind, payload string) (string, bool) {
	if p == nil || pid == "" {
		return "", true
	}
	sig, err := ActionSignature(kind, payload)
	if err != nil || sig == "" {
		return sig, true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.state(pid)
	if loose := looseActionSignature(kind, payload); loose != "" {
		st.LooseSeen[loose]++
		if st.LooseSeen[loose] >= 3 {
			st.LastMessage = "near-duplicate action pattern repeated; change parameters or strategy"
		}
	}
	if st.Seen[sig] {
		st.DuplicateHits++
		st.LastMessage = "duplicate action suppressed: " + kind
		p.persistLocked(pid, st)
		return sig, false
	}
	st.Seen[sig] = true
	p.persistLocked(pid, st)
	return sig, true
}

// Observe records whether an executed action produced new facts/artifacts.
func (p *Progress) Observe(pid, sig string, yield bool) {
	if p == nil || pid == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.state(pid)
	if yield {
		st.NoYieldStreak = 0
		st.LastMessage = "last action produced new evidence"
		now := time.Now().Unix()
		if st.FirstEvidenceAt == 0 {
			st.FirstEvidenceAt = now
		}
		st.LastEvidenceAt = now
		p.persistLocked(pid, st)
		return
	}
	st.NoYieldStreak++
	switch {
	case st.NoYieldStreak >= 4:
		st.LastMessage = "stagnation: 4+ actions without new evidence; switch strategy or abandon"
	case st.NoYieldStreak >= 2:
		st.LastMessage = "stagnation: repeated actions without new evidence; use read_evidence/python_script or change hypothesis"
	default:
		st.LastMessage = "action produced no new evidence"
	}
	p.persistLocked(pid, st)
}

// Summary renders a compact warning for prompt context.
func (p *Progress) Summary(pid string) string {
	if p == nil || pid == "" {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.states[pid]
	if st == nil {
		return ""
	}
	parts := []string{}
	if st.DuplicateHits > 0 {
		parts = append(parts, fmt.Sprintf("duplicate actions suppressed=%d", st.DuplicateHits))
	}
	if st.NoYieldStreak > 0 {
		parts = append(parts, fmt.Sprintf("no-yield streak=%d", st.NoYieldStreak))
	}
	if st.LastMessage != "" {
		parts = append(parts, st.LastMessage)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ")
}

// Snapshot returns a copy of one challenge's progress state.
func (p *Progress) Snapshot(pid string) ProgressState {
	if p == nil || pid == "" {
		return ProgressState{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.state(pid)
	copyState := *st
	copyState.Seen = cloneBoolMap(st.Seen)
	copyState.LooseSeen = cloneIntMap(st.LooseSeen)
	return copyState
}

func (p *Progress) persistLocked(pid string, st *ProgressState) {
	if p.store == nil {
		return
	}
	copyState := *st
	copyState.Seen = cloneBoolMap(st.Seen)
	copyState.LooseSeen = cloneIntMap(st.LooseSeen)
	_ = p.store.SaveProgress(pid, copyState)
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	if src == nil {
		return nil
	}
	dst := make(map[string]bool, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func cloneIntMap(src map[string]int) map[string]int {
	if src == nil {
		return nil
	}
	dst := make(map[string]int, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

// SortedKeys is a small test-friendly helper.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func looseActionSignature(kind, payload string) string {
	var p map[string]any
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		return ""
	}
	tool, _ := p["tool"].(string)
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return StableHash(map[string]any{"kind": kind, "tool": tool, "keys": keys})
}
