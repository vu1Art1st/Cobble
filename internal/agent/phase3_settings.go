package agent

// Phase 3 (P3/M3) system settings. Every setting is stored as one JSON object
// in the core-owned `agent_settings` table and is editable only through the core
// API (ADR-0036). Secret material is never stored here: only secret names
// (`secret:...` references resolve through the core secret store).

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidSettings marks a rejected settings write.
var ErrInvalidSettings = errors.New("agent: invalid settings")

// NetworkSettings controls the unified egress policy (WebFetch, worker curl,
// custom HTTP, MCP HTTP, browser, WebSearch, Shell/PTY proxy).
type NetworkSettings struct {
	AllowPrivate bool     `json:"allow_private"`
	AllowedHosts []string `json:"allowed_hosts"`
}

// TrafficSettings controls the core recording proxy.
type TrafficSettings struct {
	Enabled       bool     `json:"enabled"`
	Listen        string   `json:"listen"`
	MaxBodyBytes  int      `json:"max_body_bytes"`
	MaxEntries    int      `json:"max_entries"`
	QuotaBytes    int64    `json:"quota_bytes"`
	RetainSeconds int64    `json:"retain_seconds"`
	Redact        bool     `json:"redact"`
	RedactHeaders []string `json:"redact_headers"`
}

// WebSearchSettings configures the optional search backend.
type WebSearchSettings struct {
	Backend        string            `json:"backend"` // off | http
	Endpoint       string            `json:"endpoint"`
	Method         string            `json:"method"`
	APIKeySecret   string            `json:"api_key_secret"`
	MaxResults     int               `json:"max_results"`
	TimeoutSeconds int               `json:"timeout_seconds"`
	ResultPath     string            `json:"result_path"`
	Headers        map[string]string `json:"headers"`
}

// BrowserSettings configures the governed Playwright browser helper.
type BrowserSettings struct {
	Enabled           bool   `json:"enabled"`
	NodePath          string `json:"node_path"`
	ScriptPath        string `json:"script_path"`
	ExecutablePath    string `json:"executable_path"`
	Headless          bool   `json:"headless"`
	IgnoreHTTPSErrors bool   `json:"ignore_https_errors"`
	TimeoutSeconds    int    `json:"timeout_seconds"`
}

