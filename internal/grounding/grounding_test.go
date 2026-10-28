package grounding

import (
	"strings"
	"testing"
)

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

func TestPolicyForChallengeUsesGlobalFormatAsFallback(t *testing.T) {
	const (
		description = "Recover the universal password. The challenge text does not describe a wrapper."
		global      = "poa::xxxx"
		password    = "dr0pbe4r_BackD00r_pr0tect_by_Te4"
	)
	evidence := []string{"decoded universal password: " + password}
	policy := PolicyForChallenge(description, global)
	if !policy.Explicit {
		t.Fatal("global flag format did not produce an explicit fallback policy")
	}
	if err := GateWithPolicy("poa::"+password, evidence, policy); err != nil {
		t.Fatalf("global poa policy rejected grounded candidate: %v", err)
	}
	if err := GateWithPolicy(password, evidence, policy); err == nil {
		t.Fatal("global poa policy accepted an unprefixed candidate")
	}
	alreadyWrapped := []string{"decoded already wrapped value: poa::" + password}
	if err := GateWithPolicy("poa::"+password, alreadyWrapped, policy); err != nil {
		t.Fatalf("already wrapped grounded candidate rejected: %v", err)
	}
	if err := GateWithPolicy("poa::poa::"+password, alreadyWrapped, policy); err == nil {
		t.Fatal("duplicated poa prefix was accepted")
	}
	rules := FlagRulesForChallenge(description, global)
	if !strings.Contains(rules, "poa::<literal body>") {
		t.Fatalf("global poa rule missing from model prompt: %q", rules)
	}

	explicit := PolicyForChallenge("The flag format is flag{...}", global)
	if err := GateWithPolicy("flag{demo_value}", []string{"raw: flag{demo_value}"}, explicit); err != nil {
		t.Fatalf("challenge-local format did not override global format: %v", err)
	}
	if err := GateWithPolicy("poa::demo_value", []string{"raw: demo_value"}, explicit); err == nil {
		t.Fatal("global format overrode an explicit challenge-local format")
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

func TestGateWithPolicyWithoutExplicitFormatUsesLiteralEvidence(t *testing.T) {
	evidence := []string{
		"decrypted response: Ly_Flag{CumnOOokaDxV@A,7}",
		"decrypted response: Ly_flag{second_differences_silence_the_drift}",
		"proxy log: poa::competition",
	}
	policy := ParsePolicy("Solve the challenge and submit the recovered flag.")

	for _, candidate := range []string{
		"Ly_Flag{CumnOOokaDxV@A,7}",
		"Ly_flag{second_differences_silence_the_drift}",
		"poa::competition",
	} {
		if err := GateWithPolicy(candidate, evidence, policy); err != nil {
			t.Fatalf("grounded non-default wrapper %q rejected: %v", candidate, err)
		}
	}

	if err := GateWithPolicy("LY_FLAG{CumnOOokaDxV@A,7}", evidence, policy); err == nil {
		t.Fatal("case-mismatched wrapper was accepted")
	}
	if err := GateWithPolicy("Ly_Flag{not-in-evidence}", evidence, policy); err == nil {
		t.Fatal("generic wrapper bypassed literal evidence check")
	}
	explicitLy := ParsePolicy("flag格式为 `Ly_Flag{}`。")
	if !explicitLy.Explicit {
		t.Fatal("Ly_Flag{} format was not recognized")
	}
	if err := GateWithPolicy("Ly_Flag{CumnOOokaDxV@A,7}", evidence, explicitLy); err != nil {
		t.Fatalf("explicit Ly_Flag{} policy rejected a grounded flag: %v", err)
	}
	if err := GateWithPolicy("Ly_flag{CumnOOokaDxV@A,7}", []string{"Ly_flag{CumnOOokaDxV@A,7}"}, explicitLy); err == nil {
		t.Fatal("explicit Ly_Flag{} policy accepted case-mismatched prefix")
	}
}
