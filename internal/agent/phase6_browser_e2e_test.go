package agent

// Phase 6 real-Chromium CDP end-to-end tests. These only talk to loopback
// fixtures (127.0.0.1/localhost); metadata/private targets are rejected by the
// CDP egress bridge before any connection attempt. When node/playwright-core/
// Chromium are unavailable (e.g. the clean Go-only CI job) every test skips.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func p6SessionSnapshot(e *Engine, sessionID string) (*browserSession, bool) {
	bm := e.eco.browser
	bm.mu.Lock()
	defer bm.mu.Unlock()
	s, ok := bm.sessions[sessionID]
	return s, ok
}

func TestPhase6BrowserCDPBlocksDisallowedSubrequests(t *testing.T) {
	e := phase3Engine(t, nil)
	p6RequireBrowser(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen, traffic.MaxBodyBytes, traffic.Redact = true, "127.0.0.1:0", 256*1024, true
	applySetting(t, e, "traffic", traffic)
	network := e.broker.networkSettings()
	network.AllowPrivate = false
	network.AllowedHosts = []string{"127.0.0.1"}
	applySetting(t, e, "network", network)
	solver, err := e.CreateSessionWithRole("cdp block solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	const pageHTML = `<!doctype html><html><head><title>CDP Block Fixture</title></head><body>
<div id="allowed">pending</div><div id="local">pending</div><div id="meta">pending</div><div id="metaHost">pending</div><div id="done">pending</div>
<script>
function set(id, v) { var el = document.getElementById(id); if (el) el.textContent = v; }
async function run() {
  try { var r = await fetch("/allowed-ok", {headers: {"Authorization": "Bearer e2e-secret-token", "X-Api-Key": "e2e-key"}}); set("allowed", "ok:" + r.status); } catch (e) { set("allowed", "err:" + e.message); }
  try { var r = await fetch("http://localhost:__PORT__/blocked-loopback"); set("local", "LEAK:" + r.status); } catch (e) { set("local", "local-blocked:" + e.message); }
  try { var r = await fetch("http://169.254.169.254/latest/meta-data/"); set("meta", "LEAK:" + r.status); } catch (e) { set("meta", "meta-blocked:" + e.message); }
  try { var r = await fetch("http://metadata.google.internal/computeMetadata/v1/"); set("metaHost", "LEAK:" + r.status); } catch (e) { set("metaHost", "meta-host-blocked:" + e.message); }
  set("done", "dom-ready");
}
run();
</script></body></html>`
	srv, rec := p6FixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, port, _ := net.SplitHostPort(r.Host)
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Set-Cookie", "e2e-cookie=respsecret; Path=/")
			_, _ = io.WriteString(w, strings.ReplaceAll(pageHTML, "__PORT__", port))
		case "/allowed-ok":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Set-Cookie", "e2e-cookie=respsecret2; Path=/")
			_, _ = io.WriteString(w, `{"ok":true,"note":"secret=e2esecret"}`)
		case "/redirect-to-blocked":
			w.Header().Set("Location", "http://localhost:"+port+"/secret-blocked")
			w.WriteHeader(http.StatusFound)
		case "/secret-blocked":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "LEAK-SECRET-BLOCKED")
		default:
			http.NotFound(w, r)
		}
	})

	out := p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srv.URL + "/page"}))
	p6SkipIfBrowserUnavailable(t, out)
	if out.IsError || !strings.Contains(out.Output, "CDP Block Fixture") {
		t.Fatalf("browser open: %+v", out)
	}
	text := p6WaitBrowserText(t, e, solver.ID, "dom-ready", 15*time.Second)
	for _, want := range []string{"ok:200", "local-blocked:", "meta-blocked:", "meta-host-blocked:"} {
		if !strings.Contains(text, want) {
			t.Fatalf("page DOM missing %q: %s", want, truncateText(text, 1200))
		}
	}
	if strings.Contains(text, "LEAK:") {
		t.Fatalf("blocked subrequest produced a response: %s", truncateText(text, 1200))
	}
	if rec.hit("/blocked-loopback") != 0 {
		t.Fatalf("blocked loopback subrequest reached the fixture: %v", rec.hitsSnapshot())
	}
	if rec.hit("/allowed-ok") < 1 || rec.hit("/page") < 1 {
		t.Fatalf("allowed requests did not reach the fixture: %v", rec.hitsSnapshot())
	}

	entries := p6WaitTrafficEntries(t, e, solver, "CDP allowed/blocked captures", func(entries []blackboard.AgentTrafficEntry) bool {
		need := []func(blackboard.AgentTrafficEntry) bool{
			func(x blackboard.AgentTrafficEntry) bool {
				return x.Host == "127.0.0.1" && x.Path == "/page" && x.Status == 200
			},
			func(x blackboard.AgentTrafficEntry) bool {
				return x.Host == "127.0.0.1" && x.Path == "/allowed-ok" && x.Status == 200
			},
			func(x blackboard.AgentTrafficEntry) bool {
				return x.Host == "localhost" && x.Path == "/blocked-loopback" && x.Status == 403 && strings.Contains(x.Error, "blocked by Cobble network policy") && strings.Contains(x.Error, "localhost")
			},
			func(x blackboard.AgentTrafficEntry) bool {
				return x.Host == "169.254.169.254" && x.Status == 403 && strings.Contains(strings.ToLower(x.Error), "metadata")
			},
			func(x blackboard.AgentTrafficEntry) bool {
				return x.Host == "metadata.google.internal" && x.Status == 403 && strings.Contains(strings.ToLower(x.Error), "metadata")
			},
		}
		for _, pred := range need {
			if _, ok := p6FindTraffic(entries, pred); !ok {
				return false
			}
		}
		return true
	})
	allowed := p6MustFindTraffic(t, entries, "/allowed-ok", func(x blackboard.AgentTrafficEntry) bool {
		return x.Host == "127.0.0.1" && x.Path == "/allowed-ok"
	})
	if allowed.Method != "GET" || allowed.Status != 200 || allowed.Scheme != "http" || allowed.Port == "" || allowed.SessionID != solver.ID || allowed.RootSessionID != p6Root(solver) {
		t.Fatalf("allowed capture metadata: %+v", allowed)
	}
	if !strings.Contains(allowed.URL, "/allowed-ok") || !allowed.Redacted {
		t.Fatalf("allowed capture url/redaction: %+v", allowed)
	}
	blocked, _ := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
		return x.Host == "localhost" && x.Path == "/blocked-loopback"
	})
	if blocked.Status != 403 || blocked.ReqHeadersJSON != "{}" || blocked.RespHeadersJSON != "{}" || blocked.RespBytes != 0 {
		t.Fatalf("blocked capture must be a headerless 403: %+v", blocked)
	}
	for _, secret := range []string{"e2e-secret-token", "e2e-key", "e2esecret", "respsecret"} {
		for _, x := range entries {
			if strings.Contains(x.ReqHeadersJSON, secret) || strings.Contains(x.RespHeadersJSON, secret) || strings.Contains(x.RespPreview, secret) || strings.Contains(x.Error, secret) {
				t.Fatalf("secret %q leaked in traffic entry %+v", secret, x)
			}
		}
	}
	full, ok, err := e.board.GetAgentTraffic(allowed.ID)
	if err != nil || !ok {
		t.Fatalf("get allowed traffic: ok=%v err=%v", ok, err)
	}
	if !strings.Contains(full.ReqHeadersJSON, "[REDACTED]") || !strings.Contains(full.RespHeadersJSON, "[REDACTED]") {
		t.Fatalf("headers not redacted: req=%s resp=%s", full.ReqHeadersJSON, full.RespHeadersJSON)
	}
	if !strings.Contains(full.RespBodyText, `"ok":true`) || strings.Contains(full.RespBodyText, "e2esecret") {
		t.Fatalf("response body redaction: %q", full.RespBodyText)
	}
	if full.RespBodySHA256 == "" {
		t.Fatalf("response body hash missing: %+v", full)
	}

	out = p3Execute(t, e, solver.ID, "traffic_search", `{"query":"allowed-ok","host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "/allowed-ok") {
		t.Fatalf("traffic_search allowed: %+v", out)
	}
	if _, total, err := e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: solver.ID, RootSessionID: p6Root(solver), Scope: "session", Query: "e2e-secret-token", Limit: 10}); err != nil || total != 0 {
		t.Fatalf("request secret should not be searchable: total=%d err=%v", total, err)
	}
	out = p3Execute(t, e, solver.ID, "traffic_get", mustJSON(map[string]any{"id": allowed.ID}))
	if out.IsError || !strings.Contains(out.Output, "status: 200") || !strings.Contains(out.Output, "[REDACTED]") {
		t.Fatalf("traffic_get allowed: %+v", out)
	}
	for _, secret := range []string{"e2e-secret-token", "e2e-key", "e2esecret", "respsecret"} {
		if strings.Contains(out.Output, secret) {
			t.Fatalf("secret %q leaked in traffic_get output", secret)
		}
	}
	out = p3Execute(t, e, solver.ID, "traffic_blob", mustJSON(map[string]any{"sha256": full.RespBodySHA256}))
	if out.IsError || strings.Contains(out.Output, "e2esecret") {
		t.Fatalf("traffic_blob redaction: %+v", out)
	}
	p6AssertNoSecretsInEvents(t, e, solver.ID, []string{"e2e-secret-token", "e2e-key", "e2esecret", "respsecret"})
	if stderr := p6SessionStderr(e, solver.ID); strings.Contains(stderr, "e2e-secret-token") || strings.Contains(stderr, "e2esecret") || strings.Contains(stderr, "internal rejection") {
		t.Fatalf("helper stderr leaked/errored: %s", truncateText(stderr, 500))
	}

	// Navigation pre-check still denies metadata before the helper is involved.
	metaBefore, _ := p6SearchTraffic(e, solver.ID, p6Root(solver), 100)
	out = p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": "http://169.254.169.254/latest/meta-data/"}))
	if out.Status != "denied" || !strings.Contains(out.Output, "blocked by Cobble network policy") || !strings.Contains(strings.ToLower(out.Output), "metadata") {
		t.Fatalf("direct metadata open should be denied by core policy: %+v", out)
	}
	metaAfter, _ := p6SearchTraffic(e, solver.ID, p6Root(solver), 100)
	countMeta := func(list []blackboard.AgentTrafficEntry) int {
		n := 0
		for _, x := range list {
			if x.Host == "169.254.169.254" {
				n++
			}
		}
		return n
	}
	if countMeta(metaBefore) != countMeta(metaAfter) {
		t.Fatalf("denied pre-check navigation should not add traffic: before=%d after=%d", countMeta(metaBefore), countMeta(metaAfter))
	}

	// A redirect to a blocked hostname is aborted at the CDP layer; the blocked
	// redirect target never reaches the fixture and the 302 hop is captured.
	out = p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srv.URL + "/redirect-to-blocked"}))
	if out.Status != "denied" || !strings.Contains(out.Output, "blocked by Cobble network policy") || !strings.Contains(out.Output, "localhost") {
		t.Fatalf("blocked redirect should be denied with policy reason: %+v", out)
	}
	if rec.hit("/secret-blocked") != 0 {
		t.Fatalf("blocked redirect target reached fixture: %v", rec.hitsSnapshot())
	}
	p6WaitTrafficEntries(t, e, solver, "blocked redirect hops", func(entries []blackboard.AgentTrafficEntry) bool {
		_, ok1 := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
			return x.Host == "127.0.0.1" && x.Path == "/redirect-to-blocked" && x.Status == 302
		})
		_, ok2 := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
			return x.Host == "localhost" && x.Path == "/secret-blocked" && x.Status == 403
		})
		return ok1 && ok2
	})

	// The helper recovers from a blocked navigation: the next open works.
	out = p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srv.URL + "/page"}))
	if out.IsError {
		t.Fatalf("open after blocked navigation failed: %+v", out)
	}
	p6WaitBrowserText(t, e, solver.ID, "dom-ready", 15*time.Second)
	out = p3Execute(t, e, solver.ID, "browser", `{"action":"close"}`)
	if out.IsError {
		t.Fatalf("browser close: %+v", out)
	}
	if _, exists := p6SessionSnapshot(e, solver.ID); exists {
		t.Fatal("browser session not removed on close")
	}
	time.Sleep(250 * time.Millisecond)

	// Policy still blocks when traffic capture is disabled (and no rows are stored).
	beforeStats, _ := e.board.AgentTrafficStats()
	traffic.Enabled = false
	applySetting(t, e, "traffic", traffic)
	out = p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srv.URL + "/page"}))
	if out.IsError {
		t.Fatalf("open with capture disabled: %+v", out)
	}
	text = p6WaitBrowserText(t, e, solver.ID, "dom-ready", 15*time.Second)
	if !strings.Contains(text, "local-blocked:") || strings.Contains(text, "LEAK:") {
		t.Fatalf("policy not enforced with capture disabled: %s", truncateText(text, 800))
	}
	if rec.hit("/blocked-loopback") != 0 {
		t.Fatalf("blocked loopback reached fixture with capture disabled: %v", rec.hitsSnapshot())
	}
	time.Sleep(250 * time.Millisecond)
	afterStats, _ := e.board.AgentTrafficStats()
	if afterStats.Entries != beforeStats.Entries {
		t.Fatalf("browser capture stored while traffic disabled: %d -> %d", beforeStats.Entries, afterStats.Entries)
	}
	if out = p3Execute(t, e, solver.ID, "browser", `{"action":"close"}`); out.IsError {
		t.Fatalf("browser close (capture disabled): %+v", out)
	}
}

