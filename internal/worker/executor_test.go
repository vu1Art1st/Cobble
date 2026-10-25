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
	opts  Options
}

func (f *fakeProcessProvider) Run(_ context.Context, opts Options, _ blackboard.Intent) RunResult {
	f.calls.Add(1)
	f.opts = opts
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
	normalized, err := e.normalizeRunToolIntent(blackboard.Intent{
		Kind:    "run_tool",
		Payload: `{"tool":"tshark","params":{"path":"x","mode":"protocol_hierarchy","fields":"frame.number,tcp.srcport"}}`,
	})
	if err != nil {
		t.Fatalf("canonical tshark aliases rejected: %v", err)
	}
	var payload struct {
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal([]byte(normalized.Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Params["mode"] != "protocol-hierarchy" {
		t.Fatalf("mode alias not normalized: %+v", payload.Params)
	}
	if fields, ok := payload.Params["fields"].([]any); !ok || len(fields) != 2 {
		t.Fatalf("fields string not normalized: %+v", payload.Params["fields"])
	}

	manifest := &tools.Manifest{Tools: []tools.Tool{
		{
			Name:        "radare2",
			InputSchema: json.RawMessage(`{"type":"object","required":["path","commands"],"properties":{"path":{"type":"string"},"commands":{"type":"array"}}}`),
		},
		{
			Name:        "ghidra",
			InputSchema: json.RawMessage(`{"type":"object","required":["path","functions"],"properties":{"path":{"type":"string"},"functions":{"type":"array"},"export":{"type":"string"}}}`),
		},
	}}
	e = &Executor{Opts: ExecutorOptions{Tools: manifest}}
	normalized, err = e.normalizeRunToolIntent(blackboard.Intent{
		Kind:    "run_tool",
		Payload: `{"tool":"radare2","params":{"path":"x","commands":"aaa; axt @ str.Correct_Serial_"}}`,
	})
	if err != nil {
		t.Fatalf("radare2 command string rejected: %v", err)
	}
	payload.Params = nil
	if err := json.Unmarshal([]byte(normalized.Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if commands, ok := payload.Params["commands"].([]any); !ok || len(commands) != 2 {
		t.Fatalf("radare2 commands not normalized: %+v", payload.Params["commands"])
	}
	normalized, err = e.normalizeRunToolIntent(blackboard.Intent{
		Kind:    "run_tool",
		Payload: `{"tool":"ghidra","params":{"path":"x","functions":"main,0x401000","export":"decompile"}}`,
	})
	if err != nil {
		t.Fatalf("ghidra aliases rejected: %v", err)
	}
	payload.Params = nil
	if err := json.Unmarshal([]byte(normalized.Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if functions, ok := payload.Params["functions"].([]any); !ok || len(functions) != 2 {
		t.Fatalf("ghidra functions not normalized: %+v", payload.Params["functions"])
	}
	if payload.Params["export"] != "pseudocode" {
		t.Fatalf("ghidra export alias not normalized: %+v", payload.Params["export"])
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
	if process.opts.MaxOutputBytes != 1024 {
		t.Fatalf("tool output cap=%d want 1024", process.opts.MaxOutputBytes)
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

func TestReadEvidenceRecordsMatchedTextAsFact(t *testing.T) {
	board, err := blackboard.Open(filepath.Join(t.TempDir(), "read-evidence.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer board.Close()
	pid := "p1"
	if err := board.UpsertChallenge(blackboard.Challenge{PID: pid, Title: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := board.AddArtifact(blackboard.Artifact{
		ArtifactID: "artifact-1", ChallengeID: pid, IntentID: 1, Kind: "tool_stdout",
		Path: "data/tool-logs/1.stdout",
	}); err != nil {
		t.Fatal(err)
	}
	if err := board.AddArtifactChunk(blackboard.ArtifactChunk{
		ArtifactID: "artifact-1", ChallengeID: pid, Ordinal: 0,
		Text: "loop: imul ecx, ecx, 0x17cfb; cmp edx, 0x133",
	}); err != nil {
		t.Fatal(err)
	}
	intentID, err := board.AddChallengeIntent(pid, "reason", "read_evidence",
		`{"artifact_id":"artifact-1","query":"imul","limit":5}`, "read loop")
	if err != nil {
		t.Fatal(err)
	}
	intent, ok, err := board.ClaimPending()
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if intent.ID != intentID {
		t.Fatalf("claimed intent %d want %d", intent.ID, intentID)
	}
	executor := &Executor{Board: board, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	executor.executeReadEvidence(intent)
	facts, err := board.ListFacts(pid, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fact := range facts {
		if strings.Contains(fact.Content, "imul ecx, ecx, 0x17cfb") {
			found = true
		}
	}
	if !found {
		t.Fatalf("read_evidence did not publish matched text: %+v", facts)
	}
}
