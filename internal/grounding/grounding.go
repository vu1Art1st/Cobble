// Package grounding is the hard gate before any flag submission: a candidate
// must be well-formed AND appear literally in recorded evidence (facts or
// tool raw output). No model self-assertion can bypass it.
package grounding

import (
	"fmt"
	"strings"
	"unicode"
)

// Validate checks the basic shape of a candidate flag.
func Validate(flag string) error {
	if len(flag) < 4 {
		return fmt.Errorf("flag too short: %q", flag)
	}
	if len(flag) > 200 {
		return fmt.Errorf("flag too long: %d bytes", len(flag))
	}
	for _, r := range flag {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return fmt.Errorf("flag contains control characters")
		}
	}
	if strings.ContainsAny(flag, " \t\r\n") {
		return fmt.Errorf("flag contains whitespace")
	}
	return nil
}

// AppearsIn reports whether flag occurs literally in any haystack.
// Case-sensitive by design: the flag must match the recorded evidence byte
// for byte, so the model cannot paraphrase its way past the gate.
func AppearsIn(flag string, haystacks []string) bool {
	for _, h := range haystacks {
		if strings.Contains(h, flag) {
			return true
		}
	}
	return false
}

// Gate combines shape validation and evidence matching.
func Gate(flag string, evidence []string) error {
	if err := Validate(flag); err != nil {
		return err
	}
	if !AppearsIn(flag, evidence) {
		return fmt.Errorf("flag %q not grounded in facts or tool output", flag)
	}
	return nil
}
