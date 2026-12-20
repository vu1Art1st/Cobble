package agent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/html"

	"cobble/internal/blackboard"
)

const (
	maxFetchBytes        = 2 << 20
	maxFetchTextChars    = 24000
	maxFetchRedirects    = 5
	maxFetchRedirectHops = 64
)

// blockedHostnames are cloud metadata / local names that must never be fetched
// from an agent tool unless the test-only loopback switch is enabled.
var blockedHostnames = map[string]bool{
	"metadata":                 true,
	"metadata.google.internal": true,
	"instance-data":            true,
	"localhost.localdomain":    true,
	"kubernetes.default.svc":   true,
}

func validateFetchURL(raw string, allowLocal bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q (only http/https)", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("URL has no host")
	}
	if u.User != nil {
		return nil, fmt.Errorf("URL credentials are not allowed")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if blockedHostnames[host] {
		return nil, fmt.Errorf("blocked host %q (metadata/internal)", host)
	}
	if host == "localhost" && !allowLocal {
		return nil, fmt.Errorf("blocked host \"localhost\" (set COBBLE_AGENT_ALLOW_LOCAL_FETCH=1 only for local testing)")
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		if err := checkIP(ip, allowLocal); err != nil {
			return nil, err
		}
	}
	return u, nil
}

func checkIP(ip net.IP, allowLocal bool) error {
	if ip.IsLoopback() {
		if allowLocal {
			return nil
		}
		return fmt.Errorf("blocked loopback address %s", ip.String())
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsPrivate() {
		return fmt.Errorf("blocked private/internal address %s", ip.String())
	}
	// Carrier-grade NAT (100.64/10) and cloud metadata endpoints.
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return fmt.Errorf("blocked shared-address-space address %s", ip.String())
		}
		if ip4.String() == "169.254.169.254" || ip4.String() == "100.100.100.200" {
			return fmt.Errorf("blocked metadata address %s", ip.String())
		}
		if ip4[0] == 0 {
			return fmt.Errorf("blocked address %s", ip.String())
		}
	}
	return nil
}

