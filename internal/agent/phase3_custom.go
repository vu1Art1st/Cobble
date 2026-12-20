package agent

// Phase 3 custom tools. Adapted (rewritten) from prtseek v2.1.0 server/customtool.go (AGPL-3.0) for core single-writer/ToolBroker; see docs/licensing/provenance.md.

// Custom tools (phase 3, ADR-0036): operator-declared command/script/http/shell
// tools stored in core and executed only through ToolBroker. command/script run
// in the session workspace under the same sanitized env, proxy/CA, timeout and
// process-group cleanup as Shell; http goes through the unified governed HTTP
// client (network policy, redirects, size/timeout, proxy/CA, secret refs). A
// shell-kind custom tool only appends a declaration to the Shell tool
// description and never executes on its own. There is no inner Bash/Python
// bypass: the handler runs only after broker policy/approval/audit.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

var customKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var templateVarRe = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// validateCustomToolSpec validates and normalizes a custom tool definition.
func validateCustomToolSpec(t blackboard.AgentCustomTool) (blackboard.AgentCustomTool, error) {
	t.Key = strings.TrimSpace(t.Key)
	if !customKeyRe.MatchString(t.Key) {
		return t, fmt.Errorf("%w: key must match %s", ErrInvalidInput, customKeyRe.String())
	}
	t.Kind = strings.ToLower(strings.TrimSpace(t.Kind))
	switch t.Kind {
	case "command", "script", "http", "shell":
	default:
		return t, fmt.Errorf("%w: kind must be command, script, http or shell", ErrInvalidInput)
	}
	if strings.TrimSpace(t.Name) == "" {
		t.Name = t.Key
	}
	if t.TimeoutSeconds <= 0 {
		t.TimeoutSeconds = 60
	}
	if t.TimeoutSeconds > 900 {
		return t, fmt.Errorf("%w: timeout_seconds must be <= 900", ErrInvalidInput)
	}
	if strings.TrimSpace(t.Template) == "" && (t.Kind == "command" || t.Kind == "script") {
		return t, fmt.Errorf("%w: template is required for %s tools", ErrInvalidInput, t.Kind)
	}
	if len(t.Template) > 64*1024 {
		return t, fmt.Errorf("%w: template is too large (max 64KiB)", ErrInvalidInput)
	}
	if t.Kind == "shell" && strings.TrimSpace(t.Template) == "" {
		return t, fmt.Errorf("%w: template is required for shell declarations", ErrInvalidInput)
	}
	if strings.TrimSpace(t.InputSchemaJSON) == "" {
		t.InputSchemaJSON = "{}"
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(t.InputSchemaJSON), &schema); err != nil {
		return t, fmt.Errorf("%w: input_schema_json is not valid JSON: %v", ErrInvalidInput, err)
	}
	if t.Kind == "http" || len(schema) > 0 {
		if err := validateJSONSchemaDefinition(schema); err != nil {
			return t, fmt.Errorf("%w: input schema: %v", ErrInvalidInput, err)
		}
		if t.Kind == "http" {
			props, _ := schema["properties"].(map[string]any)
			if len(props) == 0 {
				return t, fmt.Errorf("%w: http tools require a non-empty input schema", ErrInvalidInput)
			}
		}
	}
	if t.Kind == "http" {
		t.HTTPMethod = strings.ToUpper(strings.TrimSpace(t.HTTPMethod))
		if t.HTTPMethod == "" {
			t.HTTPMethod = "GET"
		}
		switch t.HTTPMethod {
		case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD":
		default:
			return t, fmt.Errorf("%w: unsupported http method %q", ErrInvalidInput, t.HTTPMethod)
		}
		rawURL := strings.TrimSpace(t.HTTPURL)
		if rawURL == "" {
			return t, fmt.Errorf("%w: http_url is required for http tools", ErrInvalidInput)
		}
		if !strings.Contains(rawURL, "://") {
			return t, fmt.Errorf("%w: http_url must include a scheme", ErrInvalidInput)
		}
		// Validate that every placeholder exists in the schema properties.
		props, _ := schema["properties"].(map[string]any)
		for _, text := range []string{t.HTTPURL, t.HTTPBody, t.HTTPHeadersJSON} {
			for _, m := range templateVarRe.FindAllStringSubmatch(text, -1) {
				if _, ok := props[m[1]]; !ok {
					return t, fmt.Errorf("%w: placeholder {%s} is not declared in input schema", ErrInvalidInput, m[1])
				}
			}
		}
	}
	if strings.TrimSpace(t.HTTPHeadersJSON) == "" {
		t.HTTPHeadersJSON = "{}"
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(t.HTTPHeadersJSON), &headers); err != nil {
		return t, fmt.Errorf("%w: http_headers_json must be a JSON string map: %v", ErrInvalidInput, err)
	}
	if t.RoleKeysJSON == "" || strings.TrimSpace(t.RoleKeysJSON) == "[]" {
		t.RoleKeysJSON = `["command","solver"]`
	} else {
		roles := blackboard.DecodeStringList(t.RoleKeysJSON)
		for _, r := range roles {
			switch strings.ToLower(strings.TrimSpace(r)) {
			case "triage", "command", "solver", "writeup", "*", "all":
			default:
				return t, fmt.Errorf("%w: unknown role %q", ErrInvalidInput, r)
			}
		}
	}
	if strings.TrimSpace(t.DefaultArgsJSON) == "" {
		t.DefaultArgsJSON = "{}"
	}
	var defaults map[string]any
	if err := json.Unmarshal([]byte(t.DefaultArgsJSON), &defaults); err != nil {
		return t, fmt.Errorf("%w: default_args_json must be a JSON object: %v", ErrInvalidInput, err)
	}
	return t, nil
}

