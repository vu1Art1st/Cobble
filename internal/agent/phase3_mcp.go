package agent

// Phase 3 MCP HTTP/SSE transports. Adapted (rewritten) from prtseek v2.1.0 mcphttp/ and server/mcpdiscover.go (AGPL-3.0); see docs/licensing/provenance.md.

// MCP client transports (phase 3, ADR-0036): stdio (reusing internal/mcp's
// JSON-RPC-over-stdio client with a sanitized env + process group), Streamable
// HTTP and legacy HTTP+SSE. Requests go through the unified governed HTTP client
// (network policy, SSRF, proxy/CA) and every connection is closed at call end.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"cobble/internal/mcp"
)

type mcpSession interface {
	Initialize(ctx context.Context) error
	ListTools(ctx context.Context) ([]mcp.Tool, error)
	CallTool(ctx context.Context, name string, args map[string]any) (*mcp.CallResult, error)
	Close() error
}

type stdioMCPSession struct{ c *mcp.Client }

func (s *stdioMCPSession) Initialize(ctx context.Context) error { return s.c.Initialize(ctx) }
func (s *stdioMCPSession) ListTools(ctx context.Context) ([]mcp.Tool, error) {
	return s.c.ListTools(ctx)
}
func (s *stdioMCPSession) CallTool(ctx context.Context, name string, args map[string]any) (*mcp.CallResult, error) {
	return s.c.CallTool(ctx, name, args)
}
func (s *stdioMCPSession) Close() error { return s.c.Close() }

// ---- Streamable HTTP / legacy SSE ----

type mcpHTTPClient struct {
	endpoint   string
	headers    map[string]string
	client     *http.Client
	timeout    time.Duration
	legacySSE  bool
	mu         sync.Mutex
	nextID     int64
	sessionID  string
	messageURL string

	sseMu     sync.Mutex
	sseCancel context.CancelFunc
	sseBody   io.Closer
	sseReady  chan struct{}
	sseErr    error
	pending   map[int64]chan json.RawMessage
}

func newMCPHTTPClient(endpoint string, headers map[string]string, client *http.Client, timeout time.Duration, legacySSE bool) *mcpHTTPClient {
	client.Timeout = 0 // per-request contexts bound each RPC; SSE streams are long-lived
	return &mcpHTTPClient{
		endpoint: endpoint, headers: headers, client: client, timeout: timeout, legacySSE: legacySSE,
		sseReady: make(chan struct{}), pending: map[int64]chan json.RawMessage{},
	}
}

func (c *mcpHTTPClient) Close() error {
	c.sseMu.Lock()
	if c.sseCancel != nil {
		c.sseCancel()
	}
	if c.sseBody != nil {
		_ = c.sseBody.Close()
	}
	c.sseMu.Unlock()
	return nil
}

func (c *mcpHTTPClient) applyHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
}

func (c *mcpHTTPClient) rpcTimeout() time.Duration {
	if c.timeout <= 0 {
		return 30 * time.Second
	}
	return c.timeout
}

func (c *mcpHTTPClient) post(ctx context.Context, payload any) (*http.Response, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.messageURLOrEndpoint(), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req)
	req.Header.Set("Accept", "application/json, text/event-stream")
	c.mu.Lock()
	if c.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", c.sessionID)
	}
	c.mu.Unlock()
	return c.client.Do(req)
}

func (c *mcpHTTPClient) messageURLOrEndpoint() string {
	if c.messageURL != "" {
		return c.messageURL
	}
	return c.endpoint
}

type rpcErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcErrorBody   `json:"error"`
}

func (c *mcpHTTPClient) nextRequest(method string, params any) (map[string]any, int64) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.mu.Unlock()
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	return req, id
}

func (c *mcpHTTPClient) notify(ctx context.Context, method string, params any) error {
	payload := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		payload["params"] = params
	}
	resp, err := c.post(ctx, payload)
	if err != nil {
		return fmt.Errorf("%w: %v", mcp.ErrUnreachable, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%w: HTTP %d", mcp.ErrProtocol, resp.StatusCode)
	}
	return nil
}

// rpc sends one request over streamable HTTP or legacy SSE and returns the
// raw result.
func (c *mcpHTTPClient) rpc(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if c.legacySSE {
		return c.rpcSSE(ctx, method, params)
	}
	return c.rpcStreamable(ctx, method, params)
}

