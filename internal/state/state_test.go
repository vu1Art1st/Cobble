package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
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
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if st.Phase != "running" || st.IntentID != 42 || st.Pid <= 0 {
		t.Fatalf("unexpected state: %+v", st)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file left behind: %v", err)
	}
}
