package blackboard

import (
	"path/filepath"
	"testing"
)

func TestArtifactModelAndToolMetrics(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "v4.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid := "65711f4e2b1c3d4e5f607182"
	if err := b.UpsertChallenge(Challenge{PID: pid, Title: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddArtifact(Artifact{ArtifactID: "a1", ChallengeID: pid, Kind: "stdout", Path: "/tmp/a1", Bytes: 10}); err != nil {
		t.Fatal(err)
	}
	if err := b.AddArtifactChunk(ArtifactChunk{ArtifactID: "a1", ChallengeID: pid, Ordinal: 0, Text: "Authorization: flag{abc}"}); err != nil {
		t.Fatal(err)
	}
	if n, err := b.CountArtifacts(pid); err != nil || n != 1 {
		t.Fatalf("artifact count=%d err=%v", n, err)
	}
	if chunks, err := b.SearchArtifactChunks(pid, "flag", 10); err != nil || len(chunks) != 1 {
		t.Fatalf("chunks=%+v err=%v", chunks, err)
	}
	if err := b.AddModelCall(ModelCall{CallID: "c1", ChallengeID: pid, TotalTokens: 12}); err != nil {
		t.Fatal(err)
	}
	if err := b.AddToolMetric(ToolMetric{ChallengeID: pid, IntentID: 1, ActionSignature: "sig", Yielded: 1}); err != nil {
		t.Fatal(err)
	}
}
