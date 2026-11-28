package selfheal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/gateway"
	"cobble/internal/state"
)

// Supervisor owns exactly one contest round. It restarts and repairs the child
// without extending the fixed round deadline.
type Supervisor struct {
	cfg      Config
	board    *blackboard.Blackboard
	model    *gateway.Client
	budget   *tokenBudget
	logger   *slog.Logger
	deadline time.Time
	roundID  string
}

type childOutcome struct {
	Kind      string
	Trigger   string
	Signature string
	ExitCode  int
	Heartbeat state.State
	AgentLog  string
	Killed    bool
}

// New validates paths and prepares the supervisor. The blackboard is opened
// before any child starts so stale intents can be recovered safely.
func New(cfg Config) (*Supervisor, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	deadline, err := resolveDeadlineForMode(cfg.RoundDuration, cfg.StatePath, cfg.WaitForChallenges)
	if err != nil {
		return nil, err
	}
	if err := recoverOrphanedAgent(cfg.StatePath, cfg.BinaryPath, logger); err != nil {
		return nil, err
	}
	bb, err := blackboard.Open(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("selfheal: open database: %w", err)
	}
	s := &Supervisor{
		cfg: cfg, board: bb, logger: logger, deadline: deadline,
		roundID: "round-" + time.Now().UTC().Format("20060102T150405Z"),
		budget:  newTokenBudget(cfg.TokenBudget, cfg.TokenHardLimit, cfg.IncidentTokenLimit),
	}
	if cfg.DiagnoseEnabled && strings.TrimSpace(os.Getenv("COBBLE_MODEL_API_KEY")) != "" {
		modelCfg := gateway.ConfigFromEnv()
		modelCfg.AuditPath = filepath.Join(cfg.LogDir, "model-calls.jsonl")
		model, err := gateway.New(modelCfg)
		if err != nil {
			bb.Close()
			return nil, fmt.Errorf("selfheal: model gateway: %w", err)
		}
		s.model = model
	}
	return s, nil
}

// Close releases the incident database.
func (s *Supervisor) Close() error {
	if s.board != nil {
		return s.board.Close()
	}
	return nil
}

