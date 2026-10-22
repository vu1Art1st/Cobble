package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/tools"
)

// ExecutorOptions configure the shared intent executor.
type ExecutorOptions struct {
	Self           string // cobble binary path (shim entry)
	Script         string // Python worker script
	Interpreter    string // python3
	DefaultTimeout time.Duration
	DefaultMemMB   int64
	DefaultCPUSec  int64
	MaxAttempts    int
	Tools          *tools.Manifest
}

// Executor claims and runs one intent at a time through the sealed worker.
type Executor struct {
	Opts   ExecutorOptions
	Board  *blackboard.Blackboard
	Logger *slog.Logger
}

// ExecuteOne claims the oldest pending intent and runs it to a terminal
// state (done/failed/requeued). Returns ok=false when no work is pending.
func (e *Executor) ExecuteOne(ctx context.Context) (blackboard.Intent, bool, error) {
	it, ok, err := e.Board.ClaimPending()
	if err != nil || !ok {
		return it, false, err
	}
	if e.RejectNonWhitelisted(it) {
		return it, true, nil
	}
	e.execute(ctx, it)
	return it, true, nil
}

func (e *Executor) execute(ctx context.Context, it blackboard.Intent) {
	o := e.optsFor(it)

	res := Run(ctx, Options{
		Self:        o.self,
		Script:      o.script,
		Interpreter: o.interpreter,
		MemLimitMB:  o.memMB,
		CPULimitSec: o.cpuSec,
		Timeout:     o.timeout,
	}, it)

	switch {
	case res.TimedOut:
		e.Logger.Warn("worker timed out", "id", it.ID, "attempt", it.Attempts, "stderr_tail", tail(res.Stderr, 300))
		if it.Attempts >= e.Opts.MaxAttempts {
			if err := e.Board.FailIntent(it.ID, "worker timeout"); err != nil {
				e.Logger.Error("fail intent", "id", it.ID, "err", err)
			}
		} else if err := e.Board.RequeueIntent(it.ID); err != nil {
			e.Logger.Error("requeue intent", "id", it.ID, "err", err)
		}

	case res.Err != nil:
		e.Logger.Warn("worker failed", "id", it.ID, "kind", it.Kind, "err", res.Err)
		if err := e.Board.FailIntent(it.ID, res.Err.Error()); err != nil {
			e.Logger.Error("fail intent", "id", it.ID, "err", err)
		}

	default:
		e.Logger.Info("worker ok", "id", it.ID, "kind", it.Kind)
		if err := e.Board.FinishIntent(it.ID, string(res.Result)); err != nil {
			e.Logger.Error("finish intent", "id", it.ID, "err", err)
		}
		if it.Kind == "run_tool" {
			e.recordToolRun(it, res)
			e.recordFact(it, res)
		}
	}
}

type execOpts struct {
	self, script, interpreter string
	memMB, cpuSec             int64
	timeout                   time.Duration
}

func (e *Executor) optsFor(it blackboard.Intent) execOpts {
	o := execOpts{
		self: e.Opts.Self, script: e.Opts.Script, interpreter: e.Opts.Interpreter,
		memMB: e.Opts.DefaultMemMB, cpuSec: e.Opts.DefaultCPUSec, timeout: e.Opts.DefaultTimeout,
	}
	if it.Kind != "run_tool" || e.Opts.Tools == nil {
		return o
	}
	var p struct {
		Tool string `json:"tool"`
	}
	if err := json.Unmarshal([]byte(it.Payload), &p); err != nil || p.Tool == "" {
		e.Logger.Warn("run_tool payload missing tool", "id", it.ID)
		// leave defaults; the payload error surfaces as a worker failure
		return o
	}
	tool, ok := e.Opts.Tools.Lookup(p.Tool)
	if !ok {
		return o // rejection handled below
	}
	o.memMB = int64(tool.MaxMemoryMB) + 100
	o.cpuSec = int64(tool.TimeoutS)
	o.timeout = time.Duration(tool.TimeoutS) * time.Second
	return o
}

// RejectNonWhitelisted fails intents whose tool is not in the manifest. It is
// called by ClaimAndCheck before execution; kept separate so the machine and
// the CLI share the exact same hard gate.
func (e *Executor) RejectNonWhitelisted(it blackboard.Intent) bool {
	if it.Kind != "run_tool" || e.Opts.Tools == nil {
		return false
	}
	var p struct {
		Tool string `json:"tool"`
	}
	if err := json.Unmarshal([]byte(it.Payload), &p); err != nil || p.Tool == "" {
		_ = e.Board.FailIntent(it.ID, "run_tool requires {tool, params}")
		return true
	}
	if _, ok := e.Opts.Tools.Lookup(p.Tool); !ok {
		e.Logger.Warn("tool not whitelisted", "tool", p.Tool, "id", it.ID)
		_ = e.Board.FailIntent(it.ID, "tool not whitelisted: "+p.Tool)
		_ = e.Board.RecordToolRun(blackboard.ToolRun{
			ChallengeID: it.ChallengeID, IntentID: it.ID, Tool: p.Tool, ExitCode: 126,
		})
		return true
	}
	return false
}

func (e *Executor) recordToolRun(it blackboard.Intent, res RunResult) {
	var r struct {
		Tool        string `json:"tool"`
		ExitCode    int    `json:"exit_code"`
		StdoutBytes int64  `json:"stdout_bytes"`
		StderrBytes int64  `json:"stderr_bytes"`
		RSSKB       int64  `json:"max_rss_kb"`
		DurationMS  int64  `json:"duration_ms"`
	}
	if err := json.Unmarshal(res.Result, &r); err != nil {
		e.Logger.Warn("decode tool result for audit", "id", it.ID, "err", err)
		return
	}
	if err := e.Board.RecordToolRun(blackboard.ToolRun{
		ChallengeID: it.ChallengeID,
		IntentID:    it.ID,
		Tool:        r.Tool,
		ExitCode:    r.ExitCode,
		StdoutBytes: r.StdoutBytes,
		StderrBytes: r.StderrBytes,
		RSSKB:       r.RSSKB,
		DurationMS:  r.DurationMS,
	}); err != nil {
		e.Logger.Error("record tool run", "id", it.ID, "err", err)
	}
}

// recordFact turns the tool summary into one compact blackboard fact so the
// reason phase and grounding see the evidence.
func (e *Executor) recordFact(it blackboard.Intent, res RunResult) {
	if it.ChallengeID == "" {
		return
	}
	var r struct {
		Tool       string   `json:"tool"`
		StdoutPath string   `json:"stdout_path"`
		StderrPath string   `json:"stderr_path"`
		Summary    []string `json:"summary"`
	}
	if err := json.Unmarshal(res.Result, &r); err != nil || len(r.Summary) == 0 {
		return
	}
	content := fmt.Sprintf("tool %s raw_evidence(stdout=%s stderr=%s): %s",
		r.Tool, r.StdoutPath, r.StderrPath, strings.Join(r.Summary, " | "))
	if len(content) > 2400 {
		content = content[:2400] + "...[trimmed]"
	}
	if err := e.Board.AddFact(it.ChallengeID, content, fmt.Sprintf("intent#%d", it.ID), 0.7); err != nil {
		e.Logger.Error("record fact", "id", it.ID, "err", err)
	}
}