func (c *mcpHTTPClient) rpcStreamable(ctx context.Context, method string, params any) (json.RawMessage, error) {
	payload, id := c.nextRequest(method, params)
	reqCtx, cancel := context.WithTimeout(ctx, c.rpcTimeout())
	defer cancel()
	resp, err := c.post(reqCtx, payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", mcp.ErrUnreachable, err)
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("%w: HTTP %d: %s", mcp.ErrProtocol, resp.StatusCode, truncateText(string(body), 300))
	}
	ctype := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ctype, "text/event-stream") {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), mcp.MaxResponseBytes)
		var dataLines []string
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data:") {
				dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
				continue
			}
			if strings.TrimSpace(line) != "" {
				continue
			}
			if len(dataLines) == 0 {
				continue
			}
			raw := strings.Join(dataLines, "\n")
			dataLines = nil
			if result, ok, err := matchRPCResponse([]byte(raw), id); ok {
				return result, err
			}
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", mcp.ErrProtocol, err)
		}
		return nil, fmt.Errorf("%w: SSE response ended without an answer to %s", mcp.ErrUnreachable, method)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mcp.MaxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", mcp.ErrUnreachable, err)
	}
	if len(body) > mcp.MaxResponseBytes {
		return nil, mcp.ErrResponseTooLarge
	}
	if result, ok, err := matchRPCResponse(body, id); ok {
		return result, err
	}
	return nil, fmt.Errorf("%w: response did not contain id %d", mcp.ErrProtocol, id)
}

func matchRPCResponse(data []byte, id int64) (json.RawMessage, bool, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, false, nil
	}
	var single jsonRPCEnvelope
	if err := json.Unmarshal(trimmed, &single); err == nil && len(single.ID) > 0 {
		var got int64
		if json.Unmarshal(single.ID, &got) == nil && got == id {
			if single.Error != nil {
				return nil, true, &mcp.ToolError{Tool: "mcp", Message: single.Error.Message}
			}
			return single.Result, true, nil
		}
		return nil, false, nil
	}
	var batch []jsonRPCEnvelope
	if err := json.Unmarshal(trimmed, &batch); err == nil {
		for _, item := range batch {
			var got int64
			if len(item.ID) > 0 && json.Unmarshal(item.ID, &got) == nil && got == id {
				if item.Error != nil {
					return nil, true, &mcp.ToolError{Tool: "mcp", Message: item.Error.Message}
				}
				return item.Result, true, nil
			}
		}
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("%w: invalid JSON-RPC response", mcp.ErrProtocol)
}

// ---- legacy HTTP+SSE ----

func (c *mcpHTTPClient) startSSE(ctx context.Context) error {
	sseCtx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(sseCtx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		cancel()
		return err
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := c.client.Do(req)
	if err != nil {
		cancel()
		return fmt.Errorf("%w: %v", mcp.ErrUnreachable, err)
	}
	if resp.StatusCode >= 400 {
		cancel()
		_ = resp.Body.Close()
		return fmt.Errorf("%w: SSE endpoint HTTP %d", mcp.ErrProtocol, resp.StatusCode)
	}
	c.sseMu.Lock()
	c.sseCancel = cancel
	c.sseBody = resp.Body
	c.sseMu.Unlock()
	go c.readSSE(ctx, resp.Body)
	select {
	case <-c.sseReady:
		if c.sseErr != nil {
			return c.sseErr
		}
		return nil
	case <-time.After(c.rpcTimeout()):
		cancel()
		return fmt.Errorf("%w: SSE endpoint event not received", mcp.ErrTimeout)
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	}
}

func (c *mcpHTTPClient) readSSE(ctx context.Context, body io.ReadCloser) {
	defer body.Close()
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64*1024), mcp.MaxResponseBytes)
	event := "message"
	var dataLines []string
	readyOnce := sync.Once{}
	signalReady := func(err error) {
		readyOnce.Do(func() {
			c.sseMu.Lock()
			c.sseErr = err
			c.sseMu.Unlock()
			close(c.sseReady)
		})
	}
	handle := func() {
		if len(dataLines) == 0 {
			event = "message"
			return
		}
		data := strings.Join(dataLines, "\n")
		dataLines = nil
		switch event {
		case "endpoint":
			endpoint := strings.TrimSpace(data)
			if base, err := url.Parse(c.endpoint); err == nil {
				if rel, err := url.Parse(endpoint); err == nil {
					endpoint = base.ResolveReference(rel).String()
				}
			}
			c.mu.Lock()
			c.messageURL = endpoint
			c.mu.Unlock()
			signalReady(nil)
		case "message":
			var env jsonRPCEnvelope
			if err := json.Unmarshal([]byte(data), &env); err != nil || len(env.ID) == 0 {
				return
			}
			var id int64
			if json.Unmarshal(env.ID, &id) != nil {
				return
			}
			c.sseMu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.sseMu.Unlock()
			if ch != nil {
				ch <- json.RawMessage(data)
			}
		}
		event = "message"
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		case strings.TrimSpace(line) == "":
			handle()
		}
	}
	signalReady(fmt.Errorf("%w: SSE stream closed before the endpoint event", mcp.ErrUnreachable))
}

