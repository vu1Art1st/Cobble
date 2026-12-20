package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/secretstore"
)

// TestPhase3MCPStdioHelperProcess is the local stdio MCP fixture. It only runs
// when launched by the MCP client with GO_WANT_COBBLE_MCP_HELPER=1.
func TestPhase3MCPStdioHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_COBBLE_MCP_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	tools := []map[string]any{
		mcpFixtureTool("echo", "Echo text", true, nil),
		mcpFixtureTool("mutate", "Mutating action", false, nil),
		mcpFixtureTool("slow", "Sleeps", false, nil),
	}
	for sc.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue // notification
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": "2025-06-18", "serverInfo": map[string]any{"name": "cobble-stdio-fixture"},
				"capabilities": map[string]any{"tools": map[string]any{}},
			}
		case "tools/list":
			result = map[string]any{"tools": tools}
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &params)
			text, _ := params.Arguments["text"].(string)
			switch params.Name {
			case "echo":
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": "echo:" + text}}, "isError": false}
			case "mutate":
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": "mutated:" + text}}, "isError": false}
			case "slow":
				time.Sleep(2 * time.Second)
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": "late"}}, "isError": false}
			default:
				enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "tool not found"}})
				continue
			}
		default:
			enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
			continue
		}
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
	os.Exit(0)
}

func mcpFixtureTool(name, desc string, readOnly bool, annotations map[string]any) map[string]any {
	ann := map[string]any{}
	if readOnly {
		ann["readOnlyHint"] = true
	}
	for k, v := range annotations {
		ann[k] = v
	}
	return map[string]any{
		"name": name, "description": desc, "annotations": ann,
		"inputSchema": map[string]any{
			"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}},
		},
	}
}

func mcpFixtureTools() []map[string]any {
	return []map[string]any{
		mcpFixtureTool("echo", "Echo text", true, nil),
		mcpFixtureTool("mutate", "Mutating action", false, nil),
	}
}

// ---- Streamable HTTP MCP fixture ----

func newStreamableMCPFixture(t *testing.T, requireToken string) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	sessionSeen := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requireToken != "" && r.Header.Get("X-Token") != requireToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		mu.Lock()
		if req.Method != "initialize" {
			if r.Header.Get("Mcp-Session-Id") != "mcp-session-1" || sessionSeen != "mcp-session-1" {
				mu.Unlock()
				http.Error(w, "missing session id", http.StatusBadRequest)
				return
			}
		}
		if req.Method == "initialize" {
			sessionSeen = "mcp-session-1"
		}
		mu.Unlock()
		var result any
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "mcp-session-1")
			result = map[string]any{"protocolVersion": "2025-06-18", "serverInfo": map[string]any{"name": "http-fixture"}, "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": mcpFixtureTools()}
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &params)
			text, _ := params.Arguments["text"].(string)
			if params.Name == "echo" {
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": "http-echo:" + text}}, "isError": false, "structuredContent": map[string]any{"len": len(text)}}
			} else {
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": "http-mutated:" + text}}, "isError": false}
			}
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// ---- legacy HTTP+SSE MCP fixture ----

