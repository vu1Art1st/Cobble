package agent

// Phase 5 model management API (core-owned). Profiles, write-only credentials,
// health/cooldown, usage and thinking-effort probes are all persisted by core;
// the BFF only proxies these endpoints. Secrets are accepted write-only and
// stored either as an env reference or in the encrypted secret store; no
// plaintext key is ever returned, logged or included in audit/events.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

var modelProfileIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type modelProfilePayload struct {
	ID               string  `json:"id"`
	Name             *string `json:"name"`
	Format           *string `json:"format"`
	BaseURL          *string `json:"base_url"`
	Model            *string `json:"model"`
	SecretName       *string `json:"secret_name"`
	APIKey           string  `json:"api_key"`
	ClearAPIKey      bool    `json:"clear_api_key"`
	IsDefault        *bool   `json:"is_default"`
	ContextWindow    *int    `json:"context_window"`
	MaxTokens        *int    `json:"max_tokens"`
	ReasoningEffort  *string `json:"reasoning_effort"`
	ThinkingType     *string `json:"thinking_type"`
	RequestTimeoutMS *int    `json:"request_timeout_ms"`
	MaxRetries       *int    `json:"max_retries"`
	RetryIntervalMS  *int    `json:"retry_interval_ms"`
	Proxy            *string `json:"proxy"`
	Priority         *int    `json:"priority"`
	PoolEnabled      *bool   `json:"pool_enabled"`
	Enabled          *bool   `json:"enabled"`
	RateLimitPerSec  *int    `json:"rate_limit_per_sec"`
	RateLimitPerMin  *int    `json:"rate_limit_per_min"`
	SessionHeaderKey *string `json:"session_header_key"`
	CacheEnabled     *bool   `json:"cache_enabled"`
}

func (s *Server) phase5ModelRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/agent/model-profiles", s.handleListModelProfiles)
	m.HandleFunc("POST /api/v1/agent/model-profiles", s.handleCreateModelProfile)
	m.HandleFunc("GET /api/v1/agent/model-profiles/{id}", s.handleGetModelProfile)
	m.HandleFunc("PUT /api/v1/agent/model-profiles/{id}", s.handleUpdateModelProfile)
	m.HandleFunc("PATCH /api/v1/agent/model-profiles/{id}", s.handleUpdateModelProfile)
	m.HandleFunc("DELETE /api/v1/agent/model-profiles/{id}", s.handleDeleteModelProfile)
	m.HandleFunc("POST /api/v1/agent/model-profiles/{id}/default", s.handleSetDefaultModelProfile)
	m.HandleFunc("POST /api/v1/agent/model-profiles/{id}/test", s.handleTestModelProfile)
	m.HandleFunc("POST /api/v1/agent/model-profiles/{id}/discover", s.handleDiscoverModelProfile)
	m.HandleFunc("POST /api/v1/agent/model-profiles/{id}/effort/probe", s.handleProbeModelEffort)
	m.HandleFunc("GET /api/v1/agent/model-profiles/{id}/effort-probes", s.handleListModelEffortProbes)
	m.HandleFunc("POST /api/v1/agent/model-profiles/{id}/health/reset", s.handleResetModelHealth)
	m.HandleFunc("GET /api/v1/agent/model-health", s.handleListModelHealth)
	m.HandleFunc("GET /api/v1/agent/model-usage", s.handleListModelUsage)
	m.HandleFunc("GET /api/v1/agent/usage/models", s.handleListModelUsage)
	m.HandleFunc("GET /api/v1/agent/model-records", s.handleListModelRecords)
	m.HandleFunc("GET /api/v1/agent/models/effective", s.handleEffectiveModel)
}

func (s *Server) handleListModelProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.engine.ModelProfiles()
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles})
}

func (s *Server) handleGetModelProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	info, err := s.modelProfileResponse(id)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": info})
}

