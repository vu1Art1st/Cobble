package tools

import (
	"reflect"
	"testing"
)

func testManifest() *Manifest {
	return &Manifest{Version: 1, Tools: []Tool{
		{Name: "file", Namespace: "case"},
		{Name: "strings", Namespace: "case"},
		{Name: "binwalk", Namespace: "case"},
		{Name: "radare2", Namespace: "reverse"},
		{Name: "ghidra", Namespace: "reverse"},
		{Name: "tshark", Namespace: "network"},
		{Name: "log_analysis", Namespace: "evidence"},
		{Name: "curl", Namespace: "web"},
	}}
}

func names(m *Manifest) []string {
	out := make([]string, 0, len(m.Tools))
	for _, tool := range m.Tools {
		out = append(out, tool.Name)
	}
	return out
}

func TestFilterSelectsByNamespace(t *testing.T) {
	filtered, unmatched := testManifest().Filter([]string{"reverse", "network"})
	if len(unmatched) != 0 {
		t.Fatalf("unexpected unmatched namespaces: %v", unmatched)
	}
	want := []string{"radare2", "ghidra", "tshark"}
	if got := names(filtered); !reflect.DeepEqual(got, want) {
		t.Fatalf("filtered=%v want %v", got, want)
	}
	if filtered.Version != 1 {
		t.Fatalf("version not carried over: %d", filtered.Version)
	}
}

// Regression guard for the P0 defect: profiles grant capability namespaces, so
// passing a concrete tool name must not silently select anything. It must show
// up as an unmatched namespace instead.
func TestFilterDoesNotMatchToolNames(t *testing.T) {
	filtered, unmatched := testManifest().Filter([]string{"case", "tshark", "file"})
	if got := names(filtered); !reflect.DeepEqual(got, []string{"file", "strings", "binwalk"}) {
		t.Fatalf("tool names leaked into namespace matching: %v", got)
	}
	want := []string{"tshark", "file"}
	if !reflect.DeepEqual(unmatched, want) {
		t.Fatalf("unmatched=%v want %v", unmatched, want)
	}
}

func TestFilterReportsUnmatchedInDeclarationOrderWithoutDuplicates(t *testing.T) {
	_, unmatched := testManifest().Filter([]string{"shell", "case", "subagent", "shell", ""})
	want := []string{"shell", "subagent"}
	if !reflect.DeepEqual(unmatched, want) {
		t.Fatalf("unmatched=%v want %v", unmatched, want)
	}
}

func TestFilterAllUnmatchedYieldsEmptyManifest(t *testing.T) {
	filtered, unmatched := testManifest().Filter([]string{"device", "frida"})
	if len(filtered.Tools) != 0 {
		t.Fatalf("expected empty manifest, got %v", names(filtered))
	}
	if !reflect.DeepEqual(unmatched, []string{"device", "frida"}) {
		t.Fatalf("unmatched=%v", unmatched)
	}
}

func TestNamespacesIsSortedAndDistinct(t *testing.T) {
	want := []string{"case", "evidence", "network", "reverse", "web"}
	if got := testManifest().Namespaces(); !reflect.DeepEqual(got, want) {
		t.Fatalf("namespaces=%v want %v", got, want)
	}
}
