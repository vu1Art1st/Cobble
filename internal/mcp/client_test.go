package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain lets this test binary double as a stdio MCP server, so the client is
// exercised against a real process boundary instead of a fake transport.
func TestMain(m *testing.M) {
	if mode := os.Getenv("COBBLE_MCP_FIXTURE"); mode != "" {
		runFixture(mode)
		return
	}
	os.Exit(m.Run())
}

func runFixture(mode string) {
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			continue
		}
		if request.ID == 0 {
			continue // a notification needs no answer
		}
		switch request.Method {
		case "initialize":
			switch mode {
			case "protocol_mismatch":
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"1999-01-01","serverInfo":{"name":"old"}}}`+"\n", request.ID)
			case "garbage":
				fmt.Printf("this is not json\n")
			default:
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"%s","serverInfo":{"name":"fixture"}}}`+"\n", request.ID, ProtocolVersion)
			}
		case "tools/list":
			if mode == "no_tools_field" {
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{}}`+"\n", request.ID)
				continue
			}
			fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"echo","description":"echo","inputSchema":{"type":"object"}}]}}`+"\n", request.ID)
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(request.Params, &params)
			if mode == "tool_error" {
				fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"refused"}],"isError":true}}`+"\n", request.ID)
				continue
			}
			if mode == "slow" {
				time.Sleep(2 * time.Second)
			}
			text := fmt.Sprintf("echo:%v", params.Arguments["text"])
			fmt.Printf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":%q}]}}`+"\n", request.ID, text)
		}
	}
}

func fixtureCommand() []string {
	return []string{os.Args[0]}
}

func TestCallToolAgainstARealStdioServer(t *testing.T) {
	t.Setenv("COBBLE_MCP_FIXTURE", "ok")
	outcome, err := Call(context.Background(), Options{
		Command:   fixtureCommand(),
		Tool:      "echo",
		Arguments: map[string]any{"text": "hello"},
		Timeout:   10 * time.Second,
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if outcome.Result.IsError {
		t.Fatalf("result = %+v", outcome.Result)
	}
	if len(outcome.Result.Content) != 1 || outcome.Result.Content[0].Text != "echo:hello" {
		t.Fatalf("content = %+v", outcome.Result.Content)
	}
	if outcome.ElapsedMS < 0 {
		t.Fatalf("elapsed = %d", outcome.ElapsedMS)
	}
}

func TestUnreachableServerIsTyped(t *testing.T) {
	_, err := Call(context.Background(), Options{
		Command: []string{"/nonexistent/cobble-mcp-server"},
		Tool:    "echo",
		Timeout: 5 * time.Second,
	})
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("error = %v, want ErrUnreachable", err)
	}
}

func TestProtocolMismatchAndGarbageAreTyped(t *testing.T) {
	for _, mode := range []string{"protocol_mismatch", "garbage"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COBBLE_MCP_FIXTURE", mode)
			_, err := Call(context.Background(), Options{
				Command: fixtureCommand(), Tool: "echo", Timeout: 10 * time.Second,
			})
			if !errors.Is(err, ErrProtocol) {
				t.Fatalf("error = %v, want ErrProtocol", err)
			}
		})
	}
}

func TestToolsListWithoutAToolsFieldIsProtocolError(t *testing.T) {
	t.Setenv("COBBLE_MCP_FIXTURE", "no_tools_field")
	client, err := Start(context.Background(), fixtureCommand(), 10*time.Second)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer client.Close()
	if err := client.Initialize(context.Background()); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if _, err := client.ListTools(context.Background()); !errors.Is(err, ErrProtocol) {
		t.Fatalf("error = %v, want ErrProtocol", err)
	}
}

func TestToolReportedFailureIsTyped(t *testing.T) {
	t.Setenv("COBBLE_MCP_FIXTURE", "tool_error")
	outcome, err := Call(context.Background(), Options{
		Command: fixtureCommand(), Tool: "echo", Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !outcome.Result.IsError {
		t.Fatalf("result = %+v, want isError", outcome.Result)
	}
}

func TestATimedOutPeerIsTyped(t *testing.T) {
	t.Setenv("COBBLE_MCP_FIXTURE", "slow")
	_, err := Call(context.Background(), Options{
		Command: fixtureCommand(), Tool: "echo",
		Arguments: map[string]any{"text": "x"}, Timeout: 300 * time.Millisecond,
	})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("error = %v, want ErrTimeout", err)
	}
}

func TestOptionsRejectAMissingToolName(t *testing.T) {
	_, err := Call(context.Background(), Options{Command: fixtureCommand()})
	if !errors.Is(err, ErrProtocol) || !strings.Contains(err.Error(), "tool name") {
		t.Fatalf("error = %v", err)
	}
}
