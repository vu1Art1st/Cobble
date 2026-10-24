package selfheal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"cobble/internal/gateway"
)

func TestParseDiagnosisStrictAndPathBoundary(t *testing.T) {
	valid := `{"root_cause":"nil deref","confidence":0.9,"patch":[{"path":"internal/state/machine.go","diff":"--- a/internal/state/machine.go\n+++ b/internal/state/machine.go\n@@ -1 +1 @@\n-old\n+new\n"}],"restart_required":true,"notes":""}`
	if _, err := parseDiagnosis([]byte(valid)); err != nil {
		t.Fatalf("valid diagnosis rejected: %v", err)
	}
	blocked := `{"root_cause":"x","confidence":0.5,"patch":[{"path":"internal/platform/client.go","diff":"--- a/internal/platform/client.go\n+++ b/internal/platform/client.go\n@@ -1 +1 @@\n-a\n+b\n"}],"restart_required":true,"notes":""}`
	if _, err := parseDiagnosis([]byte(blocked)); err == nil {
		t.Fatal("blocked path accepted")
	}
	unknown := `{"root_cause":"x","confidence":0.5,"patch":[],"restart_required":true,"notes":"","shell":"rm"}`
	if _, err := parseDiagnosis([]byte(unknown)); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestParseDiffPathsValidatesBothHeaders(t *testing.T) {
	diff := "--- a/internal/state/machine.go\n+++ b/internal/state/machine.go\n@@ -1 +1 @@\n-a\n+b\n"
	paths, err := parseDiffPaths(diff)
	if err != nil || len(paths) != 1 || paths[0] != "internal/state/machine.go" {
		t.Fatalf("paths=%v err=%v", paths, err)
	}
	blocked := "--- a/../../etc/passwd\n+++ b/internal/state/machine.go\n@@ -1 +1 @@\n-a\n+b\n"
	if _, err := parseDiffPaths(blocked); err == nil {
		t.Fatal("traversal header accepted")
	}
}

func TestTokenBudgetLimitsIncidentAndTotal(t *testing.T) {
	b := newTokenBudget(100, 150, 80)
	if err := b.reserve(1, 70); err != nil {
		t.Fatal(err)
	}
	b.commit(gateway.Usage{TotalTokens: 60}, 1)
	if err := b.reserve(1, 30); err == nil {
		t.Fatal("incident cap not enforced")
	}
	if err := b.reserve(2, 91); err == nil {
		t.Fatal("total hard cap not enforced")
	}
}

func TestSupervisorRestartsCrashWithSameDeadline(t *testing.T) {
	t.Setenv("COBBLE_ROUND_DEADLINE", "")
	t.Setenv("COBBLE_MODEL_API_KEY", "")
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	first := filepath.Join(dir, "first-deadline")
	second := filepath.Join(dir, "second-deadline")
	script := filepath.Join(dir, "agent.sh")
	body := "#!/bin/sh\nif [ ! -f " + marker + " ]; then touch " + marker + "; printf '%s' \"$COBBLE_ROUND_DEADLINE\" > " + first + "; exit 7; fi\nprintf '%s' \"$COBBLE_ROUND_DEADLINE\" > " + second + "\nexit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Workdir: dir, BinaryPath: "/bin/sh", DBPath: filepath.Join(dir, "cobble.db"),
		StatePath: filepath.Join(dir, "state.json"), LogDir: filepath.Join(dir, "selfheal"),
		RoundDuration: 10 * time.Second, HeartbeatTimeout: 200 * time.Millisecond,
		StallTimeout: 200 * time.Millisecond, PollInterval: 10 * time.Millisecond,
		ErrorWindow: time.Minute, DedupeWindow: time.Minute, ErrorThreshold: 20,
		ConsecutiveFailures: 5, MaxIncidents: 2, MaxPatchRounds: 0, ContextBytes: 1024,
		MaxOutputTokens: 100, TokenBudget: 1000, TokenHardLimit: 1000,
		IncidentTokenLimit: 500, DiagnoseEnabled: false, AgentArgs: []string{script},
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Run(ctx); err != nil {
		t.Fatalf("run: %v", err)
	}
	a, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) == "" || string(a) != string(b) {
		t.Fatalf("deadline changed across restart: %q != %q", a, b)
	}
}

