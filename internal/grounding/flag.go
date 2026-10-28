package grounding

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	braceSpecRe    = regexp.MustCompile(`(?i)\b([a-z][a-z0-9_.:/+\-]{0,31})\{([^{}\r\n]{0,200})\}`)
	poaSpecRe      = regexp.MustCompile(`(?i)\b(poa(?:::|\x{ff1a}\x{ff1a}))([a-z0-9][a-z0-9_.:/+=\-]{0,199})`)
	formatHintRe   = regexp.MustCompile(`(?i)(?:(?:flag|answer|submission)\s*format|\x{63d0}\x{4ea4}\x{683c}\x{5f0f}|\x{7b54}\x{6848}\x{683c}\x{5f0f}|\x{683c}\x{5f0f}|\x{5305}\x{88f9}|wrap)`)
	genericBraceRe = regexp.MustCompile(`(?i)^[a-z][a-z0-9_.:/+\-]{0,31}\{[^{}\s]{1,200}\}$`)
)

// FormatSpec is one authoritative submission template extracted from the
// challenge description. Body must still be grounded in raw evidence.
type FormatSpec struct {
	ID      string
	Prefix  string
	Suffix  string
	Example string
}

// Policy captures the authoritative submission shape for one challenge.
type Policy struct {
	Explicit bool
	Examples []string
	Specs    []FormatSpec
}

func addSpec(seen map[string]bool, specs *[]FormatSpec, examples *[]string, prefix, suffix, example string) {
	key := prefix + "\x00" + suffix
	if seen[key] {
		return
	}
	seen[key] = true
	*specs = append(*specs, FormatSpec{
		ID:      fmt.Sprintf("fmt_%d", len(*specs)+1),
		Prefix:  prefix,
		Suffix:  suffix,
		Example: example,
	})
	if example != "" {
		*examples = append(*examples, example)
	}
}

// ParsePolicy extracts generic wrapper templates from challenge text. It does
// not hardcode flag/ctf: abc{<body>}, flag{<body>}, poa::<body>, and similar
// explicit wrappers all become FormatSpec entries.
func ParsePolicy(text string) Policy {
	normalized := strings.NewReplacer("\uFF1A", ":", "\uFF0C", ",", "\u3002", ".").Replace(text)
	if !formatHintRe.MatchString(normalized) {
		return Policy{}
	}
	seen := make(map[string]bool)
	var specs []FormatSpec
	var examples []string
	for _, m := range braceSpecRe.FindAllStringSubmatch(normalized, -1) {
		prefix := m[1] + "{"
		example := m[0]
		addSpec(seen, &specs, &examples, prefix, "}", example)
	}
	for _, m := range poaSpecRe.FindAllStringSubmatch(normalized, -1) {
		prefix := strings.ReplaceAll(m[1], "\uFF1A", ":")
		addSpec(seen, &specs, &examples, prefix, "", m[0])
	}
	if len(specs) == 0 {
		return Policy{}
	}
	return Policy{Explicit: true, Examples: examples, Specs: specs}
}

// PolicyForChallenge prefers a challenge-local explicit format and falls back
// to the competition-wide template when the challenge text does not specify
// any wrapper.
func PolicyForChallenge(description, globalFormat string) Policy {
	if policy := ParsePolicy(description); policy.Explicit {
		return policy
	}
	globalFormat = strings.TrimSpace(globalFormat)
	if globalFormat == "" {
		return Policy{}
	}
	return ParsePolicy("submission format: " + globalFormat)
}

// Match checks a candidate against any authoritative template.
func normalizePunctuation(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\uFF1A", ":"), "\u3002", ".")
}

func (p Policy) Match(candidate string) bool {
	candidate = normalizePunctuation(candidate)
	if !p.Explicit {
		return defaultBrace(candidate) || defaultPoa(candidate)
	}
	for _, spec := range p.Specs {
		if body, ok := spec.Body(candidate); ok && len(body) >= 4 {
			return true
		}
	}
	return false
}

// Body returns the literal body if candidate matches this template.
func (s FormatSpec) Body(candidate string) (string, bool) {
	candidate = normalizePunctuation(candidate)
	if !strings.HasPrefix(candidate, s.Prefix) {
		return "", false
	}
	if !strings.HasSuffix(candidate, s.Suffix) {
		return "", false
	}
	body := candidate[len(s.Prefix) : len(candidate)-len(s.Suffix)]
	if strings.TrimSpace(body) == "" || strings.ContainsAny(body, " \t\r\n") {
		return "", false
	}
	if s.Suffix == "" && strings.HasPrefix(strings.ToLower(body), strings.ToLower(s.Prefix)) {
		return "", false
	}
	return body, true
}

func defaultBrace(candidate string) bool {
	return genericBraceRe.MatchString(candidate)
}

func defaultPoa(candidate string) bool {
	return strings.HasPrefix(strings.ToLower(candidate), "poa::")
}

// GateWithPolicy accepts either a literal full flag or a template-derived flag
// whose literal body appears verbatim in recorded evidence.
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
	normalized := normalizePunctuation(flag)
	if AppearsIn(flag, evidence) || AppearsIn(normalized, evidence) {
		return nil
	}
	for _, spec := range policy.Specs {
		body, ok := spec.Body(flag)
		if !ok || len(body) < 4 {
			continue
		}
		if AppearsIn(body, evidence) {
			return nil
		}
	}
	return fmt.Errorf("flag %q not grounded: full flag or derived literal body not found in evidence", flag)
}

// FlagRules renders generic template guidance for model prompts.
func FlagRulesForChallenge(description, globalFormat string) string {
	p := PolicyForChallenge(description, globalFormat)
	if !p.Explicit {
		return ""
	}
	var wrappers []string
	for _, spec := range p.Specs {
		wrappers = append(wrappers, spec.Prefix+"<literal body>"+spec.Suffix)
	}
	return "Use exactly this submission format: " + strings.Join(wrappers, " or ") +
		". Do not duplicate the wrapper when <literal body> already includes it. " +
		"A derived flag is allowed only when <literal body> appears verbatim in raw evidence."
}

// FlagRules preserves the description-only helper for existing callers.
func FlagRules(text string) string {
	return FlagRulesForChallenge(text, "")
}