func (s *Server) modelProfileResponse(id string) (map[string]any, error) {
	if id == "default" {
		// The env-backed default is read-only through this endpoint.
		profiles, err := s.engine.ModelProfiles()
		if err != nil {
			return nil, err
		}
		for _, p := range profiles {
			if p.ID == "default" {
				return modelInfoMap(p, nil), nil
			}
		}
		return nil, ErrModelNotConfigured
	}
	if id == "fake" {
		profiles, err := s.engine.ModelProfiles()
		if err != nil {
			return nil, err
		}
		for _, p := range profiles {
			if p.ID == "fake" {
				return modelInfoMap(p, nil), nil
			}
		}
		return nil, ErrModelNotConfigured
	}
	row, ok, err := s.engine.board.GetAgentModelProfile(id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrInvalidInput
	}
	info := rowModelInfo(row)
	info.Configured = s.engine.profileConfigured(row)
	profiles, _ := s.engine.ModelProfiles()
	for _, p := range profiles {
		if p.ID == id {
			info = p
			break
		}
	}
	out := modelInfoMap(info, &row)
	for _, probe := range s.engine.probesFor(id) {
		out["effort_probes"] = append(anySlice(out["effort_probes"]), probe)
	}
	return out, nil
}

func anySlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return []any{}
}

func modelInfoMap(info ModelProfileInfo, row *blackboard.AgentModelProfile) map[string]any {
	out := map[string]any{
		"id": info.ID, "name": info.Name, "format": info.Format, "base_url": info.BaseURL,
		"model": info.Model, "is_default": info.IsDefault, "configured": info.Configured,
		"has_api_key": info.HasAPIKey, "fake": info.Fake,
		"context_window": info.ContextWindow, "max_tokens": info.MaxTokens,
		"reasoning_effort": info.ReasoningEffort, "thinking_type": info.ThinkingType,
		"request_timeout_ms": info.RequestTimeoutMS, "max_retries": info.MaxRetries,
		"retry_interval_ms": info.RetryIntervalMS, "priority": info.Priority,
		"pool_enabled": info.PoolEnabled, "enabled": info.Enabled,
		"rate_limit_per_sec": info.RateLimitPerSec, "rate_limit_per_min": info.RateLimitPerMin,
		"session_header_key": info.SessionHeaderKey, "cache_enabled": info.CacheEnabled,
		"credential_ref": info.CredentialRef,
	}
	if info.Proxy != "" {
		out["proxy"] = info.Proxy
	}
	if info.Health != nil {
		out["health"] = info.Health
	}
	if len(info.VerifiedEfforts) > 0 {
		out["verified_efforts"] = info.VerifiedEfforts
	}
	if row != nil {
		out["created_at"] = row.CreatedAt
		out["updated_at"] = row.UpdatedAt
	}
	return out
}

func (e *Engine) probesFor(id string) []any {
	probes, err := e.board.ListAgentEffortProbes(id)
	if err != nil {
		return nil
	}
	out := make([]any, 0, len(probes))
	for _, p := range probes {
		out = append(out, map[string]any{
			"profile_id": p.ProfileID, "format": p.Format, "model": p.Model, "effort": p.Effort,
			"thinking_type": p.ThinkingType, "supported": p.Supported, "detail": p.Detail,
			"checked_at": p.CheckedAt,
		})
	}
	return out
}

func validateModelProfileFields(name, format, baseURL, model, reasoning, thinking string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 120 {
		return fmt.Errorf("%w: name must be 1-120 characters", ErrInvalidInput)
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "openai", "anthropic", "openai-responses", "responses", "fake":
	default:
		return fmt.Errorf("%w: unsupported format %q", ErrInvalidInput, format)
	}
	if strings.TrimSpace(model) == "" || utf8.RuneCountInString(model) > 200 {
		return fmt.Errorf("%w: model must be 1-200 characters", ErrInvalidInput)
	}
	if format != "fake" && baseURL != "" {
		u, err := url.Parse(baseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%w: base_url must be an http(s) URL", ErrInvalidInput)
		}
	}
	switch strings.ToLower(strings.TrimSpace(reasoning)) {
	case "", "low", "medium", "high", "max":
	default:
		return fmt.Errorf("%w: reasoning_effort must be low/medium/high/max", ErrInvalidInput)
	}
	switch strings.ToLower(strings.TrimSpace(thinking)) {
	case "", "enabled", "disabled":
	default:
		return fmt.Errorf("%w: thinking_type must be enabled/disabled", ErrInvalidInput)
	}
	return nil
}

