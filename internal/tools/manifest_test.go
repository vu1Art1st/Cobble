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
		{"name":"file","namespace":"case","category":"general","command":["/usr/bin/file"],"timeout_s":10,"max_memory_mb":50,"max_output_bytes":65536,"input_schema":{"type":"object","required":["path"],"properties":{"path":{"type":"string"}}}},
		{"name":"radare2","namespace":"reverse","category":"binary","command":["/usr/bin/r2","-2","-q"],"timeout_s":90,"max_memory_mb":280,"max_output_bytes":131072,"input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}
	]}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if tool, ok := m.Lookup("radare2"); !ok || tool.TimeoutS != 90 || tool.MaxMemoryMB != 280 || tool.MaxOutputBytes != 131072 {
		t.Fatalf("lookup: %+v ok=%v", tool, ok)
	}
	if _, ok := m.Lookup("sh"); ok {
		t.Fatal("sh must not be whitelisted")
	}
}

func TestLoadRejectsDuplicates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := `{"tools":[{"name":"x","namespace":"case","command":["/bin/x"],"timeout_s":1,"max_memory_mb":1,"max_output_bytes":1,"input_schema":{"type":"object","properties":{}}},{"name":"x","namespace":"case","command":["/bin/x"],"timeout_s":1,"max_memory_mb":1,"max_output_bytes":1,"input_schema":{"type":"object","properties":{}}}]}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadManifest(path); err == nil {
		t.Fatal("duplicate tool must be rejected")
	}
}

func TestLoadRejectsMissingResourceContracts(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"missing_output":    `{"tools":[{"name":"x","namespace":"case","command":["/bin/x"],"timeout_s":1,"max_memory_mb":1,"input_schema":{"type":"object","properties":{}}}]}`,
		"bad_schema":        `{"tools":[{"name":"x","namespace":"case","command":["/bin/x"],"timeout_s":1,"max_memory_mb":1,"max_output_bytes":1,"input_schema":{"type":"array"}}]}`,
		"missing_parent":    `{"tools":[{"name":"x","namespace":"case","command":["/bin/x"],"timeout_s":1,"max_memory_mb":1,"max_output_bytes":1,"input_schema":{"type":"object","required":["path"],"properties":{}}}]}`,
		"missing_namespace": `{"tools":[{"name":"x","command":["/bin/x"],"timeout_s":1,"max_memory_mb":1,"max_output_bytes":1,"input_schema":{"type":"object","properties":{}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name+".json")
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadManifest(path); err == nil {
				t.Fatal("invalid manifest accepted")
			}
		})
	}
}