// Run supervises the child until the round completes, the deadline expires,
// or the incident/repair budget is exhausted.
func (s *Supervisor) Run(ctx context.Context) error {
	requeued, failed, err := s.board.RecoverRunningIntents(3)
	if err != nil {
		return fmt.Errorf("selfheal: recover running intents: %w", err)
	}
	if requeued > 0 || failed > 0 {
		s.logger.Warn("recovered stranded intents", "requeued", requeued, "failed", failed)
	}

	incidents := 0
	backoff := time.Second
	lastSignature := ""
	signatureRepeats := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.deadline.IsZero() && !time.Now().Before(s.deadline) {
			s.logger.Warn("round deadline reached; selfheal stopping", "deadline", s.deadline)
			return nil
		}
		out, err := s.runChildOnce(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.logger.Error("agent child failed", "err", err)
		}
		if out.Kind == "" {
			if err == nil {
				return nil
			}
			return err
		}
		if out.Kind == "normal" {
			s.logger.Info("agent round completed normally", "exit_code", out.ExitCode)
			return nil
		}
		s.adoptHeartbeatDeadline(out.Heartbeat)

		incidents++
		if incidents > s.cfg.MaxIncidents {
			s.reportAgentFailure(out)
			return fmt.Errorf("selfheal: incident budget exhausted after %d incidents", s.cfg.MaxIncidents)
		}
		s.logger.Warn("selfheal incident detected",
			"kind", out.Kind, "exit_code", out.ExitCode,
			"trigger", out.Trigger, "signature", out.Signature)

		// A child that died before it ever wrote a heartbeat is failing during
		// startup. Restarting cannot fix a configuration fault, so surface the
		// child's own error instead of burying it in backoff retries.
		if out.Kind == "startup_failure" && s.cfg.FailFastOnStartup {
			s.reportAgentFailure(out)
			return fmt.Errorf("selfheal: agent failed at startup (exit %d); not retrying", out.ExitCode)
		}
		// Repeating the exact same failure signature means the fault is
		// permanent; retrying only delays the report.
		if out.Signature == lastSignature {
			signatureRepeats++
		} else {
			lastSignature, signatureRepeats = out.Signature, 1
		}
		if signatureRepeats >= s.cfg.SignatureRepeatLimit {
			s.reportAgentFailure(out)
			return fmt.Errorf("selfheal: identical failure signature %s repeated %d times; not retrying",
				out.Signature, signatureRepeats)
		}

		if err := s.handleIncident(ctx, out); err != nil {
			s.logger.Error("selfheal repair pipeline failed; falling back to restart", "err", err)
		}
		if !s.deadline.IsZero() && !time.Now().Before(s.deadline) {
			return nil
		}
		if !s.deadline.IsZero() && time.Until(s.deadline) < 5*time.Minute {
			// Do not sleep through the last five minutes.
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func (s *Supervisor) runChildOnce(ctx context.Context) (childOutcome, error) {
	roundDir := filepath.Join(s.cfg.LogDir, "rounds", s.roundID)
	if err := os.MkdirAll(roundDir, 0o700); err != nil {
		return childOutcome{}, err
	}
	logPath := filepath.Join(roundDir, fmt.Sprintf("agent-%d.log", time.Now().UnixNano()))
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return childOutcome{}, err
	}
	defer logFile.Close()

	cmd := exec.Command(s.cfg.BinaryPath, s.cfg.AgentArgs...)
	cmd.Dir = s.cfg.Workdir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = append(os.Environ(), "COBBLE_WORKDIR="+s.cfg.Workdir)
	if !s.deadline.IsZero() {
		cmd.Env = append(cmd.Env, "COBBLE_ROUND_DEADLINE="+s.deadline.UTC().Format(time.RFC3339Nano))
	}
	if err := cmd.Start(); err != nil {
		return childOutcome{}, fmt.Errorf("start agent: %w", err)
	}
	s.logger.Info("agent child started", "pid", cmd.Process.Pid, "deadline", s.deadline, "log", logPath)

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	started := time.Now()
	var lastHB state.State
	lastHBAt := time.Time{}
	prev := state.Counters{}
	ticker := time.NewTicker(s.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			terminateGroup(cmd, time.Second)
			<-waitCh
			return childOutcome{}, ctx.Err()
		case err := <-waitCh:
			out := exitOutcome(cmd, err, lastHB, logPath)
			// Exiting non-zero without ever writing a heartbeat means the child
			// never reached its round loop: a startup fault, not a crash.
			if out.Kind == "crash" && lastHBAt.IsZero() && time.Since(started) <= s.cfg.StartupGrace {
				out.Kind = "startup_failure"
				out.Trigger = fmt.Sprintf("agent exited with code %d before writing a heartbeat", out.ExitCode)
				out.Signature = stableSignature("startup_failure", itoa(int64(out.ExitCode)))
			}
			return out, nil
		case <-ticker.C:
			st, readAt, ok := s.readHeartbeat(cmd.Process.Pid)
			if ok {
				lastHB, lastHBAt = st, readAt
				s.adoptHeartbeatDeadline(st)
			}
			if !ok && time.Since(started) > minDuration(15*time.Second, s.cfg.HeartbeatTimeout) {
				terminateGroup(cmd, 2*time.Second)
				waitErr := <-waitCh
				out := exitOutcome(cmd, waitErr, lastHB, logPath)
				out.Killed = true
				out.Kind = "stall"
				out.Trigger = "heartbeat file was not refreshed by the child"
				out.Signature = stableSignature("stall", out.Trigger)
				return out, nil
			}
			if ok {
				now := time.Now()
				if now.Sub(lastHBAt) > s.cfg.HeartbeatTimeout {
					terminateGroup(cmd, 2*time.Second)
					waitErr := <-waitCh
					out := exitOutcome(cmd, waitErr, lastHB, logPath)
					out.Killed = true
					out.Kind = "stall"
					out.Trigger = fmt.Sprintf("heartbeat stale for %s", now.Sub(lastHBAt).Round(time.Second))
					out.Signature = stableSignature("stall", lastHB.Phase)
					return out, nil
				}
				if lastHB.HasWork && progressAge(lastHB, now) > s.cfg.StallTimeout {
					terminateGroup(cmd, 2*time.Second)
					waitErr := <-waitCh
					out := exitOutcome(cmd, waitErr, lastHB, logPath)
					out.Killed = true
					out.Kind = "stall"
					out.Trigger = fmt.Sprintf("no progress for %s in phase %s", progressAge(lastHB, now).Round(time.Second), lastHB.Phase)
					out.Signature = stableSignature("stall", lastHB.Phase, itoa(lastHB.IntentID))
					return out, nil
				}
				if out, triggered := s.counterOutcome(cmd, waitCh, lastHB, prev, logPath); triggered {
					return out, nil
				}
				prev = lastHB.Counters
			}
		}
	}
}

