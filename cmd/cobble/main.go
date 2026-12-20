// Package main is the Cobble control-plane entry point.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"cobble/internal/agent"
	"cobble/internal/blackboard"
	"cobble/internal/gateway"
	"cobble/internal/harness"
	"cobble/internal/mcp"
	"cobble/internal/platform"
	"cobble/internal/profiles"
	"cobble/internal/secretstore"
	"cobble/internal/selfheal"
	"cobble/internal/skills"
	"cobble/internal/state"
	"cobble/internal/tools"
	"cobble/internal/workbench"
	"cobble/internal/worker"
)

var version = "0.1.0-m0"

type options struct {
	workerPath  string
	interpreter string
	pollEvery   time.Duration
	workerWait  time.Duration
	memLimitMB  int64
	cpuLimitSec int64
	maxAttempts int
	once        bool
}

// errInvalidInput marks a caller mistake (bad flag value, missing required
// operand) so the CLI can report it separately from an execution failure.
var errInvalidInput = errors.New("invalid input")

func main() {
	// Internal self-shim mode: set rlimits, then exec the real worker command.
	if len(os.Args) > 1 && os.Args[1] == "__shim" {
		if err := worker.Shim(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "shim:", err)
			os.Exit(125)
		}
		return // unreachable after a successful Exec
	}

	defaultRuntimeDir := defaultWorkdir()
	fs := flag.NewFlagSet("cobble", flag.ContinueOnError)
	var (
		dbPath      = fs.String("db", filepath.Join(defaultRuntimeDir, "data", "cobble.db"), "SQLite database path")
		workerPath  = fs.String("worker", "worker/main.py", "Python worker script")
		toolsPath   = fs.String("tools", "tools/manifest.json", "tool whitelist manifest")
		skillsPath  = fs.String("skills", "skills/manifest.json", "skill card manifest")
		interpreter = fs.String("python", "python3", "Python interpreter")
		statePath   = fs.String("state", filepath.Join(defaultRuntimeDir, "data", "state.json"), "heartbeat state file path")
		pollEvery   = fs.Duration("poll", 2*time.Second, "pending-intent poll interval")
		wTimeout    = fs.Duration("worker-timeout", 30*time.Second, "per-intent worker timeout")
		memLimitMB  = fs.Int64("mem-limit", 300, "worker RLIMIT_AS in MB")
		cpuSeconds  = fs.Int64("cpu-limit", 60, "worker RLIMIT_CPU in seconds")
		maxAttempts = fs.Int("max-attempts", 3, "attempts before an intent fails permanently")
		once        = fs.Bool("once", false, "process at most one intent, then exit")
		serveAddr   = fs.String("addr", envOr("COBBLE_AGENT_ADDR", "127.0.0.1:8766"), "agent HTTP/SSE listen address (serve)")
		sessionsDir = fs.String("sessions-dir", "", "agent session workspace root (serve)")
	)
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// profile-check validates that the active profile resolves to at least one
	// worker tool. It deliberately runs before any state is opened so a broken
	// profile cannot touch the database, and so `start.sh check` fails here
	// instead of letting `run` die seconds later.
	if fs.Arg(0) == "profile-check" {
		resolved, err := resolveProfileTools(*toolsPath, envOr("COBBLE_ROOT", "."), envOr("COBBLE_PROFILE", "contest"))
		if err != nil {
			logger.Error("load profile", "err", err)
			os.Exit(1)
		}
		if len(resolved.Unmatched) > 0 {
			logger.Warn("profile declares capability namespaces with no worker tools",
				"profile", resolved.Profile, "namespaces", resolved.Unmatched,
				"available", resolved.Manifest.Namespaces())
		}
		if len(resolved.Manifest.Tools) == 0 {
			logger.Error("profile exposes no tools", "profile", resolved.Profile,
				"declared", resolved.Declared, "available", resolved.Manifest.Namespaces())
			os.Exit(1)
		}
		logger.Info("profile check ok", "profile", resolved.Profile,
			"tools", len(resolved.Manifest.Tools), "namespaces", resolved.Manifest.Namespaces())
		return
	}

	bb, err := blackboard.Open(*dbPath)
	if err != nil {
		logger.Error("open blackboard", "err", err)
		os.Exit(1)
	}
	defer bb.Close()

	switch fs.Arg(0) {
	case "serve":
		if err := runAgentServer(logger, bb, defaultRuntimeDir, *serveAddr, *sessionsDir); err != nil {
			logger.Error("agent server", "err", err)
			os.Exit(1)
		}

	case "add":
		if fs.NArg() != 3 {
			fmt.Fprintln(os.Stderr, "usage: cobble [-flags] add <kind> <payload-json>")
			os.Exit(2)
		}
		kind, payload := fs.Arg(1), fs.Arg(2)
		if !json.Valid([]byte(payload)) {
			fmt.Fprintln(os.Stderr, "payload is not valid JSON")
			os.Exit(2)
		}
		id, err := bb.AddIntent(kind, payload)
		if err != nil {
			logger.Error("add intent", "err", err)
			os.Exit(1)
		}
		fmt.Println(id)

	case "runs":
		runs, err := bb.ListToolRuns(50)
		if err != nil {
			logger.Error("list tool runs", "err", err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		for _, r := range runs {
			if err := enc.Encode(r); err != nil {
				logger.Error("encode tool run", "err", err)
				os.Exit(1)
			}
		}

	case "mcp-list", "mcp-call":
		if err := runMcpCommand(fs); err != nil {
			writeMcpError(err)
			os.Exit(1)
		}

	case "metrics":
		summary, err := bb.MetricsSummary()
		if err != nil {
			logger.Error("metrics", "err", err)
			os.Exit(1)
		}
		if err := json.NewEncoder(os.Stdout).Encode(summary); err != nil {
			logger.Error("encode metrics", "err", err)
			os.Exit(1)
		}

	case "ls":
		intents, err := bb.ListIntents()
		if err != nil {
			logger.Error("list intents", "err", err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		for _, it := range intents {
			if err := enc.Encode(it); err != nil {
				logger.Error("encode intent", "err", err)
				os.Exit(1)
			}
		}

	case "wb-status", "wb-export", "wb-import", "wb-rebuild", "wb-apply", "wb-events", "wb-candidates",
		"wb-candidate-create", "wb-candidate-ground", "wb-candidate-reject", "wb-submission-create",
		"wb-graph", "wb-hint-add":
		if err := runWorkbenchCommand(fs, bb); err != nil {
			writeWorkbenchError(err)
			os.Exit(1)
		}

	case "graph":
		if err := runGraphCommand(fs, bb); err != nil {
			writeWorkbenchError(err)
			os.Exit(1)
		}

	case "secret-set", "secret-get", "secret-list", "secret-rotate", "secret-delete",
		"secret-rollback", "secret-check", "secret-reference":
		if err := runSecretCommand(fs, bb, defaultRuntimeDir); err != nil {
			writeSecretError(err)
			os.Exit(1)
		}

	case "":
		opts := options{
			workerPath:  *workerPath,
			interpreter: *interpreter,
			pollEvery:   *pollEvery,
			workerWait:  *wTimeout,
			memLimitMB:  *memLimitMB,
			cpuLimitSec: *cpuSeconds,
			maxAttempts: *maxAttempts,
			once:        *once,
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		hb := state.New(*statePath, version)
		tm, err := tools.LoadManifest(*toolsPath)
		if err != nil {
			logger.Error("load tool manifest", "err", err)
			os.Exit(1)
		}
		if err := runLoop(ctx, logger, bb, hb, tm, opts); err != nil {
			logger.Error("run loop", "err", err)
			os.Exit(1)
		}

	case "platform-check":
		cfg := platformConfigFromEnv()
		pc, err := platform.New(cfg)
		if err != nil {
			logger.Error("platform config", "err", err)
			os.Exit(1)
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		problems, err := pc.ListChallenges(ctx)
		if err != nil {
			logger.Error("platform check failed", "err", err)
			os.Exit(1)
		}
		for _, p := range problems {
			fmt.Printf("%s\t%d\t%s\n", p.PID, p.Score, p.Title)
		}
		logger.Info("platform check ok", "problems", len(problems), "logins", pc.LoginCount())

	case "run":
		// Full autonomous round: everything from environment, no stdin.
		resolved, err := resolveProfileTools(*toolsPath, envOr("COBBLE_ROOT", "."), envOr("COBBLE_PROFILE", "contest"))
		if err != nil {
			logger.Error("load profile", "err", err)
			os.Exit(1)
		}
		if len(resolved.Unmatched) > 0 {
			logger.Warn("profile declares capability namespaces with no worker tools",
				"profile", resolved.Profile, "namespaces", resolved.Unmatched,
				"available", resolved.Manifest.Namespaces())
		}
		toolManifest := resolved.Manifest
		if len(toolManifest.Tools) == 0 {
			logger.Error("profile exposes no tools", "profile", resolved.Profile,
				"declared", resolved.Declared, "available", resolved.Manifest.Namespaces())
			os.Exit(1)
		}
		workdir := resolveWorkdir()
		auditPath := os.Getenv("COBBLE_MODEL_AUDIT_PATH")
		if auditPath == "" {
			auditPath = filepath.Join(workdir, "data", "model-calls", "model-calls.jsonl")
		}
		modelCfg := gateway.ConfigFromEnv()
		modelCfg.AuditPath = auditPath
		gw, err := gateway.New(modelCfg)
		if err != nil {
			logger.Error("gateway config", "err", err)
			os.Exit(1)
		}
		pc, err := platform.New(platformConfigFromEnv())
		if err != nil {
			logger.Error("platform config", "err", err)
			os.Exit(1)
		}
		skillManifest, err := skills.LoadManifest(*skillsPath)
		if err != nil {
			logger.Error("skills manifest", "err", err)
			os.Exit(1)
		}
		softBudget := 0
		if v := os.Getenv("COBBLE_TOKEN_BUDGET"); v != "" {
			fmt.Sscanf(v, "%d", &softBudget)
		}
		budget := gateway.NewBudget(softBudget)
		if v := os.Getenv("COBBLE_TOTAL_TOKEN_HARD_LIMIT"); v != "" {
			var hardBudget int
			fmt.Sscanf(v, "%d", &hardBudget)
			budget.SetTotalHardLimit(hardBudget)
			logger.Warn("hard total token limit enabled", "tokens", hardBudget)
		}
		self, _ := os.Executable()
		// Prefer the bundled portable Python (has scapy/gmpy2) when present.
		workerInterpreter := envOr("COBBLE_PYTHON", *interpreter)
		roundMinutes := 90
		if v := os.Getenv("COBBLE_ROUND_MINUTES"); v != "" {
			fmt.Sscanf(v, "%d", &roundMinutes)
		}
		roundDuration := time.Duration(roundMinutes) * time.Minute
		if v := os.Getenv("COBBLE_ROUND_SECONDS"); v != "" {
			var secs int
			fmt.Sscanf(v, "%d", &secs)
			if secs > 0 {
				roundDuration = time.Duration(secs) * time.Second
			}
		}
		waitForChallenges := true
		if v := strings.TrimSpace(os.Getenv("COBBLE_WAIT_FOR_CHALLENGES")); v != "" {
			if b, err := strconv.ParseBool(v); err == nil {
				waitForChallenges = b
			}
		}
		challengePollInterval := durationEnvOr("COBBLE_CHALLENGE_POLL_INTERVAL", 10*time.Second)
		challengeWaitTimeout := durationEnvOr("COBBLE_CHALLENGE_WAIT_TIMEOUT", 2*time.Hour)
		challengeRefreshInterval := durationEnvOr("COBBLE_CHALLENGE_REFRESH_INTERVAL", 60*time.Second)
		expectedChallenges := intEnvOr("COBBLE_EXPECTED_CHALLENGES", 4)
		challengeConfirmPolls := intEnvOr("COBBLE_CHALLENGE_CONFIRM_POLLS", 2)
		challengeMaxPolls := intEnvOr("COBBLE_CHALLENGE_MAX_POLLS", 720)
		challengeCooldownInterval := durationEnvOr("COBBLE_CHALLENGE_COOLDOWN_INTERVAL", 5*time.Minute)
		challengeArmPolicy := envOr("COBBLE_CHALLENGE_ARM_POLICY", "auto")
		roundDeadline := time.Time{}
		roundDeadlineSet := false
		if raw := strings.TrimSpace(os.Getenv("COBBLE_ROUND_DEADLINE")); raw != "" {
			deadline, parseErr := time.Parse(time.RFC3339Nano, raw)
			if parseErr != nil {
				logger.Error("invalid round deadline", "err", parseErr)
				os.Exit(2)
			}
			roundDeadline = deadline
			roundDeadlineSet = true
			if remaining := time.Until(deadline); remaining > 0 && remaining < roundDuration {
				roundDuration = remaining
			}
		}
		sessionID := fmt.Sprintf("round-%d", time.Now().UnixNano())
		sessionLog, err := harness.OpenSessionLog(filepath.Join(workdir, "data", "sessions", sessionID, "events.jsonl"))
		if err != nil {
			logger.Error("open session log", "err", err)
			os.Exit(1)
		}
		defer sessionLog.Close()
		progress := harness.NewProgress()
		progress.SetStore(&state.ProgressStore{Board: bb})
		hb := state.New(*statePath, version)
		if roundDeadline.IsZero() && !waitForChallenges {
			roundDeadline = time.Now().Add(roundDuration)
		}
		if roundDeadlineSet || !roundDeadline.IsZero() {
			if err := hb.SetRoundDeadline(roundDeadline); err != nil {
				logger.Warn("set heartbeat deadline", "err", err)
			}
		} else if err := hb.ClearRoundDeadline(); err != nil {
			logger.Warn("clear heartbeat deadline", "err", err)
		}
		if requeued, failed, err := bb.RecoverRunningIntents(*maxAttempts); err != nil {
			logger.Error("recover running intents", "err", err)
			os.Exit(1)
		} else if requeued > 0 || failed > 0 {
			logger.Warn("recovered stranded intents", "requeued", requeued, "failed", failed)
		}
		maxOutputTokens := 131072
		contextTokenLimit := 1048576
		if v := os.Getenv("COBBLE_MODEL_CONTEXT_TOKENS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				contextTokenLimit = n
			}
		}
		if v := os.Getenv("COBBLE_MAX_OUTPUT_TOKENS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				maxOutputTokens = n
			}
		}
		bootstrapMaxOutputTokens := 32768
		if v := os.Getenv("COBBLE_BOOTSTRAP_MAX_OUTPUT_TOKENS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				bootstrapMaxOutputTokens = n
			}
		}
		reasonMaxOutputTokens := 65536
		if v := os.Getenv("COBBLE_REASON_MAX_OUTPUT_TOKENS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				reasonMaxOutputTokens = n
			}
		}
		recoveryMaxOutputTokens := 32768
		if v := os.Getenv("COBBLE_RECOVERY_MAX_OUTPUT_TOKENS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				recoveryMaxOutputTokens = n
			}
		}
		deepReasoning := true
		if v := os.Getenv("COBBLE_DEEP_REASONING"); v != "" {
			if b, err := strconv.ParseBool(v); err == nil {
				deepReasoning = b
			}
		}
		deepReasoningMaxOutputTokens := 65536
		if v := os.Getenv("COBBLE_DEEP_REASONING_MAX_OUTPUT_TOKENS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				deepReasoningMaxOutputTokens = n
			}
		}
		contextFactsTokens := 0
		if v := os.Getenv("COBBLE_CONTEXT_FACTS_TOKENS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				contextFactsTokens = n
			}
		}
		factLoadLimit := 1000
		if v := os.Getenv("COBBLE_FACT_LOAD_LIMIT"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				factLoadLimit = n
			}
		}
		recentObservationLimit := 12
		if v := os.Getenv("COBBLE_RECENT_OBSERVATIONS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				recentObservationLimit = n
			}
		}
		recentObservationChars := 4096
		if v := os.Getenv("COBBLE_RECENT_OBSERVATION_CHARS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				recentObservationChars = n
			}
		}
		flagReplayMode := envOr("COBBLE_FLAG_REPLAY_MODE", "fallback")
		flagReplayTimeout := durationEnvOr("COBBLE_FLAG_REPLAY_TIMEOUT", 30*time.Second)
		globalFlagFormat := strings.TrimSpace(os.Getenv("COBBLE_FLAG_FORMAT"))
		asyncAudit := true
		if v := os.Getenv("COBBLE_AUDIT_ASYNC"); v != "" {
			if b, err := strconv.ParseBool(v); err == nil {
				asyncAudit = b
			}
		}
		parallelReasons := 4
		if v := os.Getenv("COBBLE_PARALLEL_REASONS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				parallelReasons = n
			}
		}
		parallelTools := 1
		if v := os.Getenv("COBBLE_PARALLEL_TOOLS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				parallelTools = n
			}
		}
		stepwiseTools := true
		if v := os.Getenv("COBBLE_STEPWISE_TOOLS"); v != "" {
			if b, err := strconv.ParseBool(v); err == nil {
				stepwiseTools = b
			}
		}
		stepwiseMaxActions := 1
		if v := os.Getenv("COBBLE_STEPWISE_MAX_ACTIONS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				stepwiseMaxActions = n
			}
		}
		bootstrapConcurrency := 6
		if v := os.Getenv("COBBLE_BOOTSTRAP_CONCURRENCY"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				bootstrapConcurrency = n
			}
		}
		mach := &state.Machine{
			Platform: pc,
			Board:    bb,
			Orch: &state.Orchestrator{
				Board:     bb,
				Model:     gw,
				Budget:    budget,
				Skills:    skillManifest,
				Tools:     toolManifest,
				Logger:    logger,
				Session:   sessionLog,
				Progress:  progress,
				Heartbeat: hb,

				StepwiseTools:                stepwiseTools,
				StepwiseMaxActions:           stepwiseMaxActions,
				BootstrapConcurrency:         bootstrapConcurrency,
				ContextTokenLimit:            contextTokenLimit,
				ContextFactsTokenLimit:       contextFactsTokens,
				FactLoadLimit:                factLoadLimit,
				RecentObservationLimit:       recentObservationLimit,
				RecentObservationChars:       recentObservationChars,
				DeepReasoning:                deepReasoning,
				DeepReasoningMaxOutputTokens: deepReasoningMaxOutputTokens,
				MaxOutputTokens:              maxOutputTokens,
				BootstrapMaxOutputTokens:     bootstrapMaxOutputTokens,
				ReasonMaxOutputTokens:        reasonMaxOutputTokens,
				RecoveryMaxOutputTokens:      recoveryMaxOutputTokens,
			},
			Exec: &worker.Executor{
				Opts: worker.ExecutorOptions{
					Self: self, Script: *workerPath, Interpreter: workerInterpreter, Owner: leaseOwner(),
					DefaultTimeout: 30 * time.Second, DefaultMemMB: 300, DefaultCPUSec: 60,
					MaxAttempts: *maxAttempts, Tools: toolManifest,
				},
				Board:   bb,
				Session: sessionLog,
				Logger:  logger,
			},
			Cfg: state.MachineConfig{
				Workdir:                   workdir,
				RoundDuration:             roundDuration,
				RoundDeadline:             roundDeadline,
				WrapUpLead:                5 * time.Minute,
				PollInterval:              2 * time.Second,
				MaxReasonPerRound:         1024,
				MaxIdleReasonRetries:      360,
				ParallelReasons:           parallelReasons,
				ParallelTools:             parallelTools,
				WaitForChallenges:         waitForChallenges,
				ChallengePollInterval:     challengePollInterval,
				ChallengeWaitTimeout:      challengeWaitTimeout,
				ChallengeRefreshInterval:  challengeRefreshInterval,
				ExpectedChallenges:        expectedChallenges,
				ChallengeConfirmPolls:     challengeConfirmPolls,
				ChallengeMaxPolls:         challengeMaxPolls,
				ChallengeCooldownInterval: challengeCooldownInterval,
				ChallengeArmPolicy:        challengeArmPolicy,
				GlobalFlagFormat:          globalFlagFormat,
				FlagReplayMode:            flagReplayMode,
				FlagReplayTimeout:         flagReplayTimeout,
				AsyncAudit:                asyncAudit,
			},
			Logger:    logger,
			Session:   sessionLog,
			Progress:  progress,
			Heartbeat: hb,
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := mach.RunRound(ctx); err != nil {
			logger.Error("round failed", "err", err)
			os.Exit(1)
		}

	case "selfheal":
		if fs.NArg() != 2 || fs.Arg(1) != "run" {
			fmt.Fprintln(os.Stderr, "usage: cobble [-flags] selfheal run")
			os.Exit(2)
		}
		agentArgs := []string{
			"-db", *dbPath,
			"-state", *statePath,
			"-worker", *workerPath,
			"-tools", *toolsPath,
			"-skills", *skillsPath,
			"-python", *interpreter,
			"-poll", pollEvery.String(),
			"-worker-timeout", wTimeout.String(),
			"-mem-limit", fmt.Sprint(*memLimitMB),
			"-cpu-limit", fmt.Sprint(*cpuSeconds),
			"-max-attempts", fmt.Sprint(*maxAttempts),
			"run",
		}
		cfg, err := selfheal.ConfigFromEnv(agentArgs)
		if err != nil {
			logger.Error("selfheal config", "err", err)
			os.Exit(1)
		}
		cfg.DBPath = *dbPath
		cfg.StatePath = *statePath
		cfg.BinaryPath = selfExecutable()
		cfg.Logger = logger
		supervisor, err := selfheal.New(cfg)
		if err != nil {
			logger.Error("selfheal init", "err", err)
			os.Exit(1)
		}
		defer supervisor.Close()
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		if err := supervisor.Run(ctx); err != nil {
			logger.Error("selfheal run", "err", err)
			os.Exit(1)
		}

	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", fs.Arg(0))
		os.Exit(2)
	}
}

