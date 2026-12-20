// Package mcp implements a minimal JSON-RPC-over-stdio MCP client.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The three failures the Workbench must report separately: the peer could not be
// started, the peer does not speak MCP the way this client does, or the peer
// itself failed the call.
var (
	ErrUnreachable      = errors.New("mcp: server unreachable")
	ErrProtocol         = errors.New("mcp: protocol incompatible")
	ErrTimeout          = errors.New("mcp: peer timed out")
	ErrResponseTooLarge = errors.New("mcp: response too large")
)

// ProtocolVersion is the MCP revision this client asks for. A server may
// negotiate an older supported revision; the three methods execution needs are
// stable across them.
const ProtocolVersion = "2025-06-18"

// SupportedProtocolVersions are the revisions this client can talk to. It must
// stay in step with the BFF's discovery probe.
var SupportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// MaxResponseBytes bounds one JSON-RPC response line.
const MaxResponseBytes = 4 * 1024 * 1024

// ToolError is a tool call the peer refused or failed.
type ToolError struct {
	Tool    string
	Message string
}

func (e *ToolError) Error() string {
	return fmt.Sprintf("mcp tool %s failed: %s", e.Tool, e.Message)
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Tool is one MCP tool descriptor.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
	Annotations json.RawMessage `json:"annotations,omitempty"`
}

// ContentBlock is one entry of a tool call result.
type ContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// CallResult is one completed tools/call response.
type CallResult struct {
	Content    []ContentBlock
	IsError    bool
	Structured json.RawMessage
}

// Client owns one MCP stdio server process.
type Client struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	scanner *bufio.Scanner
	nextID  int64
	timeout time.Duration
}

// LaunchOptions configure a stdio MCP server process.
type LaunchOptions struct {
	Command []string
	Env     []string // nil inherits the current environment
	Dir     string
	Timeout time.Duration
}

// StartConfigured launches an MCP server command with an explicit sanitized
// environment/working directory. The child runs in its own process group so
// Close/context cancellation can kill it and any children it spawned.
func StartConfigured(ctx context.Context, opts LaunchOptions) (*Client, error) {
	if len(opts.Command) == 0 || opts.Command[0] == "" {
		return nil, fmt.Errorf("%w: empty command", ErrUnreachable)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	cmd := exec.CommandContext(ctx, opts.Command[0], opts.Command[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	cmd.Stderr = io.Discard
	if opts.Env != nil {
		cmd.Env = opts.Env
	}
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), MaxResponseBytes)
	return &Client{cmd: cmd, stdin: stdin, scanner: sc, timeout: timeout}, nil
}

// Start launches an MCP server command.
func Start(ctx context.Context, command []string, timeout time.Duration) (*Client, error) {
	return StartConfigured(ctx, LaunchOptions{Command: command, Timeout: timeout})
}

// Close terminates the server process.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	_ = c.stdin.Close()
	if c.cmd != nil && c.cmd.Process != nil {
		// Kill the whole process group so MCP server children cannot linger.
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
		_ = c.cmd.Process.Kill()
		_ = c.cmd.Wait()
	}
	return nil
}

func (c *Client) write(message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	_, err = c.stdin.Write(append(data, '\n'))
	return err
}

func (c *Client) notify(method string, params any) error {
	return c.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	id := c.nextID
	if err := c.write(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		return nil, fmt.Errorf("%w: writing %s: %v", ErrUnreachable, method, err)
	}
	type result struct {
		raw json.RawMessage
		err error
	}
	ch := make(chan result, 1)
	go func() {
		for c.scanner.Scan() {
			line := c.scanner.Bytes()
			if len(line) >= MaxResponseBytes {
				ch <- result{err: ErrResponseTooLarge}
				return
			}
			var resp rpcResponse
			if err := json.Unmarshal(line, &resp); err != nil {
				ch <- result{err: fmt.Errorf("%w: %v", ErrProtocol, err)}
				return
			}
			if resp.ID != id {
				continue
			}
			if resp.Error != nil {
				ch <- result{err: &ToolError{Tool: method, Message: resp.Error.Message}}
				return
			}
			ch <- result{raw: resp.Result}
			return
		}
		if err := c.scanner.Err(); err != nil {
			if errors.Is(err, bufio.ErrTooLong) {
				ch <- result{err: ErrResponseTooLarge}
				return
			}
			ch <- result{err: fmt.Errorf("%w: %v", ErrProtocol, err)}
			return
		}
		ch <- result{err: fmt.Errorf("%w: the server closed stdout before answering %s", ErrUnreachable, method)}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(c.timeout):
		return nil, fmt.Errorf("%w: no %s response within %s", ErrTimeout, method, c.timeout)
	case r := <-ch:
		return r.raw, r.err
	}
}

// Initialize performs the MCP initialize handshake and the required
// notifications/initialized follow-up.
func (c *Client) Initialize(ctx context.Context) error {
	raw, err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "cobble", "version": "0.1.0"},
	})
	if err != nil {
		return err
	}
	var negotiated struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &negotiated) != nil || negotiated.ProtocolVersion == "" {
		return fmt.Errorf("%w: initialize did not return a protocolVersion", ErrProtocol)
	}
	if !supported(negotiated.ProtocolVersion) {
		return fmt.Errorf(
			"%w: the server negotiated protocol %s, this client supports %s",
			ErrProtocol, negotiated.ProtocolVersion, strings.Join(SupportedProtocolVersions, ", "),
		)
	}
	c.mu.Lock()
	err = c.notify("notifications/initialized", map[string]any{})
	c.mu.Unlock()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	return nil
}

// ListTools lists tools exposed by the MCP server.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: tools/list returned %v", ErrProtocol, err)
	}
	if out.Tools == nil {
		return nil, fmt.Errorf("%w: tools/list returned no tools field", ErrProtocol)
	}
	return out.Tools, nil
}

// CallTool invokes one MCP tool.
func (c *Client) CallTool(ctx context.Context, name string, arguments map[string]any) (*CallResult, error) {
	raw, err := c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": arguments})
	if err != nil {
		return nil, err
	}
	var out struct {
		Content    []ContentBlock  `json:"content"`
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent,omitempty"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: tools/call returned %v", ErrProtocol, err)
	}
	return &CallResult{Content: out.Content, IsError: out.IsError, Structured: out.Structured}, nil
}

func supported(version string) bool {
	for _, candidate := range SupportedProtocolVersions {
		if candidate == version {
			return true
		}
	}
	return false
}

// Options describe one one-shot MCP tool call.
type Options struct {
	Command   []string
	Tool      string
	Arguments map[string]any
	Timeout   time.Duration
}

// Outcome is one completed call with its wall-clock cost.
type Outcome struct {
	Tool      string
	Result    *CallResult
	ElapsedMS int64
}

// Call starts the server, performs the handshake, calls one tool, and shuts the
// server down. It never leaves a process behind.
func Call(ctx context.Context, opts Options) (*Outcome, error) {
	if opts.Tool == "" {
		return nil, fmt.Errorf("%w: a tool name is required", ErrProtocol)
	}
	started := time.Now()
	client, err := Start(ctx, opts.Command, opts.Timeout)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	if err := client.Initialize(ctx); err != nil {
		return nil, err
	}
	result, err := client.CallTool(ctx, opts.Tool, opts.Arguments)
	if err != nil {
		return nil, err
	}
	return &Outcome{Tool: opts.Tool, Result: result, ElapsedMS: time.Since(started).Milliseconds()}, nil
}
