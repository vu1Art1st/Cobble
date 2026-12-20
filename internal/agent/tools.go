package agent

import (
	"context"
	"encoding/json"

	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/permission"
	"github.com/Autumn-27/norma/tool"
)

// brokerTool adapts one governed Cobble tool to norma's CoreTool contract.
// Every Call funnels into ToolBroker.Execute; there is no direct Bash/HTTP/file
// path that bypasses the broker (ADR-0034).
type brokerTool struct {
	name        string
	description string
	prompt      string
	schema      map[string]any
	readOnly    bool
	concurrent  bool
	broker      *ToolBroker
	sessionID   string
	runID       string
	turnID      string
	leaseID     string
}

func (t *brokerTool) Name() string                           { return t.name }
func (t *brokerTool) Description() string                    { return t.description }
func (t *brokerTool) Prompt() string                         { return t.prompt }
func (t *brokerTool) InputSchema() map[string]any            { return t.schema }
func (t *brokerTool) IsReadOnly(json.RawMessage) bool        { return t.readOnly }
func (t *brokerTool) IsConcurrencySafe(json.RawMessage) bool { return t.concurrent }
func (t *brokerTool) CheckPermissions(_ context.Context, _ json.RawMessage, _ permission.Context) permission.Decision {
	// PermissionModeBypass is used by the runtime: the Cobble ToolBroker, not
	// norma's generic pipeline, owns approval and denial.
	return permission.Allowed()
}

func (t *brokerTool) Call(ctx context.Context, input json.RawMessage, tc *tool.ToolContext) (tool.Result, error) {
	outcome, err := t.broker.Execute(ctx, ToolCall{
		SessionID: t.sessionID, RunID: t.runID, TurnID: t.turnID, LeaseID: t.leaseID,
		ToolUseID: toolUseID(tc), ToolName: t.name, Input: input,
	})
	if err != nil {
		return tool.Errorf(err.Error()), nil
	}
	if outcome.IsError {
		return tool.Result{Content: []llm.ContentBlock{llm.TextBlock(outcome.Output)}, IsError: true}, nil
	}
	return tool.Text(outcome.Output), nil
}

func toolUseID(tc *tool.ToolContext) string {
	if tc == nil {
		return ""
	}
	return tc.ToolUseID
}

// BuildTools returns the governed phase-1 toolset bound to one run.
func BuildTools(broker *ToolBroker, sessionID, runID, turnID, leaseID string) []tool.CoreTool {
	base := func(name, desc, prompt string, schema map[string]any, readOnly, concurrent bool) *brokerTool {
		return &brokerTool{
			name: name, description: desc, prompt: prompt, schema: schema,
			readOnly: readOnly, concurrent: concurrent,
			broker: broker, sessionID: sessionID, runID: runID, turnID: turnID, leaseID: leaseID,
		}
	}
	obj := func(props map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			req := make([]any, 0, len(required))
			for _, r := range required {
				req = append(req, r)
			}
			schema["required"] = req
		}
		return schema
	}
	return []tool.CoreTool{
		base("Read", "Read a file from the session tree with line numbers. Use offset/limit for large files.",
			"Paths are relative to the session directory (workspace/ holds editable files; uploads/ holds user attachments). Path escapes are rejected.",
			obj(map[string]any{
				"file_path": map[string]any{"type": "string", "description": "File path relative to the session directory or absolute inside it."},
				"offset":    map[string]any{"type": "integer", "description": "1-based first line."},
				"limit":     map[string]any{"type": "integer", "description": "Max lines (default 2000)."},
			}, "file_path"), true, true),
		base("Write", "Write a file inside the session workspace (creates parent directories).",
			"Only paths inside the session workspace/ directory may be written.",
			obj(map[string]any{
				"file_path": map[string]any{"type": "string", "description": "Path relative to the session directory (must resolve inside workspace/)."},
				"content":   map[string]any{"type": "string", "description": "Full file content."},
			}, "file_path", "content"), false, false),
		base("Edit", "Replace an exact string in a workspace file.",
			"old_string must be unique unless replace_all=true. Read the file first.",
			obj(map[string]any{
				"file_path":   map[string]any{"type": "string"},
				"old_string":  map[string]any{"type": "string"},
				"new_string":  map[string]any{"type": "string"},
				"replace_all": map[string]any{"type": "boolean"},
			}, "file_path", "old_string", "new_string"), false, false),
		base("MultiEdit", "Apply several exact string edits to one workspace file atomically.",
			"edits are applied in order; all must match.",
			obj(map[string]any{
				"file_path": map[string]any{"type": "string"},
				"edits": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"old_string":  map[string]any{"type": "string"},
							"new_string":  map[string]any{"type": "string"},
							"replace_all": map[string]any{"type": "boolean"},
						},
						"required": []any{"old_string", "new_string"},
					},
				},
			}, "file_path", "edits"), false, false),
		base("LS", "List a directory inside the session tree.",
			"", obj(map[string]any{
				"path": map[string]any{"type": "string", "description": "Directory (default '.', the session directory)."},
			}), true, true),
		base("Glob", "Find files by path glob (supports **) inside the session tree.",
			"", obj(map[string]any{
				"pattern": map[string]any{"type": "string", "description": "Glob such as '**/*.py' or 'src/*.txt'."},
				"path":    map[string]any{"type": "string", "description": "Base directory (default '.')."},
			}, "pattern"), true, true),
		base("Grep", "Search text files for a regular expression inside the session tree.",
			"Returns path:line: text matches. Skips binary and very large files.",
			obj(map[string]any{
				"pattern":     map[string]any{"type": "string", "description": "Go/RE2 regular expression."},
				"path":        map[string]any{"type": "string"},
				"glob":        map[string]any{"type": "string"},
				"max_results": map[string]any{"type": "integer"},
			}, "pattern"), true, true),
		base("Shell", "Run a shell command in the session workspace. Requires operator approval.",
			"The command runs with bash in the session workspace/ directory, a timeout, CPU/memory limits, a sanitized environment, and proxy/CA settings. Output is captured and recorded as evidence. Avoid interactive commands.",
			obj(map[string]any{
				"command":    map[string]any{"type": "string", "description": "Shell command to execute."},
				"timeout_ms": map[string]any{"type": "integer", "description": "Optional timeout in ms (bounded by the server cap)."},
			}, "command"), false, false),
		base("WebFetch", "Fetch an HTTP(S) URL with SSRF protections and return an observed extraction.",
			"Private/loopback/metadata addresses are blocked. Reports final URL, redirects, status, content-type, bytes, sha256, truncation, raw artifact path, title/links/forms and text body.",
			obj(map[string]any{
				"url":        map[string]any{"type": "string", "description": "http(s) URL to fetch."},
				"timeout_ms": map[string]any{"type": "integer"},
			}, "url"), true, true),
	}
}
