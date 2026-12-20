package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/platform"
)

// Config is the resolved runtime configuration for the Cobble agent core.
type Config struct {
	Board                *blackboard.Blackboard
	SessionsDir          string
	WorkspaceDir         string
	LibraryDir           string
	RepoRoot             string
	WorkerPath           string
	MaxTurns             int
	MaxDuration          time.Duration
	MaxTokens            int
	MaxOutputChars       int
	ContextTokens        int
	ShellTimeout         time.Duration
	ShellMemMB           int64
	ShellCPUSec          int64
	ApprovalTimeout      time.Duration
	AutoApproveShell     bool
	EnableFake           bool
	AllowLocalFetch      bool
	Proxy                string
	CACert               string
	ModelBaseURL         string
	ModelAPIKey          string
	Model                string
	ModelFormat          string
	ModelMaxRetries      int
	ReasoningEffort      string
	ThinkingType         string
	ModelRateLimitPerSec int
	ModelRateLimitPerMin int
	RawModelRecords      bool
	FakeProviderScript   string
	// CallBudget is the shared logical model-call budget for one root workflow
	// (root + all delegated descendants). 0 means the safe default (200).
	CallBudget int
	// ArchiveDir is core-owned automatic ZIP storage (phase 5).
	ArchiveDir string
	// ArchiveThreshold is the root-run duration that triggers automatic ZIP
	// archiving. Default 4h; tests set a short threshold or use the injectable
	// clock. 0 disables automatic creation (explicit triggers still work).
	ArchiveThreshold time.Duration
	// SideQuestionTimeout bounds one approval side question request. Default
	// 120s; tests may shorten it.
	SideQuestionTimeout time.Duration
	// Now is an injectable clock for deterministic deadline/budget tests. Nil
	// means time.Now.
	Now func() time.Time
	// Platform configures the read-only host validation used by
	// platform_acceptance and accepted outcome receipts. Nil means the contest
	// platform is not configured (accepted verification is unavailable).
	Platform *platform.Config
}

func envString(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func envInt64(key string, def int64) int64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func envDurationAllowZero(key string, def time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			return d
		}
	}
	return def
}

// callBudgetFromEnv reads COBBLE_AGENT_CALL_BUDGET (1..100000, default 200).
// Invalid values keep the safe default (adapted from prtseek ctfModelCallLimit).
func callBudgetFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("COBBLE_AGENT_CALL_BUDGET")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 100000 {
			return n
		}
	}
	return 200
}

func envDuration(key string, def time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return def
}