// runAgentServer starts the native Cobble agent runtime API (norma loop +
// ToolBroker + core-owned sessions/events/evidence). It is the only writer of
// agent facts; the BFF proxies this API and keeps no second copy.
func runAgentServer(logger *slog.Logger, bb *blackboard.Blackboard, workdir, addr, sessionsDir string) error {
	cfg := agent.LoadConfig(bb, workdir)
	if sessionsDir != "" {
		if abs, err := filepath.Abs(sessionsDir); err == nil {
			cfg.SessionsDir = abs
		} else {
			cfg.SessionsDir = sessionsDir
		}
	}
	var secrets *secretstore.Store
	keyPath := envOr("COBBLE_MASTER_KEY_FILE", filepath.Join(workdir, "data", "master.key"))
	if os.Getenv("COBBLE_MASTER_KEY") != "" {
		if key, err := secretstore.LoadOrCreateMasterKey(os.Getenv("COBBLE_MASTER_KEY"), keyPath); err == nil {
			defer key.Zero()
			secrets = secretstore.New(bb, key)
		} else {
			logger.Warn("agent secrets unavailable", "err", err)
		}
	} else if _, err := os.Stat(keyPath); err == nil {
		if key, err := secretstore.LoadOrCreateMasterKey("", keyPath); err == nil {
			defer key.Zero()
			secrets = secretstore.New(bb, key)
		} else {
			logger.Warn("agent secrets unavailable", "err", err)
		}
	}
	engine, err := agent.NewEngine(cfg, secrets)
	if err != nil {
		return err
	}
	defer engine.Close()
	handler := agent.NewServer(engine).Handler()
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		logger.Info("agent core listening", "addr", addr, "sessions_dir", cfg.SessionsDir, "fake_provider", cfg.EnableFake)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func selfExecutable() string {
	p, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	return p
}

func leaseOwner() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "cobble"
	}
	return fmt.Sprintf("%s-%d", host, os.Getpid())
}

