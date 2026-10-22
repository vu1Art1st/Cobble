package grounding

import (
	"fmt"
	"regexp"
	"strings"
)

// Known submission formats. The challenge description remains the only
// authority when it explicitly states a format; these patterns are defaults
// for contest platforms that do not provide a hint.
var (
	braceFlagRe  = regexp.MustCompile(`(?i)\b(?:flag|ctf)\{[^{}\r\n]{1,200}\}`)
	poaFlagRe    = regexp.MustCompile(`(?i)\bpoa(?:::|\x{ff1a}\x{ff1a})[a-z0-9][a-z0-9_.:/+=-]{0,199}`)
	formatHintRe = regexp.MustCompile(`(?i)(?:flag|answer|\x{7b54}\x{6848}|\x{63d0}\x{4ea4}\x{683c}\x{5f0f}|submission format)[^.\n]{0,32}(?:format|\x{683c}\x{5f0f}|\x{4e3a}|\x{662f}|:|\x{ff1a})`)
)

// Policy captures the authoritative flag shape for one challenge. An
// Explicit policy is derived only from the challenge description. If the
// description does not explicitly describe a format, Cobble accepts either of
// the known defaults but still requires literal evidence grounding.
type Policy struct {
	Explicit bool
	Examples []string
}

// ParsePolicy extracts an explicit format from challenge text. Ordinary
// occurrences of flag-shaped values in attachments are not enough to make the
// policy explicit: the statement must say that this is the flag/answer format.
func ParsePolicy(text string) Policy {
	normalized := strings.NewReplacer("\uFF1A", ":", "\uFF0C", ",").Replace(text)
	if !formatHintRe.MatchString(normalized) {
		return Policy{}
	}
	brace := braceFlagRe.FindAllString(normalized, -1)
	poa := poaFlagRe.FindAllString(normalized, -1)
	seen := make(map[string]bool)
	var examples []string
	for _, example := range append(brace, poa...) {
		if !seen[example] {
			seen[example] = true
			examples = append(examples, example)
		}
	}
	if len(examples) == 0 {
		return Policy{}
	}
	return Policy{Explicit: true, Examples: examples}
}

// Match checks the candidate against the policy. A non-explicit policy accepts
// either known format; an explicit policy accepts only the formats stated by
// the challenge description.
func normalizePoa(s string) string {
	return strings.ReplaceAll(s, "\uFF1A\uFF1A", "::")
}

func (p Policy) Match(candidate string) bool {
	if p.Explicit {
		for _, example := range p.Examples {
			if braceFlagRe.MatchString(example) && braceFlagRe.MatchString(candidate) {
				return true
			}
			if poaFlagRe.MatchString(normalizePoa(example)) && poaFlagRe.MatchString(normalizePoa(candidate)) {
				return true
			}
		}
		return false
	}
	return braceFlagRe.MatchString(candidate) || poaFlagRe.MatchString(normalizePoa(candidate))
}

// GateWithPolicy adds the challenge's authoritative shape to the literal
// evidence gate. Platform acceptance remains the final authority.
func GateWithPolicy(flag string, evidence []string, policy Policy) error {
	if err := Validate(flag); err != nil {
		return err
	}
	if !policy.Match(flag) {
		if policy.Explicit {
			return fmt.Errorf("flag %q does not match the format stated by the challenge description (expected one of %s)", flag, strings.Join(policy.Examples, ", "))
		}
		return fmt.Errorf("flag %q does not match a known submission format", flag)
	}
	if !AppearsIn(flag, evidence) {
		return fmt.Errorf("flag %q not grounded in facts or tool output", flag)
	}
	return nil
}

// FlagRules renders the explicit challenge rule for model prompts. It returns
// an empty string when the description does not explicitly define a format.
func FlagRules(text string) string {
	p := ParsePolicy(text)
	if !p.Explicit {
		return ""
	}
	return "Use exactly this submission format: " + strings.Join(p.Examples, " or ")
}