func TestDiagnosisJSONRoundTrip(t *testing.T) {
	d := Diagnosis{RootCause: "x", Confidence: 0.8, RestartRequired: true}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseDiagnosis(data); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidPatchIsRolledBack(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "internal", "state", "machine.go")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "package state\n\nconst answer = 41\n"
	if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Supervisor{cfg: Config{Workdir: dir, LogDir: filepath.Join(dir, "selfheal")}}
	diff := "--- a/internal/state/machine.go\n+++ b/internal/state/machine.go\n@@ -1,3 +1,3 @@\n package state\n \n-const answer = 40\n+const answer = 42\n"
	validation, _, _, err := s.applyAndValidate(context.Background(), 1, 1, []patchFile{{
		Path: "internal/state/machine.go", Diff: diff,
	}})
	if err == nil {
		t.Fatal("invalid patch unexpectedly passed")
	}
	if !strings.Contains(validation, "FAILED") && !strings.Contains(validation, "Hunk") && validation == "" {
		t.Fatalf("missing patch validation output: %q", validation)
	}
	data, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != original {
		t.Fatalf("file was not rolled back:\n%s", data)
	}
}

func TestResolveDeadlineResumesUnfinishedState(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	deadline := time.Now().Add(30 * time.Minute).UTC().Truncate(time.Nanosecond)
	payload := `{"version":"test","pid":1,"phase":"execute","round_deadline":"` + deadline.Format(time.RFC3339Nano) + `"}`
	if err := os.WriteFile(statePath, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COBBLE_ROUND_DEADLINE", "")
	t.Setenv("COBBLE_ROUND_SECONDS", "")
	got, err := resolveDeadline(90*time.Minute, statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(deadline) {
		t.Fatalf("deadline=%s want %s", got, deadline)
	}
}

func TestResolveDeadlineWaitsForChallengeArm(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	payload := `{"version":"test","pid":1,"phase":"waiting_challenges","armed":false,"has_work":false}`
	if err := os.WriteFile(statePath, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COBBLE_ROUND_DEADLINE", "")
	got, err := resolveDeadlineForMode(90*time.Minute, statePath, true)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsZero() {
		t.Fatalf("unarmed waiting state returned deadline %s", got)
	}
}

func TestDiagnoseCallsModelAndAccountsBudget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"root_cause\":\"worker crashed\",\"confidence\":0.8,\"patch\":[],\"restart_required\":true,\"notes\":\"restart\"}"}}],"usage":{"total_tokens":42}}`)
	}))
	defer srv.Close()
	model, err := gateway.New(gateway.Config{APIKey: "k", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	s := &Supervisor{
		cfg:    Config{ContextBytes: 1024, MaxOutputTokens: 128},
		model:  model,
		budget: newTokenBudget(1000, 1000, 500),
	}
	got, usage, err := s.diagnose(context.Background(), 1, "boom", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.RootCause != "worker crashed" || !got.RestartRequired || usage.TotalTokens != 42 {
		t.Fatalf("diagnosis=%+v usage=%+v", got, usage)
	}
	s.budget.commit(usage, 1)
	if s.budget.total != 42 || s.budget.incidents[1] != 42 {
		t.Fatalf("budget not committed: %+v", s.budget)
	}
}

func TestRecoverOrphanedAgentTerminatesOwnedProcessGroup(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "orphan.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "state.json")
	payload := fmt.Sprintf(`{"pid":%d,"phase":"execute"}`, cmd.Process.Pid)
	if err := os.WriteFile(statePath, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recoverOrphanedAgent(statePath, script, slog.Default()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		t.Fatal("orphan process was not terminated")
	}
}
