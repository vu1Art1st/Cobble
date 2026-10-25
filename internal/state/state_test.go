package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBeatWritesAtomicState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	hb := New(path, "test")
	if err := hb.Beat("idle", 0); err != nil {
		t.Fatalf("beat: %v", err)
	}
	if err := hb.Beat("running", 42); err != nil {
		t.Fatalf("beat: %v", err)
	}
	if err := hb.SetRoundDeadline(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("deadline: %v", err)
	}
	if err := hb.AddCounters(Counters{IntentsFailed: 2, ToolErrors: 3, LastError: "boom"}); err != nil {
		t.Fatalf("counters: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if st.Phase != "running" || st.IntentID != 42 || st.Pid <= 0 ||
		st.RoundDeadline != "2030-01-01T00:00:00Z" ||
		st.Counters.IntentsFailed != 2 || st.Counters.ToolErrors != 3 ||
		st.Counters.LastError != "boom" {
		t.Fatalf("unexpected state: %+v", st)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file left behind: %v", err)
	}
}

func TestProgressRefreshesLivenessTimestamps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	hb := New(path, "test")
	if err := hb.Beat("reason", 7); err != nil {
		t.Fatal(err)
	}
	before := hb.Snapshot()
	time.Sleep(2 * time.Millisecond)
	if err := hb.Progress(); err != nil {
		t.Fatal(err)
	}
	after := hb.Snapshot()
	if after.UpdatedAt == before.UpdatedAt || after.ProgressAt == before.ProgressAt {
		t.Fatalf("progress timestamps did not advance: before=%+v after=%+v", before, after)
	}
}