func applyProfileDefaults(p *blackboard.AgentModelProfile) {
	if p.ContextWindow <= 0 {
		p.ContextWindow = 131072
	}
	if p.MaxTokens <= 0 {
		p.MaxTokens = 8192
	}
	if p.RequestTimeoutMS <= 0 {
		p.RequestTimeoutMS = 120000
	}
	if p.MaxRetries < 0 {
		p.MaxRetries = 0
	}
	if p.RetryIntervalMS < 0 {
		p.RetryIntervalMS = 0
	}
	if p.Priority <= 0 {
		p.Priority = 100
	}
	p.Format = strings.ToLower(strings.TrimSpace(p.Format))
	p.ThinkingType = strings.ToLower(strings.TrimSpace(p.ThinkingType))
	p.ReasoningEffort = strings.ToLower(strings.TrimSpace(p.ReasoningEffort))
}

func (e *Engine) storeProfileSecret(id, apiKey string) (string, error) {
	if e.secrets == nil {
		return "", fmt.Errorf("%w: secret store is unavailable; use secret_name/env reference", ErrInvalidInput)
	}
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return "", fmt.Errorf("%w: api_key is empty", ErrInvalidInput)
	}
	name := "model-" + regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(id, "-")
	if _, err := e.secrets.Set(name, key, "model profile credential (write-only)", "model"); err != nil {
		return "", err
	}
	_ = e.secrets.AddReference(name, "model_profile", id)
	return "secret:" + name, nil
}

func (s *Server) decodeProfilePayload(w http.ResponseWriter, r *http.Request) (modelProfilePayload, bool) {
	var in modelProfilePayload
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "agent.invalid_json", "请求体不是合法 JSON: "+err.Error())
		return in, false
	}
	return in, true
}

func (s *Server) handleCreateModelProfile(w http.ResponseWriter, r *http.Request) {
	in, ok := s.decodeProfilePayload(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = newID("mp")
	}
	if id == "default" || id == "fake" || !modelProfileIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid or reserved model profile id")
		return
	}
	name := ""
	if in.Name != nil {
		name = *in.Name
	}
	if strings.TrimSpace(name) == "" {
		name = id
	}
	format := "openai"
	if in.Format != nil && strings.TrimSpace(*in.Format) != "" {
		format = *in.Format
	}
	baseURL := ""
	if in.BaseURL != nil {
		baseURL = strings.TrimSpace(*in.BaseURL)
	}
	model := ""
	if in.Model != nil {
		model = strings.TrimSpace(*in.Model)
	}
	reasoning, thinking := "", ""
	if in.ReasoningEffort != nil {
		reasoning = *in.ReasoningEffort
	}
	if in.ThinkingType != nil {
		thinking = *in.ThinkingType
	}
	if err := validateModelProfileFields(name, format, baseURL, model, reasoning, thinking); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if _, exists, err := s.engine.board.GetAgentModelProfile(id); err != nil {
		apiError(w, err)
		return
	} else if exists {
		writeError(w, http.StatusConflict, "agent.model_profile_exists", "model profile already exists")
		return
	}
	row := blackboard.AgentModelProfile{
		ID: id, Name: name, Format: format, BaseURL: baseURL, Model: model,
		ContextWindow: 131072, MaxTokens: 8192, RequestTimeoutMS: 120000, MaxRetries: 3,
		Proxy: "", Priority: 100, PoolEnabled: true, Enabled: true, CacheEnabled: true,
	}
	if in.ContextWindow != nil {
		row.ContextWindow = *in.ContextWindow
	}
	if in.MaxTokens != nil {
		row.MaxTokens = *in.MaxTokens
	}
	if in.ReasoningEffort != nil {
		row.ReasoningEffort = *in.ReasoningEffort
	}
	if in.ThinkingType != nil {
		row.ThinkingType = *in.ThinkingType
	}
	if in.RequestTimeoutMS != nil {
		row.RequestTimeoutMS = *in.RequestTimeoutMS
	}
	if in.MaxRetries != nil {
		row.MaxRetries = *in.MaxRetries
	}
	if in.RetryIntervalMS != nil {
		row.RetryIntervalMS = *in.RetryIntervalMS
	}
	if in.Proxy != nil {
		row.Proxy = strings.TrimSpace(*in.Proxy)
	}
	if in.Priority != nil {
		row.Priority = *in.Priority
	}
	if in.PoolEnabled != nil {
		row.PoolEnabled = *in.PoolEnabled
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if in.RateLimitPerSec != nil {
		row.RateLimitPerSec = *in.RateLimitPerSec
	}
	if in.RateLimitPerMin != nil {
		row.RateLimitPerMin = *in.RateLimitPerMin
	}
	if in.SessionHeaderKey != nil {
		row.SessionHeaderKey = strings.TrimSpace(*in.SessionHeaderKey)
	}
	if in.CacheEnabled != nil {
		row.CacheEnabled = *in.CacheEnabled
	}
	if err := validateModelProfileNumbers(row); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if strings.TrimSpace(in.APIKey) != "" {
		ref, err := s.engine.storeProfileSecret(id, in.APIKey)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		row.SecretName = ref
	} else if in.SecretName != nil && strings.TrimSpace(*in.SecretName) != "" {
		ref := normalizeCredentialRef(*in.SecretName)
		if err := validateCredentialRef(ref); err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		row.SecretName = ref
	}
	applyProfileDefaults(&row)
	if err := s.engine.board.UpsertAgentModelProfile(row); err != nil {
		apiError(w, err)
		return
	}
	if in.IsDefault != nil && *in.IsDefault {
		if err := s.engine.board.SetDefaultAgentModelProfile(id); err != nil {
			apiError(w, err)
			return
		}
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "model_profile.created", id, mustJSON(map[string]any{
		"name": row.Name, "format": row.Format, "model": row.Model, "has_credential": row.SecretName != "",
		"credential_ref": normalizeCredentialRef(row.SecretName), "is_default": in.IsDefault != nil && *in.IsDefault,
	}))
	out, err := s.modelProfileResponse(id)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"profile": out})
}