// JudgeSettings controls the optional LLM risk judge (disabled by default).
type JudgeSettings struct {
	Enabled        bool   `json:"enabled"`
	ModelProfileID string `json:"model_profile_id"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	FailAction     string `json:"fail_action"` // ask | allow | deny
}

// PTYSettings bounds interactive shell sessions.
type PTYSettings struct {
	IdleTimeoutSeconds int    `json:"idle_timeout_seconds"`
	WallSeconds        int    `json:"wall_seconds"`
	MaxSessions        int    `json:"max_sessions"`
	MaxOutputBytes     int    `json:"max_output_bytes"`
	DefaultShell       string `json:"default_shell"`
}

// ApprovalSettings adds operator-level defaults to the policy engine.
type ApprovalSettings struct {
	TimeoutSeconds int `json:"timeout_seconds"`
}

func defaultNetworkSettings() NetworkSettings {
	return NetworkSettings{AllowPrivate: false, AllowedHosts: []string{}}
}

func defaultTrafficSettings() TrafficSettings {
	return TrafficSettings{
		Enabled: false, Listen: "127.0.0.1:8899", MaxBodyBytes: 262144, MaxEntries: 5000,
		QuotaBytes: 64 << 20, RetainSeconds: 7 * 24 * 3600, Redact: true,
		RedactHeaders: []string{"authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "x-auth-token", "api-key"},
	}
}

func defaultWebSearchSettings() WebSearchSettings {
	return WebSearchSettings{Backend: "off", Method: "POST", MaxResults: 5, TimeoutSeconds: 20, ResultPath: "results", Headers: map[string]string{}}
}

func defaultBrowserSettings() BrowserSettings {
	return BrowserSettings{Enabled: true, NodePath: "node", ScriptPath: "scripts/agent_browser.mjs", Headless: true, IgnoreHTTPSErrors: true, TimeoutSeconds: 30}
}

func defaultJudgeSettings() JudgeSettings {
	return JudgeSettings{Enabled: false, TimeoutSeconds: 10, FailAction: "ask"}
}

func defaultPTYSettings() PTYSettings {
	return PTYSettings{IdleTimeoutSeconds: 120, WallSeconds: 1800, MaxSessions: 4, MaxOutputBytes: 262144, DefaultShell: "bash"}
}

func defaultApprovalSettings() ApprovalSettings {
	return ApprovalSettings{TimeoutSeconds: 600}
}

// KnownSettingKeys lists every settings object exposed by the core API.
var KnownSettingKeys = []string{"network", "traffic", "web_search", "browser", "judge", "pty", "approval"}

func (b *ToolBroker) loadSetting(key string, dst any) bool {
	if b == nil || b.board == nil {
		return false
	}
	raw, ok, err := b.board.GetAgentSetting(key)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return false
	}
	return json.Unmarshal([]byte(raw), dst) == nil
}

func (b *ToolBroker) networkSettings() NetworkSettings {
	s := defaultNetworkSettings()
	b.loadSetting("network", &s)
	if s.AllowedHosts == nil {
		s.AllowedHosts = []string{}
	}
	return s
}

func (b *ToolBroker) trafficSettings() TrafficSettings {
	s := defaultTrafficSettings()
	b.loadSetting("traffic", &s)
	return normalizeTrafficSettings(s)
}

func (b *ToolBroker) webSearchSettings() WebSearchSettings {
	s := defaultWebSearchSettings()
	b.loadSetting("web_search", &s)
	if s.Headers == nil {
		s.Headers = map[string]string{}
	}
	return s
}

func (b *ToolBroker) browserSettings() BrowserSettings {
	s := defaultBrowserSettings()
	b.loadSetting("browser", &s)
	return s
}

func (b *ToolBroker) judgeSettings() JudgeSettings {
	s := defaultJudgeSettings()
	b.loadSetting("judge", &s)
	return s
}

func (b *ToolBroker) ptySettings() PTYSettings {
	s := defaultPTYSettings()
	b.loadSetting("pty", &s)
	return s
}

func (b *ToolBroker) approvalSettings() ApprovalSettings {
	s := defaultApprovalSettings()
	b.loadSetting("approval", &s)
	if s.TimeoutSeconds <= 0 {
		s.TimeoutSeconds = 600
	}
	return s
}

func normalizeTrafficSettings(s TrafficSettings) TrafficSettings {
	def := defaultTrafficSettings()
	if strings.TrimSpace(s.Listen) == "" {
		s.Listen = def.Listen
	}
	if s.MaxBodyBytes <= 0 || s.MaxBodyBytes > 16<<20 {
		s.MaxBodyBytes = def.MaxBodyBytes
	}
	if s.MaxEntries <= 0 {
		s.MaxEntries = def.MaxEntries
	}
	if s.QuotaBytes <= 0 {
		s.QuotaBytes = def.QuotaBytes
	}
	if len(s.RedactHeaders) == 0 {
		s.RedactHeaders = def.RedactHeaders
	}
	return s
}

// normalizeSetting validates and canonicalizes one settings object. It rejects
// unknown fields and writes secret-like values out of scope (callers must use
// secret references instead).
func normalizeSetting(key string, raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var out any
	switch key {
	case "network":
		var s NetworkSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: network: %v", ErrInvalidSettings, err)
		}
		if s.AllowedHosts == nil {
			s.AllowedHosts = []string{}
		}
		for _, h := range s.AllowedHosts {
			if strings.TrimSpace(h) == "" || strings.ContainsAny(h, " \t\r\n/") {
				return nil, fmt.Errorf("%w: invalid allowed host %q", ErrInvalidSettings, h)
			}
		}
		out = s
	case "traffic":
		var s TrafficSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: traffic: %v", ErrInvalidSettings, err)
		}
		s = normalizeTrafficSettings(s)
		if s.MaxBodyBytes > 16<<20 {
			return nil, fmt.Errorf("%w: max_body_bytes too large", ErrInvalidSettings)
		}
		out = s
	case "web_search":
		var s WebSearchSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: web_search: %v", ErrInvalidSettings, err)
		}
		s.Backend = strings.ToLower(strings.TrimSpace(s.Backend))
		switch s.Backend {
		case "", "off":
			s.Backend = "off"
		case "http":
			if strings.TrimSpace(s.Endpoint) == "" {
				return nil, fmt.Errorf("%w: web_search http backend requires endpoint", ErrInvalidSettings)
			}
		default:
			return nil, fmt.Errorf("%w: unsupported web_search backend %q", ErrInvalidSettings, s.Backend)
		}
		if s.Method == "" {
			s.Method = "POST"
		}
		if s.Method != "GET" && s.Method != "POST" {
			return nil, fmt.Errorf("%w: web_search method must be GET or POST", ErrInvalidSettings)
		}
		if s.ResultPath == "" {
			s.ResultPath = "results"
		}
		if s.MaxResults <= 0 || s.MaxResults > 20 {
			s.MaxResults = 5
		}
		if s.TimeoutSeconds <= 0 || s.TimeoutSeconds > 120 {
			s.TimeoutSeconds = 20
		}
		if s.APIKeySecret != "" && !strings.HasPrefix(s.APIKeySecret, "secret:") && !strings.HasPrefix(s.APIKeySecret, "env:") {
			s.APIKeySecret = "secret:" + s.APIKeySecret
		}
		out = s
	case "browser":
		var s BrowserSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: browser: %v", ErrInvalidSettings, err)
		}
		if s.TimeoutSeconds <= 0 || s.TimeoutSeconds > 300 {
			s.TimeoutSeconds = 30
		}
		if strings.TrimSpace(s.NodePath) == "" {
			s.NodePath = "node"
		}
		if strings.TrimSpace(s.ScriptPath) == "" {
			s.ScriptPath = "scripts/agent_browser.mjs"
		}
		out = s
	case "judge":
		var s JudgeSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: judge: %v", ErrInvalidSettings, err)
		}
		switch s.FailAction {
		case "", "ask":
			s.FailAction = "ask"
		case "allow", "deny":
		default:
			return nil, fmt.Errorf("%w: judge fail_action must be ask/allow/deny", ErrInvalidSettings)
		}
		if s.TimeoutSeconds <= 0 || s.TimeoutSeconds > 120 {
			s.TimeoutSeconds = 10
		}
		out = s
	case "pty":
		var s PTYSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: pty: %v", ErrInvalidSettings, err)
		}
		if s.IdleTimeoutSeconds <= 0 {
			s.IdleTimeoutSeconds = 120
		}
		if s.WallSeconds <= 0 {
			s.WallSeconds = 1800
		}
		if s.MaxSessions <= 0 || s.MaxSessions > 32 {
			s.MaxSessions = 4
		}
		if s.MaxOutputBytes <= 0 || s.MaxOutputBytes > 4<<20 {
			s.MaxOutputBytes = 262144
		}
		if strings.TrimSpace(s.DefaultShell) == "" {
			s.DefaultShell = "bash"
		}
		out = s
	case "approval":
		var s ApprovalSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%w: approval: %v", ErrInvalidSettings, err)
		}
		if s.TimeoutSeconds <= 0 || s.TimeoutSeconds > 86400 {
			s.TimeoutSeconds = 600
		}
		out = s
	default:
		return nil, fmt.Errorf("%w: unknown setting %q", ErrInvalidSettings, key)
	}
	return out, nil
}

// validateSecretReference checks that a settings/client field uses a secret
// reference rather than an inline credential. Plain values are accepted only in
// non-secret fields; callers decide which fields are secret-bearing.
func validateSecretReference(value string) error {
	v := strings.TrimSpace(value)
	if v == "" {
		return nil
	}
	if strings.HasPrefix(v, "secret:") || strings.HasPrefix(v, "env:") {
		return nil
	}
	return fmt.Errorf("%w: value must be a secret: or env: reference", ErrInvalidSettings)
}

// settingValue returns the typed current value for one known settings key.
func (b *ToolBroker) settingValue(key string) any {
	switch key {
	case "network":
		return b.networkSettings()
	case "traffic":
		return b.trafficSettings()
	case "web_search":
		s := b.webSearchSettings()
		if s.Headers == nil {
			s.Headers = map[string]string{}
		}
		return s
	case "browser":
		return b.browserSettings()
	case "judge":
		return b.judgeSettings()
	case "pty":
		return b.ptySettings()
	case "approval":
		return b.approvalSettings()
	}
	return nil
}