// LoadConfig resolves agent runtime configuration from the same COBBLE_* model
// environment the Contest Auto gateway uses, plus COBBLE_AGENT_* runtime knobs.
func LoadConfig(board *blackboard.Blackboard, workdir string) Config {
	if workdir == "" {
		workdir = "var"
	}
	sessionsDir := envString("COBBLE_AGENT_SESSIONS_DIR", filepath.Join(workdir, "data", "sessions"))
	if abs, err := filepath.Abs(sessionsDir); err == nil {
		sessionsDir = abs
	}
	repoRoot := envString("COBBLE_ROOT", ".")
	if abs, err := filepath.Abs(repoRoot); err == nil {
		repoRoot = abs
	}
	proxy := envString("COBBLE_AGENT_PROXY", "")
	if proxy == "" {
		proxy = envString("HTTPS_PROXY", envString("https_proxy", ""))
	}
	workspaceDir := envString("COBBLE_AGENT_WORKSPACE_DIR", filepath.Join(workdir, "data", "workspace"))
	if abs, err := filepath.Abs(workspaceDir); err == nil {
		workspaceDir = abs
	}
	libraryDir := envString("COBBLE_AGENT_LIBRARY_DIR", filepath.Join(workdir, "data", "library"))
	if abs, err := filepath.Abs(libraryDir); err == nil {
		libraryDir = abs
	}
	archiveDir := envString("COBBLE_AGENT_ARCHIVE_DIR", filepath.Join(workdir, "data", "archives"))
	if abs, err := filepath.Abs(archiveDir); err == nil {
		archiveDir = abs
	}
	archiveThreshold := envDurationAllowZero("COBBLE_AGENT_ARCHIVE_THRESHOLD", 4*time.Hour)
	if strings.TrimSpace(os.Getenv("COBBLE_AGENT_ARCHIVE_THRESHOLD")) == "" {
		archiveThreshold = 4 * time.Hour
	}
	return Config{
		Board:                board,
		SessionsDir:          sessionsDir,
		WorkspaceDir:         workspaceDir,
		LibraryDir:           libraryDir,
		ArchiveDir:           archiveDir,
		ArchiveThreshold:     archiveThreshold,
		RepoRoot:             repoRoot,
		WorkerPath:           envString("COBBLE_WORKER", "worker/main.py"),
		MaxTurns:             envInt("COBBLE_AGENT_MAX_TURNS", 0),
		MaxDuration:          envDurationAllowZero("COBBLE_AGENT_MAX_DURATION", 0),
		MaxTokens:            envInt("COBBLE_AGENT_MAX_OUTPUT_TOKENS", 8192),
		MaxOutputChars:       envInt("COBBLE_AGENT_MAX_TOOL_OUTPUT_CHARS", 30000),
		ContextTokens:        envInt("COBBLE_MODEL_CONTEXT_TOKENS", 131072),
		ShellTimeout:         envDuration("COBBLE_AGENT_SHELL_TIMEOUT", 30*time.Second),
		ShellMemMB:           envInt64("COBBLE_AGENT_SHELL_MEM_MB", 1024),
		ShellCPUSec:          envInt64("COBBLE_AGENT_SHELL_CPU_SEC", 60),
		ApprovalTimeout:      envDuration("COBBLE_AGENT_APPROVAL_TIMEOUT", 10*time.Minute),
		AutoApproveShell:     envBool("COBBLE_AGENT_AUTO_APPROVE_SHELL", false),
		EnableFake:           envBool("COBBLE_AGENT_ENABLE_FAKE", false) || strings.EqualFold(strings.TrimSpace(os.Getenv("COBBLE_AGENT_FAKE_PROVIDER")), "1"),
		AllowLocalFetch:      envBool("COBBLE_AGENT_ALLOW_LOCAL_FETCH", false),
		Proxy:                proxy,
		CACert:               envString("COBBLE_AGENT_CA_CERT", ""),
		ModelBaseURL:         envString("COBBLE_MODEL_BASE_URL", "https://api.deepseek.com"),
		ModelAPIKey:          os.Getenv("COBBLE_MODEL_API_KEY"),
		Model:                envString("COBBLE_MODEL", "deepseek-v4.1-flash"),
		ModelFormat:          strings.ToLower(envString("COBBLE_MODEL_FORMAT", "openai")),
		ModelMaxRetries:      envInt("COBBLE_MODEL_MAX_RETRIES", 3),
		ReasoningEffort:      envString("COBBLE_AGENT_REASONING_EFFORT", ""),
		ThinkingType:         envString("COBBLE_AGENT_THINKING_TYPE", ""),
		ModelRateLimitPerSec: envInt("COBBLE_MODEL_RATE_LIMIT_PER_SEC", 0),
		ModelRateLimitPerMin: envInt("COBBLE_MODEL_RATE_LIMIT_PER_MIN", 0),
		RawModelRecords:      envBool("COBBLE_AGENT_RAW_MODEL_RECORDS", false),
		FakeProviderScript:   envString("COBBLE_AGENT_FAKE_SCRIPT", ""),
		CallBudget:           callBudgetFromEnv(),
		Platform:             loadPlatformConfig(workdir),
	}
}

// loadPlatformConfig resolves the same COBBLE_PLATFORM_* environment the
// contest round uses. It returns nil when no platform URL is configured so
// platform_acceptance reports a clear unavailable state instead of guessing.
func loadPlatformConfig(workdir string) *platform.Config {
	base := strings.TrimSpace(os.Getenv("COBBLE_PLATFORM_URL"))
	if base == "" {
		return nil
	}
	cookie := envString("COBBLE_COOKIE_PATH", filepath.Join(workdir, "data", "cookies.json"))
	allowHosts := []string{}
	for _, part := range strings.Split(os.Getenv("COBBLE_ALLOW_HOSTS"), ",") {
		if part = strings.TrimSpace(part); part != "" {
			allowHosts = append(allowHosts, part)
		}
	}
	return &platform.Config{
		BaseURL:              base,
		UID:                  os.Getenv("COBBLE_UID"),
		Password:             os.Getenv("COBBLE_PASSWORD"),
		CookiePath:           cookie,
		AllowHosts:           allowHosts,
		AllowPrivateNetworks: envBool("COBBLE_PLATFORM_ALLOW_PRIVATE", false),
		ProblemType:          os.Getenv("COBBLE_PLATFORM_PROBLEM_TYPE"),
		Endpoints: platform.Endpoints{
			Login:  os.Getenv("COBBLE_PLATFORM_LOGIN_PATH"),
			List:   os.Getenv("COBBLE_PLATFORM_LIST_PATH"),
			Query:  os.Getenv("COBBLE_PLATFORM_QUERY_PATH"),
			Submit: os.Getenv("COBBLE_PLATFORM_SUBMIT_PATH"),
		},
	}
}
