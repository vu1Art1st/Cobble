package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"iter"
	"os"
	"strings"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/blackboard"
	"cobble/internal/secretstore"
)

// ModelProfileInfo is the API-facing model profile (never includes a secret).
type ModelProfileInfo struct {
	ID               string           `json:"id"`
	Name             string           `json:"name"`
	Format           string           `json:"format"`
	BaseURL          string           `json:"base_url"`
	Model            string           `json:"model"`
	IsDefault        bool             `json:"is_default"`
	Configured       bool             `json:"configured"`
	HasAPIKey        bool             `json:"has_api_key"`
	Fake             bool             `json:"fake"`
	ContextWindow    int              `json:"context_window"`
	MaxTokens        int              `json:"max_tokens"`
	ReasoningEffort  string           `json:"reasoning_effort"`
	ThinkingType     string           `json:"thinking_type"`
	RequestTimeoutMS int              `json:"request_timeout_ms"`
	MaxRetries       int              `json:"max_retries"`
	RetryIntervalMS  int              `json:"retry_interval_ms"`
	Proxy            string           `json:"proxy,omitempty"`
	Priority         int              `json:"priority"`
	PoolEnabled      bool             `json:"pool_enabled"`
	Enabled          bool             `json:"enabled"`
	RateLimitPerSec  int              `json:"rate_limit_per_sec"`
	RateLimitPerMin  int              `json:"rate_limit_per_min"`
	SessionHeaderKey string           `json:"session_header_key,omitempty"`
	CacheEnabled     bool             `json:"cache_enabled"`
	CredentialRef    string           `json:"credential_ref,omitempty"`
	Health           *ModelHealthInfo `json:"health,omitempty"`
	VerifiedEfforts  []string         `json:"verified_efforts,omitempty"`
}

