package agent

// Phase 3 unified egress policy. Behavior adapted (rewritten) from prtseek v2.1.0 guard/ (AGPL-3.0); see docs/licensing/provenance.md.

// Unified egress/SSRF policy shared by WebFetch, worker curl, custom HTTP,
// MCP HTTP, browser, WebSearch and the Shell/PTY recording proxy (phase 3,
// ADR-0036). Loopback, private, link-local, metadata and shared address space
// are blocked unless the operator allows private destinations or names the host
// in network.allowed_hosts. Metadata endpoints stay blocked either way.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

// EgressPolicy is the resolved network policy for one check.
type EgressPolicy struct {
	AllowPrivate    bool
	AllowedHosts    []string
	AllowLocalFetch bool
}

func (p EgressPolicy) hostListed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, raw := range p.AllowedHosts {
		pat := strings.ToLower(strings.TrimSpace(raw))
		if pat == "" {
			continue
		}
		if pat == host {
			return true
		}
		if strings.HasPrefix(pat, "*.") && strings.HasSuffix(host, pat[1:]) {
			return true
		}
		if ok, _ := path.Match(pat, host); ok {
			return true
		}
	}
	return false
}

// allowsLocal reports whether loopback/private destinations are acceptable for
// this host.
func (p EgressPolicy) allowsLocal(host string) bool {
	if p.AllowLocalFetch || p.AllowPrivate {
		return true
	}
	return p.hostListed(host)
}

func isMetadataHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	switch h {
	case "metadata", "metadata.google.internal", "instance-data", "metadata.azure.com", "instance-data.ec2.internal":
		return true
	}
	return false
}

func isMetadataIP(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		s := v4.String()
		if s == "169.254.169.254" || s == "100.100.100.200" || s == "169.254.170.2" {
			return true
		}
	}
	return false
}

// checkIP enforces the policy for a concrete IP address and hostname.
func (p EgressPolicy) checkIP(host string, ip net.IP) error {
	if isMetadataHost(host) || isMetadataIP(ip) {
		return fmt.Errorf("blocked metadata host/address %s", host)
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		if p.allowsLocal(host) {
			return nil
		}
		return fmt.Errorf("blocked private/loopback address %s for %s (enable network.allow_private or add the host to network.allowed_hosts)", ip.String(), host)
	}
	if v4 := ip.To4(); v4 != nil {
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			if p.allowsLocal(host) {
				return nil
			}
			return fmt.Errorf("blocked shared-address-space address %s for %s", ip.String(), host)
		}
		if v4[0] == 0 {
			return fmt.Errorf("blocked address %s", ip.String())
		}
	}
	return nil
}

// checkHostLiteral enforces name-based rules before DNS resolution.
func (p EgressPolicy) checkHostLiteral(host string) error {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return fmt.Errorf("empty host")
	}
	if isMetadataHost(h) {
		return fmt.Errorf("blocked metadata host %q", h)
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		if p.allowsLocal(h) {
			return nil
		}
		return fmt.Errorf("blocked host %q (enable network.allow_private or add the host to network.allowed_hosts)", h)
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return p.checkIP(h, ip)
	}
	return nil
}

// CheckURL validates scheme, credentials and host-level rules.
func (p EgressPolicy) CheckURL(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("empty URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q (only http/https)", u.Scheme)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("URL has no host")
	}
	if u.User != nil {
		return fmt.Errorf("URL credentials are not allowed")
	}
	return p.checkHostLiteral(u.Hostname())
}

// DialContext resolves and validates every candidate address before connecting,
// so a DNS answer cannot redirect the connection to a blocked address.
func (p EgressPolicy) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if err := p.checkHostLiteral(host); err != nil {
		return nil, err
	}
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if ip := net.ParseIP(host); ip != nil {
		if err := p.checkIP(host, ip); err != nil {
			return nil, err
		}
		return d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("host %s resolved to no addresses", host)
	}
	var lastErr error
	for _, ipa := range ips {
		if err := p.checkIP(host, ipa.IP); err != nil {
			lastErr = err
			continue
		}
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ipa.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("no allowed address for host %s", host)
}

