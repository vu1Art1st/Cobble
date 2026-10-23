package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Client talks to the contest platform. All request methods share one
// pipeline: build -> cookie header -> send -> classify -> (bounded) retry.
type Client struct {
	cfg Config
	hc  *http.Client

	mu        sync.Mutex
	uid       string
	sig       string
	cookieAge time.Time
	authCount int // logins performed by this client instance (observability)
}

// New builds a Client and loads persisted cookies (if still within the TTL).
func New(cfg Config) (*Client, error) {
	cfg, err := cfg.Validate()
	if err != nil {
		return nil, err
	}
	c := &Client{cfg: cfg}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = cfg.HTTPTimeout
	transport.TLSHandshakeTimeout = cfg.HTTPTimeout
	transport.DialContext = c.dialContext
	c.hc = &http.Client{
		Timeout:       cfg.HTTPTimeout,
		Transport:     transport,
		CheckRedirect: c.checkRedirect,
	}
	c.loadCookies()
	return c, nil
}

// dialContext resolves a host once, rejects any non-public address, then
// connects to the checked IP. Re-resolving after the policy check would leave
// a DNS-rebinding window.
func (c *Client) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: c.cfg.HTTPTimeout, KeepAlive: 30 * time.Second}
	if c.cfg.AllowPrivateNetworks || c.isPlatformHost(hostFromAddr(addr)) {
		return dialer.DialContext(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("platform: invalid dial address %q: %w", addr, err)
	}
	ips, err := resolveHost(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("platform: resolve %q: %w", host, err)
	}
	for _, ip := range ips {
		if isForbiddenIP(ip) {
			return nil, fmt.Errorf("%w: %s resolves to non-public address %s", ErrForbiddenHost, host, ip)
		}
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no addresses resolved")
	}
	return nil, lastErr
}

func hostFromAddr(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return host
}

func (c *Client) isPlatformHost(host string) bool {
	base, err := url.Parse(c.cfg.BaseURL)
	if err != nil {
		return false
	}
	return strings.EqualFold(base.Hostname(), strings.Trim(host, "[]"))
}

func resolveHost(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		ips = append(ips, addr.IP)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no IP addresses")
	}
	return ips, nil
}

func isForbiddenIP(raw net.IP) bool {
	ip := net.IP(nil)
	if v4 := raw.To4(); v4 != nil {
		ip = v4
	} else if v16 := raw.To16(); v16 != nil {
		ip = v16
	}
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 0: // 0.0.0.0/8
			return true
		case v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127: // 100.64.0.0/10 CGNAT
			return true
		case v4[0] == 192 && v4[1] == 0 && v4[2] == 0: // 192.0.0.0/24
			return true
		case v4[0] == 192 && v4[1] == 0 && v4[2] == 2: // 192.0.2.0/24
			return true
		case v4[0] == 198 && (v4[1] == 18 || v4[1] == 19): // 198.18.0.0/15
			return true
		case v4[0] == 198 && v4[1] == 51 && v4[2] == 100: // 198.51.100.0/24
			return true
		case v4[0] == 203 && v4[1] == 0 && v4[2] == 113: // 203.0.113.0/24
			return true
		case v4[0] >= 240: // 240.0.0.0/4 reserved
			return true
		}
		return false
	}
	if len(ip) == net.IPv6len && ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
		return true // 2001:db8::/32 documentation
	}
	return false
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("platform: stopped after 10 redirects")
	}
	u := req.URL
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: redirect scheme %q", ErrForbiddenHost, u.Scheme)
	}
	if len(via) > 0 {
		prev := via[len(via)-1].URL
		if !strings.EqualFold(prev.Host, u.Host) && !c.hostAllowed(u) {
			return fmt.Errorf("%w: redirect to %q", ErrForbiddenHost, u.Host)
		}
	}
	if c.cfg.AllowPrivateNetworks || c.isPlatformHost(u.Hostname()) {
		return nil
	}
	ips, err := resolveHost(req.Context(), u.Hostname())
	if err != nil {
		return fmt.Errorf("platform: redirect resolve %q: %w", u.Hostname(), err)
	}
	for _, ip := range ips {
		if isForbiddenIP(ip) {
			return fmt.Errorf("%w: redirect host %q resolves to %s", ErrForbiddenHost, u.Hostname(), ip)
		}
	}
	return nil
}