func validateModelProfileNumbers(row blackboard.AgentModelProfile) error {
	if row.ContextWindow < 1024 || row.ContextWindow > 10_000_000 {
		return fmt.Errorf("%w: context_window must be 1024..10000000", ErrInvalidInput)
	}
	if row.MaxTokens < 1 || row.MaxTokens > 1_000_000 {
		return fmt.Errorf("%w: max_tokens must be 1..1000000", ErrInvalidInput)
	}
	if row.RequestTimeoutMS < 1000 || row.RequestTimeoutMS > 3_600_000 {
		return fmt.Errorf("%w: request_timeout_ms must be 1000..3600000", ErrInvalidInput)
	}
	if row.MaxRetries < 0 || row.MaxRetries > 10 {
		return fmt.Errorf("%w: max_retries must be 0..10", ErrInvalidInput)
	}
	if row.RetryIntervalMS < 0 || row.RetryIntervalMS > 60_000 {
		return fmt.Errorf("%w: retry_interval_ms must be 0..60000", ErrInvalidInput)
	}
	if row.Priority < 1 || row.Priority > 10_000 {
		return fmt.Errorf("%w: priority must be 1..10000", ErrInvalidInput)
	}
	if row.RateLimitPerSec < 0 || row.RateLimitPerSec > 10_000 || row.RateLimitPerMin < 0 || row.RateLimitPerMin > 100_000 {
		return fmt.Errorf("%w: rate limits out of range", ErrInvalidInput)
	}
	if row.Proxy != "" {
		u, err := url.Parse(row.Proxy)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") || u.Host == "" {
			return fmt.Errorf("%w: proxy must be http/https/socks5 URL", ErrInvalidInput)
		}
	}
	if row.SessionHeaderKey != "" && !regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`).MatchString(row.SessionHeaderKey) {
		return fmt.Errorf("%w: session_header_key is not a valid header name", ErrInvalidInput)
	}
	return nil
}

func validateCredentialRef(ref string) error {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "env:") {
		name := strings.TrimSpace(strings.TrimPrefix(ref, "env:"))
		if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(name) {
			return fmt.Errorf("%w: invalid env reference", ErrInvalidInput)
		}
		return nil
	}
	if strings.HasPrefix(ref, "secret:") {
		name := strings.TrimSpace(strings.TrimPrefix(ref, "secret:"))
		if name == "" || len(name) > 128 || strings.ContainsAny(name, " \t\r\n\\") {
			return fmt.Errorf("%w: invalid secret reference", ErrInvalidInput)
		}
		return nil
	}
	return fmt.Errorf("%w: credential reference must use env: or secret:", ErrInvalidInput)
}

func (s *Server) handleUpdateModelProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "default" || id == "fake" || !modelProfileIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "read-only or invalid model profile id")
		return
	}
	row, ok, err := s.engine.board.GetAgentModelProfile(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.model_profile_not_found", "model profile not found")
		return
	}
	in, ok := s.decodeProfilePayload(w, r)
	if !ok {
		return
	}
	if in.Name != nil {
		row.Name = *in.Name
	}
	if in.Format != nil {
		row.Format = *in.Format
	}
	if in.BaseURL != nil {
		row.BaseURL = strings.TrimSpace(*in.BaseURL)
	}
	if in.Model != nil {
		row.Model = strings.TrimSpace(*in.Model)
	}
	if in.ContextWindow != nil {
		row.ContextWindow = *in.ContextWindow
	}
	if in.MaxTokens != nil {
		row.MaxTokens = *in.MaxTokens
	}
	if in.ReasoningEffort != nil {
		row.ReasoningEffort = *in.ReasoningEffort
	}
	if in.ThinkingType != nil {
		row.ThinkingType = *in.ThinkingType
	}
	if in.RequestTimeoutMS != nil {
		row.RequestTimeoutMS = *in.RequestTimeoutMS
	}
	if in.MaxRetries != nil {
		row.MaxRetries = *in.MaxRetries
	}
	if in.RetryIntervalMS != nil {
		row.RetryIntervalMS = *in.RetryIntervalMS
	}
	if in.Proxy != nil {
		row.Proxy = strings.TrimSpace(*in.Proxy)
	}
	if in.Priority != nil {
		row.Priority = *in.Priority
	}
	if in.PoolEnabled != nil {
		row.PoolEnabled = *in.PoolEnabled
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if in.RateLimitPerSec != nil {
		row.RateLimitPerSec = *in.RateLimitPerSec
	}
	if in.RateLimitPerMin != nil {
		row.RateLimitPerMin = *in.RateLimitPerMin
	}
	if in.SessionHeaderKey != nil {
		row.SessionHeaderKey = strings.TrimSpace(*in.SessionHeaderKey)
	}
	if in.CacheEnabled != nil {
		row.CacheEnabled = *in.CacheEnabled
	}
	if err := validateModelProfileFields(row.Name, row.Format, row.BaseURL, row.Model, row.ReasoningEffort, row.ThinkingType); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if err := validateModelProfileNumbers(row); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if in.ClearAPIKey {
		row.SecretName = ""
	} else if strings.TrimSpace(in.APIKey) != "" {
		ref, err := s.engine.storeProfileSecret(id, in.APIKey)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		row.SecretName = ref
	} else if in.SecretName != nil {
		ref := normalizeCredentialRef(*in.SecretName)
		if ref != "" {
			if err := validateCredentialRef(ref); err != nil {
				writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
				return
			}
		}
		row.SecretName = ref
	}
	applyProfileDefaults(&row)
	if err := s.engine.board.UpsertAgentModelProfile(row); err != nil {
		apiError(w, err)
		return
	}
	wasDefault := row.IsDefault
	if in.IsDefault != nil {
		if *in.IsDefault {
			if err := s.engine.board.SetDefaultAgentModelProfile(id); err != nil {
				apiError(w, err)
				return
			}
			wasDefault = true
		} else if wasDefault {
			if err := s.engine.board.SetDefaultAgentModelProfile(""); err != nil {
				apiError(w, err)
				return
			}
			wasDefault = false
		}
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "model_profile.updated", id, mustJSON(map[string]any{
		"name": row.Name, "format": row.Format, "model": row.Model, "has_credential": row.SecretName != "",
		"credential_ref": normalizeCredentialRef(row.SecretName), "is_default": wasDefault,
		"enabled": row.Enabled, "pool_enabled": row.PoolEnabled,
	}))
	out, err := s.modelProfileResponse(id)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": out})
}

func (s *Server) handleDeleteModelProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "default" || id == "fake" || !modelProfileIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "read-only or invalid model profile id")
		return
	}
	row, ok, err := s.engine.board.GetAgentModelProfile(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.model_profile_not_found", "model profile not found")
		return
	}
	if refs := s.engine.modelProfileReferences(id); len(refs) > 0 {
		writeError(w, http.StatusConflict, "agent.model_profile_in_use", "model profile is referenced by: "+strings.Join(refs, ", "))
		return
	}
	if row.IsDefault {
		if err := s.engine.board.SetDefaultAgentModelProfile(""); err != nil {
			apiError(w, err)
			return
		}
	}
	if err := s.engine.board.DeleteAgentModelProfile(id); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "model_profile.deleted", id, mustJSON(map[string]any{"id": id}))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (e *Engine) modelProfileReferences(id string) []string {
	var refs []string
	if roles, err := e.board.ListAgentRoles(); err == nil {
		for _, role := range roles {
			if strings.TrimSpace(role.DefaultModelProfileID) == id {
				refs = append(refs, "role:"+role.Key)
			}
		}
	}
	if sessions, err := e.board.ListAgentSessions(500); err == nil {
		for _, sess := range sessions {
			if strings.TrimSpace(sess.ModelProfileID) == id {
				refs = append(refs, "session:"+sess.ID)
			}
		}
	}
	return refs
}

func (s *Server) handleSetDefaultModelProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id != "default" {
		if id == "fake" || !modelProfileIDPattern.MatchString(id) {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid model profile id")
			return
		}
		if _, ok, err := s.engine.board.GetAgentModelProfile(id); err != nil {
			apiError(w, err)
			return
		} else if !ok {
			writeError(w, http.StatusNotFound, "agent.model_profile_not_found", "model profile not found")
			return
		}
	}
	if err := s.engine.board.SetDefaultAgentModelProfile(func() string {
		if id == "default" {
			return ""
		}
		return id
	}()); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "model_profile.default_changed", id, mustJSON(map[string]any{"profile_id": id}))
	writeJSON(w, http.StatusOK, map[string]any{"default_profile_id": id})
}

func (s *Server) handleTestModelProfile(w http.ResponseWriter, r *http.Request) {
	result, err := s.engine.probeProfile(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrModelNotConfigured) || errors.Is(err, ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "agent.model_not_configured", err.Error())
			return
		}
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "model_profile.tested", r.PathValue("id"), mustJSON(map[string]any{
		"ok": result["ok"], "latency_ms": result["latency_ms"], "error_class": result["error_class"],
	}))
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleDiscoverModelProfile(w http.ResponseWriter, r *http.Request) {
	models, err := s.engine.discoverModels(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrModelNotConfigured) || errors.Is(err, ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "agent.model_not_configured", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "agent.model_discovery_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (s *Server) handleProbeModelEffort(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Efforts      []string `json:"efforts"`
		ThinkingType string   `json:"thinking_type"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in, 64*1024) {
			return
		}
	}
	if len(in.Efforts) == 0 {
		in.Efforts = []string{"low", "medium", "high", "max"}
	}
	if len(in.Efforts) > 8 {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "at most 8 efforts per probe")
		return
	}
	probes := make([]any, 0, len(in.Efforts))
	for _, effort := range in.Efforts {
		effort = strings.ToLower(strings.TrimSpace(effort))
		if effort == "" || effort == "none" {
			effort = "none"
		}
		probe, err := s.engine.probeEffort(r.Context(), r.PathValue("id"), effort, in.ThinkingType)
		if err != nil {
			if errors.Is(err, ErrInvalidInput) || errors.Is(err, ErrModelNotConfigured) {
				writeError(w, http.StatusBadRequest, "agent.model_not_configured", err.Error())
				return
			}
			apiError(w, err)
			return
		}
		probes = append(probes, map[string]any{
			"effort": probe.Effort, "thinking_type": probe.ThinkingType, "supported": probe.Supported,
			"detail": probe.Detail, "checked_at": probe.CheckedAt,
		})
	}
	profiles, _ := s.engine.ModelProfiles()
	var verified []string
	for _, p := range profiles {
		if p.ID == r.PathValue("id") {
			verified = p.VerifiedEfforts
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"probes": probes, "verified_efforts": verified})
}