func TestPhase6BrowserCDPAllowPrivateAndSessionIsolation(t *testing.T) {
	e := phase3Engine(t, nil)
	p6RequireBrowser(t, e)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen, traffic.MaxBodyBytes, traffic.Redact = true, "127.0.0.1:0", 256*1024, true
	applySetting(t, e, "traffic", traffic)
	sess1, err := e.CreateSessionWithRole("cdp allow 1", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	sess2, err := e.CreateSessionWithRole("cdp allow 2", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	const pageHTML = `<!doctype html><html><body><div id="local">pending</div><div id="meta">pending</div><div id="done">pending</div>
<script>
function set(id, v) { document.getElementById(id).textContent = v; }
async function run() {
  try { var r = await fetch("http://localhost:__PORT__/allowed-private"); var t = await r.text(); set("local", "ok:" + r.status + ":" + t); } catch (e) { set("local", "blocked:" + e.message); }
  try { var r = await fetch("http://169.254.169.254/latest/meta-data/"); set("meta", "LEAK:" + r.status); } catch (e) { set("meta", "meta-blocked:" + e.message); }
  set("done", "dom-ready");
}
run();
</script></body></html>`
	srv, rec := p6FixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, port, _ := net.SplitHostPort(r.Host)
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, strings.ReplaceAll(pageHTML, "__PORT__", port))
		case "/allowed-private":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "private-ok")
		case "/page2":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><head><title>Second</title></head><body>page2-ok</body></html>")
		default:
			http.NotFound(w, r)
		}
	})

	// Load the fixture via localhost so its subrequest to localhost stays
	// same-origin (this test is about egress policy, not CORS).
	srvHost := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	out := p3Execute(t, e, sess1.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srvHost + "/page"}))
	p6SkipIfBrowserUnavailable(t, out)
	if out.IsError {
		t.Fatalf("open via localhost with allow_private: %+v", out)
	}
	text := p6WaitBrowserText(t, e, sess1.ID, "dom-ready", 15*time.Second)
	if !strings.Contains(text, "ok:200:private-ok") || !strings.Contains(text, "meta-blocked:") || strings.Contains(text, "LEAK:") {
		t.Fatalf("allow_private page DOM: %s", truncateText(text, 1200))
	}
	if rec.hit("/allowed-private") < 1 {
		t.Fatalf("private subrequest did not reach fixture: %v", rec.hitsSnapshot())
	}
	entries := p6WaitTrafficEntries(t, e, sess1, "allow_private captures", func(entries []blackboard.AgentTrafficEntry) bool {
		_, ok1 := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
			return x.Host == "localhost" && x.Path == "/allowed-private" && x.Status == 200
		})
		_, ok2 := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
			return x.Host == "169.254.169.254" && x.Status == 403 && strings.Contains(strings.ToLower(x.Error), "metadata")
		})
		return ok1 && ok2
	})
	privateEntry := p6MustFindTraffic(t, entries, "/allowed-private", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/allowed-private" })
	if privateEntry.SessionID != sess1.ID || privateEntry.Status != 200 || privateEntry.Host != "localhost" {
		t.Fatalf("private capture metadata: %+v", privateEntry)
	}
	full, ok, _ := e.board.GetAgentTraffic(privateEntry.ID)
	if !ok || full.RespBodySHA256 == "" || !strings.Contains(full.RespBodyText, "private-ok") {
		t.Fatalf("private capture body: %+v ok=%v", full, ok)
	}

	// Explicit allow_private also allows direct loopback-hostname navigation.
	out = p3Execute(t, e, sess1.ID, "browser", mustJSON(map[string]any{"action": "open", "url": strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/page2"}))
	if out.IsError || !strings.Contains(out.Output, `"status": 200`) || !strings.Contains(out.Output, "localhost") {
		t.Fatalf("direct localhost navigation with allow_private: %+v", out)
	}
	if rec.hit("/page2") < 1 {
		t.Fatalf("localhost page2 did not reach fixture: %v", rec.hitsSnapshot())
	}

	// Session isolation: another session cannot search/read this session's captures.
	out = p3Execute(t, e, sess2.ID, "traffic_search", `{"host":"localhost"}`)
	if !strings.Contains(out.Output, "total: 0") {
		t.Fatalf("session isolation search failed: %s", out.Output)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_get", mustJSON(map[string]any{"id": privateEntry.ID}))
	if out.Status != "denied" {
		t.Fatalf("cross-session traffic_get should be denied: %+v", out)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_blob", mustJSON(map[string]any{"sha256": full.RespBodySHA256}))
	if out.Status != "denied" {
		t.Fatalf("cross-session traffic_blob should be denied: %+v", out)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_search", `{"scope":"global","host":"localhost"}`)
	if out.IsError || !strings.Contains(out.Output, "/allowed-private") {
		t.Fatalf("global scope should see browser captures: %+v", out)
	}
	if out = p3Execute(t, e, sess1.ID, "browser", `{"action":"close"}`); out.IsError {
		t.Fatalf("browser close: %+v", out)
	}
	if stderr := p6SessionStderr(e, sess1.ID); strings.Contains(stderr, "internal rejection") {
		t.Fatalf("helper reported internal rejection: %s", stderr)
	}
}

func TestPhase6BrowserCDPBodiesErrorsRedirectsAndRedaction(t *testing.T) {
	e := phase3Engine(t, nil)
	p6RequireBrowser(t, e)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen, traffic.MaxBodyBytes, traffic.Redact = true, "127.0.0.1:0", 64*1024, true
	applySetting(t, e, "traffic", traffic)
	solver, err := e.CreateSessionWithRole("cdp bodies solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	bigBody := strings.Repeat("X", 200*1024)
	binBody := make([]byte, 4096)
	for i := range binBody {
		binBody[i] = byte(i % 256)
	}
	const pageHTML = `<!doctype html><html><body><div id="out">pending</div><div id="done">pending</div>
<script>
document.cookie = "clientcookie=xyz";
async function run() {
  var out = [];
  try { var r = await fetch("/echo", {method: "POST", headers: {"Content-Type": "application/json", "Authorization": "Bearer topsecret-token", "X-Api-Key": "key123"}, body: JSON.stringify({hello: "world", password: "supersecret"})}); out.push("echo:" + r.status); } catch (e) { out.push("echo-err:" + e.message); }
  try { var r = await fetch("/big"); var t = await r.text(); out.push("big:" + t.length); } catch (e) { out.push("big-err:" + e.message); }
  try { var r = await fetch("/bin"); var b = await r.arrayBuffer(); out.push("bin:" + b.byteLength); } catch (e) { out.push("bin-err:" + e.message); }
  try { var r = await fetch("/err"); out.push("err:" + r.status); } catch (e) { out.push("err-err:" + e.message); }
  try { var r = await fetch("/redirect"); var t = await r.text(); out.push("redirect:" + t); } catch (e) { out.push("redirect-err:" + e.message); }
  try { var r = await fetch("http://127.0.0.1:__CLOSED__/fail"); out.push("fail:" + r.status); } catch (e) { out.push("fail-blocked:" + e.message); }
  document.getElementById("out").textContent = out.join("|");
  document.getElementById("done").textContent = "dom-ready";
}
run();
</script></body></html>`
	srv, rec := p6FixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, port, _ := net.SplitHostPort(r.Host)
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Set-Cookie", "sid=servercookie; Path=/")
			html := strings.ReplaceAll(pageHTML, "__CLOSED__", fmt.Sprint(closedPort))
			html = strings.ReplaceAll(html, "__PORT__", port)
			_, _ = io.WriteString(w, html)
		case "/echo":
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Set-Cookie", "resp=respsecret; Path=/")
			_, _ = io.WriteString(w, `{"echo":true}`)
		case "/big":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, bigBody)
		case "/bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(binBody)
		case "/err":
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "boom-error-body")
		case "/redirect":
			w.Header().Set("Location", "/final")
			w.WriteHeader(http.StatusFound)
		case "/final":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "final-body")
		default:
			http.NotFound(w, r)
		}
	})

	out := p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srv.URL + "/page"}))
	p6SkipIfBrowserUnavailable(t, out)
	if out.IsError {
		t.Fatalf("browser open: %+v", out)
	}
	text := p6WaitBrowserText(t, e, solver.ID, "dom-ready", 20*time.Second)
	for _, want := range []string{"echo:200", "big:204800", "bin:4096", "err:500", "redirect:final-body", "fail-blocked:"} {
		if !strings.Contains(text, want) {
			t.Fatalf("page DOM missing %q: %s", want, truncateText(text, 1500))
		}
	}
	if rec.hit("/echo") != 1 || rec.hit("/big") != 1 || rec.hit("/bin") != 1 || rec.hit("/err") != 1 || rec.hit("/redirect") != 1 || rec.hit("/final") != 1 {
		t.Fatalf("fixture hits: %v", rec.hitsSnapshot())
	}
	entries := p6WaitTrafficEntries(t, e, solver, "CDP body/error/redirect captures", func(entries []blackboard.AgentTrafficEntry) bool {
		need := []func(blackboard.AgentTrafficEntry) bool{
			func(x blackboard.AgentTrafficEntry) bool {
				return x.Path == "/echo" && x.Method == "POST" && x.Status == 200
			},
			func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/big" && x.Status == 200 },
			func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/bin" && x.Status == 200 },
			func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/err" && x.Status == 500 },
			func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/redirect" && x.Status == 302 },
			func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/final" && x.Status == 200 },
			func(x blackboard.AgentTrafficEntry) bool {
				return x.Path == "/fail" && x.Status == 0 && strings.Contains(x.Error, "ERR_CONNECTION_REFUSED")
			},
		}
		for _, pred := range need {
			if _, ok := p6FindTraffic(entries, pred); !ok {
				return false
			}
		}
		return true
	})

	// POST request body/headers + response Set-Cookie/body are captured and redacted.
	echoEntry := p6MustFindTraffic(t, entries, "/echo", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/echo" })
	fullEcho, ok, _ := e.board.GetAgentTraffic(echoEntry.ID)
	if !ok || fullEcho.Method != "POST" || fullEcho.ReqBytes <= 0 || fullEcho.RespBytes <= 0 {
		t.Fatalf("echo metadata: %+v ok=%v", fullEcho, ok)
	}
	if !strings.Contains(fullEcho.ReqBodyText, `"hello":"world"`) || strings.Contains(fullEcho.ReqBodyText, "supersecret") {
		t.Fatalf("echo request body: %q", fullEcho.ReqBodyText)
	}
	if !strings.Contains(fullEcho.ReqHeadersJSON, "[REDACTED]") || strings.Contains(fullEcho.ReqHeadersJSON, "topsecret-token") || strings.Contains(fullEcho.ReqHeadersJSON, "key123") || strings.Contains(fullEcho.ReqHeadersJSON, "clientcookie") {
		t.Fatalf("echo request headers redaction: %s", fullEcho.ReqHeadersJSON)
	}
	if !strings.Contains(fullEcho.RespHeadersJSON, "Set-Cookie") || !strings.Contains(fullEcho.RespHeadersJSON, "[REDACTED]") || strings.Contains(fullEcho.RespHeadersJSON, "respsecret") {
		t.Fatalf("echo response headers redaction: %s", fullEcho.RespHeadersJSON)
	}
	if !strings.Contains(fullEcho.RespBodyText, `"echo":true`) {
		t.Fatalf("echo response body: %q", fullEcho.RespBodyText)
	}

	// Large body: full size recorded, stored blob truncated and flagged.
	bigEntry := p6MustFindTraffic(t, entries, "/big", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/big" })
	if bigEntry.RespBytes != int64(len(bigBody)) {
		t.Fatalf("big RespBytes=%d want=%d", bigEntry.RespBytes, len(bigBody))
	}
	fullBig, ok, _ := e.board.GetAgentTraffic(bigEntry.ID)
	if !ok || fullBig.RespBodySHA256 == "" {
		t.Fatalf("big entry missing body hash: %+v", fullBig)
	}
	bigBlob, found, truncated, err := e.board.GetAgentTrafficBlob(fullBig.RespBodySHA256)
	if err != nil || !found || !truncated || len(bigBlob) != 64*1024 {
		t.Fatalf("big blob: found=%v truncated=%v len=%d err=%v", found, truncated, len(bigBlob), err)
	}
	out = p3Execute(t, e, solver.ID, "traffic_blob", mustJSON(map[string]any{"sha256": fullBig.RespBodySHA256}))
	if out.IsError || !strings.Contains(out.Output, "stored_truncated: true") {
		t.Fatalf("traffic_blob big: %+v", out)
	}

	// Binary body: verbatim blob, safe preview, base64 tool output.
	binEntry := p6MustFindTraffic(t, entries, "/bin", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/bin" })
	if binEntry.RespPreview != fmt.Sprintf("[binary response body: %d bytes]", len(binBody)) || binEntry.RespBodyText != "" {
		t.Fatalf("binary preview/text: preview=%q textLen=%d", binEntry.RespPreview, len(binEntry.RespBodyText))
	}
	fullBin, ok, _ := e.board.GetAgentTraffic(binEntry.ID)
	binBlob, found, truncated, err := e.board.GetAgentTrafficBlob(fullBin.RespBodySHA256)
	if !ok || err != nil || !found || truncated || !bytes.Equal(binBlob, binBody) {
		t.Fatalf("binary blob mismatch: ok=%v found=%v truncated=%v err=%v len=%d", ok, found, truncated, err, len(binBlob))
	}
	out = p3Execute(t, e, solver.ID, "traffic_blob", mustJSON(map[string]any{"sha256": fullBin.RespBodySHA256}))
	if out.IsError || !strings.Contains(out.Output, "encoding: base64") {
		t.Fatalf("traffic_blob binary: %+v", out)
	}

	// HTTP 500 captured with response body; redirect 302 + final 200 both captured.
	errEntry := p6MustFindTraffic(t, entries, "/err", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/err" })
	fullErr, ok, _ := e.board.GetAgentTraffic(errEntry.ID)
	if !ok || fullErr.Status != 500 || !strings.Contains(fullErr.RespBodyText, "boom-error-body") {
		t.Fatalf("HTTP 500 capture: %+v ok=%v", fullErr, ok)
	}
	redirectEntry := p6MustFindTraffic(t, entries, "/redirect", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/redirect" })
	fullRedirect, ok, _ := e.board.GetAgentTraffic(redirectEntry.ID)
	if !ok || fullRedirect.Status != 302 || !strings.Contains(fullRedirect.RespHeadersJSON, "Location") || !strings.Contains(fullRedirect.RespHeadersJSON, "/final") {
		t.Fatalf("redirect capture: %+v ok=%v", fullRedirect, ok)
	}
	finalEntry := p6MustFindTraffic(t, entries, "/final", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/final" })
	fullFinal, ok, _ := e.board.GetAgentTraffic(finalEntry.ID)
	if !ok || fullFinal.Status != 200 || !strings.Contains(fullFinal.RespBodyText, "final-body") {
		t.Fatalf("redirect final capture: %+v ok=%v", fullFinal, ok)
	}

	// Transport error capture is searchable by its error text.
	out = p3Execute(t, e, solver.ID, "traffic_search", `{"host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "ERR_CONNECTION_REFUSED") || !strings.Contains(out.Output, "/redirect") {
		t.Fatalf("traffic_search bodies: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "traffic_search", `{"query":"hello"}`)
	if out.IsError || !strings.Contains(out.Output, "/echo") {
		t.Fatalf("traffic_search request body keyword: %+v", out)
	}
	if _, total, err := e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: solver.ID, RootSessionID: p6Root(solver), Scope: "session", Query: "supersecret", Limit: 10}); err != nil || total != 0 {
		t.Fatalf("redacted request body secret must not be searchable: total=%d err=%v", total, err)
	}
	out = p3Execute(t, e, solver.ID, "traffic_search", `{"query":"boom-error-body"}`)
	if out.IsError || !strings.Contains(out.Output, "/err") {
		t.Fatalf("traffic_search error body keyword: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "traffic_search", `{"query":"final-body"}`)
	if out.IsError || !strings.Contains(out.Output, "/final") {
		t.Fatalf("traffic_search final body keyword: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "traffic_get", mustJSON(map[string]any{"id": echoEntry.ID}))
	if out.IsError || !strings.Contains(out.Output, "status: 200") || !strings.Contains(out.Output, "[REDACTED]") {
		t.Fatalf("traffic_get echo: %+v", out)
	}
	for _, secret := range []string{"topsecret-token", "key123", "supersecret", "respsecret", "clientcookie"} {
		if strings.Contains(out.Output, secret) {
			t.Fatalf("secret %q leaked in traffic_get output", secret)
		}
	}
	p6AssertNoSecretsInEvents(t, e, solver.ID, []string{"topsecret-token", "key123", "supersecret", "respsecret", "clientcookie"})
	if stderr := p6SessionStderr(e, solver.ID); strings.Contains(stderr, "internal rejection") || strings.Contains(stderr, "topsecret") || strings.Contains(stderr, "supersecret") {
		t.Fatalf("helper stderr leaked/errored: %s", truncateText(stderr, 500))
	}
	if snap := p6BrowserDirect(t, e, solver.ID, "snapshot", ""); snap.IsError {
		t.Fatalf("snapshot after body/error/redirect burst failed: %+v", snap)
	}
	if out = p3Execute(t, e, solver.ID, "browser", `{"action":"close"}`); out.IsError {
		t.Fatalf("browser close: %+v", out)
	}
}

func TestPhase6BrowserCDPCleanupAndCancel(t *testing.T) {
	e := phase3Engine(t, nil)
	p6RequireBrowser(t, e)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen, traffic.MaxBodyBytes = true, "127.0.0.1:0", 64*1024
	applySetting(t, e, "traffic", traffic)
	solver, err := e.CreateSessionWithRole("cdp cleanup solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	slowStarted := make(chan struct{}, 1)
	slowDone := make(chan struct{})
	srv, rec := p6FixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fast":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><body>fast-ok</body></html>")
		case "/slow":
			select {
			case slowStarted <- struct{}{}:
			default:
			}
			select {
			case <-time.After(6 * time.Second):
			case <-r.Context().Done():
			}
			close(slowDone)
		default:
			http.NotFound(w, r)
		}
	})

	out := p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srv.URL + "/fast"}))
	p6SkipIfBrowserUnavailable(t, out)
	if out.IsError {
		t.Fatalf("warm-up open: %+v", out)
	}
	sess1, exists := p6SessionSnapshot(e, solver.ID)
	if !exists || sess1 == nil || sess1.bridgeToken == "" || sess1.cmd == nil || sess1.cmd.Process == nil {
		t.Fatalf("browser session/token not established: %+v", sess1)
	}
	bm := e.eco.browser
	br, err := bm.ensureBridge()
	if err != nil {
		t.Fatalf("ensure bridge: %v", err)
	}
	token1 := sess1.bridgeToken
	pid1 := sess1.cmd.Process.Pid

	// Cancel an in-flight navigation; the helper is then killed by cleanup.
	ctx, cancel := context.WithTimeout(t.Context(), 1200*time.Millisecond)
	defer cancel()
	cancelledOut, err := e.broker.executeBrowser(ctx, ToolCall{
		SessionID: solver.ID, RunID: "run-test", TurnID: "turn-test", ToolUseID: newID("use"), ToolName: "browser",
		Input: json.RawMessage(mustJSON(map[string]any{"action": "open", "url": srv.URL + "/slow"})),
	}, blackboard.AgentToolRun{})
	if err != nil {
		t.Fatalf("executeBrowser cancel: %v", err)
	}
	if cancelledOut.Status != "cancelled" || !cancelledOut.IsError {
		t.Fatalf("expected cancelled outcome: %+v", cancelledOut)
	}
	select {
	case <-slowStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("slow navigation never reached fixture")
	}
	e.eco.cleanupSession(solver.ID)
	if _, exists := p6SessionSnapshot(e, solver.ID); exists {
		t.Fatal("browser session still registered after cleanupSession")
	}
	if !sess1.isClosed() {
		t.Fatal("browser helper session not marked closed after cleanupSession")
	}
	select {
	case <-slowDone:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request was not aborted by cleanupSession (helper/Chromium leaked)")
	}
	deadline := time.Now().Add(2 * time.Second)
	alive := true
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid1, 0); err != nil {
			alive = false
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if alive {
		t.Fatalf("browser helper pid %d still alive after cleanupSession", pid1)
	}
	if code, out := p6BridgeRequest(t, br.url, http.MethodPost, token1, mustJSON(map[string]any{"url": "http://127.0.0.1:8080/x"})); code != http.StatusUnauthorized {
		t.Fatalf("bridge token not revoked by cleanupSession: code=%d body=%v", code, out)
	}
	if stderr := p6SessionStderr(e, solver.ID); stderr != "" {
		t.Fatalf("helper stderr should be clean after cancel/cleanup: %s", truncateText(stderr, 500))
	}

	// A fresh helper starts for the same agent session with a new token; explicit
	// close removes the session and revokes its token.
	out = p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": srv.URL + "/fast"}))
	if out.IsError {
		t.Fatalf("open after cleanup: %+v", out)
	}
	sess2, exists := p6SessionSnapshot(e, solver.ID)
	if !exists || sess2 == nil || sess2.bridgeToken == "" || sess2.bridgeToken == token1 {
		t.Fatalf("new helper did not get a fresh bridge token: %+v", sess2)
	}
	token2 := sess2.bridgeToken
	if out = p3Execute(t, e, solver.ID, "browser", `{"action":"close"}`); out.IsError {
		t.Fatalf("browser close: %+v", out)
	}
	if _, exists := p6SessionSnapshot(e, solver.ID); exists {
		t.Fatal("browser session not removed on close")
	}
	if code, _ := p6BridgeRequest(t, br.url, http.MethodPost, token2, mustJSON(map[string]any{"url": "http://127.0.0.1:8080/x"})); code != http.StatusUnauthorized {
		t.Fatalf("bridge token not revoked on close: code=%d", code)
	}
	if rec.hit("/fast") < 2 {
		t.Fatalf("fixture hits after restart/close: %v", rec.hitsSnapshot())
	}

	// closeAll stops the bridge listener entirely.
	oldURL := br.url
	bm.closeAll()
	req, _ := http.NewRequest(http.MethodPost, oldURL+"/egress-check", strings.NewReader(`{"url":"http://127.0.0.1/"}`))
	req.Header.Set("Authorization", "Bearer "+token2)
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("bridge listener still reachable after closeAll: status=%d", resp.StatusCode)
	}
}

func TestPhase6BrowserCDPHTTPSFixture(t *testing.T) {
	e := phase3Engine(t, nil)
	p6RequireBrowser(t, e)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen, traffic.MaxBodyBytes, traffic.Redact = true, "127.0.0.1:0", 64*1024, true
	applySetting(t, e, "traffic", traffic)
	solver, err := e.CreateSessionWithRole("cdp https solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	const pageHTML = `<!doctype html><html><body><div id="tls">pending</div><div id="meta">pending</div><div id="done">pending</div>
<script>
function set(id, v) { document.getElementById(id).textContent = v; }
async function run() {
  try { var r = await fetch("/tls-ok"); var t = await r.text(); set("tls", "tls:ok:" + r.status + ":" + t); } catch (e) { set("tls", "tls-err:" + e.message); }
  try { var r = await fetch("http://169.254.169.254/latest/meta-data/"); set("meta", "LEAK:" + r.status); } catch (e) { set("meta", "meta-blocked:" + e.message); }
  set("done", "dom-ready");
}
run();
</script></body></html>`
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, pageHTML)
		case "/tls-ok":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "tls-ok-body")
		default:
			http.NotFound(w, r)
		}
	}))
	defer tlsSrv.Close()

	out := p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": tlsSrv.URL + "/page"}))
	p6SkipIfBrowserUnavailable(t, out)
	if out.IsError {
		t.Fatalf("HTTPS fixture open: %+v", out)
	}
	text := p6WaitBrowserText(t, e, solver.ID, "dom-ready", 15*time.Second)
	if !strings.Contains(text, "tls:ok:200:tls-ok-body") || !strings.Contains(text, "meta-blocked:") || strings.Contains(text, "LEAK:") {
		t.Fatalf("HTTPS fixture DOM: %s", truncateText(text, 1200))
	}
	entries := p6WaitTrafficEntries(t, e, solver, "HTTPS CDP captures", func(entries []blackboard.AgentTrafficEntry) bool {
		_, ok1 := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
			return x.Scheme == "https" && x.Host == "127.0.0.1" && x.Path == "/page" && x.Status == 200
		})
		_, ok2 := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
			return x.Scheme == "https" && x.Host == "127.0.0.1" && x.Path == "/tls-ok" && x.Status == 200
		})
		_, ok3 := p6FindTraffic(entries, func(x blackboard.AgentTrafficEntry) bool {
			return x.Host == "169.254.169.254" && x.Status == 403 && strings.Contains(strings.ToLower(x.Error), "metadata")
		})
		return ok1 && ok2 && ok3
	})
	okEntry := p6MustFindTraffic(t, entries, "/tls-ok", func(x blackboard.AgentTrafficEntry) bool { return x.Path == "/tls-ok" })
	if !strings.HasPrefix(okEntry.URL, "https://127.0.0.1:") || okEntry.Port == "" {
		t.Fatalf("HTTPS capture URL/port: %+v", okEntry)
	}
	full, ok, _ := e.board.GetAgentTraffic(okEntry.ID)
	if !ok || !strings.Contains(full.RespBodyText, "tls-ok-body") {
		t.Fatalf("HTTPS capture body: %+v ok=%v", full, ok)
	}
	if out = p3Execute(t, e, solver.ID, "browser", `{"action":"close"}`); out.IsError {
		t.Fatalf("browser close: %+v", out)
	}
}