// LoginCount reports how many logins this client performed.
func (c *Client) LoginCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.authCount
}

// Login authenticates and stores the uid/sig cookie pair. It never
// re-enters the auth retry loop itself (no recursion, no login loops).
func (c *Client) Login(ctx context.Context) error {
	form := url.Values{
		"uid":  {c.cfg.UID},
		"pass": {LoginDigest(c.cfg.UID, c.cfg.Password)},
	}
	body, err := c.do(ctx, http.MethodPost, c.cfg.Endpoints.Login, form, nil, false)
	if err != nil {
		return err
	}
	var resp struct {
		Err *string `json:"err"`
		Msg string  `json:"msg"`
		UID string  `json:"uid"`
		Sig string  `json:"sig"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return fmt.Errorf("platform: decode login response: %w", err)
	}
	if resp.UID == "" || resp.Sig == "" {
		return fmt.Errorf("platform: login response missing uid/sig")
	}
	c.mu.Lock()
	c.uid, c.sig, c.cookieAge = resp.UID, resp.Sig, time.Now()
	c.authCount++
	c.mu.Unlock()
	// Cookie persistence is an optimization. A read-only or unwritable cookie
	// path must not fail the current round because the in-memory session is
	// already authenticated.
	_ = c.saveCookies()
	return nil
}

// logout clears in-memory cookies.
func (c *Client) clearCookies() {
	c.mu.Lock()
	c.uid, c.sig, c.cookieAge = "", "", time.Time{}
	c.mu.Unlock()
}

func (c *Client) setCookieHeader(r *http.Request) {
	c.mu.Lock()
	uid, sig := c.uid, c.sig
	c.mu.Unlock()
	if uid != "" && sig != "" {
		r.Header.Set("Cookie", "uid="+url.QueryEscape(uid)+"; sig="+url.QueryEscape(sig))
	}
}

// buildURL joins the base URL with an endpoint path and optional query.
func (c *Client) buildURL(path string, query url.Values) (string, error) {
	base, err := url.Parse(c.cfg.BaseURL)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(path)
	if err != nil {
		return "", err
	}
	u := base.ResolveReference(ref)
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}
	return u.String(), nil
}

// do runs one endpoint through the full pipeline. When allowRelogin is true,
// a login_required/未登录 business error clears cookies, logs in again, and
// retries the endpoint, bounded by MaxAuthAttempts total logins.
func (c *Client) do(ctx context.Context, method, path string, form, query url.Values, allowRelogin bool) ([]byte, error) {
	logins := 0
	for {
		body, err := c.doWithNetworkRetry(ctx, method, path, form, query)
		if err != nil {
			return nil, err
		}
		apiErr := parseAPIError(body)
		if apiErr == nil {
			return body, nil
		}
		if !allowRelogin || !apiErr.IsLoginRequired() {
			return nil, apiErr
		}
		if logins >= c.cfg.MaxAuthAttempts {
			return nil, fmt.Errorf("%w after %d logins", ErrAuthLoop, logins)
		}
		// Expired/invalid credentials: back to LOGIN state and re-authenticate.
		c.clearCookies()
		if err := sleepCtx(ctx, c.cfg.AuthBackoff*time.Duration(logins+1)); err != nil {
			return nil, err
		}
		if err := c.Login(ctx); err != nil {
			return nil, fmt.Errorf("re-login: %w", err)
		}
		logins++
	}
}

// doWithNetworkRetry performs the HTTP call, retrying network errors and
// 408/429/5xx with exponential backoff. Auth-layer 401/403 and business
// errors are never retried here.
func (c *Client) doWithNetworkRetry(ctx context.Context, method, path string, form, query url.Values) ([]byte, error) {
	target, err := c.buildURL(path, query)
	if err != nil {
		return nil, err
	}

	for attempt := 0; ; attempt++ {
		var body io.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, target, body)
		if err != nil {
			return nil, err
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.Header.Set("Accept", "application/json")
		c.setCookieHeader(req)

		resp, err := c.hc.Do(req)
		if err != nil {
			if attempt < c.cfg.MaxNetworkRetries {
				if werr := sleepCtx(ctx, c.cfg.NetworkBackoff<<uint(attempt)); werr != nil {
					return nil, werr
				}
				continue
			}
			return nil, fmt.Errorf("platform: network error: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, c.cfg.MaxBodyBytes+1))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("platform: read response: %w", readErr)
		}
		if int64(len(data)) > c.cfg.MaxBodyBytes {
			return nil, fmt.Errorf("platform: response exceeds %d bytes", c.cfg.MaxBodyBytes)
		}

		switch {
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return nil, fmt.Errorf("%w (http %d)", ErrUnauthorized, resp.StatusCode)
		case IsRetryableHTTP(resp.StatusCode):
			if attempt < c.cfg.MaxNetworkRetries {
				if werr := sleepCtx(ctx, c.cfg.NetworkBackoff<<uint(attempt)); werr != nil {
					return nil, werr
				}
				continue
			}
			return nil, &APIError{
				StatusCode: resp.StatusCode,
				ErrCode:    fmt.Sprintf("http_%d", resp.StatusCode),
				Msg:        string(data),
			}
		case resp.StatusCode >= 400:
			return nil, &APIError{
				StatusCode: resp.StatusCode,
				ErrCode:    fmt.Sprintf("http_%d", resp.StatusCode),
				Msg:        string(data),
			}
		default:
			return data, nil
		}
	}
}

// parseAPIError decodes the `err` envelope from a 2xx body. A nil result
// means the call succeeded (err null/absent).
func parseAPIError(body []byte) *APIError {
	var env struct {
		Err  json.RawMessage `json:"err"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		// Non-JSON 2xx body (e.g. a login page): treat as login required only
		// if it is HTML; otherwise surface as a generic business error.
		if looksLikeHTML(body) {
			return &APIError{ErrCode: "login_required", Msg: "non-JSON response"}
		}
		return &APIError{ErrCode: "invalid_response", Msg: err.Error()}
	}
	if len(env.Err) == 0 || string(env.Err) == "null" {
		return nil
	}
	var code string
	if err := json.Unmarshal(env.Err, &code); err != nil {
		// `err` is an object/number: preserve its raw form.
		code = string(env.Err)
	}
	return &APIError{ErrCode: code, Msg: env.Msg}
}

