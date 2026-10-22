package skills

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSelectByTagAndPriority(t *testing.T) {
	m := &Manifest{
		Policy: Policy{MaxCardsPerChallenge: 2, MaxInjectedSummaryBytes: 2048},
		Skills: []Card{
			{ID: "crypto", Title: "Crypto", Tags: []string{"crypto"}, Priority: 50},
			{ID: "bin", Title: "Binary", Tags: []string{"binary", "reverse"}, Priority: 90},
			{ID: "pcap", Title: "PCAP", Tags: []string{"pcap", "network"}, Priority: 70},
			{ID: "win", Title: "Windows", Tags: []string{"binary", "windows"}, Priority: 40},
		},
	}
	got := m.Select([]string{"binary", "reverse"}, 0)
	if len(got) != 2 || got[0].ID != "bin" || got[1].ID != "win" {
		t.Fatalf("select order: %+v", got)
	}
	if got := m.Select([]string{"nothing"}, 0); len(got) != 0 {
		t.Fatalf("no-tag match should be empty: %+v", got)
	}
}

func TestSummaryBlockRespectsBudget(t *testing.T) {
	m := &Manifest{Policy: Policy{MaxInjectedSummaryBytes: 60}}
	cards := []Card{
		{ID: "a-very-long-card-id-that-overflows", Title: "T", Tags: []string{"x"}},
		{ID: "b", Title: "T2", Tags: []string{"y"}},
	}
	block := m.SummaryBlock(cards)
	if len(block) > 60+len("## Relevant skill cards (titles only; bodies load on demand)\n") {
		t.Fatalf("summary block too large: %d bytes", len(block))
	}
}

func TestLoadManifest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := `{"version":1,"policy":{"max_cards_per_challenge":3},"skills":[{"id":"x","title":"X","tags":["t"],"priority":1,"path":"cards/x.md","max_chars":100,"sha256":"aa"}]}`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Skills) != 1 || m.Policy.MaxCardsPerChallenge != 3 {
		t.Fatalf("manifest=%+v", m)
	}
}
