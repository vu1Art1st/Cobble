package agent

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/norma/tool"

	"cobble/internal/blackboard"
)

func phase3Engine(t *testing.T, mutate func(*Config)) *Engine {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	e := testEngine(t, func(c *Config) {
		c.RepoRoot = root
		if mutate != nil {
			mutate(c)
		}
	})
	t.Cleanup(e.Close)
	return e
}

func applySetting(t *testing.T, e *Engine, key string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.updateSetting(key, raw); err != nil {
		t.Fatalf("update setting %s: %v", key, err)
	}
}

func allowPrivateNetwork(t *testing.T, e *Engine) {
	t.Helper()
	s := e.broker.networkSettings()
	s.AllowPrivate = true
	applySetting(t, e, "network", s)
}

func addAllowRule(t *testing.T, e *Engine, id, pattern, inputRegex string, priority int) {
	t.Helper()
	if _, err := e.board.UpsertAgentPolicyRule(blackboard.AgentPolicyRule{
		ID: id, Name: id, ToolPattern: pattern, InputRegex: inputRegex, Priority: priority, Action: "allow", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPhase3PolicyRolesRulesSafetyFloorAndApproval(t *testing.T) {
	e := phase3Engine(t, func(c *Config) { c.AutoApproveShell = false; c.ApprovalTimeout = 5 * time.Second })
	solver, err := e.CreateSessionWithRole("policy solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	triage, err := e.CreateSessionWithRole("policy triage", "fake", "triage")
	if err != nil {
		t.Fatal(err)
	}

	// Safety floor denies irreversibly destructive commands without asking.
	out := p3Execute(t, e, solver.ID, "Shell", `{"command":"rm -rf /"}`)
	if out.Status != "denied" || !strings.Contains(out.Output, "safety floor") {
		t.Fatalf("safety floor: %+v", out)
	}

	// Rule allow bypasses approval, deny wins by priority.
	addAllowRule(t, e, "allow-echo", "Shell", `^echo rule`, 50)
	out = p3Execute(t, e, solver.ID, "Shell", `{"command":"echo rule-ok"}`)
	if out.IsError || !strings.Contains(out.Output, "rule-ok") {
		t.Fatalf("rule allow shell: %+v", out)
	}
	if _, err := e.board.UpsertAgentPolicyRule(blackboard.AgentPolicyRule{
		ID: "deny-deny", Name: "deny", ToolPattern: "Shell", InputRegex: `^echo deny`, Priority: 80, Action: "deny", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	out = p3Execute(t, e, solver.ID, "Shell", `{"command":"echo deny-me"}`)
	if out.Status != "denied" || !strings.Contains(out.Output, "policy rule deny") {
		t.Fatalf("rule deny shell: %+v", out)
	}

	// Default approval flow records risk/rule/snapshot and executes only after approve.
	done := make(chan ToolOutcome, 1)
	go func() {
		done <- p3Execute(t, e, solver.ID, "Shell", `{"command":"echo approved-ok"}`)
	}()
	var approval blackboard.AgentApproval
	waitFor(t, 5*time.Second, "pending shell approval", func() bool {
		list, _ := e.board.ListAgentApprovals(solver.ID, 20)
		for _, a := range list {
			if a.Status == "pending" && a.ToolName == "Shell" {
				approval = a
				return true
			}
		}
		return false
	})
	if approval.Risk != "high" || approval.InputSHA256 == "" || !strings.Contains(approval.DetailJSON, "script_snapshot") {
		t.Fatalf("approval detail missing: %+v", approval)
	}
	if _, err := e.DecideApproval(approval.ID, "approve", "tester", "ok"); err != nil {
		t.Fatal(err)
	}
	select {
	case out = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("approved shell did not finish")
	}
	if out.IsError || !strings.Contains(out.Output, "approved-ok") {
		t.Fatalf("approved shell: %+v", out)
	}
	// Real tool result produced a host-created t observation.
	if extractEvidenceID(out.Output) == "" {
		t.Fatalf("expected t observation for Shell: %s", out.Output)
	}

	// Approval timeout: rule ask + timeout_seconds=1 expires and is denied, no t.
	if _, err := e.board.UpsertAgentPolicyRule(blackboard.AgentPolicyRule{
		ID: "ask-timeout", Name: "ask-timeout", ToolPattern: "Shell", InputRegex: `^echo timeout-me`, Priority: 90, Action: "ask", Enabled: true, TimeoutSeconds: 1,
	}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	out = p3Execute(t, e, solver.ID, "Shell", `{"command":"echo timeout-me"}`)
	if out.Status != "denied" || !strings.Contains(out.Output, "expired") {
		t.Fatalf("approval timeout: %+v", out)
	}
	if time.Since(start) > 8*time.Second {
		t.Fatalf("approval timeout took too long: %s", time.Since(start))
	}
	if extractEvidenceID(out.Output) != "" {
		t.Fatalf("denied tool must not produce t evidence: %s", out.Output)
	}

	// Role binding + visibility for custom tools and worker tools.
	spec, err := validateCustomToolSpec(blackboard.AgentCustomTool{
		Key: "echoer", Kind: "command", Template: "echo {msg}", Description: "echo helper",
		InputSchemaJSON: `{"type":"object","properties":{"msg":{"type":"string"}},"required":["msg"]}`,
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentCustomTool(spec); err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentPolicyRule(blackboard.AgentPolicyRule{
		ID: "allow-custom", Name: "allow-custom", ToolPattern: "custom__*", Priority: 100, Action: "allow", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "solver"), "custom__echoer") == false {
		t.Fatal("solver should see custom__echoer")
	}
	if hasTool(BuildTools(e.broker, triage.ID, "r", "t", "l", "triage"), "custom__echoer") {
		t.Fatal("triage must not see custom__echoer bound to command/solver")
	}
	out = p3Execute(t, e, triage.ID, "custom__echoer", `{"msg":"hi"}`)
	if out.Status != "denied" || !strings.Contains(out.Output, "not authorized") {
		t.Fatalf("triage custom tool should be denied: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "custom__echoer", `{"msg":"hello custom"}`)
	if out.IsError || !strings.Contains(out.Output, "hello custom") {
		t.Fatalf("solver custom tool: %+v", out)
	}
	// Worker tool visibility: read-only worker tools for all roles; execution
	// tools only for command/solver.
	triageTools := BuildTools(e.broker, triage.ID, "r", "t", "l", "triage")
	solverTools := BuildTools(e.broker, solver.ID, "r", "t", "l", "solver")
	if !hasTool(triageTools, "file") || hasTool(triageTools, "python_script") {
		t.Fatal("triage worker tool visibility mismatch")
	}
	if !hasTool(solverTools, "python_script") || !hasTool(solverTools, "curl") {
		t.Fatal("solver should see python_script and curl")
	}
	// Browser/PTY/device execution tools are command/solver only.
	for _, name := range []string{"browser", "shell_open", "device_install", "frida_start"} {
		if hasTool(triageTools, name) || !hasTool(solverTools, name) {
			t.Fatalf("exec tool visibility mismatch for %s", name)
		}
	}
	// Default risk policies.
	dec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "python_script", Input: json.RawMessage(`{"code":"print(1)"}`)}, solver)
	if !dec.Approval || dec.Policy != "approval_python_script" {
		t.Fatalf("python_script default policy: %+v", dec)
	}
	dec = e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "browser", Input: json.RawMessage(`{"action":"eval","js":"1+1"}`)}, solver)
	if !dec.Approval {
		t.Fatalf("browser eval should require approval: %+v", dec)
	}
	dec = e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "browser", Input: json.RawMessage(`{"action":"snapshot"}`)}, solver)
	if dec.Approval || dec.Deny != "" {
		t.Fatalf("browser snapshot should be allowed: %+v", dec)
	}
	// Operator-initiated test may run an unsaved custom tool regardless of role.
	unsaved := spec
	unsaved.Key = "unsaved"
	out, err = e.broker.Execute(t.Context(), ToolCall{
		SessionID: triage.ID, RunID: "test", TurnID: "test", ToolUseID: newID("u"), ToolName: "custom__unsaved",
		Input: json.RawMessage(`{"msg":"operator-test"}`), OperatorApproved: true, CustomSpec: &unsaved, TestRun: true,
	})
	if err != nil || out.IsError || !strings.Contains(out.Output, "operator-test") {
		t.Fatalf("operator test custom tool: %+v err=%v", out, err)
	}
	if extractEvidenceID(out.Output) != "" {
		t.Fatalf("operator test must not create research t evidence: %s", out.Output)
	}
}

func p3Execute(t *testing.T, e *Engine, sessionID, tool, input string) ToolOutcome {
	t.Helper()
	out, err := e.broker.Execute(t.Context(), ToolCall{
		SessionID: sessionID, RunID: "run-test", TurnID: "turn-test",
		ToolUseID: newID("use"), ToolName: tool, Input: json.RawMessage(input),
	})
	if err != nil {
		t.Fatalf("execute %s: %v", tool, err)
	}
	return out
}

func hasTool(tools []tool.CoreTool, name string) bool {
	for _, item := range tools {
		if item.Name() == name {
			return true
		}
	}
	return false
}

func TestPhase3ApprovalScriptSnapshotAndRedaction(t *testing.T) {
	e := phase3Engine(t, nil)
	sess, err := e.CreateSessionWithRole("snapshot", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(e.sessionDir(sess.ID), "workspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "helper.py"), []byte("print('helper')\n# password=supersecret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := "cat <<EOF\nheredoc-body-line\nEOF\npython3 helper.py"
	call := ToolCall{SessionID: sess.ID, ToolName: "Shell", Input: json.RawMessage(mustJSON(map[string]any{"command": command, "token": "top-secret-token"}))}
	detail, _ := e.broker.buildApprovalDetail(call, policyDecision{Risk: "high", Source: "builtin"}, toolRisk{Level: "high", Reason: "shell"})
	args := detail["args"].(string)
	if strings.Contains(args, "top-secret-token") || !strings.Contains(args, "[REDACTED]") {
		t.Fatalf("args were not redacted: %s", args)
	}
	snap, ok := detail["script_snapshot"].(map[string]any)
	if !ok {
		t.Fatal("missing script snapshot")
	}
	if !snap["heredoc"].(bool) || !strings.Contains(snap["heredoc_body"].(string), "heredoc-body-line") {
		t.Fatalf("heredoc snapshot: %+v", snap)
	}
	files, _ := snap["referenced_files"].([]map[string]any)
	if len(files) != 1 || files[0]["path"] != "helper.py" {
		t.Fatalf("referenced files: %+v", snap["referenced_files"])
	}
	preview, _ := files[0]["preview"].(string)
	if !strings.Contains(preview, "helper") || strings.Contains(preview, "supersecret") {
		t.Fatalf("referenced file preview not redacted: %s", preview)
	}
	if snap["incomplete"].(bool) {
		t.Fatalf("expected complete snapshot: %+v", snap)
	}
	// Oversized referenced file marks the snapshot incomplete instead of loading it.
	if err := os.WriteFile(filepath.Join(ws, "big.py"), bytes.Repeat([]byte("a"), 70*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	call.Input = json.RawMessage(`{"command":"python3 big.py"}`)
	detail, _ = e.broker.buildApprovalDetail(call, policyDecision{Risk: "high"}, toolRisk{Level: "high"})
	snap = detail["script_snapshot"].(map[string]any)
	if !snap["incomplete"].(bool) {
		t.Fatalf("oversized reference should mark incomplete: %+v", snap)
	}
}

func TestPhase3TrafficProxyCaptureHTTPSIsolationRedactionAndPolicy(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled = true
	traffic.Listen = "127.0.0.1:0"
	traffic.MaxBodyBytes = 1024 * 1024
	applySetting(t, e, "traffic", traffic)

	sess1, err := e.CreateSessionWithRole("traffic1", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	sess2, err := e.CreateSessionWithRole("traffic2", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	proxyURL, caPath, ok := e.eco.proxyEndpoint(sess1.ID)
	if !ok || caPath == "" {
		t.Fatalf("proxy endpoint unavailable: %q %q", proxyURL, caPath)
	}
	client := proxyHTTPClient(t, proxyURL, caPath)

	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"body":"secret=bravo"}`))
	}))
	defer plain.Close()
	req, _ := http.NewRequest(http.MethodGet, plain.URL+"/api?x=1", nil)
	req.Header.Set("Authorization", "Bearer topsecret-token")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("proxy GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("proxy response: %d %s", resp.StatusCode, body)
	}

	// Streaming responses are recorded after the body finishes; wait for the row.
	waitFor(t, 3*time.Second, "plain HTTP traffic record", func() bool {
		_, total, _ := e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: sess1.ID, RootSessionID: sess1.ID, Scope: "session", Host: "127.0.0.1", Limit: 10})
		return total > 0
	})
	// Search as session 1 finds the recorded exchange; session 2 is isolated.
	out := p3Execute(t, e, sess1.ID, "traffic_search", `{"host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "total:") || !strings.Contains(out.Output, "GET") {
		t.Fatalf("traffic_search: %+v", out)
	}
	entries, total, err := e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: sess1.ID, RootSessionID: sess1.ID, Scope: "session", Host: "127.0.0.1", Limit: 10})
	if err != nil || total < 1 || len(entries) < 1 {
		t.Fatalf("recorded entries: total=%d err=%v", total, err)
	}
	var entry blackboard.AgentTrafficEntry
	for _, item := range entries {
		if strings.Contains(item.URL, "/api?x=1") {
			entry = item
			break
		}
	}
	if entry.ID == 0 {
		t.Fatalf("expected /api exchange, got %+v", entries)
	}
	if entry.SessionID != sess1.ID || entry.RootSessionID != sess1.ID {
		t.Fatalf("traffic session attribution: %+v", entry)
	}
	if !strings.Contains(entry.ReqHeadersJSON, "[REDACTED]") || strings.Contains(entry.ReqHeadersJSON, "topsecret") {
		t.Fatalf("authorization header not redacted: %s", entry.ReqHeadersJSON)
	}
	if strings.Contains(entry.RespPreview, "bravo") || !entry.Redacted {
		t.Fatalf("response preview not redacted: %+v", entry)
	}
	// traffic_get returns headers + @blob hint; traffic_blob returns the body.
	out = p3Execute(t, e, sess1.ID, "traffic_get", mustJSON(map[string]any{"id": entry.ID}))
	if out.IsError || !strings.Contains(out.Output, "@blob sha256=") || !strings.Contains(out.Output, "request_headers") {
		t.Fatalf("traffic_get: %+v", out)
	}
	full, ok, _ := e.board.GetAgentTraffic(entry.ID)
	if !ok || full.RespBodySHA256 == "" {
		t.Fatalf("entry body sha missing: %+v", full)
	}
	out = p3Execute(t, e, sess1.ID, "traffic_blob", mustJSON(map[string]any{"sha256": full.RespBodySHA256, "offset": 0, "length": 64}))
	if out.IsError || !strings.Contains(out.Output, "encoding: text") || !strings.Contains(out.Output, "ok") {
		t.Fatalf("traffic_blob: %+v", out)
	}
	// Isolation: session 2 default scope sees nothing and cannot read by id/hash.
	out = p3Execute(t, e, sess2.ID, "traffic_search", `{"host":"127.0.0.1"}`)
	if !strings.Contains(out.Output, "total: 0") {
		t.Fatalf("session isolation failed: %s", out.Output)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_get", mustJSON(map[string]any{"id": entry.ID}))
	if out.Status != "denied" {
		t.Fatalf("cross-session get should be denied: %+v", out)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_blob", mustJSON(map[string]any{"sha256": full.RespBodySHA256}))
	if out.Status != "denied" {
		t.Fatalf("cross-session blob should be denied: %+v", out)
	}
	out = p3Execute(t, e, sess2.ID, "traffic_search", `{"scope":"global","host":"127.0.0.1"}`)
	if !strings.Contains(out.Output, "total:") || strings.Contains(out.Output, "total: 0") {
		t.Fatalf("explicit global scope should see traffic: %s", out.Output)
	}

	// HTTPS capture through the core CA.
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("tls-body-captured"))
	}))
	defer tlsServer.Close()
	resp, err = client.Get(tlsServer.URL + "/secure")
	if err != nil {
		t.Fatalf("HTTPS through proxy: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "tls-body-captured") {
		t.Fatalf("HTTPS response: %d %s", resp.StatusCode, body)
	}
	// The proxy streams the response and writes the traffic record after the
	// upstream body finishes; wait for that asynchronous record.
	waitFor(t, 3*time.Second, "HTTPS traffic record", func() bool {
		entries, _, _ = e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: sess1.ID, RootSessionID: sess1.ID, Scope: "session", Host: "127.0.0.1", Limit: 20})
		for _, item := range entries {
			if item.Scheme == "https" && strings.Contains(item.URL, "/secure") && strings.Contains(item.RespPreview, "tls-body-captured") {
				return true
			}
		}
		return false
	})
	entries, _, _ = e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: sess1.ID, RootSessionID: sess1.ID, Scope: "session", Host: "127.0.0.1", Limit: 20})
	foundTLS := false
	for _, item := range entries {
		if item.Scheme == "https" && strings.Contains(item.URL, "/secure") && strings.Contains(item.RespPreview, "tls-body-captured") {
			foundTLS = true
		}
	}
	if !foundTLS {
		t.Fatalf("HTTPS exchange not captured: %+v", entries)
	}

	// Disabled capture: proxy stays up (policy) but no new rows are stored.
	traffic.Enabled = false
	applySetting(t, e, "traffic", traffic)
	beforeStats, _ := e.board.AgentTrafficStats()
	proxyURL, caPath, ok = e.eco.proxyEndpoint(sess1.ID)
	if !ok {
		t.Fatal("proxy stopped after disabling capture")
	}
	client = proxyHTTPClient(t, proxyURL, caPath)
	resp, err = client.Get(plain.URL + "/not-recorded")
	if err != nil {
		t.Fatalf("disabled-capture request failed: %v", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	afterStats, _ := e.board.AgentTrafficStats()
	if afterStats.Entries != beforeStats.Entries {
		t.Fatalf("capture disabled but entries grew: %d -> %d", beforeStats.Entries, afterStats.Entries)
	}

	// Unified network policy blocks loopback when not explicitly allowed.
	network := e.broker.networkSettings()
	network.AllowPrivate = false
	applySetting(t, e, "network", network)
	proxyURL, caPath, ok = e.eco.proxyEndpoint(sess1.ID)
	if !ok {
		t.Fatal("proxy unavailable after network policy update")
	}
	client = proxyHTTPClient(t, proxyURL, caPath)
	resp, err = client.Get(plain.URL + "/blocked")
	if err == nil {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 from network policy, got %d %s", resp.StatusCode, body)
		}
	}
}

func proxyHTTPClient(t *testing.T, proxyURL, caPath string) *http.Client {
	t.Helper()
	u, err := url.Parse(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if pem, err := os.ReadFile(caPath); err == nil {
		pool.AppendCertsFromPEM(pem)
	}
	tr := &http.Transport{
		Proxy:           http.ProxyURL(u),
		TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}
}

func TestPhase3CustomToolsAllKindsValidationAndAPI(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	solver, err := e.CreateSessionWithRole("custom solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	addAllowRule(t, e, "allow-custom-tools", "custom__*", "", 100)

	// command: {param} is shell-escaped.
	cmdTool, err := validateCustomToolSpec(blackboard.AgentCustomTool{
		Key: "cmd1", Kind: "command", Template: "echo {msg}", Description: "cmd",
		InputSchemaJSON: `{"type":"object","properties":{"msg":{"type":"string"}},"required":["msg"]}`, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentCustomTool(cmdTool); err != nil {
		t.Fatal(err)
	}
	out := p3Execute(t, e, solver.ID, "custom__cmd1", `{"msg":"a; echo injected"}`)
	if out.IsError || !strings.Contains(out.Output, "a; echo injected") {
		t.Fatalf("command custom tool: %+v", out)
	}
	if strings.Contains(out.Output, "\ninjected\n") {
		t.Fatalf("shell injection was not quoted: %s", out.Output)
	}
	// Missing required parameter is rejected by schema validation.
	out = p3Execute(t, e, solver.ID, "custom__cmd1", `{}`)
	if !out.IsError || !strings.Contains(out.Output, "missing required field") {
		t.Fatalf("schema validation: %+v", out)
	}

	// script: stdin JSON + COBBLE_PARAM_* env.
	scriptTool, err := validateCustomToolSpec(blackboard.AgentCustomTool{
		Key: "py1", Kind: "script", Template: "import json,sys,os\np=json.load(sys.stdin)\nprint('got', p['n'], os.environ.get('COBBLE_PARAM_N'))\n",
		InputSchemaJSON: `{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentCustomTool(scriptTool); err != nil {
		t.Fatal(err)
	}
	out = p3Execute(t, e, solver.ID, "custom__py1", `{"n":7}`)
	if out.IsError || !strings.Contains(out.Output, "got 7 7") {
		t.Fatalf("script custom tool: %+v", out)
	}

	// http: template substitution, secret header ref and unified network policy.
	secretSeen := ""
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secretSeen = r.Header.Get("X-Api-Key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"echo":"hello-http"}`))
	}))
	defer ts.Close()
	httpTool, err := validateCustomToolSpec(blackboard.AgentCustomTool{
		Key: "http1", Kind: "http", HTTPMethod: "GET", HTTPURL: ts.URL + "/{path}",
		HTTPHeadersJSON: `{"X-Api-Key":"{key}"}`,
		InputSchemaJSON: `{"type":"object","properties":{"path":{"type":"string"},"key":{"type":"string"}},"required":["path","key"]}`, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentCustomTool(httpTool); err != nil {
		t.Fatal(err)
	}
	out = p3Execute(t, e, solver.ID, "custom__http1", `{"path":"a/b","key":"k1"}`)
	if out.IsError || !strings.Contains(out.Output, "hello-http") || secretSeen != "k1" {
		t.Fatalf("http custom tool: %+v (secret=%q)", out, secretSeen)
	}
	// http with empty schema is rejected.
	if _, err := validateCustomToolSpec(blackboard.AgentCustomTool{
		Key: "badhttp", Kind: "http", HTTPMethod: "GET", HTTPURL: ts.URL,
		InputSchemaJSON: `{"type":"object","properties":{}}`,
	}); err == nil {
		t.Fatal("http tool without schema properties should be rejected")
	}
	// Placeholder not declared in schema is rejected.
	if _, err := validateCustomToolSpec(blackboard.AgentCustomTool{
		Key: "badph", Kind: "http", HTTPMethod: "GET", HTTPURL: ts.URL + "/{missing}",
		InputSchemaJSON: `{"type":"object","properties":{"other":{"type":"string"}}}`,
	}); err == nil {
		t.Fatal("undeclared placeholder should be rejected")
	}
	// SSRF policy blocks loopback when private addresses are not allowed.
	network := e.broker.networkSettings()
	network.AllowPrivate = false
	applySetting(t, e, "network", network)
	out = p3Execute(t, e, solver.ID, "custom__http1", `{"path":"blocked","key":"k"}`)
	if out.Status != "denied" || !strings.Contains(out.Output, "network policy") {
		t.Fatalf("SSRF policy for custom http: %+v", out)
	}
	network.AllowPrivate = true
	applySetting(t, e, "network", network)

	// shell declaration: only appended to the Shell description, never executed.
	if _, err := e.board.UpsertAgentCustomTool(blackboard.AgentCustomTool{
		Key: "shelldecl", Kind: "shell", Template: "jq . <<< import", Description: "decl", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	var shellDesc string
	for _, item := range BuildTools(e.broker, solver.ID, "r", "t", "l", "solver") {
		if item.Name() == "Shell" {
			shellDesc = item.Description() + item.Prompt()
		}
	}
	if !strings.Contains(shellDesc, "shelldecl") {
		t.Fatalf("shell declaration not appended to Shell description: %s", shellDesc)
	}
	out = p3Execute(t, e, solver.ID, "custom__shelldecl", `{}`)
	if !out.IsError || !strings.Contains(out.Output, "not executable") {
		t.Fatalf("shell custom tool execution: %+v", out)
	}

	// CRUD + test API through core HTTP.
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	postJSON := func(method, path, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var decoded map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&decoded)
		return resp.StatusCode, decoded
	}
	status, created := postJSON(http.MethodPost, "/api/v1/agent/tools/custom", `{
		"key":"api1","name":"API tool","description":"api","kind":"command","template":"echo {x}",
		"input_schema":{"type":"object","properties":{"x":{"type":"string"}},"required":["x"]},"roles":["solver"],"enabled":true
	}`)
	if status != http.StatusCreated {
		t.Fatalf("create custom tool status=%d body=%v", status, created)
	}
	status, listResp := postJSON(http.MethodGet, "/api/v1/agent/tools/custom", "")
	if status != 200 || len(listResp["tools"].([]any)) < 4 {
		t.Fatalf("list custom tools: %d %v", status, listResp)
	}
	status, updated := postJSON(http.MethodPut, "/api/v1/agent/tools/custom/api1", `{
		"name":"API tool 2","description":"api2","kind":"command","template":"echo {x}2",
		"input_schema":{"type":"object","properties":{"x":{"type":"string"}}},"roles":["solver"],"enabled":true,"deferred":true
	}`)
	if status != 200 || updated["tool"].(map[string]any)["deferred"] != true {
		t.Fatalf("update custom tool: %d %v", status, updated)
	}
	// Deferred tool hidden until tool_search unlocks it; then visible.
	if hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "solver"), "custom__api1") {
		t.Fatal("deferred custom tool should be hidden before unlock")
	}
	out = p3Execute(t, e, solver.ID, "tool_search", `{"query":"api1"}`)
	if out.IsError || !strings.Contains(out.Output, "custom__api1") {
		t.Fatalf("tool_search unlock: %+v", out)
	}
	if !hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "solver"), "custom__api1") {
		t.Fatal("unlocked deferred tool should be visible")
	}
	status, tested := postJSON(http.MethodPost, "/api/v1/agent/tools/custom/test", `{
		"tool":{"key":"unsaved","name":"unsaved","description":"u","kind":"command","template":"echo {x}",
		"input_schema":{"type":"object","properties":{"x":{"type":"string"}}},"roles":["command"],"enabled":true},
		"input":{"x":"from-test"}
	}`)
	if status != 200 {
		t.Fatalf("test custom tool status=%d body=%v", status, tested)
	}
	tr := tested["tool_run"].(map[string]any)
	if tr["is_error"].(bool) || !strings.Contains(tr["output"].(string), "from-test") {
		t.Fatalf("test custom tool output: %v", tr)
	}
	status, _ = postJSON(http.MethodDelete, "/api/v1/agent/tools/custom/api1", "")
	if status != 200 {
		t.Fatalf("delete custom tool status=%d", status)
	}
}

func TestPhase3SkillsLibraryVisibilityZipUploadAndMCPGating(t *testing.T) {
	skillsDir := t.TempDir()
	t.Setenv("COBBLE_SKILLS_DIR", skillsDir)
	e := phase3Engine(t, nil)
	solver, err := e.CreateSessionWithRole("skill solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	// Create a skill with frontmatter + script.
	if err := e.eco.skills.createSkill("api-recon", "---\nname: api-recon\ndescription: Recon helper\nmcps:\n  - testsrv\nallowed-tools:\n  - WebFetch\n---\n\n# API recon body\nUse WebFetch and traffic_search.\n"); err != nil {
		t.Fatal(err)
	}
	if err := e.eco.skills.writeSkillFile("api-recon", "scripts/hello.py", "print('skill-script')\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentMCPServer(blackboard.AgentMCPServer{
		Name: "testsrv", Transport: "stdio", Command: "echo", Enabled: true, TimeoutSeconds: 5,
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.board.ReplaceAgentMCPTools("testsrv", []blackboard.AgentMCPTool{{
		ServerName: "testsrv", Name: "echo", Description: "echo tool", InputSchemaJSON: `{"type":"object","properties":{}}`,
		AnnotationsJSON: `{"readOnlyHint":true}`,
	}}); err != nil {
		t.Fatal(err)
	}
	// Gated MCP server is hidden before the skill is loaded.
	if hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "solver"), "mcp__testsrv__echo") {
		t.Fatal("gated MCP tool must be hidden before skill load")
	}
	out := p3Execute(t, e, solver.ID, "Skill", `{}`)
	if out.IsError || !strings.Contains(out.Output, "api-recon") {
		t.Fatalf("Skill list: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "Skill", `{"name":"api-recon"}`)
	if out.IsError || !strings.Contains(out.Output, "API recon body") || !strings.Contains(out.Output, "unlocked_mcps: testsrv") {
		t.Fatalf("Skill load: %+v", out)
	}
	if extractEvidenceID(out.Output) != "" {
		t.Fatalf("Skill load must not create t evidence: %s", out.Output)
	}
	// Materialized copy inside the session and MCP unlocked for this session.
	if _, err := os.Stat(filepath.Join(e.sessionDir(solver.ID), "skills", "api-recon", "scripts", "hello.py")); err != nil {
		t.Fatalf("skill files not materialized: %v", err)
	}
	if !hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "solver"), "mcp__testsrv__echo") {
		t.Fatal("MCP tool should be visible after skill load")
	}
	if hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "solver"), "mcp__testsrv__missing") {
		t.Fatal("unexpected MCP tool visibility")
	}
	usage, _ := e.board.ListAgentSkillUsage()
	if len(usage) != 1 || usage[0].Calls != 1 {
		t.Fatalf("skill usage: %+v", usage)
	}
	// Resource read.
	out = p3Execute(t, e, solver.ID, "Skill", `{"name":"api-recon","resource":"scripts/hello.py"}`)
	if out.IsError || !strings.Contains(out.Output, "skill-script") {
		t.Fatalf("Skill resource: %+v", out)
	}
	// Unknown skill records a miss and fails.
	out = p3Execute(t, e, solver.ID, "Skill", `{"name":"nope"}`)
	if !out.IsError {
		t.Fatalf("unknown skill should fail: %+v", out)
	}
	usage, _ = e.board.ListAgentSkillUsage()
	misses := 0
	for _, u := range usage {
		misses += u.Misses
	}
	if misses != 1 {
		t.Fatalf("expected 1 miss: %+v", usage)
	}
	// Visibility: restrict to command -> solver cannot see/load it.
	if err := e.board.UpsertAgentSkillMeta(blackboard.AgentSkillMeta{Skill: "api-recon", RolesJSON: `["command"]`}); err != nil {
		t.Fatal(err)
	}
	out = p3Execute(t, e, solver.ID, "Skill", `{"name":"api-recon"}`)
	if !out.IsError || !strings.Contains(out.Output, "not available") {
		t.Fatalf("hidden skill should not load for solver: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "Skill", `{}`)
	if strings.Contains(out.Output, "api-recon") {
		t.Fatalf("restricted skill listed for solver: %s", out.Output)
	}
	if err := e.board.UpsertAgentSkillMeta(blackboard.AgentSkillMeta{Skill: "api-recon", RolesJSON: `[]`}); err != nil {
		t.Fatal(err)
	}
	// Resource path traversal is refused.
	out = p3Execute(t, e, solver.ID, "Skill", `{"name":"api-recon","resource":"../../secret.txt"}`)
	if !out.IsError {
		t.Fatalf("resource traversal should fail: %+v", out)
	}
	// Zip upload: valid archive with common top-level dir.
	makeZip := func(entries map[string]string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range entries {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(content))
		}
		_ = zw.Close()
		return buf.Bytes()
	}
	valid := makeZip(map[string]string{
		"zipskill/SKILL.md":           "---\nname: zipskill\ndescription: zipped\n---\n\nzip body\n",
		"zipskill/scripts/thing.py":   "print('zipped-script')\n",
		"zipskill/references/more.md": "notes",
	})
	files, err := e.eco.skills.importZip("zipskill", valid, false)
	if err != nil || files < 3 {
		t.Fatalf("import valid zip: files=%d err=%v", files, err)
	}
	if _, ok := e.eco.skills.get("zipskill"); !ok {
		t.Fatal("imported skill not loadable")
	}
	if _, err := e.eco.skills.importZip("zipskill", valid, false); err == nil {
		t.Fatal("import over existing skill without overwrite should fail")
	}
	if _, err := e.eco.skills.importZip("zipskill2", makeZip(map[string]string{"../evil.txt": "x", "SKILL.md": "---\nname: zipskill2\n---\nbody"}), false); err == nil {
		t.Fatal("zip-slip entry should be rejected")
	}
	if _, err := e.eco.skills.importZip("zipskill3", makeZip(map[string]string{"SKILL.md": "---\nname: zipskill3\n---\nbody", ".hidden": "x"}), false); err == nil {
		t.Fatal("hidden file entry should be rejected")
	}
	if _, err := e.eco.skills.importZip("zipskill4", makeZip(map[string]string{"scripts/x.py": "print(1)"}), false); err == nil {
		t.Fatal("zip without root SKILL.md should be rejected")
	}
	if err := e.eco.skills.createSkill("bad name!", ""); err == nil {
		t.Fatal("invalid skill name should be rejected")
	}
	// Rename keeps frontmatter in sync.
	if err := e.eco.skills.renameSkill("zipskill", "zipskill-renamed"); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.eco.skills.get("zipskill-renamed"); !ok {
		t.Fatal("renamed skill not loadable")
	}
}

func TestPhase3WebSearchPTYAndBrowserGating(t *testing.T) {
	e := phase3Engine(t, nil)
	solver, err := e.CreateSessionWithRole("web solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	// WebSearch unconfigured -> explicit error, never fabricated results.
	out := p3Execute(t, e, solver.ID, "web_search", `{"query":"ctf"}`)
	if !out.IsError || !strings.Contains(out.Output, "not configured") {
		t.Fatalf("web_search unconfigured: %+v", out)
	}
	allowPrivateNetwork(t, e)
	searchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer search-key" {
			http.Error(w, "missing key", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"items":[{"title":"CTF One","url":"https://example.test/one","snippet":"first result"},{"title":"CTF Two","url":"https://example.test/two","snippet":"second result"}]}}`))
	}))
	defer searchServer.Close()
	// Create the secret through the core write-only secret store path is covered
	// at the API layer; here use an env reference so no plaintext is stored.
	t.Setenv("COBBLE_TEST_SEARCH_KEY", "search-key")
	ws := e.broker.webSearchSettings()
	ws.Backend, ws.Endpoint, ws.Method, ws.APIKeySecret = "http", searchServer.URL, "GET", "env:COBBLE_TEST_SEARCH_KEY"
	ws.ResultPath, ws.MaxResults, ws.TimeoutSeconds = "data.items", 5, 10
	applySetting(t, e, "web_search", ws)
	out = p3Execute(t, e, solver.ID, "web_search", `{"query":"ctf web","max_results":1}`)
	if out.IsError || !strings.Contains(out.Output, "CTF One") || strings.Contains(out.Output, "CTF Two") {
		t.Fatalf("web_search configured: %+v", out)
	}

	// PTY tools: default open/send require approval; read/list are polling and
	// never create t evidence.
	dec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "shell_open", Input: json.RawMessage(`{}`)}, solver)
	if !dec.Approval {
		t.Fatalf("shell_open should require approval: %+v", dec)
	}
	if !researchPollingTool("shell_read") || !researchPollingTool("shell_list") || researchPollingTool("shell_send") {
		t.Fatal("PTY polling classification mismatch")
	}
	addAllowRule(t, e, "allow-pty", "shell_*", "", 100)
	out = p3Execute(t, e, solver.ID, "shell_open", `{"command":"cat"}`)
	if out.IsError || !strings.Contains(out.Output, "pty_session_id: pty-") {
		t.Fatalf("shell_open: %+v", out)
	}
	ptyID := strings.TrimSpace(strings.SplitN(strings.SplitN(out.Output, "pty_session_id: ", 2)[1], "\n", 2)[0])
	out = p3Execute(t, e, solver.ID, "shell_send", mustJSON(map[string]any{"session_id": ptyID, "data": "hello-pty"}))
	if out.IsError || !strings.Contains(out.Output, "hello-pty") {
		t.Fatalf("shell_send: %+v", out)
	}
	if extractEvidenceID(out.Output) == "" {
		t.Fatalf("shell_send should create t evidence: %s", out.Output)
	}
	out = p3Execute(t, e, solver.ID, "shell_read", mustJSON(map[string]any{"session_id": ptyID, "wait_ms": 50}))
	if out.IsError || extractEvidenceID(out.Output) != "" {
		t.Fatalf("shell_read poll: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "shell_list", `{}`)
	if out.IsError || !strings.Contains(out.Output, ptyID) || extractEvidenceID(out.Output) != "" {
		t.Fatalf("shell_list: %+v", out)
	}
	out = p3Execute(t, e, solver.ID, "shell_close", mustJSON(map[string]any{"session_id": ptyID}))
	if out.IsError {
		t.Fatalf("shell_close: %+v", out)
	}
	// Session cleanup kills remaining PTYs (open another and end the session).
	out = p3Execute(t, e, solver.ID, "shell_open", `{"command":"cat"}`)
	if !out.IsError {
		ptyID = strings.TrimSpace(strings.SplitN(strings.SplitN(out.Output, "pty_session_id: ", 2)[1], "\n", 2)[0])
		e.eco.cleanupSession(solver.ID)
		if s := e.eco.pty.find(solver.ID, ptyID); s != nil {
			t.Fatal("PTY not removed by session cleanup")
		}
	}

	// Browser: policy gating; real runtime when available, explicit error otherwise.
	browserEval := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "browser", Input: json.RawMessage(`{"action":"eval","js":"1"}`)}, solver)
	if !browserEval.Approval {
		t.Fatalf("browser eval should be ask: %+v", browserEval)
	}
	browserOpen := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "browser", Input: json.RawMessage(`{"action":"open","url":"http://127.0.0.1/"}`)}, solver)
	if browserOpen.Approval || browserOpen.Deny != "" {
		t.Fatalf("browser open should be allow: %+v", browserOpen)
	}
	script := filepath.Join(e.cfg.RepoRoot, "scripts", "agent_browser.mjs")
	nodeBin, nodeErr := exec.LookPath("node")
	_, pwErr := os.Stat(filepath.Join(e.cfg.RepoRoot, "frontend", "node_modules", "playwright-core", "package.json"))
	if nodeErr != nil || pwErr != nil {
		t.Log("browser runtime (node/playwright-core) absent; skipping live browser assertion")
	} else {
		_ = nodeBin
		htmlServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>CTF Browser Fixture</title></head><body><h1>hi-browser</h1><a href="/next">next</a></body></html>`))
		}))
		defer htmlServer.Close()
		out = p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": htmlServer.URL}))
		if out.IsError {
			low := strings.ToLower(out.Output)
			if strings.Contains(low, "playwright") || strings.Contains(low, "executable") || strings.Contains(low, "browser") && strings.Contains(low, "unavailable") {
				t.Skipf("browser runtime unavailable in this environment: %s", out.Output)
			}
			t.Fatalf("browser open failed: %+v", out)
		}
		if !strings.Contains(out.Output, "CTF Browser Fixture") {
			t.Fatalf("browser open output: %s", out.Output)
		}
		out = p3Execute(t, e, solver.ID, "browser", `{"action":"snapshot"}`)
		if out.IsError || !strings.Contains(out.Output, "hi-browser") || !strings.Contains(out.Output, "/next") {
			t.Fatalf("browser snapshot: %+v", out)
		}
		out = p3Execute(t, e, solver.ID, "browser", `{"action":"close"}`)
		if out.IsError {
			t.Fatalf("browser close: %+v", out)
		}
		_ = script
	}
}

