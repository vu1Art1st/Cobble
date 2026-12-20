package agent

// Phase 6 browser CDP egress/capture tests.
//
// Pure-Go tests (bridge auth/loopback/policy, capture ingest/redaction/redirect/
// truncation/binary/isolation) run everywhere, including CI with no Node or
// Chromium. End-to-end CDP tests drive a real local Chromium against loopback
// fixtures only, and skip cleanly when the browser runtime is absent.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

// ---- shared helpers ----

func p6RuntimeReady(e *Engine) bool {
	if _, err := exec.LookPath("node"); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(e.cfg.RepoRoot, "frontend", "node_modules", "playwright-core", "package.json")); err != nil {
		return false
	}
	settings := e.broker.browserSettings()
	exe := strings.TrimSpace(settings.ExecutablePath)
	if exe == "" {
		exe = strings.TrimSpace(os.Getenv("COBBLE_BROWSER_EXECUTABLE"))
	}
	if exe != "" {
		info, err := os.Stat(exe)
		return err == nil && !info.IsDir()
	}
	for _, candidate := range []string{"/usr/bin/chromium", "/usr/bin/chromium-browser", "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return true
		}
	}
	cacheRoot := strings.TrimSpace(os.Getenv("PLAYWRIGHT_BROWSERS_PATH"))
	if cacheRoot == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cacheRoot = filepath.Join(home, ".cache", "ms-playwright")
		}
	}
	if cacheRoot != "" {
		if entries, err := os.ReadDir(cacheRoot); err == nil {
			for _, entry := range entries {
				if entry.IsDir() && (strings.HasPrefix(entry.Name(), "chromium-") || strings.HasPrefix(entry.Name(), "chromium_headless_shell-")) {
					return true
				}
			}
		}
	}
	return false
}

func p6RequireBrowser(t *testing.T, e *Engine) {
	t.Helper()
	if !p6RuntimeReady(e) {
		t.Skip("browser runtime (node/playwright-core/Chromium) unavailable in this environment")
	}
}

func p6SkipIfBrowserUnavailable(t *testing.T, out ToolOutcome) {
	t.Helper()
	if !out.IsError {
		return
	}
	low := strings.ToLower(out.Output)
	for _, needle := range []string{"playwright", "browser runtime unavailable", "browser unavailable", "executable doesn't exist", "executable not found"} {
		if strings.Contains(low, needle) {
			t.Skipf("browser runtime unavailable in this environment: %s", truncateText(out.Output, 240))
		}
	}
}

type p6Fixture struct {
	mu   sync.Mutex
	hits map[string]int
	last map[string]string
}

func (f *p6Fixture) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hits == nil {
		f.hits = map[string]int{}
	}
	if f.last == nil {
		f.last = map[string]string{}
	}
	p := r.URL.Path
	f.hits[p]++
	f.last[p] = r.Method + "|" + r.Header.Get("Authorization") + "|" + r.Header.Get("Cookie")
}

func (f *p6Fixture) hit(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

func (f *p6Fixture) hitsSnapshot() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]int, len(f.hits))
	for k, v := range f.hits {
		out[k] = v
	}
	return out
}

func p6FixtureServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *p6Fixture) {
	t.Helper()
	rec := &p6Fixture{hits: map[string]int{}, last: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func p6Root(sess blackboard.AgentSession) string {
	if sess.RootSessionID != "" {
		return sess.RootSessionID
	}
	return sess.ID
}

func p6SearchTraffic(e *Engine, sessionID, rootID string, limit int) ([]blackboard.AgentTrafficEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	entries, _, err := e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: sessionID, RootSessionID: rootID, Scope: "session", Limit: limit})
	return entries, err
}