func (s *Server) handleListModelEffortProbes(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	writeJSON(w, http.StatusOK, map[string]any{"probes": s.engine.probesFor(id)})
}

func (s *Server) handleResetModelHealth(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id != "default" && id != "fake" {
		if _, ok, err := s.engine.board.GetAgentModelProfile(id); err != nil {
			apiError(w, err)
			return
		} else if !ok {
			writeError(w, http.StatusNotFound, "agent.model_profile_not_found", "model profile not found")
			return
		}
	}
	health := blackboard.AgentModelHealth{
		ProfileID: id, State: "healthy", ConsecutiveFailures: 0, HardFailure: false,
		CooldownUntil: 0, LastErrorClass: "", LastError: "", LastAttemptAt: eNowUnix(),
		LastSuccessAt: eNowUnix(), LatencyMS: 0, UpdatedAt: eNowUnix(),
	}
	if err := s.engine.board.UpsertAgentModelHealth(health); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "model_health.reset", id, mustJSON(map[string]any{"profile_id": id}))
	writeJSON(w, http.StatusOK, map[string]any{"health": health})
}

func eNowUnix() int64 { return time.Now().Unix() }

func (s *Server) handleListModelHealth(w http.ResponseWriter, r *http.Request) {
	health, err := s.engine.board.ListAgentModelHealth()
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(health))
	now := time.Now().Unix()
	for _, h := range health {
		out = append(out, map[string]any{
			"profile_id": h.ProfileID, "state": h.State, "consecutive_failures": h.ConsecutiveFailures,
			"hard_failure": h.HardFailure, "cooldown_until": h.CooldownUntil, "cooling": h.CooldownUntil > now,
			"last_error_class": h.LastErrorClass, "last_error": h.LastError,
			"last_attempt_at": h.LastAttemptAt, "last_success_at": h.LastSuccessAt,
			"latency_ms": h.LatencyMS, "updated_at": h.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"health": out, "server_time": now})
}