func TestPhase3TrafficCapturesWebFetchShellCustomAndBrowser(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	traffic := e.broker.trafficSettings()
	traffic.Enabled, traffic.Listen = true, "127.0.0.1:0"
	applySetting(t, e, "traffic", traffic)
	solver, err := e.CreateSessionWithRole("capture solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><head><title>Capture Fixture</title></head><body>capture-marker " + r.URL.Path + "</body></html>"))
	}))
	defer server.Close()
	// WebFetch goes through the governed client -> core proxy -> recorded.
	out := p3Execute(t, e, solver.ID, "WebFetch", mustJSON(map[string]any{"url": server.URL + "/webfetch"}))
	if out.IsError || !strings.Contains(out.Output, "capture-marker") {
		t.Fatalf("WebFetch capture: %+v", out)
	}
	// Shell curl gets the proxy/CA environment and is recorded under this session.
	addAllowRule(t, e, "allow-shell-curl", "Shell", "^curl ", 100)
	out = p3Execute(t, e, solver.ID, "Shell", mustJSON(map[string]any{"command": "curl -sS " + server.URL + "/shell-capture"}))
	if out.IsError || !strings.Contains(out.Output, "/shell-capture") {
		t.Fatalf("Shell curl capture: %+v", out)
	}
	// Custom HTTP tool is recorded too.
	httpTool, err := validateCustomToolSpec(blackboard.AgentCustomTool{
		Key: "httpcap", Kind: "http", HTTPMethod: "GET", HTTPURL: server.URL + "/custom-capture",
		InputSchemaJSON: `{"type":"object","properties":{"x":{"type":"string"}}}`, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentCustomTool(httpTool); err != nil {
		t.Fatal(err)
	}
	addAllowRule(t, e, "allow-customcap", "custom__*", "", 100)
	out = p3Execute(t, e, solver.ID, "custom__httpcap", `{"x":"1"}`)
	if out.IsError || !strings.Contains(out.Output, "capture-marker") {
		t.Fatalf("custom HTTP capture: %+v", out)
	}
	// Browser traffic through the core proxy (loopback forced via launch args).
	if _, err := exec.LookPath("node"); err == nil {
		if _, err := os.Stat(filepath.Join(e.cfg.RepoRoot, "frontend", "node_modules", "playwright-core", "package.json")); err == nil {
			out = p3Execute(t, e, solver.ID, "browser", mustJSON(map[string]any{"action": "open", "url": server.URL + "/browser-capture"}))
			if out.IsError {
				t.Logf("browser capture skipped: %s", truncateText(out.Output, 200))
			} else {
				_ = p3Execute(t, e, solver.ID, "browser", `{"action":"close"}`)
			}
		}
	}
	waitFor(t, 3*time.Second, "webfetch/shell/custom traffic records", func() bool {
		rows, _, _ := e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: solver.ID, RootSessionID: solver.ID, Scope: "session", Host: "127.0.0.1", Limit: 50})
		seen := map[string]bool{}
		for _, item := range rows {
			seen[item.Path] = true
		}
		return seen["/webfetch"] && seen["/shell-capture"] && seen["/custom-capture"]
	})
	entries, _, err := e.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{SessionID: solver.ID, RootSessionID: solver.ID, Scope: "session", Host: "127.0.0.1", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, item := range entries {
		paths[item.Path] = true
	}
	for _, want := range []string{"/webfetch", "/shell-capture", "/custom-capture"} {
		if !paths[want] {
			t.Fatalf("traffic missing %s capture; paths=%v entries=%+v", want, paths, entries)
		}
	}
	// Browser capture depends on Chromium honoring --proxy-server. Some hosts
	// ship an enterprise Chromium proxy policy (e.g. managed proxy.json) that
	// overrides command-line proxy flags and bypasses private ranges; record the
	// limitation instead of failing the deterministic suite there.
	if paths["/browser-capture"] {
		t.Log("browser traffic captured via core proxy")
	} else {
		t.Log("browser traffic not attributable through the core proxy on this host (Chromium managed proxy policy may override --proxy-server)")
	}
	// traffic_search over session finds by URL/body keyword.
	out = p3Execute(t, e, solver.ID, "traffic_search", `{"query":"capture-marker","host":"127.0.0.1"}`)
	if out.IsError || !strings.Contains(out.Output, "/shell-capture") {
		t.Fatalf("traffic_search body keyword: %+v", out)
	}
}

