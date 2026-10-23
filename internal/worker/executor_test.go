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