// ModelHealthInfo is the API projection of one profile's circuit breaker.
type ModelHealthInfo struct {
	ProfileID           string `json:"profile_id"`
	State               string `json:"state"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	HardFailure         bool   `json:"hard_failure"`
	CooldownUntil       int64  `json:"cooldown_until"`
	LastErrorClass      string `json:"last_error_class"`
	LastError           string `json:"last_error"`
	LastAttemptAt       int64  `json:"last_attempt_at"`
	LastSuccessAt       int64  `json:"last_success_at"`
	LatencyMS           int64  `json:"latency_ms"`
	UpdatedAt           int64  `json:"updated_at"`
}

var ErrModelNotConfigured = errors.New("agent: model is not configured")

func envProfile() ModelProfileInfo {
	info := ModelProfileInfo{
		ID: "default", Name: "环境默认模型", Format: "openai", BaseURL: "https://api.deepseek.com",
		ContextWindow: 131072, MaxTokens: 8192, RequestTimeoutMS: 120000, MaxRetries: 3,
		Priority: 1000, PoolEnabled: true, Enabled: true, CacheEnabled: true,
		CredentialRef: "env:COBBLE_MODEL_API_KEY",
	}
	return info
}

func (e *Engine) envProfile() ModelProfileInfo {
	p := ModelProfileInfo{
		ID: "default", Name: "环境默认模型", Format: e.cfg.ModelFormat, BaseURL: e.cfg.ModelBaseURL,
		Model: e.cfg.Model, IsDefault: false, Configured: e.envConfigured(),
		HasAPIKey:     strings.TrimSpace(e.cfg.ModelAPIKey) != "",
		ContextWindow: e.cfg.ContextTokens, MaxTokens: e.cfg.MaxTokens,
		ReasoningEffort: e.cfg.ReasoningEffort, ThinkingType: e.cfg.ThinkingType,
		RequestTimeoutMS: 120000, MaxRetries: e.cfg.ModelMaxRetries, RetryIntervalMS: 0,
		Proxy: e.cfg.Proxy, Priority: 1000, PoolEnabled: true, Enabled: true,
		RateLimitPerSec: e.cfg.ModelRateLimitPerSec, RateLimitPerMin: e.cfg.ModelRateLimitPerMin,
		CacheEnabled: true, CredentialRef: "env:COBBLE_MODEL_API_KEY",
	}
	if p.ContextWindow <= 0 {
		p.ContextWindow = 131072
	}
	if p.MaxTokens <= 0 {
		p.MaxTokens = 8192
	}
	p.Fake = p.Configured && (e.cfg.EnableFake && (p.Format == "fake" || e.cfg.ModelBaseURL == "fake"))
	return p
}

func (e *Engine) envConfigured() bool {
	if e.cfg.EnableFake || e.cfg.ModelBaseURL == "fake" {
		return true
	}
	key := strings.TrimSpace(e.cfg.ModelAPIKey)
	if key == "" || strings.HasPrefix(key, "sk-your-") {
		return false
	}
	return true
}

func rowModelInfo(row blackboard.AgentModelProfile) ModelProfileInfo {
	info := ModelProfileInfo{
		ID: row.ID, Name: row.Name, Format: row.Format, BaseURL: row.BaseURL, Model: row.Model,
		IsDefault: row.IsDefault, ContextWindow: row.ContextWindow, MaxTokens: row.MaxTokens,
		ReasoningEffort: row.ReasoningEffort, ThinkingType: row.ThinkingType,
		RequestTimeoutMS: row.RequestTimeoutMS, MaxRetries: row.MaxRetries, RetryIntervalMS: row.RetryIntervalMS,
		Proxy: row.Proxy, Priority: row.Priority, PoolEnabled: row.PoolEnabled, Enabled: row.Enabled,
		RateLimitPerSec: row.RateLimitPerSec, RateLimitPerMin: row.RateLimitPerMin,
		SessionHeaderKey: row.SessionHeaderKey, CacheEnabled: row.CacheEnabled,
	}
	if strings.TrimSpace(row.SecretName) != "" {
		info.CredentialRef = normalizeCredentialRef(row.SecretName)
		info.HasAPIKey = true
	} else {
		info.CredentialRef = "env:COBBLE_MODEL_API_KEY"
	}
	if row.Format == "fake" || row.BaseURL == "fake" {
		info.Fake = true
	}
	return info
}

func normalizeCredentialRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "secret:") || strings.HasPrefix(ref, "env:") {
		return ref
	}
	return "secret:" + ref
}

// ModelProfiles lists core-owned model profiles: the environment-backed default
// first, then the deterministic fake provider when enabled, then DB rows. The
// environment profile is marked default only when no DB row is default.
func (e *Engine) ModelProfiles() ([]ModelProfileInfo, error) {
	rows, err := e.board.ListAgentModelProfiles()
	if err != nil {
		return nil, err
	}
	hasDBDefault := false
	for _, row := range rows {
		if row.IsDefault {
			hasDBDefault = true
			break
		}
	}
	env := e.envProfile()
	env.IsDefault = !hasDBDefault
	profiles := []ModelProfileInfo{env}
	if e.cfg.EnableFake {
		profiles = append(profiles, ModelProfileInfo{
			ID: "fake", Name: "确定性伪模型 (测试)", Format: "fake", Model: "fake-ctf-agent",
			Configured: true, Fake: true, Enabled: true, PoolEnabled: false, Priority: 1,
			ContextWindow: e.cfg.ContextTokens, MaxTokens: e.cfg.MaxTokens, MaxRetries: 0, CacheEnabled: false,
		})
	}
	health, _ := e.board.ListAgentModelHealth()
	healthByID := map[string]blackboard.AgentModelHealth{}
	for _, h := range health {
		healthByID[h.ProfileID] = h
	}
	for _, row := range rows {
		if row.ID == "default" || row.ID == "fake" {
			continue
		}
		info := rowModelInfo(row)
		info.Configured = e.profileConfigured(row)
		if h, ok := healthByID[row.ID]; ok {
			info.Health = healthInfoFromRow(h)
		}
		if probes, err := e.board.ListAgentEffortProbes(row.ID); err == nil {
			for _, p := range probes {
				if p.Supported {
					info.VerifiedEfforts = append(info.VerifiedEfforts, p.Effort)
				}
			}
		}
		profiles = append(profiles, info)
	}
	return profiles, nil
}

func healthInfoFromRow(h blackboard.AgentModelHealth) *ModelHealthInfo {
	return &ModelHealthInfo{
		ProfileID: h.ProfileID, State: h.State, ConsecutiveFailures: h.ConsecutiveFailures,
		HardFailure: h.HardFailure, CooldownUntil: h.CooldownUntil,
		LastErrorClass: h.LastErrorClass, LastError: h.LastError,
		LastAttemptAt: h.LastAttemptAt, LastSuccessAt: h.LastSuccessAt,
		LatencyMS: h.LatencyMS, UpdatedAt: h.UpdatedAt,
	}
}

func (e *Engine) profileConfigured(row blackboard.AgentModelProfile) bool {
	if row.Format == "fake" || row.BaseURL == "fake" {
		return e.cfg.EnableFake
	}
	ref := normalizeCredentialRef(row.SecretName)
	if ref == "" {
		return strings.TrimSpace(e.cfg.ModelAPIKey) != "" && !strings.HasPrefix(strings.TrimSpace(e.cfg.ModelAPIKey), "sk-your-")
	}
	if strings.HasPrefix(ref, "env:") {
		return strings.TrimSpace(os.Getenv(strings.TrimPrefix(ref, "env:"))) != ""
	}
	name := strings.TrimPrefix(ref, "secret:")
	if e.secrets == nil {
		return false
	}
	_, err := e.secrets.Metadata(name)
	return err == nil
}

// modelProfileSpec is a fully resolved, ready-to-build profile attempt. APIKey
// is only kept in memory and never serialized or logged.
type modelProfileSpec struct {
	ID      string
	Info    ModelProfileInfo
	Row     *blackboard.AgentModelProfile
	Env     bool
	Fake    bool
	APIKey  string
	KeyHash string
}

func (e *Engine) resolveProfileSpec(id string) (modelProfileSpec, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		id = "default"
	}
	if id == "fake" {
		if !e.cfg.EnableFake {
			return modelProfileSpec{}, fmt.Errorf("%w: fake provider is disabled (set COBBLE_AGENT_ENABLE_FAKE=1 for tests)", ErrModelNotConfigured)
		}
		return modelProfileSpec{ID: "fake", Fake: true, Info: ModelProfileInfo{
			ID: "fake", Name: "确定性伪模型 (测试)", Format: "fake", Model: "fake-ctf-agent",
			Configured: true, Fake: true, Enabled: true, ContextWindow: e.cfg.ContextTokens,
			MaxTokens: e.cfg.MaxTokens, MaxRetries: 0, CacheEnabled: false,
		}}, nil
	}
	if id == "default" {
		info := e.envProfile()
		if !info.Configured {
			return modelProfileSpec{}, fmt.Errorf("%w: COBBLE_MODEL_API_KEY is empty (or enable the fake provider for tests)", ErrModelNotConfigured)
		}
		return modelProfileSpec{ID: "default", Env: true, Info: info, APIKey: strings.TrimSpace(e.cfg.ModelAPIKey), KeyHash: keyHash(e.cfg.ModelAPIKey)}, nil
	}
	row, ok, err := e.board.GetAgentModelProfile(id)
	if err != nil {
		return modelProfileSpec{}, err
	}
	if !ok {
		return modelProfileSpec{}, fmt.Errorf("%w: unknown profile %q", ErrModelNotConfigured, id)
	}
	if !row.Enabled {
		return modelProfileSpec{}, fmt.Errorf("%w: profile %q is disabled", ErrModelNotConfigured, id)
	}
	info := rowModelInfo(row)
	spec := modelProfileSpec{ID: row.ID, Info: info, Row: &row}
	if row.Format == "fake" || row.BaseURL == "fake" {
		if !e.cfg.EnableFake {
			return modelProfileSpec{}, fmt.Errorf("%w: fake provider is disabled (set COBBLE_AGENT_ENABLE_FAKE=1 for tests)", ErrModelNotConfigured)
		}
		spec.Fake = true
		info.Configured = true
		info.Fake = true
		spec.Info = info
		return spec, nil
	}
	ref := normalizeCredentialRef(row.SecretName)
	var key string
	switch {
	case strings.HasPrefix(ref, "env:"):
		key = strings.TrimSpace(os.Getenv(strings.TrimPrefix(ref, "env:")))
	case strings.HasPrefix(ref, "secret:"):
		name := strings.TrimPrefix(ref, "secret:")
		if e.secrets == nil {
			return spec, fmt.Errorf("%w: secret store unavailable for profile %q", ErrModelNotConfigured, docProfileRef(row.ID, name))
		}
		value, _, gerr := e.secrets.Get(name)
		if gerr != nil {
			return spec, fmt.Errorf("%w: secret reference unavailable for profile %q", ErrModelNotConfigured, row.ID)
		}
		key = strings.TrimSpace(string(value))
	default:
		key = strings.TrimSpace(e.cfg.ModelAPIKey)
	}
	if key == "" {
		return spec, fmt.Errorf("%w: profile %q has no API key", ErrModelNotConfigured, row.ID)
	}
	info.Configured = true
	info.HasAPIKey = true
	spec.APIKey = key
	spec.KeyHash = keyHash(key)
	spec.Info = info
	return spec, nil
}

func docProfileRef(id, _ string) string { return id }

func keyHash(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

// ProviderFor resolves one profile and returns a norma llm.Provider. Runtime
// calls use ProviderPoolFor (below) so failover/breaker/retry are applied; this
// single-profile helper stays for compatibility and direct probes.
func (e *Engine) ProviderFor(profileID string) (llm.Provider, ModelProfileInfo, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		profileID = e.effectiveGlobalProfileID()
	}
	spec, err := e.resolveProfileSpec(profileID)
	if err != nil {
		return nil, ModelProfileInfo{}, err
	}
	provider, err := e.providerForSpec(spec)
	if err != nil {
		return nil, spec.Info, err
	}
	return provider, spec.Info, nil
}

func (e *Engine) effectiveGlobalProfileID() string {
	rows, _ := e.board.ListAgentModelProfiles()
	for _, row := range rows {
		if row.IsDefault && row.Enabled {
			return row.ID
		}
	}
	return "default"
}

func normFormat(value string) (llm.Format, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "openai", "":
		return llm.FormatOpenAI, nil
	case "anthropic":
		return llm.FormatAnthropic, nil
	case "openai-responses", "responses":
		return llm.FormatOpenAIResponses, nil
	default:
		return "", fmt.Errorf("unsupported model format %q", value)
	}
}

// buildProvider keeps the legacy signature used by older tests; new code uses
// providerForSpec so per-profile transport, timeout, proxy and Flash integrity
// are applied consistently.
func (e *Engine) buildProvider(cfg llm.Config) (llm.Provider, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.deepseek.com"
	}
	cfg.APIKey = e.resolveEnvRef(cfg.APIKey)
	cfg.Proxy = e.cfg.Proxy
	cfg.MaxRetries = e.cfg.ModelMaxRetries
	cfg.ReasoningEffort = e.cfg.ReasoningEffort
	cfg.ThinkingType = e.cfg.ThinkingType
	return llm.NewProvider(cfg)
}

// resolveEnvRef lets a profile store a reference such as env:COBBLE_MODEL_API_KEY
// instead of a plaintext secret. Values are resolved by resolveProfileSpec.
func (e *Engine) resolveEnvRef(key string) string {
	if strings.HasPrefix(key, "env:") {
		return strings.TrimSpace(os.Getenv(strings.TrimPrefix(key, "env:")))
	}
	return key
}

// secretLookup is optional; the server wires the core secret store when present.
func (e *Engine) secretLookup(name string) (string, error) {
	if e.secrets == nil {
		return "", fmt.Errorf("secret store unavailable")
	}
	value, _, err := e.secrets.Get(name)
	if err != nil {
		return "", err
	}
	return string(value), nil
}

var _ = context.Background
var _ = iter.Seq2[llm.StreamEvent, error](nil)
var _ = secretstore.IsUnreadable
var _ = blackboard.AgentSession{}
