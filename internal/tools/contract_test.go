package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestActualManifestSchemasAreObjectContracts(t *testing.T) {
	path := filepath.Join("..", "..", "tools", "manifest.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tools []struct {
			Name           string          `json:"name"`
			MaxOutputBytes int64           `json:"max_output_bytes"`
			InputSchema    json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Tools) == 0 {
		t.Fatal("empty actual tool manifest")
	}
	for _, tool := range doc.Tools {
		if tool.Name == "" || len(tool.InputSchema) == 0 {
			t.Fatalf("tool %q missing schema", tool.Name)
		}
		if tool.MaxOutputBytes <= 0 {
			t.Fatalf("tool %q missing max_output_bytes", tool.Name)
		}
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatalf("tool %q schema invalid: %v", tool.Name, err)
		}
		if schema.Type != "object" {
			t.Fatalf("tool %q schema type=%q", tool.Name, schema.Type)
		}
		for _, req := range schema.Required {
			if _, ok := schema.Properties[req]; !ok {
				t.Fatalf("tool %q required %q missing from properties", tool.Name, req)
			}
		}
	}
}
