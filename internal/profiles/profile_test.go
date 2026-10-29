package profiles

import (
	"path/filepath"
	"testing"
)

func TestRepositoryProfiles(t *testing.T) {
	root := filepath.Join("..", "..", "profiles")
	full, err := Load(root, "full")
	if err != nil {
		t.Fatal(err)
	}
	if !full.ControlPlane || !full.Frontend || !full.AllowsTool("shell") || !full.AllowsTool("subagent") {
		t.Fatalf("unexpected full profile: %+v", full)
	}
	contest, err := Load(root, "contest")
	if err != nil {
		t.Fatal(err)
	}
	if contest.ControlPlane || contest.Frontend || contest.DSH {
		t.Fatalf("contest must stay headless: %+v", contest)
	}
	mini, err := Load(root, "mini")
	if err != nil {
		t.Fatal(err)
	}
	if mini.MemoryLimitMB > 1024 || mini.AllowsTool("frida") || mini.AllowsTool("web") {
		t.Fatalf("unexpected mini profile: %+v", mini)
	}
}

func TestRejectsUnknownProfile(t *testing.T) {
	if _, err := Load(filepath.Join("..", "..", "profiles"), "../full"); err == nil {
		t.Fatal("expected path traversal rejection")
	}
}
