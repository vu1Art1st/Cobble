package worker

import (
	"strings"
	"testing"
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
