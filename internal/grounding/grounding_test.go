package grounding

import "testing"

func TestGate(t *testing.T) {
	evidence := []string{"strings output: hello flag{real_one} world", "file: ELF"}
	if err := Gate("flag{real_one}", evidence); err != nil {
		t.Fatalf("grounded flag rejected: %v", err)
	}
	if err := Gate("flag{unmentioned}", evidence); err == nil {
		t.Fatal("ungrounded flag accepted")
	}
	if err := Gate("flag{Real_One}", evidence); err == nil {
		t.Fatal("case-mismatched flag must be rejected (literal match only)")
	}
	if err := Gate("x", evidence); err == nil {
		t.Fatal("short flag accepted")
	}
	if err := Gate("flag{with space}", evidence); err == nil {
		t.Fatal("whitespace flag accepted")
	}
	if err := Gate("flag{\x01bad}", evidence); err == nil {
		t.Fatal("control-char flag accepted")
	}
}
