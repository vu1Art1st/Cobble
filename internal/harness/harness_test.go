package harness

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionLogHashChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	log, err := OpenSessionLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append("one", "p1", map[string]any{"v": 1}); err != nil {
		t.Fatal(err)
	}
	if err := log.Append("two", "p1", map[string]any{"v": 2}); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	log, err = OpenSessionLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Append("three", "p1", map[string]any{"v": 3}); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var events []Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	if len(events) != 3 || events[0].Seq != 1 || events[1].Seq != 2 || events[2].Seq != 3 {
		t.Fatalf("bad events: %+v", events)
	}
	if events[1].PrevHash != events[0].EventHash || events[2].PrevHash != events[1].EventHash {
		t.Fatalf("hash chain broken: %+v", events)
	}
}

func TestProgressSuppressesDuplicateAndTracksStagnation(t *testing.T) {
	p := NewProgress()
	if _, ok := p.Allow("p1", "run_tool", `{"tool":"file","params":{}}`); !ok {
		t.Fatal("first action should be allowed")
	}
	if _, ok := p.Allow("p1", "run_tool", `{"tool":"file","params":{}}`); ok {
		t.Fatal("duplicate action should be suppressed")
	}
	p.Observe("p1", "sig", false)
	p.Observe("p1", "sig", false)
	if got := p.Summary("p1"); got == "" {
		t.Fatal("expected stagnation summary")
	}
}

type memoryProgressStore struct {
	states map[string]ProgressState
}

func (m *memoryProgressStore) LoadProgress(pid string) (ProgressState, bool, error) {
	state, ok := m.states[pid]
	return state, ok, nil
}

func (m *memoryProgressStore) SaveProgress(pid string, state ProgressState) error {
	if m.states == nil {
		m.states = make(map[string]ProgressState)
	}
	m.states[pid] = state
	return nil
}

func TestProgressSurvivesRestartAndRecordsEvidenceTimestamps(t *testing.T) {
	store := &memoryProgressStore{}
	first := NewProgress()
	first.SetStore(store)
	first.Allow("p1", "run_tool", `{"tool":"file","params":{}}`)
	first.Allow("p1", "run_tool", `{"tool":"file","params":{}}`)
	first.Observe("p1", "sig", false)
	first.Observe("p1", "sig", true)

	second := NewProgress()
	second.SetStore(store)
	state := second.Snapshot("p1")
	if state.DuplicateHits != 1 || state.NoYieldStreak != 0 {
		t.Fatalf("progress not restored: %+v", state)
	}
	if state.FirstEvidenceAt == 0 || state.LastEvidenceAt == 0 {
		t.Fatalf("evidence timestamps missing: %+v", state)
	}
	if !state.Seen[stableActionSignatureForTest("run_tool", `{"tool":"file","params":{}}`)] {
		t.Fatalf("seen action not restored: %+v", state.Seen)
	}
}

func stableActionSignatureForTest(kind, payload string) string {
	sig, _ := ActionSignature(kind, payload)
	return sig
}