// skillsPathFlag returns the -skills flag value (defaults to skills/manifest.json).
func skillsPathFlag(fs *flag.FlagSet) string {
	if f := fs.Lookup("skills"); f != nil {
		return f.Value.String()
	}
	return "skills/manifest.json"
}

func platformConfigFromEnv() platform.Config {
	return platform.Config{
		BaseURL:     os.Getenv("COBBLE_PLATFORM_URL"),
		UID:         os.Getenv("COBBLE_UID"),
		Password:    os.Getenv("COBBLE_PASSWORD"),
		CookiePath:  envOr("COBBLE_COOKIE_PATH", filepath.Join(resolveWorkdir(), "data", "cookies.json")),
		AllowHosts:  splitCSV(os.Getenv("COBBLE_ALLOW_HOSTS")),
		ProblemType: os.Getenv("COBBLE_PLATFORM_PROBLEM_TYPE"),
		Endpoints: platform.Endpoints{
			Login:  os.Getenv("COBBLE_PLATFORM_LOGIN_PATH"),
			List:   os.Getenv("COBBLE_PLATFORM_LIST_PATH"),
			Query:  os.Getenv("COBBLE_PLATFORM_QUERY_PATH"),
			Submit: os.Getenv("COBBLE_PLATFORM_SUBMIT_PATH"),
		},
	}
}
func defaultWorkdir() string {
	return resolveWorkdir()
}

