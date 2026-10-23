// Package gateway is the thin deepseek Chat Completions client: strict JSON
// requests, bounded retries with jitter, and hard token budgets.
package gateway

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Config configures the model gateway.
type Config struct {
	APIKey            string        // bearer token for the model API
	BaseURL           string        // e.g. https://api.deepseek.com or https://host/tokenplan/v1
	Model             string        // e.g. deepseek-v4.1-flash
	Timeout           time.Duration // per-request wall clock
	MaxRetries        int           // retries for 429/5xx/network errors
	Backoff           time.Duration // base for exponential backoff + jitter
	MaxBodyBytes      int64         // response size cap
	InitialReserve    int           // minimum tokens to reserve before a call
	StreamIdleTimeout time.Duration // max gap between SSE lines
	AuditPath         string        // JSONL model transcript path; empty disables
	Stream            bool          // use SSE chat completions when true
}

// Defaults tuned for the contest box and the 90-minute round.
const (
	DefaultBaseURL           = "https://api.deepseek.com"
	DefaultModel             = "deepseek-v4.1-flash"
	DefaultTimeout           = 180 * time.Second
	DefaultMaxRetries        = 3
	DefaultBackoff           = 1 * time.Second
	DefaultMaxBody           = int64(4 << 20)
	DefaultReserve           = 256
	DefaultStreamIdleTimeout = 60 * time.Second
)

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
	if c.InitialReserve <= 0 {
		c.InitialReserve = DefaultReserve
	}
	if c.StreamIdleTimeout <= 0 {
		c.StreamIdleTimeout = DefaultStreamIdleTimeout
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
	// Keep a reverse-proxy/API prefix such as /tokenplan/v1, but normalize
	// the trailing slash so Chat can append /chat/completions exactly once.
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	u.RawQuery, u.Fragment = "", ""
	c.BaseURL = strings.TrimRight(u.String(), "/")
	return c, nil
}
