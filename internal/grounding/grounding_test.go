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

func TestGateWithPolicyUsesChallengeDescriptionAsAuthority(t *testing.T) {
	evidence := []string{"output: flag{legacy} poa::competition poa\uFF1A\uFF1Acompetition"}
	legacy := ParsePolicy("The flag format is flag{...}")
	poa := ParsePolicy("\u7b54\u6848\u683c\u5f0f\uff1apoa::xxxx")
	unknown := ParsePolicy("This description merely mentions flag{example} in an attachment.")
	if !ParsePolicy("\u63d0\u4ea4\u683c\u5f0f\uff1apoa::xxxx").Explicit {
		t.Fatal("Chinese submit-format statement was not treated as explicit")
	}
	if err := GateWithPolicy("poa\uFF1A\uFF1Acompetition", evidence, poa); err != nil {
		t.Fatalf("full-width poa separator rejected: %v", err)
	}

	if err := GateWithPolicy("flag{legacy}", evidence, legacy); err != nil {
		t.Fatalf("explicit flag{} policy rejected a grounded flag: %v", err)
	}
	if err := GateWithPolicy("poa::competition", evidence, legacy); err == nil {
		t.Fatal("explicit flag{} policy accepted poa::")
	}
	if err := GateWithPolicy("poa::competition", evidence, poa); err != nil {
		t.Fatalf("explicit poa:: policy rejected a grounded flag: %v", err)
	}
	if err := GateWithPolicy("flag{legacy}", evidence, poa); err == nil {
		t.Fatal("explicit poa:: policy accepted flag{}")
	}
	if err := GateWithPolicy("poa::competition", evidence, unknown); err != nil {
		t.Fatalf("non-explicit policy should accept both known formats: %v", err)
	}
}

func TestGateWithPolicySupportsArbitraryTemplateAndDerivedBody(t *testing.T) {
	body := "4d0000000006010600000bb8"
	evidence := []string{"payload dump: 2 " + body}
	policy := ParsePolicy("找到上述 Data 层 HEX 后，用 abc{} 包裹提交")
	if !policy.Explicit {
		t.Fatal("abc{} format was not recognized")
	}
	if err := GateWithPolicy("abc{"+body+"}", evidence, policy); err != nil {
		t.Fatalf("derived literal body rejected: %v", err)
	}
	if err := GateWithPolicy("abc{deadbeef}", evidence, policy); err == nil {
		t.Fatal("ungrounded derived body accepted")
	}
	if err := GateWithPolicy("flag{"+body+"}", evidence, policy); err == nil {
		t.Fatal("wrong wrapper accepted")
	}
}