func p6WaitTrafficEntries(t *testing.T, e *Engine, sess blackboard.AgentSession, what string, cond func([]blackboard.AgentTrafficEntry) bool) []blackboard.AgentTrafficEntry {
	t.Helper()
	rootID := p6Root(sess)
	deadline := time.Now().Add(12 * time.Second)
	var last []blackboard.AgentTrafficEntry
	for time.Now().Before(deadline) {
		entries, err := p6SearchTraffic(e, sess.ID, rootID, 100)
		if err == nil {
			last = entries
			if cond(entries) {
				return entries
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; entries=%+v", what, last)
	return nil
}

func p6FindTraffic(entries []blackboard.AgentTrafficEntry, pred func(blackboard.AgentTrafficEntry) bool) (blackboard.AgentTrafficEntry, bool) {
	for _, e := range entries {
		if pred(e) {
			return e, true
		}
	}
	return blackboard.AgentTrafficEntry{}, false
}

func p6MustFindTraffic(t *testing.T, entries []blackboard.AgentTrafficEntry, what string, pred func(blackboard.AgentTrafficEntry) bool) blackboard.AgentTrafficEntry {
	t.Helper()
	if e, ok := p6FindTraffic(entries, pred); ok {
		return e
	}
	t.Fatalf("traffic entry %s not found; entries=%+v", what, entries)
	return blackboard.AgentTrafficEntry{}
}

func p6BrowserDirect(t *testing.T, e *Engine, sessionID, action, rawURL string) ToolOutcome {
	t.Helper()
	in := map[string]any{"action": action}
	if rawURL != "" {
		in["url"] = rawURL
	}
	out, err := e.broker.executeBrowser(t.Context(), ToolCall{
		SessionID: sessionID, RunID: "run-test", TurnID: "turn-test",
		ToolUseID: newID("use"), ToolName: "browser", Input: json.RawMessage(mustJSON(in)),
	}, blackboard.AgentToolRun{})
	if err != nil {
		t.Fatalf("browser %s direct: %v", action, err)
	}
	return out
}

func p6WaitBrowserText(t *testing.T, e *Engine, sessionID, needle string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	last := ""
	for time.Now().Before(deadline) {
		out := p6BrowserDirect(t, e, sessionID, "text", "")
		if !out.IsError {
			last = out.Output
			if strings.Contains(out.Output, needle) {
				return out.Output
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for browser text %q; last=%s", needle, truncateText(last, 1500))
	return ""
}

func p6SessionStderr(e *Engine, sessionID string) string {
	bm := e.eco.browser
	bm.mu.Lock()
	s := bm.sessions[sessionID]
	bm.mu.Unlock()
	if s == nil || s.stderr == nil {
		return ""
	}
	return s.stderr.String()
}

func p6AssertNoSecretsInEvents(t *testing.T, e *Engine, sessionID string, secrets []string) {
	t.Helper()
	events, err := e.board.ListAgentEvents(sessionID, 0, 500)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	for _, ev := range events {
		for _, secret := range secrets {
			if strings.Contains(ev.PayloadJSON, secret) {
				t.Fatalf("secret %q leaked into event %s: %s", secret, ev.Type, truncateText(ev.PayloadJSON, 500))
			}
		}
	}
	audits, err := e.board.ListAgentAudit(sessionID, 500)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	for _, a := range audits {
		for _, secret := range secrets {
			if strings.Contains(a.PayloadJSON, secret) || strings.Contains(a.Subject, secret) {
				t.Fatalf("secret %q leaked into audit %s/%s: %s", secret, a.Action, a.Subject, truncateText(a.PayloadJSON, 500))
			}
		}
	}
}

func p6B64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

func p6RecordCapture(e *Engine, sessionID string, rec map[string]any) {
	e.broker.recordBrowserCapture(sessionID, sessionID, json.RawMessage(mustJSON(rec)))
}

// ---- pure Go: bridge security, loopback-only, policy, no public exposure ----

func p6BridgeRequest(t *testing.T, baseURL, method, token, body string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, baseURL+"/egress-check", reader)
	if err != nil {
		t.Fatalf("new bridge request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("bridge request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func TestPhase6BrowserBridgeLoopbackTokenPolicyAndExposure(t *testing.T) {
	e := phase3Engine(t, nil)
	bm := e.eco.browser
	br, err := bm.ensureBridge()
	if err != nil {
		t.Fatalf("ensure bridge: %v", err)
	}
	if !strings.HasPrefix(br.url, "http://127.0.0.1:") {
		t.Fatalf("bridge must bind loopback only: %q", br.url)
	}
	host, _, _ := net.SplitHostPort(strings.TrimPrefix(br.url, "http://"))
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		t.Fatalf("bridge host is not loopback: %q", host)
	}
	sess, err := e.CreateSessionWithRole("cdp bridge", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	network := e.broker.networkSettings()
	network.AllowPrivate = false
	network.AllowedHosts = []string{"127.0.0.1"}
	applySetting(t, e, "network", network)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen, traffic.MaxBodyBytes = true, "127.0.0.1:0", 4096
	applySetting(t, e, "traffic", traffic)

	token := strings.Repeat("a", 64)
	if err := br.register(token, sess.ID); err != nil {
		t.Fatalf("register token: %v", err)
	}
	post := func(tok, url string) (int, map[string]any) {
		return p6BridgeRequest(t, br.url, http.MethodPost, tok, mustJSON(map[string]any{"url": url}))
	}
	allowedOf := func(out map[string]any) bool {
		v, _ := out["allowed"].(bool)
		return v
	}
	reasonOf := func(out map[string]any) string {
		v, _ := out["reason"].(string)
		return v
	}

	// Missing / wrong tokens are rejected before any policy decision.
	if code, out := post("", "http://127.0.0.1:8080/x"); code != http.StatusUnauthorized || allowedOf(out) {
		t.Fatalf("missing token: code=%d body=%v", code, out)
	}
	if code, out := post(strings.Repeat("b", 64), "http://127.0.0.1:8080/x"); code != http.StatusUnauthorized || allowedOf(out) {
		t.Fatalf("wrong token: code=%d body=%v", code, out)
	}
	if code, out := post("short", "http://127.0.0.1:8080/x"); code != http.StatusUnauthorized || allowedOf(out) {
		t.Fatalf("short token: code=%d body=%v", code, out)
	}
	if code, out := p6BridgeRequest(t, br.url, http.MethodGet, token, ""); code != http.StatusNotFound || allowedOf(out) {
		t.Fatalf("GET must not be served: code=%d body=%v", code, out)
	}
	if code, _ := p6BridgeRequest(t, br.url, http.MethodPost, token, "{"); code != http.StatusBadRequest {
		t.Fatalf("malformed JSON should be 400, got %d", code)
	}

	// Non-loopback peers are rejected even with a valid token.
	nr := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/egress-check", strings.NewReader(mustJSON(map[string]any{"url": "http://127.0.0.1:8080/x"})))
	nr.RemoteAddr = "192.0.2.10:4567"
	nr.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	br.serveHTTP(rec, nr)
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), `"allowed":true`) {
		t.Fatalf("non-loopback peer must be refused: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// Unified EgressPolicy: allowed host, blocked loopback hostname, metadata
	// (always blocked), private address, bad scheme and URL credentials.
	if code, out := post(token, "http://127.0.0.1:8080/x"); code != http.StatusOK || !allowedOf(out) {
		t.Fatalf("allowed host: code=%d body=%v", code, out)
	}
	if code, out := post(token, "http://localhost:8080/x"); code != http.StatusOK || allowedOf(out) || !strings.Contains(reasonOf(out), "localhost") {
		t.Fatalf("localhost should be blocked: code=%d body=%v", code, out)
	}
	if code, out := post(token, "http://169.254.169.254/latest/meta-data/"); code != http.StatusOK || allowedOf(out) || !strings.Contains(strings.ToLower(reasonOf(out)), "metadata") {
		t.Fatalf("metadata IP should be blocked: code=%d body=%v", code, out)
	}
	if code, out := post(token, "http://metadata.google.internal/computeMetadata/v1/"); code != http.StatusOK || allowedOf(out) || !strings.Contains(strings.ToLower(reasonOf(out)), "metadata") {
		t.Fatalf("metadata host should be blocked: code=%d body=%v", code, out)
	}
	if code, out := post(token, "http://10.1.2.3/secret"); code != http.StatusOK || allowedOf(out) || !strings.Contains(strings.ToLower(reasonOf(out)), "blocked") {
		t.Fatalf("private IP should be blocked: code=%d body=%v", code, out)
	}
	if code, out := post(token, "file:///etc/passwd"); code != http.StatusOK || allowedOf(out) || !strings.Contains(strings.ToLower(reasonOf(out)), "scheme") {
		t.Fatalf("file scheme should be blocked: code=%d body=%v", code, out)
	}
	if code, out := post(token, "http://user:pass@127.0.0.1:8080/x"); code != http.StatusOK || allowedOf(out) || !strings.Contains(strings.ToLower(reasonOf(out)), "credentials") {
		t.Fatalf("URL credentials should be blocked: code=%d body=%v", code, out)
	}
	// Capture settings are reported from current traffic settings.
	if _, out := post(token, "http://127.0.0.1:8080/x"); out["capture"] == nil {
		t.Fatalf("capture settings missing: %v", out)
	} else if capm, ok := out["capture"].(map[string]any); !ok || capm["enabled"] != true || capm["max_body_bytes"] != float64(4096) {
		t.Fatalf("capture settings mismatch: %v", out["capture"])
	}

	// Explicit allow_private takes effect immediately (no browser restart).
	allowPrivateNetwork(t, e)
	if code, out := post(token, "http://localhost:8080/x"); code != http.StatusOK || !allowedOf(out) {
		t.Fatalf("allow_private should allow loopback hostname: code=%d body=%v", code, out)
	}
	if code, out := post(token, "http://169.254.169.254/latest/meta-data/"); code != http.StatusOK || allowedOf(out) || !strings.Contains(strings.ToLower(reasonOf(out)), "metadata") {
		t.Fatalf("metadata must stay blocked even with allow_private: code=%d body=%v", code, out)
	}

	// The bridge is not exposed on the public core API mux (and therefore not
	// reachable through the BFF /api/v1/agent proxy path either).
	apiSrv := httptest.NewServer(NewServer(e).Handler())
	defer apiSrv.Close()
	for _, p := range []string{"/internal/agent/browser/egress-check", "/api/v1/agent/browser/egress-check", "/api/v1/agent/internal/browser/egress-check"} {
		resp, err := http.Post(apiSrv.URL+p, "application/json", strings.NewReader(`{"url":"http://127.0.0.1/"}`))
		if err != nil {
			t.Fatalf("core API probe %s: %v", p, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("internal bridge path %s must not be exposed on core API: status=%d body=%s", p, resp.StatusCode, truncateText(string(body), 200))
		}
	}
	if settingsJSON := mustJSON(e.broker.settingValue("browser")); strings.Contains(settingsJSON, token) {
		t.Fatalf("bridge token leaked into browser settings: %s", settingsJSON)
	}

	// Closing a session revokes its token; closing the manager stops the listener.
	bm.closeSession(sess.ID)
	if code, out := post(token, "http://127.0.0.1:8080/x"); code != http.StatusUnauthorized || allowedOf(out) {
		t.Fatalf("token should be revoked after session close: code=%d body=%v", code, out)
	}
	oldURL := br.url
	bm.closeAll()
	req, _ := http.NewRequest(http.MethodPost, oldURL+"/egress-check", strings.NewReader(`{"url":"http://127.0.0.1/"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("bridge listener still reachable after closeAll: status=%d", resp.StatusCode)
	}
}

// ---- pure Go: CDP capture ingest, redaction, binary/large/error/redirect, isolation ----

func TestPhase6BrowserCaptureIngestRedactionBinaryTruncationAndIsolation(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen, traffic.MaxBodyBytes, traffic.Redact = true, "127.0.0.1:0", 4096, true
	applySetting(t, e, "traffic", traffic)
	sess1, err := e.CreateSessionWithRole("cdp capture 1", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	sess2, err := e.CreateSessionWithRole("cdp capture 2", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}

	// 1) Text POST with secrets in query, request headers, request body, response
	// headers (Set-Cookie) and response body: all redacted exactly like proxy traffic.
	p6RecordCapture(e, sess1.ID, map[string]any{
		"method": "POST",
		"url":    "http://127.0.0.1:8080/api/echo?token=topsecret&x=1",
		"status": 200,
		"req_headers": map[string]string{
			"Authorization": "Bearer topsecret-token",
			"Cookie":        "sid=clientcookie",
			"X-Api-Key":     "key123",
			"Content-Type":  "application/json",
		},
		"resp_headers": map[string]string{
			"Content-Type": "application/json",
			"Set-Cookie":   "session=respsecret; Path=/",
			"X-Trace":      "ok",
		},
		"req_body_b64":  p6B64([]byte(`{"password":"supersecret","hello":"world"}`)),
		"resp_body_b64": p6B64([]byte(`{"ok":true,"secret":"bravo"}`)),
		"req_bytes":     42,
		"resp_bytes":    28,
		"duration_ms":   12,
	})
	entries, err := p6SearchTraffic(e, sess1.ID, p6Root(sess1), 100)
	if err != nil {
		t.Fatalf("search traffic: %v", err)
	}
	entry := p6MustFindTraffic(t, entries, "/api/echo", func(e blackboard.AgentTrafficEntry) bool {
		return strings.Contains(e.URL, "/api/echo")
	})
	if entry.Method != "POST" || entry.Status != 200 || entry.Host != "127.0.0.1" || entry.Port != "8080" || entry.Scheme != "http" {
		t.Fatalf("capture metadata: %+v", entry)
	}
	if entry.SessionID != sess1.ID || entry.RootSessionID != sess1.ID {
		t.Fatalf("capture attribution: %+v", entry)
	}
	if !entry.Redacted || entry.DurationMS != 12 || entry.ContentType != "application/json" {
		t.Fatalf("capture redaction/duration/type: %+v", entry)
	}
	if strings.Contains(entry.URL, "topsecret") || !strings.Contains(entry.URL, "REDACTED") {
		t.Fatalf("query secret not redacted in URL: %s", entry.URL)
	}
	if strings.Contains(entry.Path, "topsecret") || !strings.Contains(entry.Path, "REDACTED") {
		t.Fatalf("query secret not redacted in path: %s", entry.Path)
	}
	for _, secret := range []string{"topsecret-token", "clientcookie", "key123"} {
		if strings.Contains(entry.ReqHeadersJSON, secret) {
			t.Fatalf("request secret %q leaked: %s", secret, entry.ReqHeadersJSON)
		}
	}
	if !strings.Contains(entry.ReqHeadersJSON, "[REDACTED]") {
		t.Fatalf("request headers not redacted: %s", entry.ReqHeadersJSON)
	}
	if strings.Contains(entry.RespHeadersJSON, "respsecret") || !strings.Contains(entry.RespHeadersJSON, "[REDACTED]") {
		t.Fatalf("response Set-Cookie not redacted: %s", entry.RespHeadersJSON)
	}
	full, ok, err := e.board.GetAgentTraffic(entry.ID)
	if err != nil || !ok {
		t.Fatalf("get traffic %d: ok=%v err=%v", entry.ID, ok, err)
	}
	if strings.Contains(full.ReqBodyText, "supersecret") || !strings.Contains(full.ReqBodyText, "hello") {
		t.Fatalf("request body redaction: %q", full.ReqBodyText)
	}
	if strings.Contains(full.RespBodyText, "bravo") || !strings.Contains(full.RespBodyText, `"ok":true`) {
		t.Fatalf("response body redaction: %q", full.RespBodyText)
	}
	if full.ReqBytes != 42 || full.RespBytes != 28 {
		t.Fatalf("body byte counts: req=%d resp=%d", full.ReqBytes, full.RespBytes)
	}
	if full.ReqBodySHA256 == "" || full.RespBodySHA256 == "" {
		t.Fatalf("body hashes missing: %+v", full)
	}

	// traffic_search/get/blob expose the capture without plaintext secrets.
	out := p3Execute(t, e, sess1.ID, "traffic_search", `{"host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "/api/echo") {
		t.Fatalf("traffic_search: %+v", out)
	}
	for _, secret := range []string{"topsecret", "supersecret", "bravo", "clientcookie", "respsecret"} {
		if strings.Contains(out.Output, secret) {
			t.Fatalf("secret %q leaked in traffic_search output: %s", secret, out.Output)
		}
	}
	out = p3Execute(t, e, sess1.ID, "traffic_search", `{"query":"hello","host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "/api/echo") {
		t.Fatalf("traffic_search body keyword: %+v", out)
	}
	out = p3Execute(t, e, sess1.ID, "traffic_search", `{"query":"supersecret"}`)
	if !strings.Contains(out.Output, "total: 0") {
		t.Fatalf("redacted request secret should not be searchable: %s", out.Output)
	}
	out = p3Execute(t, e, sess1.ID, "traffic_get", mustJSON(map[string]any{"id": entry.ID}))
	if out.IsError || !strings.Contains(out.Output, "status: 200") || !strings.Contains(out.Output, "@blob sha256=") || !strings.Contains(out.Output, "[REDACTED]") {
		t.Fatalf("traffic_get: %+v", out)
	}
	for _, secret := range []string{"topsecret", "supersecret", "bravo", "clientcookie", "respsecret"} {
		if strings.Contains(out.Output, secret) {
			t.Fatalf("secret %q leaked in traffic_get output", secret)
		}
	}
	out = p3Execute(t, e, sess1.ID, "traffic_blob", mustJSON(map[string]any{"sha256": full.RespBodySHA256, "offset": 0, "length": 4096}))
	if out.IsError || !strings.Contains(out.Output, "encoding: text") || strings.Contains(out.Output, "bravo") {
		t.Fatalf("traffic_blob redacted body: %+v", out)
	}

	// 2) Binary body: stored verbatim as blob, never rendered as raw text preview.
	binBody := make([]byte, 1024)
	for i := range binBody {
		binBody[i] = byte(i % 256)
	}
	p6RecordCapture(e, sess1.ID, map[string]any{
		"method":        "GET",
		"url":           "http://127.0.0.1:8080/bin",
		"status":        200,
		"resp_headers":  map[string]string{"Content-Type": "application/octet-stream"},
		"resp_body_b64": p6B64(binBody),
		"resp_bytes":    len(binBody),
	})
	entries, _ = p6SearchTraffic(e, sess1.ID, p6Root(sess1), 100)
	binEntry := p6MustFindTraffic(t, entries, "/bin", func(e blackboard.AgentTrafficEntry) bool { return e.Path == "/bin" })
	if binEntry.RespBytes != int64(len(binBody)) {
		t.Fatalf("binary resp bytes: %+v", binEntry)
	}
	if binEntry.RespBodyText != "" {
		t.Fatalf("binary body must not be decoded into text: %q", binEntry.RespBodyText)
	}
	if binEntry.RespPreview != fmt.Sprintf("[binary response body: %d bytes]", len(binBody)) {
		t.Fatalf("binary preview not safe: %q", binEntry.RespPreview)
	}
	fullBin, ok, _ := e.board.GetAgentTraffic(binEntry.ID)
	if !ok || fullBin.RespBodySHA256 == "" {
		t.Fatalf("binary entry missing body hash: %+v", fullBin)
	}
	blob, found, truncated, err := e.board.GetAgentTrafficBlob(fullBin.RespBodySHA256)
	if err != nil || !found || truncated || !bytes.Equal(blob, binBody) {
		t.Fatalf("binary blob mismatch: found=%v truncated=%v err=%v len=%d", found, truncated, err, len(blob))
	}
	out = p3Execute(t, e, sess1.ID, "traffic_blob", mustJSON(map[string]any{"sha256": fullBin.RespBodySHA256, "offset": 0, "length": 8192}))
	if out.IsError || !strings.Contains(out.Output, "encoding: base64") {
		t.Fatalf("traffic_blob binary: %+v", out)
	}
	if i := strings.Index(out.Output, "content:\n"); i < 0 {
		t.Fatalf("traffic_blob binary output missing content: %s", truncateText(out.Output, 300))
	} else {
		encoded := strings.TrimSpace(strings.SplitN(out.Output[i+len("content:\n"):], "\n", 2)[0])
		decoded, derr := base64.StdEncoding.DecodeString(encoded)
		if derr != nil || !bytes.Equal(decoded, binBody) {
			t.Fatalf("traffic_blob binary decode mismatch: err=%v len=%d", derr, len(decoded))
		}
	}

	// 3) Large response: full size recorded, blob truncated to max_body_bytes and flagged.
	bigBody := strings.Repeat("A", 3*4096)
	p6RecordCapture(e, sess1.ID, map[string]any{
		"method":        "GET",
		"url":           "http://127.0.0.1:8080/big",
		"status":        200,
		"resp_headers":  map[string]string{"Content-Type": "text/plain"},
		"resp_body_b64": p6B64([]byte(bigBody)),
		"resp_bytes":    len(bigBody),
	})
	entries, _ = p6SearchTraffic(e, sess1.ID, p6Root(sess1), 100)
	bigEntry := p6MustFindTraffic(t, entries, "/big", func(e blackboard.AgentTrafficEntry) bool { return e.Path == "/big" })
	if bigEntry.RespBytes != int64(len(bigBody)) {
		t.Fatalf("large body real size not preserved: %+v", bigEntry)
	}
	fullBig, ok, _ := e.board.GetAgentTraffic(bigEntry.ID)
	if !ok || fullBig.RespBodySHA256 == "" {
		t.Fatalf("large entry missing body: %+v", fullBig)
	}
	bigBlob, found, truncated, err := e.board.GetAgentTrafficBlob(fullBig.RespBodySHA256)
	if err != nil || !found || !truncated || len(bigBlob) != 4096 {
		t.Fatalf("large blob truncation: found=%v truncated=%v len=%d err=%v", found, truncated, len(bigBlob), err)
	}
	if !strings.HasPrefix(fullBig.RespPreview, "AAAA") || len(fullBig.RespBodyText) > trafficBodyTextLimit+len("…[truncated]") {
		t.Fatalf("large text previews not bounded: previewLen=%d bodyLen=%d", len(fullBig.RespPreview), len(fullBig.RespBodyText))
	}
	out = p3Execute(t, e, sess1.ID, "traffic_blob", mustJSON(map[string]any{"sha256": fullBig.RespBodySHA256, "offset": 0, "length": 8192}))
	if out.IsError || !strings.Contains(out.Output, "stored_truncated: true") || !strings.Contains(out.Output, "total_bytes: 4096") {
		t.Fatalf("traffic_blob truncation flag: %+v", out)
	}

	// 4) Blocked request: core forces 403, drops headers/bodies, records reason.
	p6RecordCapture(e, sess1.ID, map[string]any{
		"method":        "GET",
		"url":           "http://169.254.169.254/latest/meta-data/",
		"status":        200,
		"blocked":       true,
		"error":         "blocked metadata host/address 169.254.169.254",
		"req_headers":   map[string]string{"Authorization": "Bearer should-not-be-stored"},
		"resp_body_b64": p6B64([]byte("should-not-be-stored")),
	})
	entries, _ = p6SearchTraffic(e, sess1.ID, p6Root(sess1), 100)
	blockedEntry := p6MustFindTraffic(t, entries, "blocked metadata", func(e blackboard.AgentTrafficEntry) bool {
		return e.Host == "169.254.169.254" && e.Status == 403
	})
	if blockedEntry.Method != "GET" || blockedEntry.URL != "http://169.254.169.254/latest/meta-data/" || blockedEntry.Port != "80" {
		t.Fatalf("blocked entry metadata: %+v", blockedEntry)
	}
	if !strings.Contains(blockedEntry.Error, "blocked by Cobble network policy") || !strings.Contains(strings.ToLower(blockedEntry.Error), "metadata") {
		t.Fatalf("blocked entry reason: %+v", blockedEntry)
	}
	if blockedEntry.ReqHeadersJSON != "{}" || blockedEntry.RespHeadersJSON != "{}" || blockedEntry.ContentType != "text/plain" || !blockedEntry.Redacted {
		t.Fatalf("blocked entry must not store headers/body: %+v", blockedEntry)
	}
	if blockedEntry.ReqBytes != 0 || blockedEntry.RespBytes != 0 || blockedEntry.ReqBodySHA256 != "" || blockedEntry.RespBodySHA256 != "" {
		t.Fatalf("blocked entry must not store bodies: %+v", blockedEntry)
	}
	out = p3Execute(t, e, sess1.ID, "traffic_search", `{"host":"169.254.169.254"}`)
	if out.IsError || !strings.Contains(out.Output, "total: 1") || !strings.Contains(out.Output, "metadata") {
		t.Fatalf("traffic_search blocked: %+v", out)
	}
	out = p3Execute(t, e, sess1.ID, "traffic_get", mustJSON(map[string]any{"id": blockedEntry.ID}))
	if out.IsError || !strings.Contains(out.Output, "status: 403") || !strings.Contains(out.Output, "error: blocked by Cobble network policy") || strings.Contains(out.Output, "should-not-be-stored") {
		t.Fatalf("traffic_get blocked: %+v", out)
	}

	// 5) Transport error: status 0 + error text recorded and searchable.
	p6RecordCapture(e, sess1.ID, map[string]any{
		"method": "GET",
		"url":    "http://127.0.0.1:1/fail",
		"status": 0,
		"error":  "net::ERR_CONNECTION_REFUSED",
	})
	entries, _ = p6SearchTraffic(e, sess1.ID, p6Root(sess1), 100)
	failEntry := p6MustFindTraffic(t, entries, "/fail", func(e blackboard.AgentTrafficEntry) bool { return e.Path == "/fail" })
	if failEntry.Status != 0 || !strings.Contains(failEntry.Error, "ERR_CONNECTION_REFUSED") || failEntry.Port != "1" {
		t.Fatalf("transport error entry: %+v", failEntry)
	}
	out = p3Execute(t, e, sess1.ID, "traffic_search", `{"host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "ERR_CONNECTION_REFUSED") {
		t.Fatalf("traffic_search transport error: %+v", out)
	}

	// 6) Session isolation matches existing traffic semantics.
	out = p3Execute(t, e, sess2.ID, "traffic_search", `{"host":"127.0.0.1"}`)
	if !strings.Contains(out.Output, "total: 0") {
		t.Fatalf("session isolation failed: %s", out.Output)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_get", mustJSON(map[string]any{"id": entry.ID}))
	if out.Status != "denied" {
		t.Fatalf("cross-session traffic_get should be denied: %+v", out)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_blob", mustJSON(map[string]any{"sha256": full.RespBodySHA256}))
	if out.Status != "denied" {
		t.Fatalf("cross-session traffic_blob should be denied: %+v", out)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_search", `{"scope":"global","host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "total:") || strings.Contains(out.Output, "total: 0") {
		t.Fatalf("explicit global scope should see browser captures: %s", out.Output)
	}

	// 7) traffic.enabled=false stops capture writes (policy enforcement is separate).
	beforeStats, _ := e.board.AgentTrafficStats()
	traffic.Enabled = false
	applySetting(t, e, "traffic", traffic)
	p6RecordCapture(e, sess1.ID, map[string]any{"method": "GET", "url": "http://127.0.0.1:8080/not-recorded", "status": 200})
	afterStats, _ := e.board.AgentTrafficStats()
	if afterStats.Entries != beforeStats.Entries {
		t.Fatalf("traffic disabled but browser capture stored: %d -> %d", beforeStats.Entries, afterStats.Entries)
	}
}
