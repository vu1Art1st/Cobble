// Package gateway is the thin deepseek Chat Completions client: strict JSON
// requests, bounded retries with jitter, and hard token budgets.
package gateway

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config configures the model gateway.
type Config struct {
	APIKey                string        // bearer token for the model API
	BaseURL               string        // e.g. https://api.deepseek.com or https://host/tokenplan/v1
	Model                 string        // e.g. deepseek-v4.1-flash
	Timeout               time.Duration // absolute safety limit for one model call
	MaxRetries            int           // retries for 429/5xx/network errors
	Backoff               time.Duration // base for exponential backoff + jitter
	MaxBodyBytes          int64         // response size cap
	InitialReserve        int           // minimum tokens to reserve before a call
	ResponseHeaderTimeout time.Duration // max wait for provider response headers
	StreamIdleTimeout     time.Duration // max gap between SSE lines
	AuditPath             string        // JSONL model transcript path; empty disables
	Stream                bool          // use SSE when true
	Format                string        // openai | anthropic | openai-responses
}

// Defaults tuned for the contest box and the 90-minute round.
const (
	DefaultBaseURL               = "https://api.deepseek.com"
	DefaultModel                 = "deepseek-v4.1-flash"
	DefaultTimeout               = 30 * time.Minute
	DefaultMaxRetries            = 3
	DefaultBackoff               = 1 * time.Second
	DefaultMaxBody               = int64(4 << 20)
	DefaultReserve               = 256
	DefaultResponseHeaderTimeout = 30 * time.Second
	DefaultStreamIdleTimeout     = 2 * time.Minute
)

// ConfigFromEnv reads model transport settings shared by the agent and the
// self-heal supervisor. Runtime paths remain caller-owned.
func ConfigFromEnv() Config {
	cfg := Config{
		APIKey:  os.Getenv("COBBLE_MODEL_API_KEY"),
		BaseURL: os.Getenv("COBBLE_MODEL_BASE_URL"),
		Model:   os.Getenv("COBBLE_MODEL"),
	}
	cfg.Timeout = durationEnv("COBBLE_MODEL_TIMEOUT", 0)
	cfg.ResponseHeaderTimeout = durationEnv("COBBLE_MODEL_RESPONSE_HEADER_TIMEOUT", 0)
	cfg.StreamIdleTimeout = durationEnv("COBBLE_MODEL_STREAM_IDLE_TIMEOUT", 0)
	cfg.Backoff = durationEnv("COBBLE_MODEL_BACKOFF", 0)
	if v := strings.TrimSpace(os.Getenv("COBBLE_MODEL_MAX_RETRIES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxRetries = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("COBBLE_MODEL_MAX_BODY_BYTES")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			cfg.MaxBodyBytes = n
		}
	}
	cfg.Stream = true
	if v := strings.TrimSpace(os.Getenv("COBBLE_MODEL_STREAM")); v != "" {
		cfg.Stream = v != "0" && !strings.EqualFold(v, "false")
	}
	cfg.Format = strings.ToLower(strings.TrimSpace(os.Getenv("COBBLE_MODEL_FORMAT")))
	return cfg
}

func durationEnv(key string, def time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return def
	}
	return parsed
}

func (c Config) withDefaults() Config {
	if c.BaseURL == "" {
		c.BaseURL = DefaultBaseURL
	}
	if c.Model == "" {
		c.Model = DefaultModel
	}
	if c.Timeout <= 0 {
		c.Timeout = DefaultTimeout
	}
	if c.MaxRetries == 0 {
		c.MaxRetries = DefaultMaxRetries
	} else if c.MaxRetries < 0 {
		c.MaxRetries = 0 // explicit disable
	}
	if c.Backoff <= 0 {
		c.Backoff = DefaultBackoff
	}
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = DefaultMaxBody
	}
	if c.ResponseHeaderTimeout <= 0 {
		c.ResponseHeaderTimeout = DefaultResponseHeaderTimeout
	}
	if c.InitialReserve <= 0 {
		c.InitialReserve = DefaultReserve
	}
	if c.StreamIdleTimeout <= 0 {
		c.StreamIdleTimeout = DefaultStreamIdleTimeout
	}
	if c.Format == "" {
		c.Format = "openai"
	}
	return c
}

// Validate normalizes the config.
func (c Config) Validate() (Config, error) {
	if c.APIKey == "" {
		return c, fmt.Errorf("gateway: api key is required")
	}
	c = c.withDefaults()
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return c, fmt.Errorf("gateway: invalid base URL %q", c.BaseURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return c, fmt.Errorf("gateway: base URL scheme must be http or https")
	}
	switch c.Format {
	case "openai", "anthropic", "openai-responses":
	default:
		return c, fmt.Errorf("gateway: unsupported model format %q", c.Format)
	}
	// Keep a reverse-proxy/API prefix such as /tokenplan/v1, but normalize
	// the trailing slash so Chat can append /chat/completions exactly once.
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	u.RawQuery, u.Fragment = "", ""
	c.BaseURL = strings.TrimRight(u.String(), "/")
	return c, nil
}
