package agent

// Phase 3 MCP manager/executors. Adapted (rewritten) from prtseek v2.1.0 mcphttp/ and server/mcpdiscover.go (AGPL-3.0); see docs/licensing/provenance.md.

// Core MCP manager and model-facing MCP executors. Connections are one-shot per
// operation and always closed (including stdio process groups), so a run end,
// cancel or restart cannot leave MCP helper processes behind.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/mcp"
)

type mcpManager struct {
	engine *Engine

	mu   sync.Mutex
	pool map[string]*pooledMCP
}

type pooledMCP struct {
	key         string
	sessionID   string
	serverName  string
	client      mcpSession
	initialized bool
	lastUsed    time.Time

	mu sync.Mutex
}

func newMCPManager(e *Engine) *mcpManager {
	return &mcpManager{engine: e, pool: map[string]*pooledMCP{}}
}

func mcpIdleTTL() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("COBBLE_AGENT_MCP_IDLE_TTL")); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
	}
	return 5 * time.Minute
}

func mcpPoolKey(sessionID string, srv blackboard.AgentMCPServer) string {
	data, _ := json.Marshal(srv)
	sum := sha256.Sum256(append([]byte(sessionID+"|"), data...))
	return hex.EncodeToString(sum[:])
}

// closeSession drains every pooled connection for a session (run end/cancel,
// root drain or session delete). Idle TTL is enforced opportunistically on
// every acquire, and closeAll handles process shutdown.
func (m *mcpManager) closeSession(sessionID string) {
	m.mu.Lock()
	var closeList []*pooledMCP
	for key, entry := range m.pool {
		if entry.sessionID == sessionID {
			delete(m.pool, key)
			closeList = append(closeList, entry)
		}
	}
	m.mu.Unlock()
	for _, entry := range closeList {
		entry.mu.Lock()
		_ = entry.client.Close()
		entry.mu.Unlock()
	}
}

func (m *mcpManager) closeAll() {
	m.mu.Lock()
	var closeList []*pooledMCP
	for key, entry := range m.pool {
		delete(m.pool, key)
		closeList = append(closeList, entry)
	}
	m.mu.Unlock()
	for _, entry := range closeList {
		entry.mu.Lock()
		_ = entry.client.Close()
		entry.mu.Unlock()
	}
}

func (m *mcpManager) sweepIdleLocked() {
	ttl := mcpIdleTTL()
	now := time.Now()
	var closeList []*pooledMCP
	for key, entry := range m.pool {
		if entry.lastUsed.Add(ttl).Before(now) {
			delete(m.pool, key)
			closeList = append(closeList, entry)
		}
	}
	for _, entry := range closeList {
		entry.mu.Lock()
		_ = entry.client.Close()
		entry.mu.Unlock()
	}
}

func (m *mcpManager) evict(entry *pooledMCP) {
	m.mu.Lock()
	if cur, ok := m.pool[entry.key]; ok && cur == entry {
		delete(m.pool, entry.key)
	}
	m.mu.Unlock()
	entry.mu.Lock()
	_ = entry.client.Close()
	entry.mu.Unlock()
}

// acquire returns a pooled connection for session+server configuration. A
// changed server row produces a new key and closes the stale connection for the
// same session/server name. The "control" session and empty session IDs use
// one-shot connections handled by runSession.
func (m *mcpManager) acquire(sessionID string, srv blackboard.AgentMCPServer) (*pooledMCP, error) {
	key := mcpPoolKey(sessionID, srv)
	m.mu.Lock()
	m.sweepIdleLocked()
	var stale []*pooledMCP
	for k, entry := range m.pool {
		if k != key && entry.sessionID == sessionID && entry.serverName == srv.Name {
			delete(m.pool, k)
			stale = append(stale, entry)
		}
	}
	for _, entry := range stale {
		entry.mu.Lock()
		_ = entry.client.Close()
		entry.mu.Unlock()
	}
	if entry, ok := m.pool[key]; ok {
		entry.lastUsed = time.Now()
		m.mu.Unlock()
		return entry, nil
	}
	m.mu.Unlock()
	client, err := m.buildClient(sessionID, srv)
	if err != nil {
		return nil, err
	}
	entry := &pooledMCP{key: key, sessionID: sessionID, serverName: srv.Name, client: client, lastUsed: time.Now()}
	m.mu.Lock()
	if existing, ok := m.pool[key]; ok {
		m.mu.Unlock()
		_ = client.Close()
		existing.lastUsed = time.Now()
		return existing, nil
	}
	m.pool[key] = entry
	m.mu.Unlock()
	return entry, nil
}