func TestPhase3DeviceAdapterContract(t *testing.T) {
	e := phase3Engine(t, nil)
	solver, err := e.CreateSessionWithRole("device solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	// Default risk: device/frida writes ask; reads allow.
	dec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "device_install", Input: json.RawMessage(`{"apk_path":"workspace/a.apk"}`)}, solver)
	if !dec.Approval {
		t.Fatalf("device_install should require approval: %+v", dec)
	}
	dec = e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "device_info", Input: json.RawMessage(`{}`)}, solver)
	if dec.Approval || dec.Deny != "" {
		t.Fatalf("device_info should be allowed: %+v", dec)
	}
	// Managed Frida actions now run through the core Frida session manager.
	// They use the real (injectable) adb/frida CLI boundary; the old
	// "not available in the phase-3 core adapter" placeholder is gone.
	fridaRunner := newFakeFridaRunner()
	installFakeFrida(t, e, fridaRunner)
	addAllowRule(t, e, "allow-frida", "frida_*", "", 100)
	out := p3Execute(t, e, solver.ID, "frida_spawn", `{"package_name":"com.example.app"}`)
	if out.IsError || !strings.Contains(out.Output, "session_id: fs_") || strings.Contains(out.Output, "not available in the phase-3 core adapter") {
		t.Fatalf("frida_spawn contract: %+v", out)
	}
	if fridaRunner.startCount() != 1 {
		t.Fatalf("frida_spawn must manage a real Frida CLI process: starts=%d", fridaRunner.startCount())
	}
	if stopped := p3Execute(t, e, solver.ID, "frida_stop", fridaJSONSessionID(fridaSessionIDFromOutput(t, out.Output))); stopped.IsError {
		t.Fatalf("frida_stop contract: %+v", stopped)
	}
	// jadx class name / path validation happens before any external command.
	out = p3Execute(t, e, solver.ID, "reverse_jadx_class", `{"path":"../etc/passwd","class_name":"a.b"}`)
	if !out.IsError {
		t.Fatalf("jadx path escape should fail: %+v", out)
	}
}