// validateJSONSchemaDefinition rejects schemas we cannot validate against
// (type must be object at the root).
func validateJSONSchemaDefinition(schema map[string]any) error {
	if schema == nil {
		return nil
	}
	if typ, _ := schema["type"].(string); typ != "" && typ != "object" {
		return fmt.Errorf("root type must be object")
	}
	if props, ok := schema["properties"]; ok {
		if _, ok := props.(map[string]any); !ok {
			return fmt.Errorf("properties must be an object")
		}
	}
	if req, ok := schema["required"]; ok {
		list, ok := req.([]any)
		if !ok {
			return fmt.Errorf("required must be an array")
		}
		for _, item := range list {
			if _, ok := item.(string); !ok {
				return fmt.Errorf("required entries must be strings")
			}
		}
	}
	return nil
}

func jsonTypeMatches(expected string, v any) bool {
	switch expected {
	case "string":
		_, ok := v.(string)
		return ok
	case "integer":
		switch n := v.(type) {
		case float64:
			return n == float64(int64(n))
		case int:
			return true
		case int64:
			return true
		case json.Number:
			_, err := n.Int64()
			return err == nil
		}
		return false
	case "number":
		switch v.(type) {
		case float64, int, int64, json.Number:
			return true
		}
		return false
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "null":
		return v == nil
	}
	return true
}