func looksLikeHTML(body []byte) bool {
	t := bytes.TrimSpace(body)
	t = bytes.TrimSpace(bytes.TrimPrefix(t, []byte{0xEF, 0xBB, 0xBF}))
	return hasPrefixFold(t, []byte("<html")) || hasPrefixFold(t, []byte("<!doctype"))
}

func hasPrefixFold(b, prefix []byte) bool {
	return len(b) >= len(prefix) && bytes.EqualFold(b[:len(prefix)], prefix)
}

// sleepCtx sleeps for d, honoring context cancellation.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// cookieFile is the persisted credential shape.
type cookieFile struct {
	BaseURL string `json:"base_url,omitempty"`
	UID     string `json:"uid"`
	Sig     string `json:"sig"`
	SavedAt int64  `json:"saved_at"`
}

func (c *Client) saveCookies() error {
	if c.cfg.CookiePath == "" {
		return nil
	}
	c.mu.Lock()
	cf := cookieFile{BaseURL: c.cfg.BaseURL, UID: c.uid, Sig: c.sig, SavedAt: time.Now().Unix()}
	c.mu.Unlock()
	if cf.UID == "" {
		return nil // nothing to persist
	}
	if err := os.MkdirAll(filepath.Dir(c.cfg.CookiePath), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(cf)
	if err != nil {
		return err
	}
	tmp := c.cfg.CookiePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.cfg.CookiePath)
}

func (c *Client) loadCookies() {
	if c.cfg.CookiePath == "" {
		return
	}
	data, err := os.ReadFile(c.cfg.CookiePath)
	if err != nil {
		return // missing file is normal on first boot
	}
	var cf cookieFile
	if err := json.Unmarshal(data, &cf); err != nil {
		return // corrupt file: just log in again later
	}
	if cf.UID == "" || cf.Sig == "" {
		return
	}
	if cf.UID != c.cfg.UID {
		return // another contest account: force fresh login
	}
	if cf.BaseURL != "" && cf.BaseURL != c.cfg.BaseURL {
		return // another contest platform: never reuse an old session cookie
	}
	if time.Since(time.Unix(cf.SavedAt, 0)) > c.cfg.CookieTTL {
		return // expired: force fresh login
	}
	c.mu.Lock()
	c.uid, c.sig, c.cookieAge = cf.UID, cf.Sig, time.Unix(cf.SavedAt, 0)
	c.mu.Unlock()
}