// egressPolicy resolves the current network settings from core.
func (b *ToolBroker) egressPolicy() EgressPolicy {
	s := b.networkSettings()
	return EgressPolicy{AllowPrivate: s.AllowPrivate, AllowedHosts: s.AllowedHosts, AllowLocalFetch: b.cfg.AllowLocalFetch}
}

// checkBrowserURL enforces the unified egress policy for a URL requested by the
// browser helper's CDP Fetch interception. Chromium resolves DNS independently,
// so the hostname is resolved here and every returned address must pass checkIP;
// a mixed public/private DNS answer is rejected fail-closed. Policy names and
// metadata rules stay identical to DialContext/CheckURL.
func (p EgressPolicy) checkBrowserURL(ctx context.Context, rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if err := p.CheckURL(u); err != nil {
		return err
	}
	host := u.Hostname()
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return p.checkIP(host, ip)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("cannot resolve host %q: %v", host, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("host %s resolved to no addresses", host)
	}
	for _, ipa := range ips {
		if err := p.checkIP(host, ipa.IP); err != nil {
			return err
		}
	}
	return nil
}

// effectiveProxyCA returns the proxy URL and CA certificate path that tools must
// use. When the core egress proxy is running it takes precedence; otherwise the
// configured COBBLE_AGENT_PROXY / COBBLE_AGENT_CA_CERT values are used.
func (b *ToolBroker) effectiveProxyCA(sessionID string) (proxyURL, caCert string) {
	if b.engine != nil && b.engine.eco != nil {
		if p, ca, ok := b.engine.eco.proxyEndpoint(sessionID); ok {
			return p, ca
		}
	}
	return b.cfg.Proxy, b.cfg.CACert
}

// governedHTTPClient builds an HTTP client that enforces the egress policy,
// injects the effective proxy/CA, and validates every redirect hop.
func (b *ToolBroker) governedHTTPClient(sessionID string, timeout time.Duration, customCA string) (*http.Client, error) {
	policy := b.egressPolicy()
	proxyURL, caCert := b.effectiveProxyCA(sessionID)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = policy.DialContext
	if proxyURL != "" {
		pu, err := url.Parse(proxyURL)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL: %w", err)
		}
		tr.Proxy = http.ProxyURL(pu)
	} else {
		tr.Proxy = nil
	}
	var caFiles []string
	if caCert != "" {
		caFiles = append(caFiles, caCert)
	}
	if customCA != "" && customCA != caCert {
		caFiles = append(caFiles, customCA)
	}
	if len(caFiles) > 0 {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		for _, file := range caFiles {
			pem, err := os.ReadFile(file)
			if err != nil {
				return nil, fmt.Errorf("cannot read CA cert %s: %w", file, err)
			}
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("CA cert %s is not valid PEM", file)
			}
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	client := &http.Client{Transport: tr, Timeout: timeout}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects (max 5)")
		}
		return policy.CheckURL(req.URL)
	}
	return client, nil
}

// governedDirectHTTPClient builds a policy-enforcing client that connects
// directly (no recording proxy). MCP HTTP/SSE uses it so long-lived SSE streams
// are not buffered by the recording proxy; SSRF/network policy, redirects and
// CA configuration are still identical.
func (b *ToolBroker) governedDirectHTTPClient(timeout time.Duration) (*http.Client, error) {
	policy := b.egressPolicy()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = policy.DialContext
	tr.Proxy = nil
	if b.cfg.CACert != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		pem, err := os.ReadFile(b.cfg.CACert)
		if err != nil {
			return nil, fmt.Errorf("cannot read CA cert: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA cert is not valid PEM")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	client := &http.Client{Transport: tr, Timeout: timeout}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects (max 5)")
		}
		return policy.CheckURL(req.URL)
	}
	return client, nil
}
