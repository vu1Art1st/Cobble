package agent

// WebSearch and governed browser tools (phase 3, ADR-0036). WebSearch uses an
// operator-configured HTTP backend (never fabricates results). The browser tool
// drives a real Chromium through scripts/agent_browser.mjs + playwright-core;
// if the runtime is missing it reports a clear error.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"cobble/internal/blackboard"
)

// ---- browser ----

type browserManager struct {
	engine   *Engine
	mu       sync.Mutex
	sessions map[string]*browserSession
	bridge   *browserBridge
}

type browserSession struct {
	sessionID   string
	rootID      string
	engine      *Engine
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	writeMu     sync.Mutex
	mu          sync.Mutex
	pending     map[int64]chan browserReply
	nextID      int64
	closed      bool
	fatalErr    string
	stderr      *limitedBuffer
	bridgeToken string
}

type browserReply struct {
	ID     int64           `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
	Event  string          `json:"event,omitempty"`
	// Capture carries one CDP traffic event (event="traffic") emitted by the
	// helper; it is written to the traffic store by the core, not by the helper.
	Capture json.RawMessage `json:"capture,omitempty"`
}

const browserBridgeTokenBytes = 32

// browserBridge is a private, loopback-only helper->core policy check endpoint.
// It is owned by the browser manager (not the public API mux or the BFF proxy),
// requires a random per-session bearer token passed to the helper via env, and
// is read-only: it answers allow/block by running the unified EgressPolicy
// (including DNS resolution) and reports current capture settings. The helper
// still fails closed if the bridge is unreachable or rejects its token.
type browserBridge struct {
	engine *Engine
	ln     net.Listener
	srv    *http.Server
	url    string

	mu     sync.Mutex
	tokens map[string]string // bearer token -> agent session id
}

func newBrowserBridge(e *Engine) (*browserBridge, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	br := &browserBridge{engine: e, ln: ln, url: "http://" + ln.Addr().String(), tokens: map[string]string{}}
	br.srv = &http.Server{Handler: http.HandlerFunc(br.serveHTTP), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = br.srv.Serve(ln) }()
	return br, nil
}

func (br *browserBridge) close() {
	if br == nil {
		return
	}
	if br.srv != nil {
		_ = br.srv.Close()
	}
	if br.ln != nil {
		_ = br.ln.Close()
	}
	br.mu.Lock()
	br.tokens = map[string]string{}
	br.mu.Unlock()
}

func (br *browserBridge) register(token, sessionID string) error {
	if token == "" || sessionID == "" {
		return fmt.Errorf("invalid browser bridge token registration")
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	br.tokens[token] = sessionID
	return nil
}

func (br *browserBridge) unregisterSession(sessionID string) {
	if br == nil {
		return
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	for token, sid := range br.tokens {
		if sid == sessionID {
			delete(br.tokens, token)
		}
	}
}

func (br *browserBridge) lookupToken(token string) (string, bool) {
	if len(token) != browserBridgeTokenBytes*2 {
		return "", false
	}
	br.mu.Lock()
	defer br.mu.Unlock()
	var found string
	matched := false
	for candidate, sid := range br.tokens {
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(token)) == 1 {
			found, matched = sid, true
		}
	}
	return found, matched
}

func newBridgeToken() (string, error) {
	buf := make([]byte, browserBridgeTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func bridgeRemoteIsLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func bearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > len("bearer ") && strings.EqualFold(auth[:7], "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// serveHTTP implements POST /egress-check. Non-loopback peers, missing/unknown
// tokens, wrong methods/paths and malformed bodies are rejected without running
// a policy check; the response never contains credentials or captured data.
func (br *browserBridge) serveHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !bridgeRemoteIsLoopback(r.RemoteAddr) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "loopback only"})
		return
	}
	if r.URL.Path != "/egress-check" || r.Method != http.MethodPost {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	if _, ok := br.lookupToken(bearerToken(r)); !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var in struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	policy := br.engine.broker.egressPolicy()
	resp := map[string]any{"allowed": false}
	if err := policy.checkBrowserURL(ctx, in.URL); err != nil {
		resp["reason"] = err.Error()
	} else {
		resp["allowed"] = true
	}
	ts := br.engine.broker.trafficSettings()
	maxBody := ts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 262144
	}
	if maxBody > browserCaptureMaxBody {
		maxBody = browserCaptureMaxBody
	}
	resp["capture"] = map[string]any{"enabled": ts.Enabled, "max_body_bytes": maxBody}
	writeJSON(w, http.StatusOK, resp)
}

func newBrowserManager(e *Engine) *browserManager {
	return &browserManager{engine: e, sessions: map[string]*browserSession{}}
}

func (bm *browserManager) closeSession(sessionID string) {
	bm.mu.Lock()
	s := bm.sessions[sessionID]
	delete(bm.sessions, sessionID)
	br := bm.bridge
	bm.mu.Unlock()
	if br != nil {
		br.unregisterSession(sessionID)
	}
	if s != nil {
		s.kill()
	}
}

func (bm *browserManager) closeAll() {
	bm.mu.Lock()
	sessions := bm.sessions
	bm.sessions = map[string]*browserSession{}
	br := bm.bridge
	bm.bridge = nil
	bm.mu.Unlock()
	for _, s := range sessions {
		s.kill()
	}
	if br != nil {
		br.close()
	}
}

func (bm *browserManager) ensureBridgeLocked() (*browserBridge, error) {
	if bm.bridge != nil {
		return bm.bridge, nil
	}
	br, err := newBrowserBridge(bm.engine)
	if err != nil {
		return nil, err
	}
	bm.bridge = br
	return br, nil
}

// ensureBridge starts (lazily) the private loopback bridge. It is also used by
// tests to exercise bridge authentication without launching a browser.
func (bm *browserManager) ensureBridge() (*browserBridge, error) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.ensureBridgeLocked()
}

func (s *browserSession) kill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	_ = s.stdin.Close()
	if s.cmd != nil && s.cmd.Process != nil {
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
		_ = s.cmd.Process.Kill()
		_ = s.cmd.Wait()
	}
	for id, ch := range s.pending {
		select {
		case ch <- browserReply{ID: id, Error: "browser session closed"}:
		default:
		}
		delete(s.pending, id)
	}
}

func (bm *browserManager) ensure(sessionID string) (*browserSession, error) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if s, ok := bm.sessions[sessionID]; ok {
		if !s.isClosed() {
			return s, nil
		}
		// Drop the stale helper and its bridge token before starting a new one.
		delete(bm.sessions, sessionID)
		if bm.bridge != nil {
			bm.bridge.unregisterSession(sessionID)
		}
	}
	settings := bm.engine.broker.browserSettings()
	if !settings.Enabled {
		return nil, fmt.Errorf("browser tools are disabled in System Settings")
	}
	script := settings.ScriptPath
	if !filepath.IsAbs(script) {
		script = filepath.Join(bm.engine.cfg.RepoRoot, script)
	}
	if info, err := os.Stat(script); err != nil || info.IsDir() {
		return nil, fmt.Errorf("browser helper script not found: %s", script)
	}
	node := strings.TrimSpace(settings.NodePath)
	if node == "" {
		node = "node"
	}
	if _, err := exec.LookPath(node); err != nil {
		return nil, fmt.Errorf("node runtime not found (%q): install Node.js or configure browser.node_path", node)
	}
	sessionDir := bm.engine.broker.sessionDir(sessionID)
	workspace := filepath.Join(sessionDir, "workspace")
	home := filepath.Join(sessionDir, "home")
	_ = os.MkdirAll(workspace, 0o755)
	_ = os.MkdirAll(home, 0o755)
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"LANG=" + envOr("LANG", "C.UTF-8"),
		"COBBLE_ROOT=" + bm.engine.cfg.RepoRoot,
		"COBBLE_PLAYWRIGHT_PATH=" + envOr("COBBLE_PLAYWRIGHT_PATH", filepath.Join(bm.engine.cfg.RepoRoot, "frontend", "node_modules")),
		"COBBLE_BROWSER_HEADLESS=" + boolDigit(settings.Headless),
		"COBBLE_BROWSER_IGNORE_HTTPS=" + boolDigit(settings.IgnoreHTTPSErrors),
	}
	executable := strings.TrimSpace(settings.ExecutablePath)
	if executable == "" {
		executable = strings.TrimSpace(os.Getenv("COBBLE_BROWSER_EXECUTABLE"))
	}
	if executable == "" {
		for _, candidate := range []string{"/usr/bin/chromium", "/usr/bin/chromium-browser", "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable"} {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				executable = candidate
				break
			}
		}
	}
	if executable != "" {
		if _, err := os.Stat(executable); err != nil {
			return nil, fmt.Errorf("configured Chromium executable not found: %s", executable)
		}
		env = append(env, "COBBLE_BROWSER_EXECUTABLE="+executable)
	}
	if pw := strings.TrimSpace(os.Getenv("PLAYWRIGHT_BROWSERS_PATH")); pw != "" {
		env = append(env, "PLAYWRIGHT_BROWSERS_PATH="+pw)
	} else if userHome, err := os.UserHomeDir(); err == nil {
		def := filepath.Join(userHome, ".cache", "ms-playwright")
		if info, err := os.Stat(def); err == nil && info.IsDir() {
			env = append(env, "PLAYWRIGHT_BROWSERS_PATH="+def)
		}
	}
	if proxyURL, ca := bm.engine.broker.effectiveProxyCA(sessionID); proxyURL != "" {
		env = append(env, "COBBLE_BROWSER_PROXY_URL="+proxyURL)
		if ca != "" {
			env = append(env, "NODE_EXTRA_CA_CERTS="+ca)
		}
	}
	br, err := bm.ensureBridgeLocked()
	if err != nil {
		return nil, fmt.Errorf("browser egress bridge unavailable: %w", err)
	}
	token, err := newBridgeToken()
	if err != nil {
		return nil, fmt.Errorf("browser bridge token generation failed: %w", err)
	}
	if err := br.register(token, sessionID); err != nil {
		return nil, err
	}
	// Pass the effective egress policy, capture limits and the per-session bridge
	// token to the helper. The bridge itself resolves current policy/settings on
	// every check, so mid-session changes take effect without restarting Chromium.
	policy := bm.engine.broker.egressPolicy()
	traffic := bm.engine.broker.trafficSettings()
	allowedHosts := policy.AllowedHosts
	if allowedHosts == nil {
		allowedHosts = []string{}
	}
	captureMaxBody := traffic.MaxBodyBytes
	if captureMaxBody <= 0 {
		captureMaxBody = 262144
	}
	if captureMaxBody > browserCaptureMaxBody {
		captureMaxBody = browserCaptureMaxBody
	}
	env = append(env,
		"COBBLE_BROWSER_BRIDGE_URL="+br.url,
		"COBBLE_BROWSER_BRIDGE_TOKEN="+token,
		"COBBLE_BROWSER_ALLOW_PRIVATE="+boolDigit(policy.AllowPrivate || policy.AllowLocalFetch),
		"COBBLE_BROWSER_ALLOWED_HOSTS="+mustJSON(allowedHosts),
		"COBBLE_BROWSER_CAPTURE_ENABLED="+boolDigit(traffic.Enabled),
		"COBBLE_BROWSER_CAPTURE_MAX_BODY="+fmt.Sprint(captureMaxBody),
	)
	cmd := exec.Command(node, script)
	cmd.Dir = workspace
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := &limitedBuffer{limit: 16 * 1024}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		br.unregisterSession(sessionID)
		return nil, fmt.Errorf("cannot start browser helper: %w", err)
	}
	rootID := sessionID
	if bm.engine.board != nil {
		if sess, ok, err := bm.engine.board.GetAgentSession(sessionID); err == nil && ok && sess.RootSessionID != "" {
			rootID = sess.RootSessionID
		}
	}
	s := &browserSession{sessionID: sessionID, rootID: rootID, engine: bm.engine, cmd: cmd, stdin: stdin, pending: map[int64]chan browserReply{}, stderr: stderr, bridgeToken: token}
	go s.readLoop(stdout)
	bm.sessions[sessionID] = s
	return s, nil
}

func boolDigit(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func (s *browserSession) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *browserSession) readLoop(stdout io.Reader) {
	sc := bufio.NewScanner(stdout)
	// A capture event carries at most two bounded base64 bodies (hard cap 2 MiB
	// each) plus bounded headers; 16 MiB keeps one line comfortably in range.
	sc.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var reply browserReply
		if err := json.Unmarshal([]byte(line), &reply); err != nil {
			continue
		}
		if reply.Event == "traffic" {
			// CDP capture events are streamed on stdout while actions are in
			// flight. The core is the only writer and attributes them to this
			// browser session's session/root id (never helper-supplied ids).
			if s.engine != nil {
				s.engine.broker.recordBrowserCapture(s.sessionID, s.rootID, reply.Capture)
			}
			continue
		}
		s.mu.Lock()
		if reply.ID == 0 && !reply.OK {
			// Fatal startup error (e.g. playwright missing).
			s.fatalErr = reply.Error
			for id, ch := range s.pending {
				select {
				case ch <- browserReply{ID: id, Error: reply.Error}:
				default:
				}
				delete(s.pending, id)
			}
			s.mu.Unlock()
			continue
		}
		ch := s.pending[reply.ID]
		delete(s.pending, reply.ID)
		s.mu.Unlock()
		if ch != nil {
			select {
			case ch <- reply:
			default:
			}
		}
	}
	s.mu.Lock()
	errMsg := "browser helper exited"
	if s.fatalErr != "" {
		errMsg = s.fatalErr
	} else if tail := strings.TrimSpace(s.stderr.String()); tail != "" {
		errMsg += ": " + truncateText(tail, 500)
	}
	s.closed = true
	for id, ch := range s.pending {
		select {
		case ch <- browserReply{ID: id, Error: errMsg}:
		default:
		}
		delete(s.pending, id)
	}
	s.mu.Unlock()
}

func (s *browserSession) action(ctx context.Context, payload map[string]any, timeout time.Duration) (json.RawMessage, error) {
	s.mu.Lock()
	if s.closed {
		err := s.fatalErr
		s.mu.Unlock()
		if err == "" {
			err = "browser session closed"
		}
		return nil, fmt.Errorf("%s", err)
	}
	s.nextID++
	id := s.nextID
	ch := make(chan browserReply, 1)
	s.pending[id] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()
	payload["id"] = id
	data, _ := json.Marshal(payload)
	s.writeMu.Lock()
	_, werr := s.stdin.Write(append(data, '\n'))
	s.writeMu.Unlock()
	if werr != nil {
		return nil, fmt.Errorf("browser helper write failed: %w", werr)
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case reply := <-ch:
		if !reply.OK {
			return nil, fmt.Errorf("%s", reply.Error)
		}
		return reply.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, fmt.Errorf("browser action timed out after %s", timeout)
	}
}

func (b *ToolBroker) executeBrowser(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	if b.engine == nil || b.engine.eco == nil || b.engine.eco.browser == nil {
		return fail("browser manager is not configured")
	}
	var in struct {
		Action   string `json:"action"`
		URL      string `json:"url"`
		Selector string `json:"selector"`
		Text     string `json:"text"`
		Key      string `json:"key"`
		JS       string `json:"js"`
		WaitMS   int    `json:"wait_ms"`
		FullPage bool   `json:"full_page"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return fail("invalid browser input: " + err.Error())
	}
	in.Action = strings.ToLower(strings.TrimSpace(in.Action))
	switch in.Action {
	case "open", "navigate", "snapshot", "text", "html", "click", "type", "press", "eval", "screenshot", "close":
	default:
		return fail("unsupported browser action: " + in.Action)
	}
	if in.Action == "open" || in.Action == "navigate" {
		u, err := url.Parse(strings.TrimSpace(in.URL))
		if err != nil {
			return fail("invalid URL: " + err.Error())
		}
		if err := b.egressPolicy().CheckURL(u); err != nil {
			return ToolOutcome{Output: "blocked by Cobble network policy: " + err.Error(), IsError: true, ExitCode: -1, Status: "denied"}, nil
		}
	}
	settings := b.browserSettings()
	bm := b.engine.eco.browser
	sess, err := bm.ensure(call.SessionID)
	if err != nil {
		return fail("browser unavailable: " + err.Error())
	}
	sessionDir := b.sessionDir(call.SessionID)
	workspace := filepath.Join(sessionDir, "workspace")
	payload := map[string]any{
		"action": in.Action, "url": in.URL, "selector": in.Selector, "text": in.Text, "key": in.Key,
		"js": in.JS, "wait_ms": in.WaitMS, "full_page": in.FullPage,
		"timeout_ms": settings.TimeoutSeconds * 1000,
	}
	// Refresh the helper's egress/capture configuration per action (env carries
	// the initial values; the bridge response carries the authoritative current
	// policy and capture settings for every intercepted request).
	policy := b.egressPolicy()
	allowedHosts := policy.AllowedHosts
	if allowedHosts == nil {
		allowedHosts = []string{}
	}
	traffic := b.trafficSettings()
	captureMaxBody := traffic.MaxBodyBytes
	if captureMaxBody <= 0 {
		captureMaxBody = 262144
	}
	if captureMaxBody > browserCaptureMaxBody {
		captureMaxBody = browserCaptureMaxBody
	}
	payload["egress"] = map[string]any{
		"allow_private": policy.AllowPrivate || policy.AllowLocalFetch,
		"allowed_hosts": allowedHosts,
	}
	payload["capture"] = map[string]any{
		"enabled":        traffic.Enabled,
		"max_body_bytes": captureMaxBody,
	}
	screenshotRel := ""
	if in.Action == "screenshot" {
		dir := filepath.Join(workspace, "browser")
		_ = os.MkdirAll(dir, 0o755)
		name := "shot-" + newID("b") + ".png"
		payload["screenshot_path"] = filepath.Join(dir, name)
		screenshotRel = filepath.ToSlash(filepath.Join("workspace", "browser", name))
	}
	timeout := time.Duration(settings.TimeoutSeconds+15) * time.Second
	result, err := sess.action(ctx, payload, timeout)
	if err != nil {
		if ctx.Err() != nil {
			return ToolOutcome{Output: "cancelled: " + ctx.Err().Error(), IsError: true, ExitCode: -1, Status: "cancelled"}, nil
		}
		if in.Action == "close" && strings.Contains(err.Error(), "closed") {
			return ToolOutcome{Output: "browser session closed", Status: "completed"}, nil
		}
		if strings.Contains(err.Error(), "blocked by Cobble network policy:") {
			return ToolOutcome{Output: err.Error(), IsError: true, ExitCode: -1, Status: "denied"}, nil
		}
		return fail("browser action failed: " + err.Error())
	}
	var parsed map[string]any
	_ = json.Unmarshal(result, &parsed)
	if in.Action == "close" {
		bm.closeSession(call.SessionID)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "browser action: %s\n", in.Action)
	if in.Action == "screenshot" {
		abs := payload["screenshot_path"].(string)
		if data, err := os.ReadFile(abs); err == nil {
			sum := sha256.Sum256(data)
			sha := hex.EncodeToString(sum[:])
			artifactID := "shot-" + sha[:16]
			_, _ = b.board.AddArtifact(blackboard.Artifact{
				ArtifactID: artifactID, ChallengeID: call.SessionID, Kind: "agent.browser.screenshot",
				Path: abs, SHA256: sha, Bytes: int64(len(data)),
				Metadata: mustJSON(map[string]any{"action": "screenshot", "url": parsed["url"]}),
			})
			fmt.Fprintf(&sb, "screenshot: %s\nartifact: %s\nbytes: %d\nsha256: %s\n", screenshotRel, artifactID, len(data), sha)
		}
	}
	if len(parsed) > 0 {
		data, _ := json.MarshalIndent(parsed, "", "  ")
		fmt.Fprintf(&sb, "result:\n%s\n", truncateText(string(data), 60000))
	}
	b.event(call, "browser.action", map[string]any{
		"action": in.Action, "url": parsed["url"], "title": parsed["title"], "screenshot": screenshotRel,
	})
	_ = b.board.AppendAgentAudit(call.SessionID, "browser", "browser.action", in.Action, mustJSON(map[string]any{
		"url": parsed["url"], "screenshot": screenshotRel, "session_id": call.SessionID,
	}))
	return ToolOutcome{Output: truncateText(sb.String(), 100000), Status: "completed"}, nil
}

