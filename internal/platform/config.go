// Package platform implements the contest-platform HTTP contract: form-encoded
// POSTs, `err`-first business semantics, uid/sig cookie auth, and bounded
// re-login on expiry.
package platform

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Endpoints contains the platform API paths. Paths may be absolute paths
// (for example /api/login) or full http(s) URLs for a separately hosted API.
type Endpoints struct {
	Login  string
	List   string
	Query  string
	Submit string
}

// Config configures a platform Client.
type Config struct {
	BaseURL    string   // e.g. http://10.0.0.1 (origin only; path is discarded)
	UID        string   // platform username
	Password   string   // plaintext password (digest computed in-process)
	CookiePath string   // cookie persistence file; empty = memory only
	AllowHosts []string // extra hosts allowed for attachment downloads
	// AllowPrivateNetworks is intended only for local development and tests.
	// It disables the post-DNS public-address gate, not the attachment
	// same-origin/whitelist policy.
	AllowPrivateNetworks bool
	HTTPTimeout          time.Duration // per-request timeout
	ProblemType          string        // list query problem_type; defaults to CTF
	Endpoints            Endpoints     // optional API paths; empty fields use defaults

	MaxNetworkRetries int           // retries for network errors / 408 / 429 / 5xx
	NetworkBackoff    time.Duration // base for exponential network backoff
	MaxAuthAttempts   int           // max logins per API call before giving up
	AuthBackoff       time.Duration // base for re-login backoff
	CookieTTL         time.Duration // cookie validity window (platform: 2 days)
	MaxBodyBytes      int64         // cap for JSON response bodies
	MaxAttachBytes    int64         // cap for one attachment download
}

// Default values chosen for the 1 vCPU / 1 GB contest box.
const (
	DefaultHTTPTimeout     = 15 * time.Second
	DefaultMaxNetRetries   = 3
	DefaultNetworkBackoff  = 500 * time.Millisecond
	DefaultMaxAuthAttempts = 3 // per plan: 最多认证退避 3 次
	DefaultAuthBackoff     = 500 * time.Millisecond
	DefaultCookieTTL       = 48 * time.Hour
	DefaultMaxBodyBytes    = 10 << 20
	DefaultMaxAttachBytes  = 512 << 20

	DefaultLoginPath   = "/api/login"
	DefaultListPath    = "/api/challenge/list"
	DefaultQueryPath   = "/api/challenge/query"
	DefaultSubmitPath  = "/api/challenge/submit_flag"
	DefaultProblemType = "CTF"
)

func (c Config) withDefaults() Config {
	if c.Endpoints.Login == "" {
		c.Endpoints.Login = DefaultLoginPath
	}
	if c.Endpoints.List == "" {
		c.Endpoints.List = DefaultListPath
	}
	if c.Endpoints.Query == "" {
		c.Endpoints.Query = DefaultQueryPath
	}
	if c.Endpoints.Submit == "" {
		c.Endpoints.Submit = DefaultSubmitPath
	}
	if strings.TrimSpace(c.ProblemType) == "" {
		c.ProblemType = DefaultProblemType
	}
	if c.HTTPTimeout <= 0 {
		c.HTTPTimeout = DefaultHTTPTimeout
	}
	if c.MaxNetworkRetries <= 0 {
		c.MaxNetworkRetries = DefaultMaxNetRetries
	}
	if c.NetworkBackoff <= 0 {
		c.NetworkBackoff = DefaultNetworkBackoff
	}
	if c.MaxAuthAttempts <= 0 {
		c.MaxAuthAttempts = DefaultMaxAuthAttempts
	}
	if c.AuthBackoff <= 0 {
		c.AuthBackoff = DefaultAuthBackoff
	}
	if c.CookieTTL <= 0 {
		c.CookieTTL = DefaultCookieTTL
	}
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if c.MaxAttachBytes <= 0 {
		c.MaxAttachBytes = DefaultMaxAttachBytes
	}
	return c
}

// Validate checks required fields and normalizes the base URL.
func (c Config) Validate() (Config, error) {
	c = c.withDefaults()
	if c.UID == "" {
		return c, fmt.Errorf("platform: uid is required")
	}
	if c.Password == "" {
		return c, fmt.Errorf("platform: password is required")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return c, fmt.Errorf("platform: invalid base URL %q", c.BaseURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return c, fmt.Errorf("platform: base URL scheme must be http or https")
	}
	// Drop path/query/fragment: endpoints are joined from the root.
	u.Path, u.RawPath, u.RawQuery, u.Fragment = "", "", "", ""
	c.BaseURL = u.String()
	for _, ep := range []struct {
		name     string
		endpoint string
	}{
		{"login", c.Endpoints.Login},
		{"list", c.Endpoints.List},
		{"query", c.Endpoints.Query},
		{"submit", c.Endpoints.Submit},
	} {
		if err := validateEndpoint(ep.name, ep.endpoint); err != nil {
			return c, err
		}
	}
	return c, nil
}

func validateEndpoint(name, endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("platform: invalid %s endpoint %q: %w", name, endpoint, err)
	}
	if u.IsAbs() {
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("platform: %s endpoint must be an http(s) URL or an absolute path", name)
		}
		return nil
	}
	if strings.HasPrefix(endpoint, "//") {
		return fmt.Errorf("platform: %s endpoint %q must not be a protocol-relative URL", name, endpoint)
	}
	if !strings.HasPrefix(endpoint, "/") {
		return fmt.Errorf("platform: %s endpoint %q must start with / or be a full URL", name, endpoint)
	}
	return nil
}
