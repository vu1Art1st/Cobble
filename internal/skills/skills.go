// Package skills loads the static decision-card manifest and selects cards
// by challenge type. Cards are data, never executable instructions.
package skills

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Card is one static decision card entry from the manifest.
type Card struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Tags     []string `json:"tags"`
	Priority int      `json:"priority"`
	Path     string   `json:"path"`
	MaxChars int      `json:"max_chars"`
	SHA256   string   `json:"sha256"`
}

// Policy holds the injection budgets from the manifest.
type Policy struct {
	MaxCardsPerRound        int `json:"max_cards_per_round"`
	MaxCardsPerChallenge    int `json:"max_cards_per_challenge"`
	MaxInjectedSummaryBytes int `json:"max_injected_summary_bytes"`
	MaxLoadedBodyBytes      int `json:"max_loaded_body_bytes"`
}

// Manifest is the skills/manifest.json document.
type Manifest struct {
	Version int    `json:"version"`
	Policy  Policy `json:"policy"`
	Skills  []Card `json:"skills"`
}

// LoadManifest reads and validates the manifest.
func LoadManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("skills: read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("skills: decode manifest: %w", err)
	}
	if len(m.Skills) == 0 {
		return nil, fmt.Errorf("skills: manifest has no cards")
	}
	if m.Policy.MaxCardsPerChallenge <= 0 {
		m.Policy.MaxCardsPerChallenge = 6
	}
	if m.Policy.MaxCardsPerRound <= 0 {
		m.Policy.MaxCardsPerRound = 2 * m.Policy.MaxCardsPerChallenge
	}
	if m.Policy.MaxInjectedSummaryBytes <= 0 {
		m.Policy.MaxInjectedSummaryBytes = 2048
	}
	if m.Policy.MaxLoadedBodyBytes <= 0 {
		m.Policy.MaxLoadedBodyBytes = 12288
	}
	return &m, nil
}

// Select picks the most relevant cards for a challenge: tag overlap first,
// then priority. It never reads card bodies — only manifest metadata.
func (m *Manifest) Select(tags []string, max int) []Card {
	if max <= 0 {
		max = m.Policy.MaxCardsPerChallenge
	}
	want := make(map[string]bool, len(tags))
	for _, t := range tags {
		want[strings.ToLower(strings.TrimSpace(t))] = true
	}
	type scored struct {
		card Card
		hits int
	}
	var out []scored
	for _, c := range m.Skills {
		hits := 0
		for _, t := range c.Tags {
			if want[strings.ToLower(t)] {
				hits++
			}
		}
		if hits > 0 {
			out = append(out, scored{c, hits})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].hits != out[j].hits {
			return out[i].hits > out[j].hits
		}
		return out[i].card.Priority > out[j].card.Priority
	})
	if len(out) > max {
		out = out[:max]
	}
	cards := make([]Card, len(out))
	for i, s := range out {
		cards[i] = s.card
	}
	return cards
}

// SummaryBlock renders selected card ids/titles/tags within the injected
// summary byte budget. Bodies are loaded later, on demand, by worker intents.
func (m *Manifest) SummaryBlock(cards []Card) string {
	var b strings.Builder
	b.WriteString("## Relevant skill cards (titles only; bodies load on demand)\n")
	for _, c := range cards {
		line := fmt.Sprintf("- %s | %s | tags=%s\n", c.ID, c.Title, strings.Join(c.Tags, ","))
		if b.Len()+len(line) > m.Policy.MaxInjectedSummaryBytes {
			break
		}
		b.WriteString(line)
	}
	return b.String()
}
