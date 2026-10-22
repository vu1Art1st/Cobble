// Package tools loads the tool manifest: the single source of truth for
// which commands the worker may execute and with which resource seals.
package tools

import (
	"encoding/json"
	"fmt"
	"os"
)

// Tool is one whitelisted command.
type Tool struct {
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Command     []string        `json:"command"`
	Packages    []string        `json:"packages"`
	TimeoutS    int             `json:"timeout_s"`
	MaxMemoryMB int             `json:"max_memory_mb"`
	Tags        []string        `json:"tags"`
	Risk        string          `json:"risk"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Manifest is the tools/manifest.json document.
type Manifest struct {
	Version int    `json:"version"`
	Tools   []Tool `json:"tools"`
}

// LoadManifest reads and validates the manifest.
func LoadManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("tools: read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("tools: decode manifest: %w", err)
	}
	if len(m.Tools) == 0 {
		return nil, fmt.Errorf("tools: manifest has no tools")
	}
	seen := make(map[string]bool, len(m.Tools))
	for _, t := range m.Tools {
		if t.Name == "" {
			return nil, fmt.Errorf("tools: tool with empty name")
		}
		if seen[t.Name] {
			return nil, fmt.Errorf("tools: duplicate tool %q", t.Name)
		}
		seen[t.Name] = true
		if len(t.Command) == 0 {
			return nil, fmt.Errorf("tools: tool %q has no command", t.Name)
		}
		if t.TimeoutS <= 0 {
			t.TimeoutS = 30
		}
		if t.MaxMemoryMB <= 0 {
			t.MaxMemoryMB = 100
		}
	}
	return &m, nil
}

// Lookup finds a tool by name.
func (m *Manifest) Lookup(name string) (Tool, bool) {
	for _, t := range m.Tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}
