package local

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Bundle is the checked-in local challenge contract.
type Bundle struct {
	Title       string   `json:"title"`
	Category    string   `json:"category"`
	Score       int      `json:"score"`
	Description string   `json:"description"`
	FlagFormat  string   `json:"flag_format"`
	Attachments []string `json:"attachments"`
}

// LoadBundle reads and validates a challenge bundle without following links.
func LoadBundle(root string) (Bundle, error) {
	var b Bundle
	data, err := os.ReadFile(filepath.Join(root, "challenge.json"))
	if err != nil {
		return b, fmt.Errorf("read challenge.json: %w", err)
	}
	if err := json.Unmarshal(data, &b); err != nil {
		return b, fmt.Errorf("decode challenge.json: %w", err)
	}
	b.Title = strings.TrimSpace(b.Title)
	b.Category = strings.TrimSpace(b.Category)
	b.Description = strings.TrimSpace(b.Description)
	b.FlagFormat = strings.TrimSpace(b.FlagFormat)
	if b.Title == "" || b.Category == "" || b.Description == "" {
		return b, fmt.Errorf("bundle requires title, category, and description")
	}
	if b.Score < 0 {
		return b, fmt.Errorf("bundle score must not be negative")
	}
	seen := map[string]bool{}
	for _, name := range b.Attachments {
		if name == "" || seen[name] {
			return b, fmt.Errorf("invalid or duplicate attachment %q", name)
		}
		seen[name] = true
		resolved, err := filepath.Abs(filepath.Join(root, name))
		if err != nil || !strings.HasPrefix(resolved, filepath.Clean(root)+string(os.PathSeparator)) {
			return b, fmt.Errorf("attachment escapes bundle: %s", name)
		}
		if info, err := os.Stat(resolved); err != nil || info.IsDir() {
			return b, fmt.Errorf("attachment missing: %s", name)
		}
	}
	return b, nil
}

// CopyAttachments copies one bundle into the case work directory.
func CopyAttachments(root, destDir string) ([]string, error) {
	b, err := LoadBundle(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	var paths []string
	for _, name := range b.Attachments {
		source := filepath.Join(root, name)
		target := filepath.Join(destDir, filepath.Base(name))
		if err := copyFile(source, target); err != nil {
			return nil, fmt.Errorf("copy attachment %s: %w", name, err)
		}
		paths = append(paths, filepath.Base(name))
	}
	return paths, nil
}

func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := out.ReadFrom(in); err != nil {
		return err
	}
	return out.Sync()
}