// ---- web_search ----

func (b *ToolBroker) executeWebSearch(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	settings := b.webSearchSettings()
	if settings.Backend == "" || settings.Backend == "off" {
		return fail("web_search is not configured; set the WebSearch backend/endpoint in System Settings (agent settings) or enable a policy rule that permits another search path")
	}
	var in struct {
		Query      string `json:"query"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return fail("invalid web_search input: " + err.Error())
	}
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return fail("query is required")
	}
	maxResults := settings.MaxResults
	if in.MaxResults > 0 && in.MaxResults < maxResults {
		maxResults = in.MaxResults
	}
	if maxResults <= 0 {
		maxResults = 5
	}
	var req *http.Request
	var err error
	timeout := time.Duration(settings.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	switch settings.Method {
	case "GET", "":
		u, perr := url.Parse(settings.Endpoint)
		if perr != nil {
			return fail("invalid web_search endpoint: " + perr.Error())
		}
		q := u.Query()
		q.Set("q", query)
		q.Set("query", query)
		q.Set("max_results", fmt.Sprint(maxResults))
		u.RawQuery = q.Encode()
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	default:
		body, _ := json.Marshal(map[string]any{"query": query, "max_results": maxResults})
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, settings.Endpoint, bytes.NewReader(body))
		if req != nil {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	if err != nil {
		return fail("search request error: " + err.Error())
	}
	req.Header.Set("Accept", "application/json")
	if settings.APIKeySecret != "" {
		key, kerr := b.resolveToolSecret(settings.APIKeySecret)
		if kerr != nil {
			return fail("web_search API key error: " + kerr.Error())
		}
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	hkeys := make([]string, 0, len(settings.Headers))
	for k := range settings.Headers {
		hkeys = append(hkeys, k)
	}
	sort.Strings(hkeys)
	for _, k := range hkeys {
		val, rerr := b.resolveToolSecret(settings.Headers[k])
		if rerr != nil {
			return fail("web_search header " + k + " error: " + rerr.Error())
		}
		if strings.ContainsAny(val, "\r\n") {
			return fail("web_search header " + k + " contains CR/LF")
		}
		req.Header.Set(k, val)
	}
	client, err := b.governedHTTPClient(call.SessionID, timeout, "")
	if err != nil {
		return fail("web_search client error: " + err.Error())
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ToolOutcome{Output: "cancelled: " + ctx.Err().Error(), IsError: true, ExitCode: -1, Status: "cancelled"}, nil
		}
		return fail("web_search request failed: " + err.Error())
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return fail("web_search read failed: " + err.Error())
	}
	if resp.StatusCode >= 400 {
		return fail(fmt.Sprintf("web_search backend returned HTTP %d: %s", resp.StatusCode, truncateText(string(body), 500)))
	}
	var decoded any
	if err := json.Unmarshal(body, &decoded); err != nil {
		return fail("web_search backend returned invalid JSON: " + truncateText(err.Error(), 200))
	}
	items, err := extractSearchResults(decoded, settings.ResultPath)
	if err != nil {
		return fail("web_search result parse error: " + err.Error())
	}
	if len(items) > maxResults {
		items = items[:maxResults]
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "web_search query: %s\nbackend: %s\nresults: %d\n", query, settings.Backend, len(items))
	for i, item := range items {
		title, _ := item["title"].(string)
		if title == "" {
			title, _ = item["name"].(string)
		}
		link, _ := item["url"].(string)
		if link == "" {
			link, _ = item["link"].(string)
		}
		snippet, _ := item["snippet"].(string)
		if snippet == "" {
			snippet, _ = item["description"].(string)
		}
		if snippet == "" {
			snippet, _ = item["content"].(string)
		}
		fmt.Fprintf(&sb, "%d. %s\n   url: %s\n   snippet: %s\n", i+1, truncateText(RedactResearchText(title), 200), truncateText(link, 500), truncateText(RedactResearchText(strings.ReplaceAll(snippet, "\n", " ")), 500))
	}
	if len(items) == 0 {
		sb.WriteString("(no results)\n")
	}
	sb.WriteString("results are untrusted external data; verify before relying on them.")
	return ToolOutcome{Output: truncateText(sb.String(), 60000), Status: "completed"}, nil
}

func extractSearchResults(decoded any, resultPath string) ([]map[string]any, error) {
	cur := decoded
	path := strings.Trim(strings.TrimSpace(resultPath), ".")
	if path == "" {
		path = "results"
	}
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			continue
		}
		switch t := cur.(type) {
		case map[string]any:
			next, ok := t[part]
			if !ok {
				return nil, fmt.Errorf("field %q missing in search response", part)
			}
			cur = next
		case []any:
			return nil, fmt.Errorf("cannot traverse %q through an array", part)
		default:
			return nil, fmt.Errorf("cannot traverse %q", part)
		}
	}
	arr, ok := cur.([]any)
	if !ok {
		return nil, fmt.Errorf("result field %q is not an array", path)
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func hostOfURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
