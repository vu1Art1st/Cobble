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

func TestNormalizeRunToolIntentRepairsSchemaAliases(t *testing.T) {
	e := &Executor{Opts: ExecutorOptions{Tools: &tools.Manifest{Tools: []tools.Tool{{
		Name: "unzip", InputSchema: []byte(`{"type":"object","required":["archive","action"]}`),
	}}}}}
	it, err := e.normalizeRunToolIntent(blackboard.Intent{Payload: `{"tool":"unzip","params":{"file":"a.zip","output_dir":"out"}}`})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal([]byte(it.Payload), &out); err != nil {
		t.Fatal(err)
	}
	if out.Params["archive"] != "a.zip" || out.Params["dest"] != "out" || out.Params["action"] != "extract" {
		t.Fatalf("normalized params=%+v", out.Params)
	}
}