// runSession executes fn against an initialized session. Read-only operations
// (discover/list/test) retry once after a connection failure; tool calls never
// replay automatically because the tool may have side effects. Timeouts and
// transport failures evict the connection so the next call reconnects.
func (m *mcpManager) runSession(ctx context.Context, sessionID string, srv blackboard.AgentMCPServer, retry bool, fn func(context.Context, mcpSession) error) error {
	ephemeral := strings.TrimSpace(sessionID) == "" || sessionID == "control"
	for attempt := 0; ; attempt++ {
		var entry *pooledMCP
		var client mcpSession
		if ephemeral {
			c, err := m.buildClient(sessionID, srv)
			if err != nil {
				return err
			}
			client = c
			defer c.Close()
		} else {
			e, err := m.acquire(sessionID, srv)
			if err != nil {
				return err
			}
			entry = e
			entry.mu.Lock()
			client = entry.client
		}
		opCtx, cancel := context.WithTimeout(ctx, mcpCallTimeout(srv))
		if !ephemeral && !entry.initialized {
			if err := client.Initialize(opCtx); err != nil {
				cancel()
				entry.mu.Unlock()
				m.evict(entry)
				return err
			}
			entry.initialized = true
		} else if ephemeral {
			if err := client.Initialize(opCtx); err != nil {
				cancel()
				return err
			}
		}
		err := fn(opCtx, client)
		cancel()
		if ephemeral {
			return err
		}
		entry.lastUsed = time.Now()
		entry.mu.Unlock()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.Is(err, mcp.ErrUnreachable) {
			m.evict(entry)
		}
		if retry && attempt == 0 && ctx.Err() == nil {
			continue
		}
		return err
	}
}

func (m *mcpManager) buildClient(sessionID string, srv blackboard.AgentMCPServer) (mcpSession, error) {
	b := m.engine.broker
	timeout := time.Duration(srv.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	sessionDir := b.sessionDir(sessionID)
	switch strings.ToLower(strings.TrimSpace(srv.Transport)) {
	case "stdio", "":
		command := strings.TrimSpace(srv.Command)
		if command == "" {
			return nil, fmt.Errorf("%w: stdio server has no command", mcp.ErrUnreachable)
		}
		var args []string
		if err := json.Unmarshal([]byte(srv.ArgsJSON), &args); err != nil {
			return nil, fmt.Errorf("invalid args: %w", err)
		}
		argv := append([]string{command}, args...)
		envMap := map[string]string{}
		if err := json.Unmarshal([]byte(srv.EnvJSON), &envMap); err != nil {
			return nil, fmt.Errorf("invalid env: %w", err)
		}
		base := b.workerAgentEnv(sessionID, sessionDir)
		keys := make([]string, 0, len(envMap))
		for k := range envMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if strings.ContainsAny(k, "=\x00") || strings.TrimSpace(k) == "" {
				return nil, fmt.Errorf("invalid env key %q", k)
			}
			val, err := b.resolveToolSecret(envMap[k])
			if err != nil {
				return nil, fmt.Errorf("env %s: %w", k, err)
			}
			if strings.ContainsRune(val, '\x00') {
				return nil, fmt.Errorf("env %s contains NUL", k)
			}
			base = append(base, k+"="+val)
		}
		_ = os.MkdirAll(filepath.Join(sessionDir, "workspace"), 0o755)
		client, err := mcp.StartConfigured(context.Background(), mcp.LaunchOptions{
			Command: argv, Env: base, Dir: filepath.Join(sessionDir, "workspace"), Timeout: timeout,
		})
		if err != nil {
			return nil, err
		}
		return &stdioMCPSession{c: client}, nil
	case "http", "sse":
		rawURL := strings.TrimSpace(srv.URL)
		if rawURL == "" {
			return nil, fmt.Errorf("%w: %s server has no URL", mcp.ErrUnreachable, srv.Transport)
		}
		u, err := parseHTTPURL(rawURL)
		if err != nil {
			return nil, err
		}
		if err := b.egressPolicy().CheckURL(u); err != nil {
			return nil, fmt.Errorf("blocked by Cobble network policy: %w", err)
		}
		headers := map[string]string{}
		if err := json.Unmarshal([]byte(srv.HeadersJSON), &headers); err != nil {
			return nil, fmt.Errorf("invalid headers: %w", err)
		}
		resolved := map[string]string{}
		for k, v := range headers {
			val, err := b.resolveToolSecret(v)
			if err != nil {
				return nil, fmt.Errorf("header %s: %w", k, err)
			}
			if strings.ContainsAny(val, "\r\n") {
				return nil, fmt.Errorf("header %s contains CR/LF", k)
			}
			resolved[k] = val
		}
		// Direct governed client: MCP HTTP/SSE must stream (no recording-proxy
		// buffering), while SSRF policy/redirects/CA stay unified.
		client, err := b.governedDirectHTTPClient(0)
		if err != nil {
			return nil, err
		}
		return newMCPHTTPClient(rawURL, resolved, client, timeout, strings.EqualFold(srv.Transport, "sse")), nil
	}
	return nil, fmt.Errorf("unsupported MCP transport %q", srv.Transport)
}

func parseHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid MCP URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("MCP URL must be http/https")
	}
	return u, nil
}

func mcpCallTimeout(srv blackboard.AgentMCPServer) time.Duration {
	t := time.Duration(srv.TimeoutSeconds) * time.Second
	if t <= 0 {
		t = 30 * time.Second
	}
	return t*3 + 5*time.Second
}

// discover connects, performs the MCP handshake, lists tools and returns the
// cache rows. It never persists; callers update the core table.
func (m *mcpManager) discover(ctx context.Context, sessionID string, srv blackboard.AgentMCPServer) ([]blackboard.AgentMCPTool, error) {
	var tools []mcp.Tool
	err := m.runSession(ctx, sessionID, srv, true, func(opCtx context.Context, client mcpSession) error {
		var lerr error
		tools, lerr = client.ListTools(opCtx)
		return lerr
	})
	if err != nil {
		return nil, err
	}
	out := make([]blackboard.AgentMCPTool, 0, len(tools))
	for _, t := range tools {
		row := blackboard.AgentMCPTool{ServerName: srv.Name, Name: t.Name, Description: t.Description}
		row.InputSchemaJSON = "{}"
		if len(t.InputSchema) > 0 && json.Valid(t.InputSchema) {
			row.InputSchemaJSON = string(t.InputSchema)
		}
		row.AnnotationsJSON = "{}"
		if len(t.Annotations) > 0 && json.Valid(t.Annotations) {
			row.AnnotationsJSON = string(t.Annotations)
		}
		out = append(out, row)
	}
	return out, nil
}

func (m *mcpManager) call(ctx context.Context, sessionID string, srv blackboard.AgentMCPServer, toolName string, args map[string]any) (*mcp.CallResult, error) {
	var result *mcp.CallResult
	err := m.runSession(ctx, sessionID, srv, false, func(opCtx context.Context, client mcpSession) error {
		var cerr error
		result, cerr = client.CallTool(opCtx, toolName, args)
		return cerr
	})
	return result, err
}

// TestConnection performs handshake + tools/list and returns the tool count.
func (m *mcpManager) TestConnection(ctx context.Context, sessionID string, srv blackboard.AgentMCPServer) (int, error) {
	tools, err := m.discover(ctx, sessionID, srv)
	if err != nil {
		_ = m.engine.board.UpdateAgentMCPHealth(srv.Name, "unhealthy", truncateText(RedactResearchText(err.Error()), 500))
		return 0, err
	}
	return len(tools), nil
}

// ---- executors ----