func (s *Supervisor) counterOutcome(cmd *exec.Cmd, waitCh <-chan error, hb state.State, prev state.Counters, logPath string) (childOutcome, bool) {
	trigger := ""
	kind := ""
	switch {
	case hb.Counters.IntentsFailed >= int64(s.cfg.ConsecutiveFailures):
		kind, trigger = "worker_error", fmt.Sprintf("%d failed intents", hb.Counters.IntentsFailed)
	case hb.Counters.ToolErrors+hb.Counters.ToolWarnings >= int64(s.cfg.ErrorThreshold):
		kind, trigger = "log_flood", fmt.Sprintf("%d classified tool log issues", hb.Counters.ToolErrors+hb.Counters.ToolWarnings)
	case hb.Counters.ModelErrors >= 3:
		kind, trigger = "model_error", fmt.Sprintf("%d model failures", hb.Counters.ModelErrors)
	case hb.Counters.PlatformErrors >= 3:
		kind, trigger = "platform_error", fmt.Sprintf("%d platform failures", hb.Counters.PlatformErrors)
	}
	if trigger == "" {
		return childOutcome{}, false
	}
	terminateGroup(cmd, 2*time.Second)
	waitErr := <-waitCh
	out := exitOutcome(cmd, waitErr, hb, logPath)
	out.Killed = true
	out.Kind = kind
	out.Trigger = trigger
	out.Signature = stableSignature(kind, hb.Counters.LastError, trigger)
	return out, true
}

func (s *Supervisor) readHeartbeat(childPID int) (state.State, time.Time, bool) {
	data, err := os.ReadFile(s.cfg.StatePath)
	if err != nil {
		return state.State{}, time.Time{}, false
	}
	var st state.State
	if err := json.Unmarshal(data, &st); err != nil || st.Pid != childPID {
		return state.State{}, time.Time{}, false
	}
	updated, err := time.Parse(time.RFC3339Nano, st.UpdatedAt)
	if err != nil {
		return state.State{}, time.Time{}, false
	}
	return st, updated, true
}

func (s *Supervisor) adoptHeartbeatDeadline(st state.State) {
	if !s.deadline.IsZero() || st.RoundDeadline == "" {
		return
	}
	if !st.Armed && st.Phase == "waiting_challenges" {
		return
	}
	deadline, err := time.Parse(time.RFC3339Nano, st.RoundDeadline)
	if err != nil {
		return
	}
	s.deadline = deadline
	s.logger.Info("agent armed round deadline", "deadline", deadline)
}

func (s *Supervisor) handleIncident(ctx context.Context, out childOutcome) error {
	contextText := s.collectContext(ctx, out)
	contextJSON, _ := json.Marshal(map[string]any{
		"kind": out.Kind, "trigger": out.Trigger, "signature": out.Signature,
		"exit_code": out.ExitCode, "heartbeat": out.Heartbeat, "context": contextText,
	})
	inc := blackboard.SelfHealIncident{
		RoundID: s.roundID, Kind: out.Kind, Signature: out.Signature,
		Status: "diagnosing", Trigger: out.Trigger, ContextJSON: string(contextJSON),
	}
	id, duplicate, err := s.board.UpsertSelfHealIncident(inc, s.cfg.DedupeWindow)
	if err != nil {
		return err
	}
	if duplicate {
		_ = s.board.UpdateSelfHealIncident(id, "duplicate", "{}", string(contextJSON))
		s.logger.Warn("duplicate incident suppressed", "incident_id", id, "signature", out.Signature)
		return nil
	}
	if s.model == nil || !s.cfg.DiagnoseEnabled {
		_ = s.board.UpdateSelfHealIncident(id, "unrepaired", "{}", string(contextJSON))
		s.logger.Warn("selfheal diagnosis unavailable; restarting instead", "incident_id", id,
			"diagnose_enabled", s.cfg.DiagnoseEnabled, "model_configured", s.model != nil)
		return nil
	}
	patchRounds := repairBudgetFor(s.cfg.MaxPatchRounds, s.deadline, time.Now())
	lastFailure := ""
	for attempt := 1; attempt <= patchRounds; attempt++ {
		diagnosis, usage, err := s.diagnose(ctx, id, contextText, lastFailure)
		s.budget.commit(usage, id)
		if err != nil {
			_ = s.board.UpdateSelfHealIncident(id, "diagnosis_failed", "{}", string(contextJSON))
			return err
		}
		diagJSON, _ := json.Marshal(diagnosis)
		_ = s.board.UpdateSelfHealIncident(id, "repairing", string(diagJSON), string(contextJSON))
		if len(diagnosis.Patch) == 0 {
			_ = s.board.UpdateSelfHealIncident(id, "restart_only", string(diagJSON), string(contextJSON))
			return nil
		}
		repairID, err := s.board.AddSelfHealRepair(blackboard.SelfHealRepair{
			IncidentID: id, Attempt: attempt, ValidationStatus: "validating",
		})
		if err != nil {
			return err
		}
		validation, patchPath, backupPath, applyErr := s.applyAndValidate(ctx, id, attempt, diagnosis.Patch)
		_ = s.board.UpdateSelfHealRepairArtifacts(repairID, patchPath, backupPath)
		_ = s.board.UpdateSelfHealRepair(repairID, statusFor(applyErr), validation)
		if applyErr == nil {
			_ = s.board.UpdateSelfHealIncident(id, "repaired", string(diagJSON), string(contextJSON))
			s.logger.Info("selfheal patch validated and promoted", "incident_id", id, "attempt", attempt)
			return nil
		}
		lastFailure = validation + "\n" + applyErr.Error()
		s.logger.Warn("selfheal patch attempt failed", "incident_id", id, "attempt", attempt, "err", applyErr)
	}
	_ = s.board.UpdateSelfHealIncident(id, "unrepaired", "{}", string(contextJSON))
	return fmt.Errorf("selfheal patch rounds exhausted")
}