// resolvedProfileTools is the outcome of narrowing the tool manifest by profile.
type resolvedProfileTools struct {
	Profile   string
	Declared  []string
	Unmatched []string
	Manifest  *tools.Manifest
}

// resolveProfileTools narrows the worker tool manifest to the capability
// namespaces the active profile grants. This is the single place where the
// profile vocabulary meets the manifest, so `run` and `profile-check` can never
// drift apart. Namespaces with no backing tool are reported rather than silently
// dropping capabilities.
func resolveProfileTools(toolsPath, profileRoot, profileName string) (resolvedProfileTools, error) {
	manifest, err := tools.LoadManifest(toolsPath)
	if err != nil {
		return resolvedProfileTools{}, err
	}
	profile, err := profiles.Load(filepath.Join(profileRoot, "profiles"), profileName)
	if err != nil {
		return resolvedProfileTools{}, err
	}
	filtered, unmatched := manifest.Filter(profile.Tools)
	return resolvedProfileTools{
		Profile:   profileName,
		Declared:  profile.Tools,
		Unmatched: unmatched,
		Manifest:  filtered,
	}, nil
}

func resolveWorkdir() string {
	workdir := envOr("COBBLE_WORKDIR", "var")
	abs, err := filepath.Abs(workdir)
	if err != nil {
		return workdir
	}
	return abs
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func durationEnvOr(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return def
}

func intEnvOr(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return def
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func runLoop(ctx context.Context, logger *slog.Logger, bb *blackboard.Blackboard, hb *state.Heartbeat, tm *tools.Manifest, o options) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := hb.Beat("idle", 0); err != nil {
		logger.Warn("heartbeat write failed", "err", err)
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		it, ok, err := bb.ClaimPending()
		if err != nil {
			logger.Error("claim pending intent", "err", err)
		} else if !ok {
			if err := hb.Beat("idle", 0); err != nil {
				logger.Warn("heartbeat write failed", "err", err)
			}
		} else {
			logger.Info("intent claimed", "id", it.ID, "kind", it.Kind, "attempt", it.Attempts)
			if err := hb.Beat("running", it.ID); err != nil {
				logger.Warn("heartbeat write failed", "err", err)
			}
			handleIntent(ctx, logger, bb, tm, self, it, o)
			if err := hb.Beat("idle", 0); err != nil {
				logger.Warn("heartbeat write failed", "err", err)
			}
			if o.once {
				return nil
			}
			continue // immediately look for the next intent
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(o.pollEvery):
		}
	}
}

func handleIntent(ctx context.Context, logger *slog.Logger, bb *blackboard.Blackboard, tm *tools.Manifest, self string, it blackboard.Intent, o options) {
	// Tool intents get a per-tool seal from the manifest (whitelist + limits).
	var toolName string
	if it.Kind == "run_tool" {
		var p struct {
			Tool string `json:"tool"`
		}
		if err := json.Unmarshal([]byte(it.Payload), &p); err != nil || p.Tool == "" {
			logger.Warn("run_tool payload missing tool", "id", it.ID)
			if err := bb.FailIntent(it.ID, "run_tool requires {tool, params}"); err != nil {
				logger.Error("fail intent", "id", it.ID, "err", err)
			}
			return
		}
		toolName = p.Tool
		tool, ok := tm.Lookup(toolName)
		if !ok {
			// Hard whitelist gate: never execute unknown commands.
			logger.Warn("tool not whitelisted", "tool", toolName, "id", it.ID)
			if err := bb.FailIntent(it.ID, "tool not whitelisted: "+toolName); err != nil {
				logger.Error("fail intent", "id", it.ID, "err", err)
			}
			if err := bb.RecordToolRun(blackboard.ToolRun{ChallengeID: it.ChallengeID, IntentID: it.ID, Tool: toolName, ExitCode: 126}); err != nil {
				logger.Error("record tool run", "id", it.ID, "err", err)
			}
			return
		}
		// Interpreter margin: the Python worker itself needs ~60-100 MB.
		// Both AS and CPU seals must cover the tool's manifest budget so the
		// child can tighten them without raising the inherited hard limits.
		o.memLimitMB = int64(tool.MaxMemoryMB) + 100
		o.cpuLimitSec = int64(tool.TimeoutS)
		o.workerWait = time.Duration(tool.TimeoutS) * time.Second
	}

	res := worker.Run(ctx, worker.Options{
		Self:        self,
		Script:      o.workerPath,
		Interpreter: o.interpreter,
		MemLimitMB:  o.memLimitMB,
		CPULimitSec: o.cpuLimitSec,
		Timeout:     o.workerWait,
	}, it)

	switch {
	case res.TimedOut:
		msg := "worker timeout after " + o.workerWait.String()
		logger.Warn("worker timed out", "id", it.ID, "attempt", it.Attempts, "stderr_tail", tail(res.Stderr, 400))
		recordFailedToolRun(logger, bb, it, toolName, res, 124)
		if it.Attempts >= o.maxAttempts {
			if err := bb.FailIntent(it.ID, msg); err != nil {
				logger.Error("fail intent", "id", it.ID, "err", err)
			}
		} else if err := bb.RequeueIntent(it.ID); err != nil {
			logger.Error("requeue intent", "id", it.ID, "err", err)
		}

	case res.Err != nil:
		logger.Error("worker failed", "id", it.ID, "attempt", it.Attempts, "err", res.Err, "stderr_tail", tail(res.Stderr, 400))
		recordFailedToolRun(logger, bb, it, toolName, res, 1)
		if err := bb.FailIntent(it.ID, res.Err.Error()); err != nil {
			logger.Error("fail intent", "id", it.ID, "err", err)
		}

	default:
		logger.Info("worker ok", "id", it.ID, "kind", it.Kind, "result", string(res.Result))
		if err := bb.FinishIntent(it.ID, string(res.Result)); err != nil {
			logger.Error("finish intent", "id", it.ID, "err", err)
			return
		}
		if it.Kind == "run_tool" {
			recordToolRun(logger, bb, it, toolName, res)
		}
	}
}

func recordFailedToolRun(logger *slog.Logger, bb *blackboard.Blackboard, it blackboard.Intent, toolName string, res worker.RunResult, exitCode int) {
	if it.Kind != "run_tool" {
		return
	}
	if err := bb.RecordToolRun(blackboard.ToolRun{
		ChallengeID: it.ChallengeID, IntentID: it.ID, Tool: toolName, ExitCode: exitCode,
		StderrBytes: int64(len(res.Stderr)), StderrErrorCount: res.StderrErrors,
		StderrWarningCount: res.StderrWarnings, ErrorSignature: res.ErrorSignature,
	}); err != nil {
		logger.Error("record failed tool run", "id", it.ID, "err", err)
	}
}

// recordToolRun persists the worker's execution audit for scheduling data.
func recordToolRun(logger *slog.Logger, bb *blackboard.Blackboard, it blackboard.Intent, toolName string, res worker.RunResult) {
	var r struct {
		Tool        string `json:"tool"`
		ExitCode    int    `json:"exit_code"`
		StdoutBytes int64  `json:"stdout_bytes"`
		StderrBytes int64  `json:"stderr_bytes"`
		RSSKB       int64  `json:"max_rss_kb"`
		DurationMS  int64  `json:"duration_ms"`
	}
	if err := json.Unmarshal(res.Result, &r); err != nil {
		logger.Warn("decode tool result for audit", "id", it.ID, "err", err)
		return
	}
	if r.Tool != "" {
		toolName = r.Tool
	}
	if err := bb.RecordToolRun(blackboard.ToolRun{
		ChallengeID:        it.ChallengeID,
		IntentID:           it.ID,
		Tool:               toolName,
		ExitCode:           r.ExitCode,
		StdoutBytes:        r.StdoutBytes,
		StderrBytes:        r.StderrBytes,
		StderrErrorCount:   res.StderrErrors,
		StderrWarningCount: res.StderrWarnings,
		ErrorSignature:     res.ErrorSignature,
		RSSKB:              r.RSSKB,
		DurationMS:         r.DurationMS,
	}); err != nil {
		logger.Error("record tool run", "id", it.ID, "err", err)
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// runWorkbenchCommand serves the Cobble-core Project/Challenge domain to the
// Workbench BFF (backend Phase 3A). Every verb prints exactly one JSON object on
// stdout so the BFF never has to parse logs.
func runWorkbenchCommand(fs *flag.FlagSet, bb *blackboard.Blackboard) error {
	verb := fs.Arg(0)
	sub := flag.NewFlagSet("cobble "+verb, flag.ContinueOnError)
	environment := sub.String("environment", envOr("COBBLE_ENVIRONMENT", "production"), "production or test")
	file := sub.String("file", "", "JSON export or bundle path (wb-import/wb-rebuild)")
	since := sub.Int64("since", 0, "read core domain events after this sequence (wb-events)")
	limit := sub.Int("limit", 500, "maximum events to read (wb-events, wb-candidates)")
	challenge := sub.String("challenge", "", "challenge id (wb-candidates, flag write verbs)")
	candidateID := sub.Int64("candidate-id", 0, "flag candidate row id (flag write verbs)")
	sourceFactID := sub.Int64("source-fact-id", 0, "fact id the candidate literal came from (wb-candidate-create)")
	literal := sub.String("flag", "", "candidate flag literal (wb-candidate-create, wb-submission-create)")
	body := sub.String("body", "", "candidate derivation note (wb-candidate-create)")
	reason := sub.String("reason", "", "rejection reason (wb-candidate-reject)")
	content := sub.String("content", "", "hint content (wb-hint-add, graph hint-add)")
	author := sub.String("author", "operator", "hint author (wb-hint-add, graph hint-add)")
	cursor := sub.String("cursor", "", "opaque graph page cursor (wb-graph)")
	if err := sub.Parse(fs.Args()[1:]); err != nil {
		return err
	}
	graphLimit := 0
	sub.Visit(func(f *flag.Flag) {
		if f.Name == "limit" {
			graphLimit = *limit
		}
	})
	service := workbench.New(bb, envOr("COBBLE_WORKBENCH_STREAM_EPOCH", "core-workbench-1"))
	switch verb {
	case "wb-status":
		counts, err := service.Status(*environment)
		if err != nil {
			return err
		}
		return printJSON(map[string]any{"environment": *environment, "counts": counts})

	case "wb-export":
		export, err := service.Export(*environment)
		if err != nil {
			return err
		}
		return printJSON(export)

	case "wb-events":
		views, next, err := service.Events(*since, *environment, *limit)
		if err != nil {
			return err
		}
		return printJSON(map[string]any{
			"environment": *environment, "events": views, "next": next,
		})

	case "wb-candidates":
		ledger, err := service.Candidates(*challenge, *limit)
		if err != nil {
			return err
		}
		return printJSON(ledger)

	case "wb-graph":
		snapshot, err := bb.ExportGraphPage(*challenge, blackboard.GraphPageOptions{
			Limit: graphLimit, Cursor: *cursor,
		})
		if err != nil {
			return err
		}
		return printJSON(snapshot)

	case "wb-hint-add":
		hint, err := bb.AddHint(*challenge, *content, *author)
		if err != nil {
			return err
		}
		return printJSON(hint)

	case "wb-candidate-create", "wb-candidate-ground", "wb-candidate-reject", "wb-submission-create":
		operation := workbench.Operation{
			ChallengeID: *challenge, CandidateID: *candidateID,
			SourceFactID: *sourceFactID, Flag: *literal, Body: *body, Reason: *reason,
		}
		switch verb {
		case "wb-candidate-create":
			operation.Op = "candidate.create"
		case "wb-candidate-ground":
			operation.Op = "candidate.ground"
		case "wb-candidate-reject":
			operation.Op = "candidate.reject"
		case "wb-submission-create":
			operation.Op = "submission.create"
			if url := strings.TrimSpace(os.Getenv("COBBLE_PLATFORM_URL")); url != "" {
				client, err := platform.New(platformConfigFromEnv())
				if err != nil {
					return fmt.Errorf("platform config: %w", err)
				}
				service.SetSubmitter(client)
			}
		}
		service.SetFlagReplayMode(envOr("COBBLE_WORKBENCH_REPLAY_MODE", ""))
		results, err := service.ApplyOperations(*environment, []workbench.Operation{operation})
		if err != nil {
			return err
		}
		return printJSON(flagWriteResponse(*challenge, results[0]))

	case "wb-apply":
		if strings.TrimSpace(*file) == "" {
			return fmt.Errorf("wb-apply requires --file")
		}
		blob, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		var request struct {
			Operations []workbench.Operation `json:"operations"`
		}
		if err := json.Unmarshal(blob, &request); err != nil {
			return fmt.Errorf("decode operations: %w", err)
		}
		results, err := service.ApplyOperations(*environment, request.Operations)
		if err != nil {
			return err
		}
		return printJSON(map[string]any{"environment": *environment, "results": results})

	case "wb-import", "wb-rebuild":
		if strings.TrimSpace(*file) == "" {
			return fmt.Errorf("%s requires --file", verb)
		}
		blob, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(blob, &probe); err != nil {
			return fmt.Errorf("%s: %w", verb, err)
		}
		if _, ok := probe["project"]; ok {
			if verb == "wb-rebuild" {
				return fmt.Errorf("wb-rebuild needs a full export, not a single bundle")
			}
			var bundle workbench.BundleInput
			if err := json.Unmarshal(blob, &bundle); err != nil {
				return fmt.Errorf("decode bundle: %w", err)
			}
			report, err := service.ImportBundle(bundle)
			if err != nil {
				return err
			}
			return printJSON(report)
		}
		var export workbench.Export
		if err := json.Unmarshal(blob, &export); err != nil {
			return fmt.Errorf("decode export: %w", err)
		}
		var report workbench.RebuildReport
		if verb == "wb-import" {
			report, err = service.Apply(*environment, export)
		} else {
			report, err = service.Rebuild(*environment, export)
		}
		if err != nil {
			return err
		}
		return printJSON(report)
	}
	return fmt.Errorf("unknown workbench command %q", verb)
}

// flagWriteResponse projects one flag-write OperationResult into the verb's
// stdout contract. The candidate row is authoritative; grounded/status exist so
// the BFF does not have to infer the decision from the row alone.
func flagWriteResponse(challengeID string, result workbench.OperationResult) map[string]any {
	response := map[string]any{
		"challenge_id": challengeID, "op": result.Op, "created": result.Created,
	}
	if result.CandidateID != 0 {
		response["candidate_id"] = result.CandidateID
	}
	if result.Candidate != nil {
		response["candidate"] = result.Candidate
		response["status"] = result.Candidate.Status
		if result.Op == "candidate.ground" {
			response["grounded"] = result.Grounded
		}
	}
	if result.Submission != nil {
		response["submission"] = result.Submission
	}
	return response
}

// runMcpCommand serves the Workbench BFF's MCP execution path. The server
// command travels as a JSON argv array (or COBBLE_MCP_COMMAND) because the BFF
// owns the server configuration; the protocol work stays in internal/mcp.
func runMcpCommand(fs *flag.FlagSet) error {
	verb := fs.Arg(0)
	sub := flag.NewFlagSet("cobble "+verb, flag.ContinueOnError)
	commandJSON := sub.String("command-json", "", `server argv as a JSON array, e.g. ["npx","-y","server"]`)
	tool := sub.String("tool", "", "MCP tool name to call")
	argumentsJSON := sub.String("arguments", "{}", "MCP tool arguments as a JSON object")
	timeoutMS := sub.Int("timeout-ms", 20000, "handshake and call timeout in milliseconds")
	if err := sub.Parse(fs.Args()[1:]); err != nil {
		return err
	}

	var command []string
	if raw := strings.TrimSpace(*commandJSON); raw != "" {
		if err := json.Unmarshal([]byte(raw), &command); err != nil {
			return fmt.Errorf("%w: --command-json must be a JSON string array: %v", errInvalidInput, err)
		}
	} else {
		command = strings.Fields(os.Getenv("COBBLE_MCP_COMMAND"))
	}
	if len(command) == 0 {
		return fmt.Errorf("%w: an MCP server command is required (--command-json or COBBLE_MCP_COMMAND)", errInvalidInput)
	}
	timeout := time.Duration(*timeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout+5*time.Second)
	defer cancel()

	if verb == "mcp-list" {
		client, err := mcp.Start(ctx, command, timeout)
		if err != nil {
			return err
		}
		defer client.Close()
		if err := client.Initialize(ctx); err != nil {
			return err
		}
		tools, err := client.ListTools(ctx)
		if err != nil {
			return err
		}
		return printJSON(map[string]any{"tools": tools})
	}

	name := strings.TrimSpace(*tool)
	if name == "" && sub.NArg() >= 1 {
		// Legacy positional form: mcp-call <tool> [json-args].
		name = sub.Arg(0)
		if sub.NArg() >= 2 && *argumentsJSON == "{}" {
			*argumentsJSON = sub.Arg(1)
		}
	}
	if name == "" {
		return fmt.Errorf("%w: --tool is required", errInvalidInput)
	}
	arguments := map[string]any{}
	if raw := strings.TrimSpace(*argumentsJSON); raw != "" {
		if err := json.Unmarshal([]byte(raw), &arguments); err != nil {
			return fmt.Errorf("%w: --arguments must be a JSON object: %v", errInvalidInput, err)
		}
	}
	outcome, err := mcp.Call(ctx, mcp.Options{
		Command: command, Tool: name, Arguments: arguments, Timeout: timeout,
	})
	if err != nil {
		return err
	}
	response := map[string]any{
		"tool": outcome.Tool, "is_error": outcome.Result.IsError,
		"content": outcome.Result.Content, "elapsed_ms": outcome.ElapsedMS,
	}
	if len(outcome.Result.Structured) > 0 {
		response["structured"] = json.RawMessage(outcome.Result.Structured)
	}
	return printJSON(response)
}

// runGraphCommand serves the read-only graph projection and the operator hint
// write channel. Graph topology itself is written by core only.
func runGraphCommand(fs *flag.FlagSet, bb *blackboard.Blackboard) error {
	verb := fs.Arg(0)
	sub := flag.NewFlagSet("cobble graph "+verb, flag.ContinueOnError)
	challenge := sub.String("challenge", "", "workbench challenge id")
	format := sub.String("format", "json", "output format")
	content := sub.String("content", "", "hint content")
	author := sub.String("author", "operator", "hint author")
	limit := sub.Int("limit", 0, "maximum items per graph collection")
	cursor := sub.String("cursor", "", "opaque graph page cursor")
	if err := sub.Parse(fs.Args()[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*challenge) == "" {
		return fmt.Errorf("%w: graph %s requires --challenge", errInvalidInput, verb)
	}
	switch verb {
	case "export":
		if *format != "json" {
			return fmt.Errorf("%w: graph export supports --format json", errInvalidInput)
		}
		snapshot, err := bb.ExportGraphPage(*challenge, blackboard.GraphPageOptions{
			Limit: *limit, Cursor: *cursor,
		})
		if err != nil {
			return err
		}
		return printJSON(snapshot)
	case "hint-add", "add-hint":
		hint, err := bb.AddHint(*challenge, *content, *author)
		if err != nil {
			return err
		}
		return printJSON(hint)
	default:
		return fmt.Errorf("%w: unknown graph verb %q", errInvalidInput, verb)
	}
}

// writeMcpError maps the MCP failure classes onto stable codes.
func writeMcpError(err error) {
	code := "mcp.call_failed"
	switch {
	case errors.Is(err, errInvalidInput):
		code = "mcp.invalid_arguments"
	case errors.Is(err, mcp.ErrUnreachable):
		code = "mcp.unreachable"
	case errors.Is(err, mcp.ErrProtocol):
		code = "mcp.protocol_incompatible"
	case errors.Is(err, mcp.ErrTimeout):
		code = "mcp.timeout"
	case errors.Is(err, mcp.ErrResponseTooLarge):
		code = "mcp.response_too_large"
	}
	var toolErr *mcp.ToolError
	if errors.As(err, &toolErr) {
		code = "mcp.tool_failed"
	}
	envelope := map[string]any{"error": map[string]string{"code": code, "message": err.Error()}}
	encoder := json.NewEncoder(os.Stderr)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(envelope)
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

// writeWorkbenchError renders one machine-readable error envelope for the BFF.
func writeWorkbenchError(err error) {
	code := "workbench_error"
	switch {
	case errors.Is(err, workbench.ErrSourceHashConflict):
		code = "source_hash_conflict"
	case errors.Is(err, workbench.ErrIdentityConflict):
		code = "identity_conflict"
	case errors.Is(err, workbench.ErrRevisionConflict):
		code = "revision_conflict"
	case errors.Is(err, workbench.ErrUnknownProject):
		code = "unknown_project"
	case errors.Is(err, workbench.ErrUnknownChallenge):
		code = "unknown_challenge"
	case errors.Is(err, workbench.ErrInvalidInput):
		code = "invalid_input"
	case errors.Is(err, workbench.ErrUnknownCandidate):
		code = "unknown_candidate"
	case errors.Is(err, workbench.ErrCandidateSourceRequired):
		code = "candidate_source_required"
	case errors.Is(err, workbench.ErrCandidateNotGroundable):
		code = "candidate_not_grounded"
	case errors.Is(err, workbench.ErrCandidateRejected):
		code = "candidate_rejected"
	case errors.Is(err, workbench.ErrCandidateAlreadyDecided):
		code = "candidate_already_decided"
	case errors.Is(err, workbench.ErrSubmissionDuplicate):
		code = "submission_duplicate"
	case errors.Is(err, workbench.ErrSubmissionUnavailable):
		code = "submission_provider_unavailable"
	case errors.Is(err, blackboard.ErrGraphUnknownChallenge):
		code = "graph_unknown_challenge"
	case errors.Is(err, blackboard.ErrGraphInvalidEdge):
		code = "graph_invalid_edge"
	case errors.Is(err, blackboard.ErrGraphNodeMissing):
		code = "graph_node_missing"
	case errors.Is(err, blackboard.ErrGraphInvalidAsset):
		code = "graph_invalid_asset"
	case errors.Is(err, blackboard.ErrGraphInvalidCursor):
		code = "graph_invalid_cursor"
	case errors.Is(err, blackboard.ErrGraphCursorStale):
		code = "graph_cursor_stale"
	case errors.Is(err, blackboard.ErrGraphInvalidLimit):
		code = "graph_invalid_limit"
	case errors.Is(err, blackboard.ErrChallengeUnknown):
		code = "challenge_unknown"
	case errors.Is(err, blackboard.ErrChallengeNotSolved):
		code = "challenge_not_solved"
	case errors.Is(err, blackboard.ErrChallengeArchived):
		code = "challenge_archived"
	case errors.Is(err, blackboard.ErrReopenReasonRequired):
		code = "challenge_reopen_reason_required"
	case errors.Is(err, blackboard.ErrReopenSourceInvalid):
		code = "challenge_reopen_source_invalid"
	case errors.Is(err, errInvalidInput):
		code = "invalid_input"
	}
	envelope := map[string]any{"error": map[string]string{"code": code, "message": err.Error()}}
	encoder := json.NewEncoder(os.Stderr)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(envelope)
}
