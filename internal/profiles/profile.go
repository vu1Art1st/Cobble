// Package profiles loads the single-repository full, contest, and mini contracts.
package profiles

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Manifest describes one build and runtime profile.
type Manifest struct {
	SchemaVersion string   `json:"schema_version"`
	Name          string   `json:"name"`
	ControlPlane  bool     `json:"control_plane"`
	Frontend      bool     `json:"frontend"`
	DSH           bool     `json:"dsh"`
	MemoryLimitMB int      `json:"memory_limit_mb"`
	Tools         []string `json:"tools"`
}

// allowedTools is the capability namespace vocabulary a profile may grant. It
// mirrors control-plane ToolName (control-plane/src/cobble/tools/contracts.py);
// only namespaces with backing worker tools are listed here.
var allowedTools = map[string]bool{
	"case": true, "device": true, "frida": true, "reverse": true,
	"network": true, "evidence": true, "shell": true, "web": true,
	"subagent": true,
}

// Namespaces returns the capability namespace vocabulary, sorted. It is the
// authority the tool manifest is checked against.
func Namespaces() []string {
	out := make([]string, 0, len(allowedTools))
	for name := range allowedTools {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Load reads profiles/<name>.yaml. The file is JSON-compatible structured data
// so the core does not need a YAML dependency.
func Load(directory, name string) (*Manifest, error) {
	if name != "full" && name != "contest" && name != "mini" {
		return nil, fmt.Errorf("profiles: unsupported profile %q", name)
	}
	path := filepath.Join(directory, name+".yaml")
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("profiles: open %s: %w", path, err)
	}
	defer file.Close()
	var manifest Manifest
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("profiles: decode %s: %w", path, err)
	}
	if manifest.SchemaVersion != "1.0" || manifest.Name != name {
		return nil, fmt.Errorf("profiles: invalid identity in %s", path)
	}
	if manifest.MemoryLimitMB <= 0 {
		return nil, fmt.Errorf("profiles: %s requires a positive memory limit", name)
	}
	if len(manifest.Tools) == 0 {
		return nil, fmt.Errorf("profiles: %s has no tools", name)
	}
	seen := map[string]bool{}
	for _, tool := range manifest.Tools {
		if !allowedTools[tool] || seen[tool] {
			return nil, fmt.Errorf("profiles: invalid or duplicate tool %q", tool)
		}
		seen[tool] = true
	}
	if name == "mini" {
		if manifest.ControlPlane || manifest.Frontend || manifest.DSH {
			return nil, fmt.Errorf("profiles: mini must not include control plane, frontend, or DSH")
		}
		for _, heavy := range []string{"device", "frida", "shell", "web", "subagent"} {
			if seen[heavy] {
				return nil, fmt.Errorf("profiles: mini must not include %s", heavy)
			}
		}
	}
	return &manifest, nil
}

// AllowsTool reports whether the profile exposes one tool namespace.
func (m *Manifest) AllowsTool(name string) bool {
	for _, tool := range m.Tools {
		if strings.EqualFold(tool, name) {
			return true
		}
	}
	return false
}