func exitOutcome(cmd *exec.Cmd, waitErr error, hb state.State, logPath string) childOutcome {
	code := 0
	if waitErr != nil {
		code = 1
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		}
	}
	out := childOutcome{ExitCode: code, Heartbeat: hb, AgentLog: logPath}
	if code == 0 {
		out.Kind = "normal"
		out.Signature = "normal"
		return out
	}
	out.Kind = "crash"
	out.Trigger = fmt.Sprintf("agent exited with code %d", code)
	if cmd.ProcessState != nil {
		out.Trigger = cmd.ProcessState.String()
	}
	out.Signature = stableSignature("crash", itoa(int64(code)), hb.Counters.LastError)
	return out
}

func terminateGroup(cmd *exec.Cmd, grace time.Duration) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	time.Sleep(grace)
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

// repairBudgetFor returns how many patch attempts an incident may consume.
//
// A zero deadline means the round has not armed yet ("waiting for challenges"),
// not that time has run out, so the full budget applies. Treating it as "no time
// left" used to disable self-repair precisely when a startup fault needed it.
func repairBudgetFor(maxPatchRounds int, deadline, now time.Time) int {
	if deadline.IsZero() {
		return maxPatchRounds
	}
	remaining := deadline.Sub(now)
	if remaining < 5*time.Minute {
		return 0
	}
	if remaining < 15*time.Minute && maxPatchRounds > 1 {
		return 1
	}
	return maxPatchRounds
}

// reportAgentFailure surfaces the child's own error on the supervisor's log
// stream. Without this the root cause stays hidden in the per-round agent log
// while the operator only sees restart noise.
func (s *Supervisor) reportAgentFailure(out childOutcome) {
	s.logger.Error("agent failure detail",
		"kind", out.Kind, "exit_code", out.ExitCode, "trigger", out.Trigger, "log", out.AgentLog)
	for _, line := range tailLogLines(out.AgentLog, 5) {
		s.logger.Error("agent output", "line", line)
	}
}

// maxLogTailBytes bounds how much of a child log is read when reporting a
// failure, so a runaway log cannot be pulled into memory.
const maxLogTailBytes = 64 * 1024

