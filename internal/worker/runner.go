// Package worker runs one-shot Python workers under hard resource seals.
package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"cobble/internal/blackboard"
)

const defaultMaxOutputBytes = 64 * 1024

// Options configure a single worker run.
type Options struct {
	Self           string        // path to the cobble binary (used for the shim)
	Script         string        // Python worker script path
	Interpreter    string        // Python interpreter
	MemLimitMB     int64         // RLIMIT_AS for the worker process tree
	CPULimitSec    int64         // RLIMIT_CPU for the worker process tree
	Timeout        time.Duration // wall-clock timeout
	MaxOutputBytes int64         // captured stdout/stderr cap per stream
	// Dir is the working directory for the worker process; empty inherits the
	// current directory. Env, when non-nil, replaces the process environment
	// (used by agent tools to pass a sanitized environment and session dirs).
	Dir string
	Env []string
}

// RunResult is the outcome of one worker execution.
type RunResult struct {
	Result         json.RawMessage // raw JSON-RPC "result" field on success
	Stdout         string
	Stderr         string
	StderrErrors   int
	StderrWarnings int
	ErrorSignature string
	TimedOut       bool
	Err            error
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Run executes the worker for one intent. The worker is launched through the
// cobble binary itself in "__shim" mode, which applies RLIMIT_AS / RLIMIT_CPU
// before exec-ing Python, so the limits cover the interpreter and every child
// it spawns.
func Run(ctx context.Context, o Options, intent blackboard.Intent) RunResult {
	actx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()

	params, err := json.Marshal(map[string]any{
		"kind":    intent.Kind,
		"payload": json.RawMessage(intent.Payload),
	})
	if err != nil {
		return RunResult{Err: fmt.Errorf("marshal params: %w", err)}
	}
	req, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "run",
		"params":  json.RawMessage(params),
	})
	if err != nil {
		return RunResult{Err: fmt.Errorf("marshal request: %w", err)}
	}

	cmd := exec.CommandContext(actx, o.Self,
		"__shim",
		fmt.Sprintf("--as=%d", o.MemLimitMB*1024*1024),
		fmt.Sprintf("--cpu=%d", o.CPULimitSec),
		"--", o.Interpreter, o.Script,
	)
	cmd.Stdin = bytes.NewReader(append(req, '\n'))
	if o.Dir != "" {
		cmd.Dir = o.Dir
	}
	if o.Env != nil {
		cmd.Env = o.Env
	}
	outputCap := o.MaxOutputBytes
	if outputCap <= 0 {
		outputCap = defaultMaxOutputBytes
	}
	if outputCap > int64(^uint(0)>>1) {
		outputCap = defaultMaxOutputBytes
	}
	out := newTruncBuffer(int(outputCap))
	errb := newTruncBuffer(int(outputCap))
	cmd.Stdout = out
	cmd.Stderr = errb
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // own process group
	var timedOut bool
	cmd.Cancel = func() error {
		timedOut = true
		if cmd.Process != nil {
			// Kill the whole group: worker + any tool subprocesses.
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 3 * time.Second

	runErr := cmd.Run()
	errors, warnings, signature := ClassifyStderr(errb.String())
	if timedOut {
		return RunResult{
			Stdout: out.String(), Stderr: errb.String(), StderrErrors: errors,
			StderrWarnings: warnings, ErrorSignature: signature, TimedOut: true,
		}
	}
	if runErr != nil {
		return RunResult{
			Stdout: out.String(), Stderr: errb.String(), StderrErrors: errors,
			StderrWarnings: warnings, ErrorSignature: signature,
			Err: fmt.Errorf("worker exited: %w; stderr: %s", runErr, tail(errb.String(), 400)),
		}
	}

	// Parse the single JSON-RPC response line.
	line := strings.TrimSpace(out.String())
	if i := strings.LastIndexByte(line, '\n'); i >= 0 {
		line = strings.TrimSpace(line[i+1:])
	}
	if line == "" {
		return RunResult{
			Stdout: out.String(), Stderr: errb.String(), StderrErrors: errors,
			StderrWarnings: warnings, ErrorSignature: signature,
			Err: fmt.Errorf("worker produced no response"),
		}
	}
	var resp rpcResponse
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return RunResult{
			Stdout: out.String(), Stderr: errb.String(), StderrErrors: errors,
			StderrWarnings: warnings, ErrorSignature: signature,
			Err: fmt.Errorf("bad response: %w; stdout: %s", err, tail(out.String(), 200)),
		}
	}
	if resp.Error != nil {
		return RunResult{
			Stdout: out.String(), Stderr: errb.String(), StderrErrors: errors,
			StderrWarnings: warnings, ErrorSignature: signature,
			Err: fmt.Errorf("rpc error %d: %s", resp.Error.Code, resp.Error.Message),
		}
	}
	return RunResult{
		Result: resp.Result, Stdout: out.String(), Stderr: errb.String(),
		StderrErrors: errors, StderrWarnings: warnings, ErrorSignature: signature,
	}
}

var (
	errorLinePattern   = regexp.MustCompile(`(?i)\b(error|exception|traceback|fatal|panic|failed)\b`)
	warningLinePattern = regexp.MustCompile(`(?i)\b(warn|warning)\b`)
)

// ClassifyStderr counts deduplicated issue lines and derives a stable
// signature from the first normalized error line.
func ClassifyStderr(text string) (errors, warnings int, signature string) {
	seen := make(map[string]bool)
	var signatures []string
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		normalized := strings.Join(strings.Fields(line), " ")
		if len(normalized) > 300 {
			normalized = normalized[:300]
		}
		key := strings.ToLower(normalized)
		if seen[key] {
			continue
		}
		seen[key] = true
		switch {
		case errorLinePattern.MatchString(normalized):
			errors++
			signatures = append(signatures, normalized)
		case warningLinePattern.MatchString(normalized):
			warnings++
		}
	}
	if len(signatures) == 0 {
		return errors, warnings, ""
	}
	sort.Strings(signatures)
	sum := sha256.Sum256([]byte(strings.Join(signatures, "\n")))
	return errors, warnings, fmt.Sprintf("%x", sum[:8])
}

// truncBuffer keeps at most cap bytes of output but always reports full write
// lengths so the pipe never blocks.
type truncBuffer struct {
	buf bytes.Buffer
	cap int
}

func newTruncBuffer(cap int) *truncBuffer {
	return &truncBuffer{cap: cap}
}

func (b *truncBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if room := b.cap - b.buf.Len(); room > 0 {
		if len(p) > room {
			p = p[:room]
		}
		b.buf.Write(p)
	}
	return n, nil
}

func (b *truncBuffer) String() string { return b.buf.String() }

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
