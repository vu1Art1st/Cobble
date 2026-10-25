package state

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/worker"
)

type fakeReplayProvider struct {
	calls int
	path  string
}

func (f *fakeReplayProvider) Run(context.Context, worker.Options, blackboard.Intent) worker.RunResult {
	f.calls++
	result, _ := json.Marshal(map[string]any{"stdout_path": f.path, "status": "ok"})
	return worker.RunResult{Result: result}
}

func TestVerifyCandidateUsesCachedBoundedReplay(t *testing.T) {
	b, err := blackboard.Open(filepath.Join(t.TempDir(), "verify.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "fan", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	intentID, err := b.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"python_script","params":{"code":"print(derive())"}}`, "derive")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddArtifact(blackboard.Artifact{
		ArtifactID: "a1", ChallengeID: pid, IntentID: intentID, Kind: "tool_stdout",
		Path: "data/tool-logs/a1.stdout", SHA256: "input-hash",
	}); err != nil {
		t.Fatal(err)
	}
	factID, err := b.AddFactReturningID(pid, "candidate flag: flag{derived}", "model", 0.9)
	if err != nil {
		t.Fatal(err)
	}
	candidateID, err := b.AddFlagCandidate(blackboard.FlagCandidate{
		ChallengeID: pid, SourceFactID: factID, Flag: "flag{derived}", Body: "derived", Status: "needs_replay",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddFlagDerivation(blackboard.FlagDerivation{
		ChallengeID: pid, CandidateID: candidateID, FactID: factID, IntentID: intentID, ArtifactID: "a1",
		Mode: "derived_script", ScriptSHA256: stableHash(`{"tool":"python_script","params":{"code":"print(derive())"}}`),
		InputSHA256: "input-hash", OutputSHA256: stableHash("flag{derived}"), Status: "recorded",
	}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "replay.stdout")
	if err := os.WriteFile(out, []byte("derived output: flag{derived}"), 0o600); err != nil {
		t.Fatal(err)
	}
	replay := &fakeReplayProvider{path: out}
	m := &Machine{
		Board:  b,
		Exec:   &worker.Executor{Opts: worker.ExecutorOptions{Self: "cobble", Script: "worker/main.py", Interpreter: "python3", DefaultMemMB: 128, DefaultCPUSec: 5}},
		Replay: replay,
		Cfg:    MachineConfig{FlagReplayMode: "fallback", FlagReplayTimeout: time.Second},
	}
	ok, err := m.verifyCandidateEvidence(context.Background(), pid, candidateFlag{ID: factID, Flag: "flag{derived}"})
	if err != nil || !ok {
		t.Fatalf("verification failed: ok=%v err=%v", ok, err)
	}
	if replay.calls != 1 {
		t.Fatalf("replay calls=%d want 1", replay.calls)
	}
	ok, err = m.verifyCandidateEvidence(context.Background(), pid, candidateFlag{ID: factID, Flag: "flag{derived}"})
	if err != nil || !ok {
		t.Fatalf("cached verification failed: ok=%v err=%v", ok, err)
	}
	if replay.calls != 1 {
		t.Fatalf("cached verification reran script: calls=%d", replay.calls)
	}
}
