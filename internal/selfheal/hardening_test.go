package selfheal

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRepairBudgetForZeroDeadlineKeepsFullBudget guards the defect where a round
// that had not armed yet (zero deadline) computed time.Until as a large negative
// value and silently disabled every patch attempt.
func TestRepairBudgetForZeroDeadlineKeepsFullBudget(t *testing.T) {
	now := time.Now()
	if got := repairBudgetFor(3, time.Time{}, now); got != 3 {
		t.Fatalf("zero deadline budget = %d, want full budget 3", got)
	}
}

func TestRepairBudgetForShrinksNearDeadline(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name     string
		deadline time.Duration
		max      int
		want     int
	}{
		{"plenty of time", 60 * time.Minute, 3, 3},
		{"under fifteen minutes", 10 * time.Minute, 3, 1},
		{"under five minutes", 2 * time.Minute, 3, 0},
		{"single attempt profile", 10 * time.Minute, 1, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := repairBudgetFor(tc.max, now.Add(tc.deadline), now); got != tc.want {
				t.Fatalf("budget = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestTailLogLinesReturnsTrailingNonEmptyLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.log")
	body := "one\ntwo\n\nthree\nfour\nfive\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got := tailLogLines(path, 3)
	want := []string{"three", "four", "five"}
	if len(got) != len(want) {
		t.Fatalf("lines=%v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("lines=%v want %v", got, want)
		}
	}
	if lines := tailLogLines(filepath.Join(dir, "missing.log"), 3); lines != nil {
		t.Fatalf("missing log should yield no lines, got %v", lines)
	}
}

// TestAgentProcessMatchesRejectsForeignBinary proves stale-heartbeat recovery
// cannot signal an unrelated recycled pid: a live process that is not the
// recorded binary must not match.
func TestAgentProcessMatchesRejectsForeignBinary(t *testing.T) {
	self := os.Getpid()
	if agentProcessMatches(self, "/nonexistent/cobble-binary") {
		t.Fatal("unrelated pid matched a foreign binary path")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !agentProcessMatches(self, exe) {
		t.Fatalf("own executable %q did not match pid %d", exe, self)
	}
}

// TestSupervisorFailsFastOnStartupFailure covers the defect where a permanent
// configuration fault was retried with exponential backoff until a generic
// "incident budget exhausted" replaced the child's real error.
func TestSupervisorFailsFastOnStartupFailure(t *testing.T) {
	dir := t.TempDir()
	spawns := filepath.Join(dir, "spawns")
	script := filepath.Join(dir, "agent.sh")
	body := "#!/bin/sh\necho x >> " + spawns + "\nexit 3\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COBBLE_MODEL_API_KEY", "")
	t.Setenv("COBBLE_ROUND_DEADLINE", "")

	cfg := baseTestConfig(dir)
	cfg.AgentArgs = []string{script}
	cfg.FailFastOnStartup = true
	cfg.StartupGrace = 10 * time.Second

	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	runErr := s.Run(ctx)
	if runErr == nil || !strings.Contains(runErr.Error(), "failed at startup") {
		t.Fatalf("expected a startup failure, got %v", runErr)
	}
	if got := countLines(t, spawns); got != 1 {
		t.Fatalf("child spawned %d times, want exactly 1 (no retry loop)", got)
	}
}

// TestSupervisorAbortsOnRepeatedSignature covers the defect where an identical
// crash signature was deduplicated forever instead of being treated as a
// permanent fault.
func TestSupervisorAbortsOnRepeatedSignature(t *testing.T) {
	dir := t.TempDir()
	spawns := filepath.Join(dir, "spawns")
	statePath := filepath.Join(dir, "state.json")
	script := filepath.Join(dir, "agent.sh")
	// The child publishes a heartbeat (so it is not a startup failure) and then
	// crashes with a stable exit code.
	body := "#!/bin/sh\n" +
		"echo x >> " + spawns + "\n" +
		"printf '{\"version\":\"test\",\"pid\":%s,\"phase\":\"execute\",\"updated_at\":\"%s\",\"round_deadline\":\"%s\"}' " +
		"\"$$\" \"$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)\" \"$(date -u -d '+30 minutes' +%Y-%m-%dT%H:%M:%S.%NZ)\" > \"$COBBLE_STATE\"\n" +
		"sleep 0.5\n" +
		"exit 9\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COBBLE_MODEL_API_KEY", "")
	t.Setenv("COBBLE_ROUND_DEADLINE", "")
	t.Setenv("COBBLE_STATE", statePath)

	cfg := baseTestConfig(dir)
	cfg.StatePath = statePath
	cfg.AgentArgs = []string{script}
	cfg.FailFastOnStartup = false
	cfg.SignatureRepeatLimit = 3
	cfg.MaxIncidents = 10

	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runErr := s.Run(ctx)
	if runErr == nil || !strings.Contains(runErr.Error(), "identical failure signature") {
		t.Fatalf("expected a repeated-signature abort, got %v", runErr)
	}
	if got := countLines(t, spawns); got != 3 {
		t.Fatalf("child spawned %d times, want 3 before aborting", got)
	}
}

func baseTestConfig(dir string) Config {
	return Config{
		Workdir: dir, BinaryPath: "/bin/sh", DBPath: filepath.Join(dir, "cobble.db"),
		StatePath: filepath.Join(dir, "state.json"), LogDir: filepath.Join(dir, "selfheal"),
		RoundDuration: 30 * time.Minute, WaitForChallenges: true,
		HeartbeatTimeout: 10 * time.Second, StallTimeout: 10 * time.Second,
		PollInterval: 5 * time.Millisecond, ErrorWindow: time.Minute, DedupeWindow: time.Minute,
		ErrorThreshold: 1000, ConsecutiveFailures: 1000, MaxIncidents: 10, MaxPatchRounds: 0,
		ContextBytes: 1024, MaxOutputTokens: 100, TokenBudget: 1000, TokenHardLimit: 1000,
		IncidentTokenLimit: 500, DiagnoseEnabled: false, SignatureRepeatLimit: 3,
	}
}

func countLines(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return len(strings.Split(strings.TrimRight(string(data), "\n"), "\n"))
}