func (b *ToolBroker) executeMCPDiscover(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	if b.engine == nil || b.engine.eco == nil || b.engine.eco.mcp == nil {
		return fail("MCP manager is not configured")
	}
	roleKey := "triage"
	if sess, ok, err := b.board.GetAgentSession(call.SessionID); err == nil && ok {
		roleKey = roleOrDefault(sess.AgentKey)
	}
	var in struct {
		Server  string `json:"server"`
		Refresh bool   `json:"refresh"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return fail("invalid mcp_discover input: " + err.Error())
	}
	serverName := strings.TrimSpace(in.Server)
	if serverName != "" {
		srv, ok, err := b.board.GetAgentMCPServer(serverName)
		if err != nil {
			return fail("mcp server lookup failed: " + err.Error())
		}
		if !ok {
			return fail("MCP server " + serverName + " not found")
		}
		if !rolesBindingAllows(roleKey, srv.RoleKeysJSON) {
			return ToolOutcome{Output: "MCP server " + serverName + " is not visible to role " + roleKey, IsError: true, ExitCode: -1, Status: "denied"}, nil
		}
		if in.Refresh {
			if !srv.Enabled {
				return fail("MCP server " + serverName + " is disabled")
			}
			tools, err := b.engine.eco.mcp.discover(ctx, call.SessionID, srv)
			if err != nil {
				_ = b.board.UpdateAgentMCPHealth(serverName, "unhealthy", truncateText(RedactResearchText(err.Error()), 500))
				_ = b.board.AppendAgentAudit(call.SessionID, "mcp", "mcp.discover_failed", serverName, mustJSON(map[string]any{"error": truncateText(RedactResearchText(err.Error()), 300)}))
				return fail("MCP discovery failed: " + RedactResearchText(err.Error()))
			}
			if err := b.board.ReplaceAgentMCPTools(serverName, tools); err != nil {
				return fail("MCP tool cache update failed: " + err.Error())
			}
			_ = b.board.AppendAgentAudit(call.SessionID, "mcp", "mcp.discovered", serverName, mustJSON(map[string]any{"tools": len(tools)}))
			b.event(call, "mcp.discovered", map[string]any{"server": serverName, "tools": len(tools)})
			var sb strings.Builder
			fmt.Fprintf(&sb, "MCP server %s: discovered %d tool(s)\n", serverName, len(tools))
			for _, t := range tools {
				fmt.Fprintf(&sb, "- %s — %s\n", t.Name, truncateText(t.Description, 160))
			}
			return ToolOutcome{Output: truncateText(sb.String(), 60000), Status: "completed"}, nil
		}
		tools, _ := b.board.ListAgentMCPTools(serverName)
		var sb strings.Builder
		fmt.Fprintf(&sb, "MCP server %s (%s, health=%s, enabled=%v, last_error=%s)\n", srv.Name, srv.Transport, srv.LastHealth, srv.Enabled, truncateText(srv.LastError, 200))
		for _, t := range tools {
			fmt.Fprintf(&sb, "- %s — %s\n", t.Name, truncateText(t.Description, 160))
		}
		if len(tools) == 0 {
			sb.WriteString("(no cached tools; call mcp_discover with refresh=true to discover)\n")
		}
		return ToolOutcome{Output: sb.String(), Status: "completed"}, nil
	}
	servers, err := b.board.ListAgentMCPServers()
	if err != nil {
		return fail("cannot list MCP servers: " + err.Error())
	}
	var sb strings.Builder
	gated := b.engine.eco.mcpGatedServers()
	count := 0
	for _, srv := range servers {
		if !rolesBindingAllows(roleKey, srv.RoleKeysJSON) {
			continue
		}
		count++
		tools, _ := b.board.ListAgentMCPTools(srv.Name)
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			names = append(names, t.Name)
		}
		gate := ""
		if gated[srv.Name] {
			gate = fmt.Sprintf(" gated=skill-unlocked:%v", b.engine.eco.unlockedMCP(call.SessionID, srv.Name))
		}
		fmt.Fprintf(&sb, "- %s [%s] enabled=%v health=%s deferred=%v%s tools=%d\n", srv.Name, srv.Transport, srv.Enabled, srv.LastHealth, srv.Deferred, gate, len(tools))
		if len(names) > 0 {
			fmt.Fprintf(&sb, "    tools: %s\n", strings.Join(names, ", "))
		}
		if srv.LastError != "" {
			fmt.Fprintf(&sb, "    last_error: %s\n", truncateText(srv.LastError, 200))
		}
	}
	if count == 0 {
		sb.WriteString("(no MCP servers visible to role " + roleKey + ")\n")
	}
	return ToolOutcome{Output: sb.String(), Status: "completed"}, nil
}

func (b *ToolBroker) executeMCPTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	if b.engine == nil || b.engine.eco == nil || b.engine.eco.mcp == nil {
		return fail("MCP manager is not configured")
	}
	serverName, toolName, ok := splitMCPToolName(call.ToolName)
	if !ok {
		return fail("invalid MCP tool name")
	}
	srv, found, err := b.board.GetAgentMCPServer(serverName)
	if err != nil {
		return fail("mcp server lookup failed: " + err.Error())
	}
	if !found || !srv.Enabled {
		return ToolOutcome{Output: "MCP server " + serverName + " is not available", IsError: true, ExitCode: -1, Status: "denied"}, nil
	}
	// Second authorization check at the executor boundary.
	roleKey := "triage"
	if sess, ok, err := b.board.GetAgentSession(call.SessionID); err == nil && ok {
		roleKey = roleOrDefault(sess.AgentKey)
	}
	if !rolesBindingAllows(roleKey, srv.RoleKeysJSON) || !b.engine.eco.mcpAllowedForSessionID(call.SessionID, srv.Name) {
		return ToolOutcome{Output: "MCP tool " + call.ToolName + " is not authorized for this session/role", IsError: true, ExitCode: -1, Status: "denied"}, nil
	}
	// Ensure the tool is actually in the discovered cache for this server.
	tools, _ := b.board.ListAgentMCPTools(serverName)
	known := false
	for _, t := range tools {
		if t.Name == toolName {
			known = true
			break
		}
	}
	if !known {
		return fail("MCP tool " + toolName + " is not in the discovery cache for server " + serverName + "; call mcp_discover refresh=true or refresh it from the MCP page")
	}
	args := map[string]any{}
	if len(call.Input) > 0 {
		if err := json.Unmarshal(call.Input, &args); err != nil {
			return fail("invalid MCP tool arguments (must be a JSON object): " + err.Error())
		}
	}
	res, err := b.engine.eco.mcp.call(ctx, call.SessionID, srv, toolName, args)
	if err != nil {
		msg := RedactResearchText(err.Error())
		if errors.Is(err, mcp.ErrTimeout) {
			return ToolOutcome{Output: "MCP call timed out: " + msg, IsError: true, ExitCode: -1, Status: "failed"}, nil
		}
		var toolErr *mcp.ToolError
		if errors.As(err, &toolErr) {
			return ToolOutcome{Output: "MCP tool failed: " + msg, IsError: true, ExitCode: -1, Status: "failed"}, nil
		}
		if ctx.Err() != nil {
			return ToolOutcome{Output: "cancelled: " + ctx.Err().Error(), IsError: true, ExitCode: -1, Status: "cancelled"}, nil
		}
		return fail("MCP call failed: " + msg)
	}
	output := b.formatMCPResult(call.SessionID, serverName, toolName, res)
	_ = b.board.AppendAgentAudit(call.SessionID, "mcp", "mcp.called", call.ToolName, mustJSON(map[string]any{
		"server": serverName, "tool": toolName, "is_error": res.IsError, "output_chars": len(output),
	}))
	status := "completed"
	isError := false
	if res.IsError {
		status, isError = "failed", true
	}
	return ToolOutcome{Output: truncateText(RedactResearchText(output), 180000), IsError: isError, ExitCode: 0, Status: status}, nil
}

func (b *ToolBroker) formatMCPResult(sessionID, server, toolName string, res *mcp.CallResult) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "mcp: server=%s tool=%s is_error=%v\n", server, toolName, res.IsError)
	for _, block := range res.Content {
		switch block.Type {
		case "text":
			sb.WriteString(block.Text)
			sb.WriteString("\n")
		case "image", "audio":
			ext := ".bin"
			if strings.Contains(block.MimeType, "png") {
				ext = ".png"
			} else if strings.Contains(block.MimeType, "jpeg") {
				ext = ".jpg"
			}
			path := ""
			if data, err := base64.StdEncoding.DecodeString(block.Data); err == nil && len(data) <= 8<<20 {
				dir := filepath.Join(b.sessionDir(sessionID), "artifacts", "mcp")
				if err := os.MkdirAll(dir, 0o755); err == nil {
					path = filepath.Join(dir, server+"-"+toolName+"-"+newID("m")+ext)
					_ = os.WriteFile(path, data, 0o644)
				}
			}
			fmt.Fprintf(&sb, "[%s block mime=%s bytes=%d path=%s]\n", block.Type, block.MimeType, len(block.Data)*3/4, path)
		default:
			raw, _ := json.Marshal(block)
			sb.WriteString(string(raw))
			sb.WriteString("\n")
		}
	}
	if len(res.Structured) > 0 {
		fmt.Fprintf(&sb, "structured_content:\n%s\n", truncateText(string(res.Structured), 60000))
	}
	if sb.Len() == 0 {
		sb.WriteString("(empty MCP result)")
	}
	return sb.String()
}

var _ = time.Now
