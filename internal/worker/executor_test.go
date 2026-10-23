package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"cobble/internal/blackboard"
	"cobble/internal/tools"
)

type fakeProcessProvider struct {
	calls atomic.Int32
}

func (f *fakeProcessProvider) Run(_ context.Context, _ Options, _ blackboard.Intent) RunResult {
	f.calls.Add(1)
	return RunResult{Result: json.RawMessage(`{"tool":"file","status":"ok","exit_code":0,"stdout_bytes":2,"stderr_bytes":0,"max_rss_kb":1,"duration_ms":1,"summary":["ok"]}`)}
}

func TestChunkTextAndTags(t *testing.T) {
	text := "line1\nAuthorization: Bearer abc\nflag{test}\n"
	chunks := chunkText(text, 2, 1024)
	if len(chunks) == 0 {
		t.Fatal("no chunks")
	}
	tags := strings.Join(tagsFor(text), ",")
	if !strings.Contains(tags, "flag") || !strings.Contains(tags, "credential") {
		t.Fatalf("missing tags: %s", tags)
	}
}

func TestClassifyStderrDeduplicatesAndCounts(t *testing.T) {
	text := "warning: noisy\nwarning: noisy\nERROR: failed open\nTraceback: boom\n"
	errors, warnings, sig := ClassifyStderr(text)
	if errors != 2 || warnings != 1 {
		t.Fatalf("errors=%d warnings=%d", errors, warnings)
	}
	if sig == "" {
		t.Fatal("missing error signature")
	}
	if _, _, again := ClassifyStderr(text); again != sig {
		t.Fatalf("signature is not stable: %s != %s", sig, again)
	}
}

func TestCanonicalToolPreflight(t *testing.T) {
	t.Setenv("COBBLE_HARNESS_CANONICAL", "1")
	m := &tools.Manifest{Tools: []tools.Tool{{
		Name: "tshark",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"additionalProperties":false,
			"required":["path","mode"],
			"properties":{"path":{"type":"string"},"mode":{"type":"string"},"display_filter":{"type":"string"},"fields":{"type":"array"},"limit":{"type":"integer"}}
		}`),
	}}}
	e := &Executor{Opts: ExecutorOptions{Tools: m}}
	cases := []string{
		`{"tool":"tshark","params":{"args":["-r","x"]}}`,
		`{"tool":"tshark","params":{"path":"x","fields":["frame.number"]}}`,
		`{"tool":"tshark","params":{"path":"x","mode":"fields"}}`,
		`{"tool":"tshark","params":{"path":"x","mode":"display","filter":"tcp"}}`,
	}
	for _, payload := range cases {
		_, err := e.normalizeRunToolIntent(blackboard.Intent{Kind: "run_tool", Payload: payload})
		if err == nil {
			t.Fatalf("canonical preflight accepted invalid payload: %s", payload)
		}
	}
	_, err := e.normalizeRunToolIntent(blackboard.Intent{
		Kind:    "run_tool",
		Payload: `{"tool":"tshark","params":{"path":"x","mode":"fields","fields":["frame.number"],"display_filter":"tcp"}}`,
	})
	if err != nil {
		t.Fatalf("valid canonical tshark intent rejected: %v", err)
	}
}

func TestProcessProviderRunsClaimedIntent(t *testing.T) {
	board, err := blackboard.Open(filepath.Join(t.TempDir(), "parallel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer board.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := board.AddChallengeIntent(pid, "explore", "run_tool", `{"tool":"file","params":{"path":"x"}}`, ""); err != nil {
		t.Fatal(err)
	}
	manifest := &tools.Manifest{Tools: []tools.Tool{{
		Name: "file", Command: []string{"file"}, TimeoutS: 10, MaxMemoryMB: 50, MaxOutputBytes: 1024,
		InputSchema: json.RawMessage(`{"type":"object","required":["path"],"properties":{"path":{"type":"string"}}}`),
	}}}
	process := &fakeProcessProvider{}
	executor := &Executor{
		Opts:   ExecutorOptions{Process: process, Tools: manifest, MaxAttempts: 1},
		Board:  board,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	intent, ok, err := executor.ExecuteOne(context.Background())
	intents, listErr := board.ListIntents()
	if err != nil || listErr != nil || !ok || intents[0].Status != "done" || process.calls.Load() != 1 {
		t.Fatalf("intent=%+v ok=%v calls=%d err=%v list_err=%v", intent, ok, process.calls.Load(), err, listErr)
	}
}

func TestIndexFileStoresFullArtifactMetadata(t *testing.T) {
	board, err := blackboard.Open(filepath.Join(t.TempDir(), "artifact.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer board.Close()
	data := bytes.Repeat([]byte("artifact-preview-"), (1<<20)/len("artifact-preview-")+64)
	path := filepath.Join(t.TempDir(), "stdout.log")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	executor := &Executor{Board: board, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	executor.indexFile(blackboard.Intent{ID: 7, ChallengeID: "p1"}, "stdout", "strings", path)
	artifact, err := board.GetArtifact("intent-7-strings-stdout")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if artifact.Bytes != int64(len(data)) || artifact.SHA256 != fmt.Sprintf("%x", sum) {
		t.Fatalf("artifact metadata mismatch: bytes=%d sha=%s", artifact.Bytes, artifact.SHA256)
	}
	if !strings.Contains(artifact.Metadata, "preview_bytes") || !strings.Contains(artifact.Metadata, "total_bytes") {
		t.Fatalf("artifact metadata missing preview info: %s", artifact.Metadata)
	}
}
