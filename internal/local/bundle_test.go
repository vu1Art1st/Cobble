package local

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeBundle(t *testing.T, attachments ...string) string {
	t.Helper()
	root := t.TempDir()
	doc := map[string]any{"title": "dropbear", "category": "reverse", "score": 150, "description": "Recover the password.", "flag_format": "flag{...}", "attachments": attachments}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "challenge.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range attachments {
		if err := os.WriteFile(filepath.Join(root, name), []byte("sample"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoadBundle(t *testing.T) {
	root := writeBundle(t, "binary.elf")
	got, err := LoadBundle(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "dropbear" || got.Category != "reverse" {
		t.Fatalf("got %+v", got)
	}
}

func TestCopyAttachments(t *testing.T) {
	root := writeBundle(t, "binary.elf")
	dest := t.TempDir()
	paths, err := CopyAttachments(root, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "binary.elf" {
		t.Fatalf("paths = %v", paths)
	}
	if _, err := os.Stat(filepath.Join(dest, "binary.elf")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadBundleRejectsTraversal(t *testing.T) {
	root := writeBundle(t)
	doc := []byte(`{"title":"x","category":"misc","description":"x","attachments":["../challenge.json"]}`)
	if err := os.WriteFile(filepath.Join(root, "challenge.json"), doc, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBundle(root); err == nil {
		t.Fatal("expected traversal rejection")
	}
}
