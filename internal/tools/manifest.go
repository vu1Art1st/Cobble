// Package tools loads the tool manifest: the single source of truth for
// which commands the worker may execute and with which resource seals.
package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

// Tool is one whitelisted command.
//
// Namespace is the capability namespace the tool belongs to. It is the value
// profiles/*.yaml list in their "tools" field and it deliberately differs from
// Name: Name identifies one executable command, Namespace identifies the
// capability a profile grants. A tool has exactly one primary namespace.
type Tool struct {
	Name           string          `json:"name"`
	Namespace      string          `json:"namespace"`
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
		if t.Namespace == "" {
			return nil, fmt.Errorf("tools: tool %q has no namespace", t.Name)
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

// Filter returns a manifest holding only the tools exposed by the given
// capability namespaces (the profile vocabulary: case/reverse/network/...).
//
// Namespaces are matched against Tool.Namespace, never against Tool.Name: a
// profile grants capabilities, while Tool.Name identifies one executable.
// Namespaces that match no tool are returned in unmatched, preserving
// declaration order and dropping duplicates, so a caller can report
// declared-but-unavailable capabilities instead of silently shipping an empty
// manifest.
func (m *Manifest) Filter(namespaces []string) (*Manifest, []string) {
	allowed := make(map[string]bool, len(namespaces))
	order := make([]string, 0, len(namespaces))
	for _, ns := range namespaces {
		if ns == "" || allowed[ns] {
			continue
		}
		allowed[ns] = true
		order = append(order, ns)
	}
	filtered := &Manifest{Version: m.Version}
	matched := make(map[string]bool, len(order))
	for _, tool := range m.Tools {
		if allowed[tool.Namespace] {
			filtered.Tools = append(filtered.Tools, tool)
			matched[tool.Namespace] = true
		}
	}
	unmatched := make([]string, 0, len(order))
	for _, ns := range order {
		if !matched[ns] {
			unmatched = append(unmatched, ns)
		}
	}
	return filtered, unmatched
}

// Namespaces returns the distinct namespaces present in the manifest, sorted.
func (m *Manifest) Namespaces() []string {
	seen := make(map[string]bool, len(m.Tools))
	names := make([]string, 0, len(m.Tools))
	for _, tool := range m.Tools {
		if tool.Namespace == "" || seen[tool.Namespace] {
			continue
		}
		seen[tool.Namespace] = true
		names = append(names, tool.Namespace)
	}
	sort.Strings(names)
	return names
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
