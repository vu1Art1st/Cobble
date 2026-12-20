package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func TestPhase5MCPConnectionPoolReusesAndCleansUp(t *testing.T) {
	e := phase3Engine(t, nil)
	allowPrivateNetwork(t, e)
	var initializeCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			initializeCalls.Add(1)
			w.Header().Set("Mcp-Session-Id", "pool-session")
			result = map[string]any{"protocolVersion": "2025-06-18", "serverInfo": map[string]any{"name": "pool-fixture"}, "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{"name": "echo", "description": "echo", "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(req.Params, &params)
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "echo:" + params.Arguments["text"].(string)}}, "isError": false}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer server.Close()
	srv := blackboard.AgentMCPServer{Name: "pool", Transport: "http", URL: server.URL + "/mcp", TimeoutSeconds: 5, Enabled: true, HeadersJSON: "{}", EnvJSON: "{}", ArgsJSON: "[]"}
	m := e.eco.mcp
	sessionID := "s-mcp-pool"
	for i := 0; i < 2; i++ {
		res, err := m.call(t.Context(), sessionID, srv, "echo", map[string]any{"text": "hi"})
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if len(res.Content) == 0 || res.Content[0].Text != "echo:hi" {
			t.Fatalf("call %d result: %+v", i, res)
		}
	}
	if initializeCalls.Load() != 1 {
		t.Fatalf("connection was not reused; initialize calls=%d", initializeCalls.Load())
	}
	tools, err := m.discover(t.Context(), sessionID, srv)
	if err != nil || len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("discover on pooled connection: %+v err=%v", tools, err)
	}
	if initializeCalls.Load() != 1 {
		t.Fatalf("discover reconnected unnecessarily; initialize calls=%d", initializeCalls.Load())
	}
	// Session end/cancel/root-drain cleanup closes pooled connections.
	m.closeSession(sessionID)
	if _, err := m.call(t.Context(), sessionID, srv, "echo", map[string]any{"text": "again"}); err != nil {
		t.Fatalf("call after cleanup: %v", err)
	}
	if initializeCalls.Load() != 2 {
		t.Fatalf("expected reconnect after cleanup; initialize calls=%d", initializeCalls.Load())
	}
	// Engine close/restart cleanup drains every connection.
	e.Close()
	if _, err := m.call(t.Context(), "s-restart", srv, "echo", map[string]any{"text": "x"}); err != nil {
		t.Fatalf("engine restart connection: %v", err)
	}
	e.Close()
	if _, err := m.call(t.Context(), "s-restart", srv, "echo", map[string]any{"text": "y"}); err != nil {
		t.Fatalf("second engine cycle: %v", err)
	}
	// Idle TTL is honored (forced by setting the last-used timestamp backward).
	e2 := phase3Engine(t, nil)
	allowPrivateNetwork(t, e2)
	if _, err := e2.eco.mcp.call(t.Context(), "s-ttl", srv, "echo", map[string]any{"text": "a"}); err != nil {
		t.Fatal(err)
	}
	before := initializeCalls.Load()
	e2.eco.mcp.mu.Lock()
	for _, entry := range e2.eco.mcp.pool {
		entry.lastUsed = time.Now().Add(-2 * time.Hour)
	}
	e2.eco.mcp.mu.Unlock()
	if _, err := e2.eco.mcp.call(t.Context(), "s-ttl", srv, "echo", map[string]any{"text": "b"}); err != nil {
		t.Fatal(err)
	}
	if initializeCalls.Load() != before+1 {
		t.Fatalf("idle TTL did not close/reconnect: before=%d after=%d", before, initializeCalls.Load())
	}
}