// validateAgainstSchema validates params against the supported JSON Schema
// subset (type/required/properties/enum/min/max/length/items/additionalProperties).
func validateAgainstSchema(schema map[string]any, value any, pathPrefix string) error {
	if schema == nil {
		return nil
	}
	if typ, ok := schema["type"].(string); ok && typ != "" {
		if !jsonTypeMatches(typ, value) {
			return fmt.Errorf("%s must be %s", nonEmpty(pathPrefix, "params"), typ)
		}
	}
	if enum, ok := schema["enum"].([]any); ok && len(enum) > 0 {
		found := false
		for _, item := range enum {
			if fmt.Sprint(item) == fmt.Sprint(value) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s must be one of %v", nonEmpty(pathPrefix, "params"), enum)
		}
	}
	if n, ok := toFloat(value); ok {
		if min, ok := toFloat(schema["minimum"]); ok && n < min {
			return fmt.Errorf("%s must be >= %v", pathPrefix, min)
		}
		if max, ok := toFloat(schema["maximum"]); ok && n > max {
			return fmt.Errorf("%s must be <= %v", pathPrefix, max)
		}
	}
	if s, ok := value.(string); ok {
		if min, ok := toFloat(schema["minLength"]); ok && float64(len(s)) < min {
			return fmt.Errorf("%s is shorter than %v", pathPrefix, min)
		}
		if max, ok := toFloat(schema["maxLength"]); ok && float64(len(s)) > max {
			return fmt.Errorf("%s is longer than %v", pathPrefix, max)
		}
	}
	if arr, ok := value.([]any); ok {
		if min, ok := toFloat(schema["minItems"]); ok && float64(len(arr)) < min {
			return fmt.Errorf("%s needs at least %v items", pathPrefix, min)
		}
		if max, ok := toFloat(schema["maxItems"]); ok && float64(len(arr)) > max {
			return fmt.Errorf("%s allows at most %v items", pathPrefix, max)
		}
		if items, ok := schema["items"].(map[string]any); ok {
			for i, item := range arr {
				if err := validateAgainstSchema(items, item, fmt.Sprintf("%s[%d]", pathPrefix, i)); err != nil {
					return err
				}
			}
		}
	}
	if obj, ok := value.(map[string]any); ok {
		props, _ := schema["properties"].(map[string]any)
		if req, ok := schema["required"].([]any); ok {
			for _, item := range req {
				name, _ := item.(string)
				if _, present := obj[name]; !present {
					return fmt.Errorf("%s missing required field %q", nonEmpty(pathPrefix, "params"), name)
				}
			}
		}
		if ap, ok := schema["additionalProperties"].(bool); ok && !ap {
			for name := range obj {
				if _, declared := props[name]; !declared {
					return fmt.Errorf("%s has unknown field %q", nonEmpty(pathPrefix, "params"), name)
				}
			}
		}
		names := make([]string, 0, len(props))
		for name := range props {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if child, present := obj[name]; present {
				ps, _ := props[name].(map[string]any)
				if err := validateAgainstSchema(ps, child, joinPath(pathPrefix, name)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func joinPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func paramString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	default:
		data, _ := json.Marshal(t)
		return string(data)
	}
}

func renderCommandTemplate(tpl string, params map[string]any) (string, error) {
	var missing []string
	out := templateVarRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := m[1 : len(m)-1]
		v, ok := params[name]
		if !ok {
			missing = append(missing, name)
			return m
		}
		return shellQuote(paramString(v))
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("missing template parameters: %s", strings.Join(missing, ", "))
	}
	return out, nil
}

func renderRawTemplate(tpl string, params map[string]any, jsonEscape bool) (string, error) {
	var missing []string
	out := templateVarRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := m[1 : len(m)-1]
		v, ok := params[name]
		if !ok {
			missing = append(missing, name)
			return m
		}
		s := paramString(v)
		if jsonEscape {
			b, _ := json.Marshal(s)
			return strings.Trim(string(b), `"`)
		}
		return s
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("missing template parameters: %s", strings.Join(missing, ", "))
	}
	return out, nil
}

// resolveCustomSpec loads the custom tool spec for a call (persisted row or the
// unsaved operator test spec).
func (b *ToolBroker) resolveCustomSpec(call ToolCall) (blackboard.AgentCustomTool, error) {
	if call.CustomSpec != nil {
		return *call.CustomSpec, nil
	}
	key := strings.TrimPrefix(call.ToolName, "custom__")
	t, ok, err := b.board.GetAgentCustomTool(key)
	if err != nil {
		return t, err
	}
	if !ok {
		return t, fmt.Errorf("custom tool %q not found", key)
	}
	return t, nil
}

func (b *ToolBroker) executeCustomTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	spec, err := b.resolveCustomSpec(call)
	if err != nil {
		return fail(err.Error())
	}
	if !call.OperatorApproved && !spec.Enabled {
		return ToolOutcome{Output: "custom tool " + spec.Key + " is disabled", IsError: true, ExitCode: -1, Status: "denied"}, nil
	}
	if spec.Kind == "shell" {
		return fail("custom shell declarations are not executable tools; they only describe Shell snippets")
	}
	sessionDir := b.sessionDir(call.SessionID)
	workspaceDir := filepath.Join(sessionDir, "workspace")
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		return fail("cannot create workspace: " + err.Error())
	}
	var params map[string]any
	if err := json.Unmarshal(call.Input, &params); err != nil {
		return fail("invalid custom tool input: " + err.Error())
	}
	// Apply defaults from the definition, then validate against the schema.
	var defaults map[string]any
	_ = json.Unmarshal([]byte(spec.DefaultArgsJSON), &defaults)
	for k, v := range defaults {
		if _, exists := params[k]; !exists {
			params[k] = v
		}
	}
	var schema map[string]any
	_ = json.Unmarshal([]byte(spec.InputSchemaJSON), &schema)
	if schema == nil {
		schema = map[string]any{}
	}
	if err := validateAgainstSchema(schema, map[string]any(params), ""); err != nil {
		return fail("input validation failed: " + err.Error())
	}
	timeout := time.Duration(spec.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	switch spec.Kind {
	case "command":
		rendered, err := renderCommandTemplate(spec.Template, params)
		if err != nil {
			return fail(err.Error())
		}
		return b.executeCustomCommand(ctx, call, sessionDir, workspaceDir, rendered, timeout)
	case "script":
		return b.executeCustomScript(ctx, call, sessionDir, workspaceDir, spec, params, timeout)
	case "http":
		return b.executeCustomHTTP(ctx, call, sessionDir, spec, params, timeout)
	}
	return fail("unsupported custom tool kind " + spec.Kind)
}

