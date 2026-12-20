package agent

// Worker 22 tool family wired into the agent ToolBroker (phase 3, ADR-0036).
// Execution reuses the one-shot Python worker protocol and its shim/RLIMIT/
// process-group sandbox (internal/worker), never a copied command
// implementation and never the old intent state machine: the agent executor
// builds a one-shot run_tool intent directly, and the result is recorded by
// core as a ToolRun/artifact/evidence.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/worker"
)

var workerToolNames = map[string]bool{
	"file": true, "strings": true, "xxd": true, "readelf": true, "objdump": true,
	"unzip": true, "tar": true, "seven_zip": true, "binwalk": true, "rabin2": true,
	"radare2": true, "upx": true, "tshark": true, "capinfos": true, "scapy": true,
	"exiftool": true, "zbar": true, "curl": true, "python_crypto": true, "ghidra": true,
	"log_analysis": true, "python_script": true,
}

func isWorkerToolName(name string) bool { return workerToolNames[name] }

// workerTool returns the manifest definition for a worker tool.
func (eco *ecosystem) workerTool(name string) (workerManifestTool, bool) {
	if eco == nil || eco.workerTools == nil {
		return workerManifestTool{}, false
	}
	t, ok := eco.workerTools[name]
	if !ok {
		return workerManifestTool{}, false
	}
	var schema map[string]any
	if len(t.InputSchema) > 0 {
		_ = json.Unmarshal(t.InputSchema, &schema)
	}
	if schema == nil {
		schema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return workerManifestTool{
		Name: t.Name, Description: describeWorkerTool(t.Name, t.Namespace, t.Risk, t.TimeoutS, schema), Schema: schema,
		TimeoutS: t.TimeoutS, MaxMemoryMB: t.MaxMemoryMB, MaxOutputBytes: t.MaxOutputBytes,
		Risk: t.Risk, Namespace: t.Namespace,
	}, true
}

type workerManifestTool struct {
	Name, Description, Risk, Namespace string
	Schema                             map[string]any
	TimeoutS, MaxMemoryMB              int
	MaxOutputBytes                     int64
}

func workerToolNamesSorted() []string {
	out := make([]string, 0, len(workerToolNames))
	for name := range workerToolNames {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// workerDescription builds a short model-facing description from manifest
// metadata (tags/risk/namespace are data, not instructions).
func describeWorkerTool(name, namespace, risk string, timeout int, schema map[string]any) string {
	props := ""
	if p, ok := schema["properties"].(map[string]any); ok {
		keys := make([]string, 0, len(p))
		for k := range p {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		props = strings.Join(keys, ", ")
	}
	desc := fmt.Sprintf("Cobble worker tool %q (%s, risk %s, timeout %ds) running in the session's governed sandbox. Parameters: %s.", name, namespace, risk, timeout, props)
	if timeout >= 300 {
		desc += " Long-running; large outputs are capped and raw output files stay inside the session workspace."
	}
	return desc
}

// resolveWorkerBin picks the executable that implements the __shim mode.
func (b *ToolBroker) resolveWorkerBin() string {
	if v := strings.TrimSpace(os.Getenv("COBBLE_SELF")); v != "" {
		return v
	}
	candidate := filepath.Join(b.cfg.RepoRoot, "bin", "cobble")
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate
	}
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return "cobble"
}

func (b *ToolBroker) workerScriptPath() string {
	p := strings.TrimSpace(b.cfg.WorkerPath)
	if p == "" {
		p = "worker/main.py"
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(b.cfg.RepoRoot, p)
	}
	return p
}

func (b *ToolBroker) workerInterpreter() string {
	if v := strings.TrimSpace(os.Getenv("COBBLE_WORKER_PYTHON")); v != "" {
		return v
	}
	return "python3"
}

// workerAgentEnv builds the sanitized environment for one agent worker run.
// Model API keys and the master key are never passed; proxy/CA settings are.
func (b *ToolBroker) workerAgentEnv(sessionID, sessionDir string) []string {
	keep := map[string]bool{"PATH": true, "LANG": true, "LC_ALL": true, "TERM": true, "USER": true, "LOGNAME": true}
	env := map[string]string{}
	for _, entry := range os.Environ() {
		if i := strings.IndexByte(entry, '='); i > 0 {
			k, v := entry[:i], entry[i+1:]
			if keep[k] {
				env[k] = v
			}
		}
	}
	path := env["PATH"]
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	if b.cfg.RepoRoot != "" {
		path = filepath.Join(b.cfg.RepoRoot, "tools", "bin") + string(os.PathListSeparator) + path
	}
	env["PATH"] = path
	home := filepath.Join(sessionDir, "home")
	tmp := filepath.Join(sessionDir, "tmp")
	_ = os.MkdirAll(home, 0o755)
	_ = os.MkdirAll(tmp, 0o755)
	env["HOME"] = home
	env["TMPDIR"] = tmp
	env["COBBLE_ROOT"] = b.cfg.RepoRoot
	env["COBBLE_WORKDIR"] = sessionDir
	env["COBBLE_WRITE_ROOT"] = filepath.Join(sessionDir, "workspace")
	env["COBBLE_SESSION_ID"] = sessionID
	if b.engine != nil && b.engine.eco != nil && b.engine.eco.workerManifestPath != "" {
		env["COBBLE_TOOLS_MANIFEST"] = b.engine.eco.workerManifestPath
	}
	if proxyURL, caCert := b.effectiveProxyCA(sessionID); proxyURL != "" || caCert != "" {
		if proxyURL != "" {
			env["HTTP_PROXY"], env["HTTPS_PROXY"] = proxyURL, proxyURL
			env["http_proxy"], env["https_proxy"] = proxyURL, proxyURL
		}
		if caCert != "" {
			env["SSL_CERT_FILE"] = caCert
			env["REQUESTS_CA_BUNDLE"] = caCert
			env["CURL_CA_BUNDLE"] = caCert
			env["NODE_EXTRA_CA_CERTS"] = caCert
		}
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+env[k])
	}
	return out
}

func (b *ToolBroker) executeWorkerTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	if b.engine == nil || b.engine.eco == nil {
		return ToolOutcome{Output: "worker tools are not configured", IsError: true, ExitCode: -1}, nil
	}
	tool, ok := b.engine.eco.workerTool(call.ToolName)
	if !ok {
		msg := "worker tool " + call.ToolName + " is not in tools/manifest.json"
		if b.engine.eco.workerErr != "" {
			msg += " (" + b.engine.eco.workerErr + ")"
		}
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	var params map[string]any
	if err := json.Unmarshal(call.Input, &params); err != nil {
		return ToolOutcome{Output: "invalid " + call.ToolName + " input: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	sessionDir := b.sessionDir(call.SessionID)
	workspaceDir := filepath.Join(sessionDir, "workspace")
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		return ToolOutcome{Output: "cannot create workspace: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	// Pre-flight network policy for worker curl (the proxy also enforces it and
	// redirects are disabled so every hop is re-checked).
	if call.ToolName == "curl" {
		if rawURL, _ := params["url"].(string); rawURL != "" {
			u, err := url.Parse(strings.TrimSpace(rawURL))
			if err != nil {
				return ToolOutcome{Output: "invalid curl URL: " + err.Error(), IsError: true, ExitCode: -1}, nil
			}
			if err := b.egressPolicy().CheckURL(u); err != nil {
				return ToolOutcome{Output: "blocked by Cobble network policy: " + err.Error(), IsError: true, ExitCode: -1, Status: "denied"}, nil
			}
		}
	}
	payload, _ := json.Marshal(map[string]any{"tool": call.ToolName, "params": params})
	// Outer timeout is slightly larger than the manifest tool timeout so the
	// worker's own subprocess timeout produces the structured timeout result;
	// the outer seal is a hard backstop.
	outerTimeout := time.Duration(tool.TimeoutS)*time.Second + 5*time.Second
	// The shim's RLIMIT_AS covers the Python worker itself (threads, imports),
	// so mirror the Contest Auto executor: tool memory + 100MB headroom; Ghidra
	// needs 4096MB virtual address space for the JVM.
	memMB := int64(tool.MaxMemoryMB) + 100
	if tool.Name == "ghidra" {
		memMB = 4096
	}
	opts := worker.Options{
		Self:           b.resolveWorkerBin(),
		Script:         b.workerScriptPath(),
		Interpreter:    b.workerInterpreter(),
		MemLimitMB:     memMB,
		CPULimitSec:    int64(tool.TimeoutS),
		Timeout:        outerTimeout,
		MaxOutputBytes: tool.MaxOutputBytes,
		Dir:            sessionDir,
		Env:            b.workerAgentEnv(call.SessionID, sessionDir),
	}
	actx, cancel := context.WithTimeout(ctx, outerTimeout+2*time.Second)
	defer cancel()
	res := worker.Run(actx, opts, blackboard.Intent{Kind: "run_tool", Payload: string(payload)})
	if res.Err != nil && !res.TimedOut {
		return ToolOutcome{Output: "worker failed: " + res.Err.Error() + workerStderrSuffix(res.Stderr), IsError: true, ExitCode: -1}, nil
	}
	if res.TimedOut {
		return ToolOutcome{Output: fmt.Sprintf("worker timed out after %s (manifest timeout %ds)", outerTimeout, tool.TimeoutS) + workerStderrSuffix(res.Stderr), IsError: true, ExitCode: -1, Status: "failed"}, nil
	}
	if len(res.Result) == 0 {
		return ToolOutcome{Output: "worker returned no result" + workerStderrSuffix(res.Stderr), IsError: true, ExitCode: -1}, nil
	}
	var wr struct {
		Tool           string         `json:"tool"`
		Status         string         `json:"status"`
		ExitCode       int            `json:"exit_code"`
		TimedOut       bool           `json:"timed_out"`
		DurationMS     int64          `json:"duration_ms"`
		StdoutBytes    int64          `json:"stdout_bytes"`
		StderrBytes    int64          `json:"stderr_bytes"`
		Summary        []string       `json:"summary"`
		Truncated      bool           `json:"truncated"`
		Error          string         `json:"error"`
		StdoutPath     string         `json:"stdout_path"`
		StderrPath     string         `json:"stderr_path"`
		Diagnostics    map[string]any `json:"diagnostics"`
		MaxOutputBytes int64          `json:"max_output_bytes"`
	}
	if err := json.Unmarshal(res.Result, &wr); err != nil {
		return ToolOutcome{Output: "worker returned non-JSON result: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	if wr.Tool == "" {
		// A worker-level error such as an unknown kind.
		return ToolOutcome{Output: "worker error: " + truncateText(string(res.Result), 2000), IsError: true, ExitCode: -1}, nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "tool: %s\nstatus: %s\nexit_code: %d\ntimed_out: %v\nduration_ms: %d\nstdout_bytes: %d\nstderr_bytes: %d\ntruncated: %v\n",
		wr.Tool, wr.Status, wr.ExitCode, wr.TimedOut, wr.DurationMS, wr.StdoutBytes, wr.StderrBytes, wr.Truncated)
	if wr.Error != "" {
		fmt.Fprintf(&sb, "error: %s\n", wr.Error)
	}
	if len(wr.Summary) > 0 {
		sb.WriteString("summary:\n")
		for _, line := range wr.Summary {
			fmt.Fprintf(&sb, "  - %s\n", line)
		}
	}
	const rawLimit = 160 * 1024
	if raw := b.readWorkerRawFile(sessionDir, wr.StdoutPath, rawLimit); raw != "" {
		fmt.Fprintf(&sb, "stdout:\n%s\n", raw)
	}
	if raw := b.readWorkerRawFile(sessionDir, wr.StderrPath, 16*1024); raw != "" {
		fmt.Fprintf(&sb, "stderr:\n%s\n", raw)
	}
	out := truncateText(sb.String(), 220*1024)
	isError := wr.TimedOut || wr.ExitCode != 0 || wr.Status == "tool_error"
	status := "completed"
	if wr.TimedOut && ctx.Err() == nil {
		isError, status = true, "failed"
	} else if ctx.Err() != nil {
		isError, status = true, "cancelled"
	} else if isError {
		status = "failed"
	}
	return ToolOutcome{Output: out, IsError: isError, ExitCode: wr.ExitCode, Status: status}, nil
}

func workerStderrSuffix(stderr string) string {
	s := strings.TrimSpace(stderr)
	if s == "" {
		return ""
	}
	return "\nworker stderr: " + truncateText(RedactResearchText(s), 1500)
}

// readWorkerRawFile reads a worker raw output file only if it resolves inside
// the session directory (defense against a tampered result).
func (b *ToolBroker) readWorkerRawFile(sessionDir, rawPath string, limit int) string {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return ""
	}
	target, err := resolveSessionPath(sessionDir, filepath.Join(sessionDir, "workspace"), rawPath, false)
	if err != nil {
		return ""
	}
	f, err := os.Open(target)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return ""
	}
	truncated := false
	if len(data) > limit {
		data = data[:limit]
		truncated = true
	}
	out := string(data)
	if truncated {
		out += "\n…[raw output truncated at " + fmt.Sprint(limit) + " bytes]"
	}
	return out
}

var _ = exec.Command