func (c *mcpHTTPClient) rpcSSE(ctx context.Context, method string, params any) (json.RawMessage, error) {
	payload, id := c.nextRequest(method, params)
	ch := make(chan json.RawMessage, 1)
	c.sseMu.Lock()
	c.pending[id] = ch
	c.sseMu.Unlock()
	defer func() {
		c.sseMu.Lock()
		delete(c.pending, id)
		c.sseMu.Unlock()
	}()
	reqCtx, cancel := context.WithTimeout(ctx, c.rpcTimeout())
	defer cancel()
	resp, err := c.post(reqCtx, payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", mcp.ErrUnreachable, err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%w: HTTP %d posting %s", mcp.ErrProtocol, resp.StatusCode, method)
	}
	select {
	case raw := <-ch:
		var env jsonRPCEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, fmt.Errorf("%w: %v", mcp.ErrProtocol, err)
		}
		if env.Error != nil {
			return nil, &mcp.ToolError{Tool: method, Message: env.Error.Message}
		}
		return env.Result, nil
	case <-reqCtx.Done():
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: no %s response within %s", mcp.ErrTimeout, method, c.rpcTimeout())
		}
		return nil, reqCtx.Err()
	}
}

// ---- shared session methods ----

func (c *mcpHTTPClient) Initialize(ctx context.Context) error {
	if c.legacySSE {
		if err := c.startSSE(ctx); err != nil {
			return err
		}
	}
	raw, err := c.rpc(ctx, "initialize", map[string]any{
		"protocolVersion": mcp.ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "cobble", "version": "0.1.0"},
	})
	if err != nil {
		return err
	}
	var negotiated struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &negotiated) != nil || negotiated.ProtocolVersion == "" {
		return fmt.Errorf("%w: initialize did not return a protocolVersion", mcp.ErrProtocol)
	}
	supported := false
	for _, v := range mcp.SupportedProtocolVersions {
		if v == negotiated.ProtocolVersion {
			supported = true
		}
	}
	if !supported {
		return fmt.Errorf("%w: unsupported protocol version %s", mcp.ErrProtocol, negotiated.ProtocolVersion)
	}
	if err := c.notify(ctx, "notifications/initialized", map[string]any{}); err != nil {
		return err
	}
	return nil
}

func (c *mcpHTTPClient) ListTools(ctx context.Context) ([]mcp.Tool, error) {
	raw, err := c.rpc(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []mcp.Tool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Tools == nil {
		return nil, fmt.Errorf("%w: tools/list returned no tools field", mcp.ErrProtocol)
	}
	return out.Tools, nil
}

func (c *mcpHTTPClient) CallTool(ctx context.Context, name string, args map[string]any) (*mcp.CallResult, error) {
	raw, err := c.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return nil, err
	}
	var out struct {
		Content    []mcp.ContentBlock `json:"content"`
		IsError    bool               `json:"isError"`
		Structured json.RawMessage    `json:"structuredContent,omitempty"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: tools/call returned %v", mcp.ErrProtocol, err)
	}
	return &mcp.CallResult{Content: out.Content, IsError: out.IsError, Structured: out.Structured}, nil
}
