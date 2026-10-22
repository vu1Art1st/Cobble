package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndLookup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := `{"version":1,"tools":[
		{"name":"file","category":"general","command":["/usr/bin/file"],"timeout_s":10,"max_memory_mb":50},
		{"name":"radare2","category":"binary","command":["/usr/bin/r2","-2","-q"],"timeout_s":90,"max_memory_mb":280}
	]}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if tool, ok := m.Lookup("radare2"); !ok || tool.TimeoutS != 90 || tool.MaxMemoryMB != 280 {
		t.Fatalf("lookup: %+v ok=%v", tool, ok)
	}
	if _, ok := m.Lookup("sh"); ok {
		t.Fatal("sh must not be whitelisted")
	}
}

func TestLoadRejectsDuplicates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := `{"tools":[{"name":"x","command":["/bin/x"]},{"name":"x","command":["/bin/x"]}]}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil {
		t.Fatal("duplicate tool must be rejected")
	}
}
