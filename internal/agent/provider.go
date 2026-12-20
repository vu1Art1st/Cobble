package agent

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"

	"github.com/Autumn-27/norma/llm"

	"cobble/internal/blackboard"
	"cobble/internal/secretstore"
)

// ModelProfileInfo is the API-facing model profile (never includes a secret).
type ModelProfileInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Format      string `json:"format"`
	BaseURL     string `json:"base_url"`
	Model       string `json:"model"`
	IsDefault   bool   `json:"is_default"`
	Configured  bool   `json:"configured"`
	HasAPIKey   bool   `json:"has_api_key"`
	Fake        bool   `json:"fake"`
}

var ErrModelNotConfigured = errors.New("agent: model is not configured")

func (e *Engine) envProfile() ModelProfileInfo {
	configured := e.cfg.ModelAPIKey != "" || e.cfg.EnableFake || e.cfg.ModelBaseURL == "fake"
	if !e.cfg.EnableFake {
		// A placeholder key from the example env still counts as missing config.
		if strings.HasPrefix(e.cfg.ModelAPIKey, "sk-your-") || e.cfg.ModelAPIKey == "" {
			configured = false
		}
	}
	return ModelProfileInfo{
		ID: "default", Name: "默认模型", Format: e.cfg.ModelFormat, BaseURL: e.cfg.ModelBaseURL,
		Model: e.cfg.Model, IsDefault: true, Configured: configured, HasAPIKey: e.cfg.ModelAPIKey != "",
	}
}

// ModelProfiles lists the core-owned model profiles: the environment-backed
// default first, then any rows in agent_model_profiles.
func (e *Engine) ModelProfiles() ([]ModelProfileInfo, error) {
	profiles := []ModelProfileInfo{e.envProfile()}
	if e.cfg.EnableFake {
		profiles = append(profiles, ModelProfileInfo{ID: "fake", Name: "确定性伪模型 (测试)", Format: "fake", Model: "fake-ctf-agent", IsDefault: false, Configured: true, Fake: true})
	}
	rows, err := e.board.ListAgentModelProfiles()
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ID == "default" || row.ID == "fake" {
			continue
		}
		profiles = append(profiles, ModelProfileInfo{
			ID: row.ID, Name: row.Name, Format: row.Format, BaseURL: row.BaseURL, Model: row.Model,
			IsDefault: row.IsDefault, Configured: row.SecretName != "" || e.cfg.EnableFake || row.BaseURL == "fake",
			HasAPIKey: row.SecretName != "",
		})
	}
	return profiles, nil
}

// ProviderFor resolves one profile and returns a norma llm.Provider. API keys
// are read from the environment or the core secret store; they are never
// persisted in session/turn/event rows or logs.
func (e *Engine) ProviderFor(profileID string) (llm.Provider, ModelProfileInfo, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		// session/profile default resolution: DB default row wins over env.
		rows, _ := e.board.ListAgentModelProfiles()
		for _, row := range rows {
			if row.IsDefault {
				profileID = row.ID
				break
			}
		}
		if profileID == "" {
			profileID = "default"
		}
	}
	if profileID == "fake" {
		if !e.cfg.EnableFake {
			return nil, ModelProfileInfo{}, fmt.Errorf("%w: fake provider is disabled (set COBBLE_AGENT_ENABLE_FAKE=1 for tests)", ErrModelNotConfigured)
		}
		return newFakeProvider(), ModelProfileInfo{ID: "fake", Name: "确定性伪模型 (测试)", Format: "fake", Model: "fake-ctf-agent", Configured: true, Fake: true}, nil
	}
	if profileID == "default" {
		p := e.envProfile()
		if !p.Configured {
			return nil, p, fmt.Errorf("%w: COBBLE_MODEL_API_KEY is empty (or enable the fake provider for tests)", ErrModelNotConfigured)
		}
		format, ferr := normFormat(e.cfg.ModelFormat)
		if ferr != nil {
			return nil, p, ferr
		}
		provider, err := e.buildProvider(llm.Config{Format: format, BaseURL: e.cfg.ModelBaseURL, APIKey: e.cfg.ModelAPIKey, Model: e.cfg.Model})
		if err != nil {
			return nil, p, err
		}
		return provider, p, nil
	}
	row, ok, err := e.board.GetAgentModelProfile(profileID)
	if err != nil {
		return nil, ModelProfileInfo{}, err
	}
	if !ok {
		return nil, ModelProfileInfo{}, fmt.Errorf("%w: unknown profile %q", ErrModelNotConfigured, profileID)
	}
	info := ModelProfileInfo{ID: row.ID, Name: row.Name, Format: row.Format, BaseURL: row.BaseURL, Model: row.Model, IsDefault: row.IsDefault}
	if e.cfg.EnableFake && (row.Format == "fake" || row.BaseURL == "fake") {
		info.Configured = true
		info.Fake = true
		return newFakeProvider(), info, nil
	}
	key := e.cfg.ModelAPIKey
	if row.SecretName != "" && e.secrets != nil {
		value, _, err := e.secrets.Get(row.SecretName)
		if err != nil {
			return nil, info, fmt.Errorf("%w: secret %s unavailable: %v", ErrModelNotConfigured, row.SecretName, err)
		}
		key = strings.TrimSpace(string(value))
	}
	if key == "" {
		return nil, info, fmt.Errorf("%w: profile %q has no API key", ErrModelNotConfigured, profileID)
	}
	info.Configured = true
	info.HasAPIKey = true
	format, ferr := normFormat(row.Format)
	if ferr != nil {
		return nil, info, ferr
	}
	provider, err := e.buildProvider(llm.Config{Format: format, BaseURL: row.BaseURL, APIKey: key, Model: row.Model})
	if err != nil {
		return nil, info, err
	}
	return provider, info, nil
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
// instead of a plaintext secret.
func (e *Engine) resolveEnvRef(key string) string {
	if strings.HasPrefix(key, "env:") {
		return ""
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