// tailLogLines returns up to n trailing non-empty lines of a log file.
func tailLogLines(path string, n int) []string {
	if path == "" || n <= 0 {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	if info, statErr := file.Stat(); statErr == nil && info.Size() > maxLogTailBytes {
		if _, seekErr := file.Seek(info.Size()-maxLogTailBytes, io.SeekStart); seekErr != nil {
			return nil
		}
	}
	data, err := io.ReadAll(io.LimitReader(file, maxLogTailBytes))
	if err != nil {
		return nil
	}
	raw := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	lines := make([]string, 0, n)
	for i := len(raw) - 1; i >= 0 && len(lines) < n; i-- {
		if strings.TrimSpace(raw[i]) == "" {
			continue
		}
		lines = append([]string{raw[i]}, lines...)
	}
	return lines
}

func recoverOrphanedAgent(statePath, binaryPath string, logger *slog.Logger) error {
	data, err := os.ReadFile(statePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read previous heartbeat: %w", err)
	}
	var st state.State
	if err := json.Unmarshal(data, &st); err != nil || st.Pid <= 1 || st.Phase == "ended" {
		return nil
	}
	if err := syscall.Kill(st.Pid, 0); err != nil {
		return nil // stale pid from a dead process
	}
	// A live pid is not proof that it is ours: the recorded pid may have been
	// recycled by an unrelated process. Never signal a process group we have not
	// positively identified as a Cobble agent.
	if !agentProcessMatches(st.Pid, binaryPath) {
		logger.Warn("heartbeat pid is alive but does not belong to this agent", "pid", st.Pid)
		return nil
	}
	if pgid, pgErr := syscall.Getpgid(st.Pid); pgErr == nil && pgid == syscall.Getpgrp() {
		logger.Warn("refusing to terminate the process group this supervisor belongs to", "pid", st.Pid, "pgid", pgid)
		return nil
	}
	logger.Warn("terminating orphaned agent process group", "pid", st.Pid, "phase", st.Phase)
	_ = syscall.Kill(-st.Pid, syscall.SIGTERM)
	time.Sleep(2 * time.Second)
	_ = syscall.Kill(-st.Pid, syscall.SIGKILL)
	return nil
}

// agentProcessMatches reports whether pid really is the Cobble binary, so
// stale-heartbeat recovery cannot signal an unrelated recycled pid.
func agentProcessMatches(pid int, binaryPath string) bool {
	// /proc/<pid>/exe is authoritative, but it is unreadable for processes owned
	// by other users and reports " (deleted)" for replaced binaries.
	if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil && exe != "" {
		resolvedExe, exeErr := filepath.EvalSymlinks(exe)
		resolvedWant, wantErr := filepath.EvalSymlinks(binaryPath)
		if exeErr == nil && wantErr == nil && resolvedExe == resolvedWant {
			return true
		}
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return false
	}
	for _, arg := range strings.Split(string(cmdline), "\x00") {
		if arg == binaryPath {
			return true
		}
	}
	return false
}

func resolveDeadline(duration time.Duration, statePath string) (time.Time, error) {
	return resolveDeadlineForMode(duration, statePath, false)
}

func resolveDeadlineForMode(duration time.Duration, statePath string, waitForChallenges bool) (time.Time, error) {
	if raw := strings.TrimSpace(os.Getenv("COBBLE_ROUND_DEADLINE")); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return time.Time{}, fmt.Errorf("selfheal: invalid COBBLE_ROUND_DEADLINE: %w", err)
		}
		return t, nil
	}
	if data, err := os.ReadFile(statePath); err == nil {
		var st state.State
		if json.Unmarshal(data, &st) == nil && st.Phase != "ended" {
			if deadline, parseErr := time.Parse(time.RFC3339Nano, st.RoundDeadline); parseErr == nil && time.Now().Before(deadline) &&
				(st.Armed || st.Phase != "waiting_challenges") {
				return deadline, nil
			}
		}
	}
	if waitForChallenges {
		return time.Time{}, nil
	}
	if raw := strings.TrimSpace(os.Getenv("COBBLE_ROUND_SECONDS")); raw != "" {
		if secs, err := time.ParseDuration(raw + "s"); err == nil && secs > 0 {
			duration = secs
		}
	}
	return time.Now().Add(duration), nil
}

func progressAge(st state.State, now time.Time) time.Duration {
	raw := st.ProgressAt
	if raw == "" {
		raw = st.UpdatedAt
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return 0
	}
	return now.Sub(t)
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func statusFor(err error) string {
	if err == nil {
		return "passed"
	}
	return "failed"
}

// tokenBudget is process-local and incident-scoped. It is deliberately
// independent from the solve budget tracked by gateway.Budget.
type tokenBudget struct {
	mu          sync.Mutex
	soft        int
	hard        int
	incidentCap int
	total       int
	incidents   map[int64]int
}

func newTokenBudget(soft, hard, incidentCap int) *tokenBudget {
	return &tokenBudget{soft: soft, hard: hard, incidentCap: incidentCap, incidents: make(map[int64]int)}
}

func (b *tokenBudget) reserve(incidentID int64, minTokens int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hard > 0 && b.total+minTokens > b.hard {
		return fmt.Errorf("selfheal token hard limit reached: %d/%d", b.total, b.hard)
	}
	if b.incidentCap > 0 && b.incidents[incidentID]+minTokens > b.incidentCap {
		return fmt.Errorf("selfheal incident token limit reached: %d/%d", b.incidents[incidentID], b.incidentCap)
	}
	return nil
}

func (b *tokenBudget) commit(usage gateway.Usage, incidentID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total += usage.TotalTokens
	b.incidents[incidentID] += usage.TotalTokens
}

func stableSignature(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return fmt.Sprintf("%x", sum[:8])
}

func itoa(v int64) string {
	return strconv.FormatInt(v, 10)
}
