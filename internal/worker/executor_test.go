package worker

import (
	"encoding/json"
	"strings"
	"testing"

	"cobble/internal/blackboard"
	"cobble/internal/tools"
)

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