func (b *ToolBroker) executeCustomCommand(ctx context.Context, call ToolCall, sessionDir, workspaceDir, rendered string, timeout time.Duration) (ToolOutcome, error) {
	actx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cpu := b.cfg.ShellCPUSec
	if cpu <= 0 {
		cpu = 60
	}
	memKB := b.cfg.ShellMemMB * 1024
	if memKB <= 0 {
		memKB = 1024 * 1024
	}
	prefix := fmt.Sprintf("ulimit -t %d 2>/dev/null; ulimit -v %d 2>/dev/null; exec bash -c \"$1\"", cpu, memKB)
	cmd := exec.CommandContext(actx, "bash", "-c", prefix, "_", rendered)
	cmd.Dir = workspaceDir
	cmd.Env = b.shellEnvFor(call.SessionID, sessionDir)
	outBuf := &limitedBuffer{limit: 256 * 1024}
	errBuf := &limitedBuffer{limit: 32 * 1024}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var timedOut bool
	cmd.Cancel = func() error {
		timedOut = true
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errorsAsExit(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "custom command exit_code: %d\n", exitCode)
	if timedOut {
		fmt.Fprintf(&sb, "timed_out: true (limit %s)\n", timeout)
	}
	if outBuf.truncated {
		sb.WriteString("stdout_truncated: true\n")
	}
	fmt.Fprintf(&sb, "stdout:\n%s\n", outBuf.String())
	if errBuf.truncated {
		sb.WriteString("stderr_truncated: true\n")
	}
	fmt.Fprintf(&sb, "stderr:\n%s\n", errBuf.String())
	out := truncateText(sb.String(), 220*1024)
	status := "completed"
	isError := false
	if timedOut && ctx.Err() == nil {
		status, isError = "failed", true
	} else if ctx.Err() != nil {
		status, isError = "cancelled", true
	} else if exitCode != 0 {
		status, isError = "failed", true
	}
	return ToolOutcome{Output: out, IsError: isError, ExitCode: exitCode, Status: status}, nil
}

func errorsAsExit(err error, target **exec.ExitError) bool {
	if e, ok := err.(*exec.ExitError); ok {
		*target = e
		return true
	}
	return false
}

func (b *ToolBroker) executeCustomScript(ctx context.Context, call ToolCall, sessionDir, workspaceDir string, spec blackboard.AgentCustomTool, params map[string]any, timeout time.Duration) (ToolOutcome, error) {
	tmpDir := filepath.Join(workspaceDir, ".cobble-tools")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return ToolOutcome{Output: "cannot create script directory: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	scriptPath := filepath.Join(tmpDir, spec.Key+"-"+newID("run")+".py")
	if err := os.WriteFile(scriptPath, []byte(spec.Template), 0o644); err != nil {
		return ToolOutcome{Output: "cannot write script: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	defer os.Remove(scriptPath)
	paramsJSON, _ := json.Marshal(params)
	actx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cpu := b.cfg.ShellCPUSec
	if cpu <= 0 {
		cpu = 60
	}
	memKB := b.cfg.ShellMemMB * 1024
	if memKB <= 0 {
		memKB = 1024 * 1024
	}
	env := b.shellEnvFor(call.SessionID, sessionDir)
	// Expose parameters as env vars in addition to stdin JSON.
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		envKey := "COBBLE_PARAM_" + regexp.MustCompile(`[^A-Za-z0-9_]`).ReplaceAllString(strings.ToUpper(k), "_")
		env = append(env, envKey+"="+paramString(params[k]))
	}
	prefix := fmt.Sprintf("ulimit -t %d 2>/dev/null; ulimit -v %d 2>/dev/null; exec python3 \"$1\"", cpu, memKB)
	cmd := exec.CommandContext(actx, "bash", "-c", prefix, "_", scriptPath)
	cmd.Dir = workspaceDir
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(paramsJSON)
	outBuf := &limitedBuffer{limit: 256 * 1024}
	errBuf := &limitedBuffer{limit: 32 * 1024}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var timedOut bool
	cmd.Cancel = func() error {
		timedOut = true
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errorsAsExit(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "custom script exit_code: %d\n", exitCode)
	if timedOut {
		fmt.Fprintf(&sb, "timed_out: true (limit %s)\n", timeout)
	}
	if outBuf.truncated {
		sb.WriteString("stdout_truncated: true\n")
	}
	fmt.Fprintf(&sb, "stdout:\n%s\n", outBuf.String())
	if errBuf.truncated {
		sb.WriteString("stderr_truncated: true\n")
	}
	fmt.Fprintf(&sb, "stderr:\n%s\n", errBuf.String())
	out := truncateText(sb.String(), 220*1024)
	status := "completed"
	isError := false
	if timedOut && ctx.Err() == nil {
		status, isError = "failed", true
	} else if ctx.Err() != nil {
		status, isError = "cancelled", true
	} else if exitCode != 0 {
		status, isError = "failed", true
	}
	return ToolOutcome{Output: out, IsError: isError, ExitCode: exitCode, Status: status}, nil
}

func (b *ToolBroker) resolveToolSecret(value string) (string, error) {
	v := strings.TrimSpace(value)
	if strings.HasPrefix(v, "secret:") {
		name := strings.TrimPrefix(v, "secret:")
		if b.engine == nil {
			return "", fmt.Errorf("secret store unavailable")
		}
		return b.engine.secretLookup(name)
	}
	if strings.HasPrefix(v, "env:") {
		return os.Getenv(strings.TrimPrefix(v, "env:")), nil
	}
	return v, nil
}

func (b *ToolBroker) executeCustomHTTP(ctx context.Context, call ToolCall, sessionDir string, spec blackboard.AgentCustomTool, params map[string]any, timeout time.Duration) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	rawURL, err := renderRawTemplate(spec.HTTPURL, params, false)
	if err != nil {
		return fail(err.Error())
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fail("invalid URL: " + err.Error())
	}
	if err := b.egressPolicy().CheckURL(u); err != nil {
		return ToolOutcome{Output: "blocked by Cobble network policy: " + err.Error(), IsError: true, ExitCode: -1, Status: "denied"}, nil
	}
	bodyText := spec.HTTPBody
	if bodyText != "" {
		trimmed := strings.TrimSpace(bodyText)
		jsonBody := strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")
		bodyText, err = renderRawTemplate(bodyText, params, jsonBody)
		if err != nil {
			return fail(err.Error())
		}
	}
	method := strings.ToUpper(spec.HTTPMethod)
	if method == "" {
		method = "GET"
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), strings.NewReader(bodyText))
	if err != nil {
		return fail("request error: " + err.Error())
	}
	var headers map[string]string
	_ = json.Unmarshal([]byte(spec.HTTPHeadersJSON), &headers)
	hkeys := make([]string, 0, len(headers))
	for k := range headers {
		hkeys = append(hkeys, k)
	}
	sort.Strings(hkeys)
	for _, k := range hkeys {
		val, err := renderRawTemplate(headers[k], params, false)
		if err != nil {
			return fail("header " + k + ": " + err.Error())
		}
		val, err = b.resolveToolSecret(val)
		if err != nil {
			return fail("header " + k + " secret error: " + err.Error())
		}
		if strings.ContainsAny(val, "\r\n") {
			return fail("header " + k + " contains CR/LF")
		}
		req.Header.Set(k, val)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Cobble-Custom-Tool/0.1")
	}
	client, err := b.governedHTTPClient(call.SessionID, timeout, "")
	if err != nil {
		return fail("http client error: " + err.Error())
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ToolOutcome{Output: "cancelled: " + ctx.Err().Error(), IsError: true, ExitCode: -1, Status: "cancelled"}, nil
		}
		return fail("request failed: " + err.Error())
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if readErr != nil {
		return fail("read body failed: " + readErr.Error())
	}
	truncated := false
	if len(body) > 2<<20 {
		body = body[:2<<20]
		truncated = true
	}
	sum := sha256.Sum256(body)
	hexSum := hex.EncodeToString(sum[:])
	rawDir := filepath.Join(sessionDir, "artifacts", "custom-http")
	_ = os.MkdirAll(rawDir, 0o755)
	rawPath := filepath.Join(rawDir, hexSum+".bin")
	_ = os.WriteFile(rawPath, body, 0o644)
	if _, err := b.board.AddArtifact(blackboard.Artifact{
		ArtifactID: "custom-" + hexSum[:16], ChallengeID: call.SessionID, Kind: "agent.custom.http",
		Path: rawPath, SHA256: hexSum, Bytes: int64(len(body)),
		Metadata: mustJSON(map[string]any{"url": resp.Request.URL.String(), "status": resp.StatusCode, "tool": spec.Key}),
	}); err != nil {
		return fail("record raw artifact failed: " + err.Error())
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "custom tool: %s\nfinal_url: %s\nstatus: %d\nduration_ms: %d\nbytes: %d\nsha256: %s\ntruncated: %v\n",
		spec.Key, resp.Request.URL.String(), resp.StatusCode, time.Since(start).Milliseconds(), len(body), hexSum, truncated)
	sb.WriteString("headers:\n")
	hkeysResp := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		hkeysResp = append(hkeysResp, k)
	}
	sort.Strings(hkeysResp)
	redactNames := map[string]bool{"set-cookie": true, "authorization": true, "www-authenticate": false}
	for _, k := range hkeysResp {
		val := strings.Join(resp.Header.Values(k), ", ")
		if redactNames[strings.ToLower(k)] {
			val = "[REDACTED]"
		}
		fmt.Fprintf(&sb, "  %s: %s\n", k, truncateText(val, 500))
	}
	if utf8.Valid(body) && !bytes.ContainsRune(body, 0) {
		fmt.Fprintf(&sb, "body_text:\n%s\n", truncateText(RedactResearchText(string(body)), 60000))
	} else {
		fmt.Fprintf(&sb, "body: (binary %d bytes; raw artifact custom-%s at %s)\n", len(body), hexSum[:16], rawPath)
	}
	return ToolOutcome{Output: truncateText(sb.String(), 80000), ExitCode: 0, Status: "completed"}, nil
}