func (s *Server) handleListModelUsage(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := fmt.Sscanf(raw, "%d", &limit); err != nil || n != 1 {
			limit = 200
		}
	}
	usage, err := s.engine.board.ListAgentModelUsage(r.URL.Query().Get("session_id"), limit)
	if err != nil {
		apiError(w, err)
		return
	}
	totals, _ := s.engine.board.AgentModelUsageTotals()
	writeJSON(w, http.StatusOK, map[string]any{"usage": usage, "totals": totals})
}

func (s *Server) handleListModelRecords(w http.ResponseWriter, r *http.Request) {
	if !s.engine.cfg.RawModelRecords {
		writeJSON(w, http.StatusOK, map[string]any{"records": []any{}, "enabled": false})
		return
	}
	records, err := s.engine.board.ListAgentModelRecords(r.URL.Query().Get("session_id"), 100)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records, "enabled": true})
}

func (s *Server) handleEffectiveModel(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	roleKey := strings.TrimSpace(r.URL.Query().Get("agent_key"))
	var sess blackboard.AgentSession
	if sessionID != "" {
		s, ok, err := s.engine.board.GetAgentSession(sessionID)
		if err != nil {
			apiError(w, err)
			return
		}
		if !ok {
			apiError(w, ErrUnknownSession)
			return
		}
		sess = s
		roleKey = s.AgentKey
	}
	if roleKey == "" {
		roleKey = "triage"
	}
	role, ok, err := s.engine.board.GetAgentRole(roleKey)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "agent role not found")
		return
	}
	effective := s.engine.EffectiveModelProfileID(sess, role)
	profiles, _ := s.engine.ModelProfiles()
	var matched map[string]any
	for _, p := range profiles {
		if p.ID == effective {
			matched = modelInfoMap(p, nil)
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"effective_profile_id": effective,
		"session_id":           ifString(sessionID),
		"agent_key":            roleKey,
		"session_override":     sess.ModelProfileID,
		"role_default":         role.DefaultModelProfileID,
		"profile":              matched,
		"resolution":           "session > role default > global default > environment default",
	})
}

func ifString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

var _ = context.Background
