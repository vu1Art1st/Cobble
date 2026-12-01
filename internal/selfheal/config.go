// Package selfheal supervises one Cobble round, diagnoses abnormal behavior,
// and applies bounded source patches through a fixed validation pipeline.
package selfheal

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config controls the recovery supervisor. The model configuration is kept
// separate from the agent's solve budget and audit stream.
type Config struct {
	Workdir           string
	BinaryPath        string
	DBPath            string
	StatePath         string
	LogDir            string
	SessionDir        string
	ModelAudit        string
	RoundID           string
	RoundDuration     time.Duration
	WaitForChallenges bool

	HeartbeatTimeout    time.Duration
	StallTimeout        time.Duration
	PollInterval        time.Duration
	ErrorWindow         time.Duration
	DedupeWindow        time.Duration
	ErrorThreshold      int
	ConsecutiveFailures int
	MaxIncidents        int
	MaxPatchRounds      int
	ContextBytes        int64
	MaxOutputTokens     int
	TokenBudget         int
	TokenHardLimit      int
	IncidentTokenLimit  int

	// FailFastOnStartup stops the supervisor from retrying a child that died
	// before it ever wrote a heartbeat. Such an exit is a configuration or
	// deployment fault (bad profile, missing tool, bad credentials), so a
	// restart loop only hides the real error behind backoff noise.
	FailFastOnStartup bool
	// StartupGrace is the window after spawning in which a heartbeat-less exit
	// is treated as a startup fault rather than a runtime crash.
	StartupGrace time.Duration
	// SignatureRepeatLimit aborts the round once the same failure signature
	// repeats this many times in a row, i.e. the fault is clearly permanent.
	SignatureRepeatLimit int

	GoBin           string
	PythonBin       string
	BuildMemoryKB   int64
	DiagnoseEnabled bool
	AgentArgs       []string
	Logger          *slog.Logger
}

// ConfigFromEnv builds production defaults. AgentArgs are the already-parsed
// CLI flags that make the child execute `cobble run`.
func ConfigFromEnv(agentArgs []string) (Config, error) {
	workdir := envOr("COBBLE_WORKDIR", "var")
	abs, err := filepath.Abs(workdir)
	if err != nil {
		return Config{}, err
	}
	self, err := os.Executable()
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		Workdir:              abs,
		BinaryPath:           envOr("COBBLE_BIN", self),
		DBPath:               envOr("COBBLE_DB", filepath.Join(abs, "data", "cobble.db")),
		StatePath:            envOr("COBBLE_STATE", filepath.Join(abs, "data", "state.json")),
		LogDir:               envOr("COBBLE_SELFHEAL_LOG_DIR", filepath.Join(abs, "data", "selfheal")),
		SessionDir:           filepath.Join(abs, "data", "sessions"),
		ModelAudit:           envOr("COBBLE_MODEL_AUDIT_PATH", filepath.Join(abs, "data", "model-calls", "model-calls.jsonl")),
		RoundDuration:        minutesEnv("COBBLE_ROUND_MINUTES", 90*time.Minute),
		WaitForChallenges:    boolEnv("COBBLE_WAIT_FOR_CHALLENGES", true),
		HeartbeatTimeout:     durationEnv("COBBLE_HEARTBEAT_TIMEOUT", 5*time.Minute),
		StallTimeout:         durationEnv("COBBLE_SELFHEAL_STALL_TIMEOUT", 10*time.Minute),
		PollInterval:         durationEnv("COBBLE_SELFHEAL_POLL_INTERVAL", 2*time.Second),
		ErrorWindow:          durationEnv("COBBLE_SELFHEAL_ERROR_WINDOW", 10*time.Minute),
		DedupeWindow:         durationEnv("COBBLE_SELFHEAL_DEDUPE_WINDOW", 10*time.Minute),
		ErrorThreshold:       intEnv("COBBLE_SELFHEAL_ERROR_THRESHOLD", 20),
		ConsecutiveFailures:  intEnv("COBBLE_SELFHEAL_CONSECUTIVE_FAILURES", 5),
		MaxIncidents:         intEnv("COBBLE_SELFHEAL_MAX_INCIDENTS", 6),
		MaxPatchRounds:       intEnv("COBBLE_SELFHEAL_MAX_PATCH_ROUNDS", 3),
		ContextBytes:         int64Env("COBBLE_SELFHEAL_CONTEXT_BYTES", 16384),
		MaxOutputTokens:      intEnv("COBBLE_SELFHEAL_MAX_OUTPUT_TOKENS", 8192),
		TokenBudget:          intEnv("COBBLE_SELFHEAL_TOKEN_BUDGET", 120000),
		TokenHardLimit:       intEnv("COBBLE_SELFHEAL_TOKEN_HARD_LIMIT", 150000),
		IncidentTokenLimit:   intEnv("COBBLE_SELFHEAL_INCIDENT_TOKEN_LIMIT", 32000),
		FailFastOnStartup:    boolEnv("COBBLE_SELFHEAL_FAIL_FAST", true),
		StartupGrace:         durationEnv("COBBLE_SELFHEAL_STARTUP_GRACE", 5*time.Second),
		SignatureRepeatLimit: intEnv("COBBLE_SELFHEAL_SIGNATURE_REPEAT_LIMIT", 3),
		GoBin:                envOr("COBBLE_GO", filepath.Join(abs, "tools", "bin", "go")),
		PythonBin:            envOr("COBBLE_PYTHON", filepath.Join(abs, "tools", "bin", "python3")),
		BuildMemoryKB:        int64Env("COBBLE_SELFHEAL_BUILD_MEMORY_KB", 512*1024),
		DiagnoseEnabled:      boolEnv("COBBLE_SELFHEAL_DIAGNOSE", true),
		AgentArgs:            append([]string(nil), agentArgs...),
		Logger:               slog.Default(),
	}
	if err := os.MkdirAll(cfg.LogDir, 0o700); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks the minimum paths required before starting an agent child and
// fills in safe defaults. It takes a pointer receiver so the defaults reach the
// supervisor: previously the value receiver silently discarded them.
func (c *Config) Validate() error {
	if c.BinaryPath == "" || c.DBPath == "" || c.StatePath == "" {
		return fmt.Errorf("selfheal: binary, db, and state paths are required")
	}
	if len(c.AgentArgs) == 0 {
		return fmt.Errorf("selfheal: child agent arguments are required")
	}
	if c.MaxIncidents <= 0 {
		c.MaxIncidents = 6
	}
	if c.MaxPatchRounds < 0 {
		c.MaxPatchRounds = 0
	}
	if c.StartupGrace <= 0 {
		c.StartupGrace = 5 * time.Second
	}
	if c.SignatureRepeatLimit <= 0 {
		c.SignatureRepeatLimit = 3
	}
	return nil
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func durationEnv(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		// Backward compatible with the old shell timeout, expressed in seconds.
		return time.Duration(n) * time.Second
	}
	return def
}

func minutesEnv(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return time.Duration(n) * time.Minute
}

func intEnv(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return def
	}
	return n
}

func int64Env(key string, def int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return def
	}
	return n
}

func boolEnv(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