func safeDialer(allowLocal bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			if err := checkIP(ip, allowLocal); err != nil {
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
			if err := checkIP(ipa.IP, allowLocal); err != nil {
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
}

func (b *ToolBroker) fetchClient() (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = safeDialer(b.cfg.AllowLocalFetch)
	if b.cfg.Proxy != "" {
		u, err := url.Parse(b.cfg.Proxy)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL: %w", err)
		}
		tr.Proxy = http.ProxyURL(u)
	} else {
		tr.Proxy = nil
	}
	if b.cfg.CACert != "" {
		pem, err := os.ReadFile(b.cfg.CACert)
		if err != nil {
			return nil, fmt.Errorf("cannot read CA cert: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA cert is not valid PEM")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr, Timeout: 25 * time.Second}, nil
}

// executeWebFetch performs an observed, SSRF-guarded HTTP fetch. It records the
// final URL, redirect chain, status, bytes, sha256, truncation and saves the raw
// body as an artifact; the model receives a bounded text/HTML extraction.
func (b *ToolBroker) executeWebFetch(ctx context.Context, call ToolCall, sessionDir string) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	var in struct {
		URL       string `json:"url"`
		TimeoutMS int    `json:"timeout_ms"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return fail("invalid WebFetch input: " + err.Error())
	}
	u, err := validateFetchURL(in.URL, b.egressPolicy().allowsLocal(hostOfURL(in.URL)))
	if err != nil {
		return fail("blocked: " + err.Error())
	}
	policy := b.egressPolicy()
	if err := policy.CheckURL(u); err != nil {
		return fail("blocked: " + err.Error())
	}
	fetchTimeout := 25 * time.Second
	if in.TimeoutMS > 0 {
		t := time.Duration(in.TimeoutMS) * time.Millisecond
		if t > 60*time.Second {
			t = 60 * time.Second
		}
		fetchTimeout = t
	}
	client, err := b.governedHTTPClient(call.SessionID, fetchTimeout, b.cfg.CACert)
	if err != nil {
		return fail("fetch client error: " + err.Error())
	}
	client.Timeout = fetchTimeout
	var chain []string
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxFetchRedirects {
			return fmt.Errorf("too many redirects (max %d)", maxFetchRedirects)
		}
		if err := policy.CheckURL(req.URL); err != nil {
			return fmt.Errorf("redirect blocked: %w", err)
		}
		chain = append(chain, req.URL.String())
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fail("request error: " + err.Error())
	}
	req.Header.Set("User-Agent", "Cobble-Research-Agent/0.1 (+CTF; observed fetch)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain,application/json,*/*;q=0.8")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ToolOutcome{Output: "cancelled: " + ctx.Err().Error(), IsError: true, ExitCode: -1, Status: "cancelled"}, nil
		}
		return fail("fetch failed: " + err.Error())
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes+1))
	if readErr != nil {
		return fail("read body failed: " + readErr.Error())
	}
	truncated := false
	if len(body) > maxFetchBytes {
		truncated = true
		body = body[:maxFetchBytes]
	}
	sum := sha256HexBytes(body)
	rawDir := filepath.Join(sessionDir, "artifacts", "http")
	_ = os.MkdirAll(rawDir, 0o755)
	rawPath := filepath.Join(rawDir, sum+".bin")
	_ = os.WriteFile(rawPath, body, 0o644)
	artifactID := "http-" + sum[:16]
	if _, err := b.board.AddArtifact(blackboard.Artifact{
		ArtifactID: artifactID, ChallengeID: call.SessionID, Kind: "agent.http.raw",
		Path: rawPath, SHA256: sum, Bytes: int64(len(body)),
		Metadata: mustJSON(map[string]any{"url": resp.Request.URL.String(), "status": resp.StatusCode, "content_type": resp.Header.Get("Content-Type")}),
	}); err != nil {
		return fail("record raw artifact failed: " + err.Error())
	}

	contentType := resp.Header.Get("Content-Type")
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	var sb strings.Builder
	fmt.Fprintf(&sb, "final_url: %s\n", resp.Request.URL.String())
	fmt.Fprintf(&sb, "status: %d\n", resp.StatusCode)
	fmt.Fprintf(&sb, "content_type: %s\n", contentType)
	if len(chain) > 0 {
		fmt.Fprintf(&sb, "redirects: %s\n", strings.Join(chain, " -> "))
	} else {
		sb.WriteString("redirects: []\n")
	}
	fmt.Fprintf(&sb, "bytes: %d\n", len(body))
	fmt.Fprintf(&sb, "sha256: %s\n", sum)
	fmt.Fprintf(&sb, "truncated: %v\n", truncated)
	fmt.Fprintf(&sb, "duration_ms: %d\n", time.Since(start).Milliseconds())
	fmt.Fprintf(&sb, "raw_artifact: %s (path: %s)\n", artifactID, rawPath)
	if strings.HasPrefix(mediaType, "text/html") || strings.HasPrefix(mediaType, "application/xhtml") {
		title, text, links, forms := extractHTML(string(body))
		fmt.Fprintf(&sb, "title: %s\n", title)
		if len(links) > 0 {
			sb.WriteString("links:\n")
			for _, l := range links {
				sb.WriteString("  - " + l + "\n")
			}
		}
		if len(forms) > 0 {
			sb.WriteString("forms:\n")
			for _, f := range forms {
				sb.WriteString("  - " + f + "\n")
			}
		}
		fmt.Fprintf(&sb, "body_text:\n%s\n", truncateText(text, maxFetchTextChars))
	} else if strings.HasPrefix(mediaType, "text/") || strings.Contains(mediaType, "json") || strings.Contains(mediaType, "xml") || strings.Contains(mediaType, "javascript") {
		fmt.Fprintf(&sb, "body_text:\n%s\n", truncateText(string(body), maxFetchTextChars))
	} else {
		fmt.Fprintf(&sb, "body_text: (binary content, %d bytes; raw saved at %s)\n", len(body), rawPath)
	}
	return ToolOutcome{Output: truncateText(sb.String(), 36000), ExitCode: 0, Status: "completed"}, nil
}

// extractHTML returns the page title, de-noised visible text, absolute-ish links
// and form summaries. Script/style/noscript content is skipped.
func extractHTML(input string) (string, string, []string, []string) {
	doc, err := html.Parse(strings.NewReader(input))
	if err != nil {
		return "", input, nil, nil
	}
	var title string
	var text strings.Builder
	var links []string
	var forms []string
	seenLinks := map[string]bool{}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, inTitle bool) {
		if n.Type == html.ElementNode {
			name := strings.ToLower(n.Data)
			switch name {
			case "script", "style", "noscript", "svg", "template":
				return
			case "title":
				inTitle = true
			}
			if name == "a" {
				for _, attr := range n.Attr {
					if strings.EqualFold(attr.Key, "href") {
						href := strings.TrimSpace(attr.Val)
						if href != "" && !strings.HasPrefix(href, "javascript:") && !strings.HasPrefix(href, "#") && !seenLinks[href] && len(links) < 60 {
							seenLinks[href] = true
							links = append(links, href)
						}
					}
				}
			}
			if name == "form" && len(forms) < 20 {
				summary := "form"
				for _, attr := range n.Attr {
					if strings.EqualFold(attr.Key, "action") {
						summary += " action=" + attr.Val
					}
					if strings.EqualFold(attr.Key, "method") {
						summary += " method=" + attr.Val
					}
				}
				var fields []string
				var collect func(*html.Node)
				collect = func(x *html.Node) {
					if x.Type == html.ElementNode && len(fields) < 20 {
						tag := strings.ToLower(x.Data)
						if tag == "input" || tag == "textarea" || tag == "select" || tag == "button" {
							for _, attr := range x.Attr {
								if strings.EqualFold(attr.Key, "name") && attr.Val != "" {
									fields = append(fields, attr.Val)
								}
							}
						}
					}
					for c := x.FirstChild; c != nil; c = c.NextSibling {
						collect(c)
					}
				}
				collect(n)
				if len(fields) > 0 {
					summary += " fields=[" + strings.Join(fields, ",") + "]"
				}
				forms = append(forms, summary)
			}
		}
		if n.Type == html.TextNode {
			t := strings.TrimSpace(n.Data)
			if t != "" {
				if inTitle {
					title = strings.TrimSpace(title + " " + t)
				} else if text.Len() < maxFetchTextChars*2 {
					text.WriteString(t)
					text.WriteByte(' ')
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inTitle)
		}
	}
	walk(doc, false)
	return title, strings.TrimSpace(text.String()), links, forms
}