func newSSEMCPFixture(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	stream := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "no flush", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, "event: endpoint\ndata: /messages?session=sse-1\n\n")
			flusher.Flush()
			for {
				select {
				case msg := <-stream:
					fmt.Fprintf(w, "event: message\ndata: %s\n\n", msg)
					flusher.Flush()
				case <-r.Context().Done():
					return
				}
			}
		case "/messages":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			if len(req.ID) == 0 || string(req.ID) == "null" {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			var result any
			switch req.Method {
			case "initialize":
				result = map[string]any{"protocolVersion": "2025-06-18", "serverInfo": map[string]any{"name": "sse-fixture"}, "capabilities": map[string]any{}}
			case "tools/list":
				result = map[string]any{"tools": mcpFixtureTools()}
			case "tools/call":
				var params struct {
					Name      string         `json:"name"`
					Arguments map[string]any `json:"arguments"`
				}
				_ = json.Unmarshal(req.Params, &params)
				text, _ := params.Arguments["text"].(string)
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": "sse-echo:" + text}}, "isError": false}
			default:
				result = map[string]any{}
			}
			payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			mu.Lock()
			stream <- string(payload)
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func phase3EngineWithSecrets(t *testing.T, mutate func(*Config)) (*Engine, *secretstore.Store) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bb, err := blackboard.Open(filepath.Join(dir, "cobble.db"))
	if err != nil {
		t.Fatalf("open board: %v", err)
	}
	key, err := secretstore.LoadOrCreateMasterKey("", filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	secrets := secretstore.New(bb, key)
	cfg := Config{
		Board: bb, SessionsDir: filepath.Join(dir, "sessions"), RepoRoot: root,
		MaxTurns: 8, MaxDuration: 30 * time.Second, MaxTokens: 512,
		MaxOutputChars: 30000, ContextTokens: 32000,
		ShellTimeout: 5 * time.Second, ShellMemMB: 512, ShellCPUSec: 20,
		ApprovalTimeout: 20 * time.Second, EnableFake: true,
		Model: "fake", ModelFormat: "openai", ModelBaseURL: "fake",
	}
	if mutate != nil {
		mutate(&cfg)
	}
	e, err := NewEngine(cfg, secrets)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	t.Cleanup(func() { e.Close(); _ = bb.Close() })
	return e, secrets
}

func TestPhase3MCPTransportsDiscoveryVisibilityApprovalAndAPI(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	solver, err := e.CreateSessionWithRole("mcp solver", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	callAPI := func(method, path, body string) (int, map[string]any) {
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
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stdioServer := map[string]any{
		"name": "stdio1", "transport": "stdio", "command": exe, "args": []string{"-test.run=TestPhase3MCPStdioHelperProcess"},
		"env": map[string]string{"GO_WANT_COBBLE_MCP_HELPER": "1"}, "enabled": true, "roles": []string{"solver"}, "timeout_seconds": 10,
	}
	body, _ := json.Marshal(stdioServer)
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers", string(body)); status != http.StatusCreated {
		t.Fatalf("create stdio mcp: %d %v", status, resp)
	}
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers/stdio1/discover", "{}"); status != 200 || resp["ok"] != true || resp["tools"].(float64) != 3 {
		t.Fatalf("discover stdio: %d %v", status, resp)
	}
	// Visibility: solver sees the server's tools; triage does not (roles binding).
	if !hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "solver"), "mcp__stdio1__echo") {
		t.Fatal("solver should see mcp__stdio1__echo")
	}
	if hasTool(BuildTools(e.broker, solver.ID, "r", "t", "l", "triage"), "mcp__stdio1__echo") {
		t.Fatal("triage must not see solver-only MCP tool")
	}
	// readOnlyHint=true -> allow; missing annotation -> ask.
	dec := e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "mcp__stdio1__echo", Input: json.RawMessage(`{"text":"x"}`)}, solver)
	if dec.Approval || dec.Deny != "" {
		t.Fatalf("mcp readOnlyHint tool should be allowed: %+v", dec)
	}
	dec = e.broker.policy(t.Context(), ToolCall{SessionID: solver.ID, ToolName: "mcp__stdio1__mutate", Input: json.RawMessage(`{"text":"x"}`)}, solver)
	if !dec.Approval {
		t.Fatalf("mcp tool without readOnlyHint should ask: %+v", dec)
	}
	out := p3Execute(t, e, solver.ID, "mcp__stdio1__echo", `{"text":"hi"}`)
	if out.IsError || !strings.Contains(out.Output, "echo:hi") {
		t.Fatalf("stdio MCP call: %+v", out)
	}
	if extractEvidenceID(out.Output) == "" {
		t.Fatalf("MCP tool call should produce t evidence: %s", out.Output)
	}
	audit, _ := e.board.ListAgentAudit(solver.ID, 200)
	sawMCPCall := false
	for _, entry := range audit {
		if entry.Action == "mcp.called" {
			sawMCPCall = true
		}
	}
	if !sawMCPCall {
		t.Fatal("MCP call not audited")
	}
	// Timeout: server timeout_seconds=1 with rule allow.
	addAllowRule(t, e, "allow-all-mcp", "mcp__*", "", 100)
	_, _ = callAPI(http.MethodPut, "/api/v1/agent/mcp/servers/stdio1", `{
		"name":"stdio1","transport":"stdio","command":"`+strings.ReplaceAll(exe, `\`, `\\`)+`","args":["-test.run=TestPhase3MCPStdioHelperProcess"],
		"env":{"GO_WANT_COBBLE_MCP_HELPER":"1"},"enabled":true,"roles":["solver"],"timeout_seconds":1
	}`)
	out = p3Execute(t, e, solver.ID, "mcp__stdio1__slow", `{}`)
	if !out.IsError || !strings.Contains(strings.ToLower(out.Output), "timed out") {
		t.Fatalf("MCP timeout: %+v", out)
	}

	// Streamable HTTP transport.
	httpFixture := newStreamableMCPFixture(t, "")
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers", mustJSON(map[string]any{
		"name": "http1", "transport": "http", "url": httpFixture.URL + "/mcp", "enabled": true, "roles": []string{"solver"}, "timeout_seconds": 10,
	})); status != http.StatusCreated {
		t.Fatalf("create http mcp: %d %v", status, resp)
	}
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers/http1/discover", "{}"); status != 200 || resp["ok"] != true || resp["tools"].(float64) != 2 {
		t.Fatalf("discover http: %d %v", status, resp)
	}
	out = p3Execute(t, e, solver.ID, "mcp__http1__echo", `{"text":"stream"}`)
	if out.IsError || !strings.Contains(out.Output, "http-echo:stream") || !strings.Contains(out.Output, "structured_content") {
		t.Fatalf("streamable HTTP MCP call: %+v", out)
	}

	// Legacy HTTP+SSE transport.
	sseFixture := newSSEMCPFixture(t)
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers", mustJSON(map[string]any{
		"name": "sse1", "transport": "sse", "url": sseFixture.URL + "/sse", "enabled": true, "roles": []string{"solver"}, "timeout_seconds": 10,
	})); status != http.StatusCreated {
		t.Fatalf("create sse mcp: %d %v", status, resp)
	}
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers/sse1/discover", "{}"); status != 200 || resp["ok"] != true || resp["tools"].(float64) != 2 {
		t.Fatalf("discover sse: %d %v", status, resp)
	}
	out = p3Execute(t, e, solver.ID, "mcp__sse1__echo", `{"text":"legacy"}`)
	if out.IsError || !strings.Contains(out.Output, "sse-echo:legacy") {
		t.Fatalf("SSE MCP call: %+v", out)
	}
	// The pooled legacy SSE connection stays open for reuse; close it before
	// the fixture server cleanup so httptest.Server.Close is not blocked.
	e.eco.mcp.closeSession(solver.ID)

	// Broken server: explicit error + unhealthy health, no fake success.
	if status, _ := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers", mustJSON(map[string]any{
		"name": "bad1", "transport": "stdio", "command": "/definitely/not/a/real/mcp-binary", "enabled": true, "timeout_seconds": 3,
	})); status != http.StatusCreated {
		t.Fatalf("create bad mcp: %d", status)
	}
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers/bad1/discover", "{}"); status != 200 || resp["ok"] != false || resp["error"] == "" {
		t.Fatalf("bad mcp discover: %d %v", status, resp)
	}
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers/bad1/test", "{}"); status != 200 || resp["ok"] != false {
		t.Fatalf("bad mcp test: %d %v", status, resp)
	}
	bad, ok, _ := e.board.GetAgentMCPServer("bad1")
	if !ok || bad.LastHealth != "unhealthy" || bad.LastError == "" {
		t.Fatalf("bad mcp health: %+v", bad)
	}
	// MCP HTTP follows the unified network policy (loopback blocked when disallowed).
	network := e.broker.networkSettings()
	network.AllowPrivate = false
	applySetting(t, e, "network", network)
	if status, resp := callAPI(http.MethodPost, "/api/v1/agent/mcp/servers/http1/discover", "{}"); status != 200 || resp["ok"] != false || !strings.Contains(strings.ToLower(fmt.Sprint(resp["error"])), "network policy") {
		t.Fatalf("MCP HTTP SSRF policy: %d %v", status, resp)
	}
	// Secret-only header references are stored as refs and resolved at call time.
	network.AllowPrivate = true
	applySetting(t, e, "network", network)
}

func TestPhase3MCPSecretsAreWriteOnlyAndResolved(t *testing.T) {
	e, secrets := phase3EngineWithSecrets(t, nil)
	allowPrivateNetwork(t, e)
	if _, err := secrets.Set("mcp_token", "s3cr3t-token", "fixture", "mcp"); err != nil {
		t.Fatal(err)
	}
	solver, err := e.CreateSessionWithRole("mcp secrets", "fake", "solver")
	if err != nil {
		t.Fatal(err)
	}
	httpFixture := newStreamableMCPFixture(t, "s3cr3t-token")
	api := httptest.NewServer(NewServer(e).Handler())
	defer api.Close()
	status, resp := apiJSON(t, api.URL, http.MethodPost, "/api/v1/agent/mcp/servers", mustJSON(map[string]any{
		"name": "auth1", "transport": "http", "url": httpFixture.URL + "/mcp",
		"headers": map[string]string{"X-Token": "secret:mcp_token"}, "enabled": true, "roles": []string{"solver"},
	}))
	if status != http.StatusCreated {
		t.Fatalf("create secret mcp: %d %v", status, resp)
	}
	// Inline plaintext secrets are rejected.
	status, _ = apiJSON(t, api.URL, http.MethodPost, "/api/v1/agent/mcp/servers", mustJSON(map[string]any{
		"name": "inline1", "transport": "http", "url": httpFixture.URL + "/mcp",
		"headers": map[string]string{"Authorization": "Bearer plaintext"}, "enabled": true,
	}))
	if status != http.StatusBadRequest {
		t.Fatalf("inline secret header should be rejected, got %d", status)
	}
	if status, resp := apiJSON(t, api.URL, http.MethodPost, "/api/v1/agent/mcp/servers/auth1/discover", "{}"); status != 200 || resp["ok"] != true {
		t.Fatalf("discover secret mcp: %d %v", status, resp)
	}
	out := p3Execute(t, e, solver.ID, "mcp__auth1__echo", `{"text":"authorized"}`)
	if out.IsError || !strings.Contains(out.Output, "http-echo:authorized") {
		t.Fatalf("secret mcp call: %+v", out)
	}
	// API never returns the resolved secret; the stored header is only the ref.
	_, listResp := apiJSON(t, api.URL, http.MethodGet, "/api/v1/agent/mcp/servers", "")
	raw, _ := json.Marshal(listResp)
	if strings.Contains(string(raw), "s3cr3t-token") {
		t.Fatalf("secret leaked through MCP server API: %s", raw)
	}
	if !strings.Contains(string(raw), "secret:mcp_token") {
		t.Fatalf("secret reference missing from API: %s", raw)
	}
	// Secret API is write-only and never echoes the value.
	status, setResp := apiJSON(t, api.URL, http.MethodPost, "/api/v1/agent/secrets", mustJSON(map[string]any{"name": "api_key", "value": "value-that-must-not-leak", "hint": "search"}))
	if status != http.StatusCreated {
		t.Fatalf("set secret: %d %v", status, setResp)
	}
	setRaw, _ := json.Marshal(setResp)
	if strings.Contains(string(setRaw), "value-that-must-not-leak") {
		t.Fatalf("secret API echoed the value: %s", setRaw)
	}
	_, secretsResp := apiJSON(t, api.URL, http.MethodGet, "/api/v1/agent/secrets", "")
	secretsRaw, _ := json.Marshal(secretsResp)
	if strings.Contains(string(secretsRaw), "value-that-must-not-leak") || !strings.Contains(string(secretsRaw), "api_key") {
		t.Fatalf("secret list: %s", secretsRaw)
	}
	// Audit chain never contains either plaintext value.
	audit, _ := e.board.ListAgentAudit("", 500)
	auditRaw, _ := json.Marshal(audit)
	if strings.Contains(string(auditRaw), "s3cr3t-token") || strings.Contains(string(auditRaw), "value-that-must-not-leak") {
		t.Fatal("plaintext secret leaked into audit")
	}
	if valid, broken, err := e.board.VerifyAgentAudit(); err != nil || !valid {
		t.Fatalf("audit chain invalid: valid=%v broken=%d err=%v", valid, broken, err)
	}
	_ = context.Background
}

func apiJSON(t *testing.T, base, method, path, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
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
