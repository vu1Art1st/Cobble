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
	Name           string          `json:"name"`
	Category       string          `json:"category"`
	Command        []string        `json:"command"`
	Packages       []string        `json:"packages"`
	TimeoutS       int             `json:"timeout_s"`
	MaxMemoryMB    int             `json:"max_memory_mb"`
	MaxOutputBytes int64           `json:"max_output_bytes"`
	Tags           []string        `json:"tags"`
	Risk           string          `json:"risk"`
	InputSchema    json.RawMessage `json:"input_schema"`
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
			return nil, fmt.Errorf("tools: tool %q must declare a positive timeout_s", t.Name)
		}
		if t.MaxMemoryMB <= 0 {
			return nil, fmt.Errorf("tools: tool %q must declare a positive max_memory_mb", t.Name)
		}
		if t.MaxOutputBytes <= 0 {
			return nil, fmt.Errorf("tools: tool %q must declare a positive max_output_bytes", t.Name)
		}
		if err := validateInputSchema(t); err != nil {
			return nil, err
		}
	}
	return &m, nil
}

func validateInputSchema(t Tool) error {
	if len(t.InputSchema) == 0 {
		return fmt.Errorf("tools: tool %q has no input_schema", t.Name)
	}
	var schema struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
		return fmt.Errorf("tools: tool %q input_schema: %w", t.Name, err)
	}
	if schema.Type != "object" {
		return fmt.Errorf("tools: tool %q input_schema type must be object", t.Name)
	}
	for _, name := range schema.Required {
		if _, ok := schema.Properties[name]; !ok {
			return fmt.Errorf("tools: tool %q required param %q is not declared", t.Name, name)
		}
	}
	return nil
}

// Filter returns a manifest containing only the named tool namespaces.
func (m *Manifest) Filter(names []string) *Manifest {
	allowed := make(map[string]bool, len(names))
	for _, name := range names {
		allowed[name] = true
	}
	filtered := &Manifest{Version: m.Version}
	for _, tool := range m.Tools {
		if allowed[tool.Name] {
			filtered.Tools = append(filtered.Tools, tool)
		}
	}
	return filtered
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
