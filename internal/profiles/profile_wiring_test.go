package profiles

import (
	"path/filepath"
	"testing"

	"cobble/internal/tools"
)

// TestRepositoryProfilesExposeWorkerTools is the regression guard for the P0
// defect: profiles declare capability namespaces while the worker manifest was
// filtered by concrete tool name, so every repository profile resolved to zero
// tools and `cobble run` exited with "profile exposes no tools" on startup.
//
// It exercises the real repository artifacts, so a namespace typo in
// tools/manifest.json or a profile that stops resolving to tools fails the build.
func TestRepositoryProfilesExposeWorkerTools(t *testing.T) {
	root := filepath.Join("..", "..")
	manifest, err := tools.LoadManifest(filepath.Join(root, "tools", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}

	vocabulary := map[string]bool{}
	for _, ns := range Namespaces() {
		vocabulary[ns] = true
	}
	// A namespace in the manifest that is absent from the profile vocabulary
	// would silently remove that tool from every profile.
	for _, ns := range manifest.Namespaces() {
		if !vocabulary[ns] {
			t.Fatalf("manifest namespace %q is not in the profile vocabulary %v", ns, Namespaces())
		}
	}

	resolved := map[string][]string{}
	for _, name := range []string{"full", "contest", "mini"} {
		profile, err := Load(filepath.Join(root, "profiles"), name)
		if err != nil {
			t.Fatal(err)
		}
		filtered, _ := manifest.Filter(profile.Tools)
		if len(filtered.Tools) == 0 {
			t.Fatalf("profile %q exposes no worker tools (declared %v)", name, profile.Tools)
		}
		granted := map[string]bool{}
		for _, ns := range profile.Tools {
			granted[ns] = true
		}
		toolNames := make([]string, 0, len(filtered.Tools))
		for _, tool := range filtered.Tools {
			// Every selected tool must be justified by a granted namespace.
			if !granted[tool.Namespace] {
				t.Fatalf("profile %q selected tool %q from ungranted namespace %q", name, tool.Name, tool.Namespace)
			}
			toolNames = append(toolNames, tool.Name)
		}
		resolved[name] = toolNames
	}

	// The end-to-end mock round drives `strings`, so contest must expose it or
	// scripts/m4_test.sh can never pass.
	if !contains(resolved["contest"], "strings") {
		t.Fatalf("contest must expose strings, got %v", resolved["contest"])
	}
	// The `web` namespace is declared by full only; the gate must be observable.
	if !contains(resolved["full"], "curl") {
		t.Fatalf("full must expose curl, got %v", resolved["full"])
	}
	for _, name := range []string{"contest", "mini"} {
		if contains(resolved[name], "curl") {
			t.Fatalf("profile %q must not expose the web-only tool curl: %v", name, resolved[name])
		}
	}
}

func contains(haystack []string, needle string) bool {
	for _, item := range haystack {
		if item == needle {
			return true
		}
	}
	return false
}

// TestUnknownNamespaceNeverResolves documents that an unknown capability is
// reported as unmatched instead of silently granting tools.
func TestUnknownNamespaceNeverResolves(t *testing.T) {
	manifest, err := tools.LoadManifest(filepath.Join("..", "..", "tools", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	filtered, unmatched := manifest.Filter([]string{"not_a_namespace"})
	if len(filtered.Tools) != 0 {
		t.Fatalf("unknown namespace granted %d tools", len(filtered.Tools))
	}
	if len(unmatched) != 1 || unmatched[0] != "not_a_namespace" {
		t.Fatalf("unmatched=%v", unmatched)
	}
}
