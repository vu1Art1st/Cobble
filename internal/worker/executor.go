package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"cobble/internal/blackboard"
	"cobble/internal/harness"
	"cobble/internal/tools"
)

// ExecutorOptions configure the shared intent executor.
type ExecutorOptions struct {
	Self           string // cobble binary path (shim entry)
	Script         string // Python worker script
	Interpreter    string // python3
	Owner          string // lease owner for claimed intents
	DefaultTimeout time.Duration
	DefaultMemMB   int64
	DefaultCPUSec  int64
	MaxAttempts    int
	Tools          *tools.Manifest
	Process        ProcessProvider
}

// ProcessProvider runs one sealed worker invocation.
type ProcessProvider interface {
	Run(ctx context.Context, opts Options, intent blackboard.Intent) RunResult
}

type sealedProcessProvider struct{}

func (sealedProcessProvider) Run(ctx context.Context, opts Options, intent blackboard.Intent) RunResult {
	return Run(ctx, opts, intent)
}

// Executor claims and runs one intent at a time through the sealed worker.
type Executor struct {
	Opts    ExecutorOptions
	Board   *blackboard.Blackboard
	Session *harness.SessionLog
	Logger  *slog.Logger
}

func canonicalToolContracts() bool {
	return os.Getenv("COBBLE_HARNESS_CANONICAL") != "0"
}

// ExecuteOne claims the oldest pending intent and runs it to a terminal
// state (done/failed/requeued). Returns ok=false when no work is pending.
func (e *Executor) ExecuteOne(ctx context.Context) (blackboard.Intent, bool, error) {
	owner := e.Opts.Owner
	if owner == "" {
		owner = "executor"
	}
	it, ok, err := e.Board.ClaimPendingWithLease(owner, 5*time.Minute)
	if err != nil || !ok {
		return it, false, err
	}
	if e.Session != nil {
		_ = e.Session.Append("intent/claimed", it.ChallengeID, map[string]any{
			"intent_id": it.ID, "generation": it.Generation, "lease_owner": it.LeaseOwner,
			"lease_until": it.LeaseUntil, "kind": it.Kind,
		})
	}
	allowed, err := e.intentAllowed(it)
	if err != nil {
		return it, true, err
	}
	if !allowed {
		_ = e.Board.AbandonIntent(it.ID, "challenge is not active or generation changed")
		if e.Session != nil {
			_ = e.Session.Append("intent/stale", it.ChallengeID, map[string]any{"intent_id": it.ID, "generation": it.Generation})
		}
		return it, true, nil
	}
	if e.RejectNonWhitelisted(it) {
		return it, true, nil
	}
	if it.Kind == "run_tool" {
		normalized, err := e.normalizeRunToolIntent(it)
		if err != nil {
			_ = e.Board.FailIntent(it.ID, "tool schema preflight: "+err.Error())
			if e.Session != nil {
				_ = e.Session.Append("tool/failed", it.ChallengeID, map[string]any{"intent_id": it.ID, "stage": "preflight", "error": err.Error()})
			}
			return it, true, nil
		}
		it = normalized
	}
	switch it.Kind {
	case "read_evidence":
		e.executeReadEvidence(it)
	case "tool_schema":
		e.executeToolSchema(it)
	case "remember":
		e.executeRemember(it)
	case "recall":
		e.executeRecall(it)
	default:
		e.execute(ctx, it)
	}
	return it, true, nil
}

func (e *Executor) execute(ctx context.Context, it blackboard.Intent) {
	o := e.optsFor(it)
	if e.Session != nil {
		_ = e.Session.Append("tool/pre-execute", it.ChallengeID, map[string]any{
			"intent_id": it.ID, "kind": it.Kind, "payload": json.RawMessage(it.Payload),
			"timeout_ms": o.timeout.Milliseconds(), "mem_limit_mb": o.memMB, "cpu_limit_s": o.cpuSec,
		})
	}

	stopLease := e.renewLease(ctx, it)
	defer stopLease()
	res := e.processProvider().Run(ctx, Options{
		Self:           o.self,
		Script:         o.script,
		Interpreter:    o.interpreter,
		MemLimitMB:     o.memMB,
		CPULimitSec:    o.cpuSec,
		Timeout:        o.timeout,
		MaxOutputBytes: o.outputBytes,
	}, it)

	allowed, validErr := e.intentAllowed(it)
	if validErr != nil {
		e.recordFailedToolRun(it, res, 1)
		_ = e.Board.FailIntent(it.ID, "validate intent after execution: "+validErr.Error())
		e.Logger.Error("validate intent after execution", "id", it.ID, "err", validErr)
		return
	}
	if !allowed {
		_ = e.Board.AbandonIntent(it.ID, "challenge abandoned or generation changed while running")
		if e.Session != nil {
			_ = e.Session.Append("intent/stale", it.ChallengeID, map[string]any{"intent_id": it.ID, "generation": it.Generation})
		}
		return
	}

	switch {
	case res.TimedOut:
		e.Logger.Warn("worker timed out", "id", it.ID, "attempt", it.Attempts, "stderr_tail", tail(res.Stderr, 300))
		e.recordFailedToolRun(it, res, 124)
		if it.Attempts >= e.Opts.MaxAttempts {
			if err := e.Board.FailIntent(it.ID, "worker timeout"); err != nil {
				e.Logger.Error("fail intent", "id", it.ID, "err", err)
			}
		} else if err := e.Board.RequeueIntent(it.ID); err != nil {
			e.Logger.Error("requeue intent", "id", it.ID, "err", err)
		}

	case res.Err != nil:
		e.Logger.Warn("worker failed", "id", it.ID, "kind", it.Kind, "err", res.Err)
		e.recordFailedToolRun(it, res, 1)
		if err := e.Board.FailIntent(it.ID, res.Err.Error()); err != nil {
			e.Logger.Error("fail intent", "id", it.ID, "err", err)
		}

	default:
		e.Logger.Info("worker ok", "id", it.ID, "kind", it.Kind)
		if err := e.Board.FinishIntent(it.ID, string(res.Result)); err != nil {
			e.Logger.Error("finish intent", "id", it.ID, "err", err)
			return
		}
		if it.Kind == "run_tool" {
			e.recordToolRun(it, res)
			e.indexToolOutputs(it, res)
			e.recordFact(it, res)
		}
	}
}

func (e *Executor) processProvider() ProcessProvider {
	if e.Opts.Process != nil {
		return e.Opts.Process
	}
	return sealedProcessProvider{}
}

func (e *Executor) intentAllowed(it blackboard.Intent) (bool, error) {
	if it.ChallengeID == "" {
		return true, nil
	}
	challenge, ok, err := e.Board.GetChallenge(it.ChallengeID)
	if err != nil || !ok {
		return false, err
	}
	return challenge.Status == "active" && challenge.Generation == it.Generation, nil
}

func (e *Executor) recordFailedToolRun(it blackboard.Intent, res RunResult, exitCode int) {
	if it.Kind != "run_tool" {
		return
	}
	var p struct {
		Tool string `json:"tool"`
	}
	_ = json.Unmarshal([]byte(it.Payload), &p)
	_ = e.Board.RecordToolRun(blackboard.ToolRun{
		ChallengeID: it.ChallengeID, IntentID: it.ID, Tool: p.Tool, ExitCode: exitCode,
		StderrBytes: int64(len(res.Stderr)), StderrErrorCount: res.StderrErrors,
		StderrWarningCount: res.StderrWarnings, ErrorSignature: res.ErrorSignature,
	})
}

type execOpts struct {
	self, script, interpreter string
	memMB, cpuSec             int64
	timeout                   time.Duration
	outputBytes               int64
}

func (e *Executor) optsFor(it blackboard.Intent) execOpts {
	o := execOpts{
		self: e.Opts.Self, script: e.Opts.Script, interpreter: e.Opts.Interpreter,
		memMB: e.Opts.DefaultMemMB, cpuSec: e.Opts.DefaultCPUSec, timeout: e.Opts.DefaultTimeout,
		outputBytes: defaultMaxOutputBytes,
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
	if tool.MaxOutputBytes > 0 {
		o.outputBytes = tool.MaxOutputBytes
	}
	if tool.Name == "ghidra" {
		// Ghidra 12.2 runs on JDK 25, whose virtual-address reservation is much
		// larger than its heap. The capped wrapper enforces physical memory;
		// RLIMIT_AS must leave room for the JVM to start.
		o.memMB = 4096
	}
	return o
}

func (e *Executor) renewLease(ctx context.Context, it blackboard.Intent) func() {
	if e.Board == nil || it.LeaseOwner == "" {
		return func() {}
	}
	leaseCtx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-leaseCtx.Done():
				return
			case <-ticker.C:
				if err := e.Board.RenewIntentLease(it.ID, it.LeaseOwner, 5*time.Minute); err != nil && e.Logger != nil {
					e.Logger.Warn("renew intent lease", "id", it.ID, "owner", it.LeaseOwner, "err", err)
				}
			}
		}
	}()
	return cancel
}

func (e *Executor) normalizeRunToolIntent(it blackboard.Intent) (blackboard.Intent, error) {
	var outer struct {
		Tool   string         `json:"tool"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal([]byte(it.Payload), &outer); err != nil || outer.Tool == "" {
		return it, fmt.Errorf("requires {tool, params}")
	}
	tool, ok := e.Opts.Tools.Lookup(outer.Tool)
	if !ok {
		return it, fmt.Errorf("unknown tool %q", outer.Tool)
	}
	if outer.Params == nil {
		outer.Params = map[string]any{}
	}
	if _, ok := outer.Params["args"]; ok && canonicalToolContracts() {
		return it, fmt.Errorf("tool %s does not accept raw args; use canonical structured params", outer.Tool)
	}
	if !canonicalToolContracts() {
		aliases := map[string]string{
			"file": "path", "ffile": "path", "filename": "path", "archive_path": "archive",
			"output_dir": "dest", "output": "dest", "destination": "dest",
		}
		for from, to := range aliases {
			if _, exists := outer.Params[to]; !exists {
				if v, ok := outer.Params[from]; ok {
					outer.Params[to] = v
				}
			}
		}
	}
	if (outer.Tool == "unzip" || outer.Tool == "seven_zip") && !canonicalToolContracts() {
		if _, ok := outer.Params["archive"]; !ok {
			if v, ok := outer.Params["path"]; ok {
				outer.Params["archive"] = v
			}
		}
		if _, ok := outer.Params["action"]; !ok {
			if list, ok := outer.Params["list"].(bool); ok && list {
				outer.Params["action"] = "list"
			} else if _, ok := outer.Params["dest"]; ok {
				outer.Params["action"] = "extract"
			} else {
				outer.Params["action"] = "list"
			}
		}
	}
	if outer.Tool == "python_script" && !canonicalToolContracts() {
		if _, ok := outer.Params["code"]; !ok {
			if v, ok := outer.Params["script"]; ok {
				outer.Params["code"] = v
			}
		}
	}
	if rawArgs, ok := outer.Params["args"]; ok && !canonicalToolContracts() {
		var args []string
		switch v := rawArgs.(type) {
		case []any:
			for _, item := range v {
				args = append(args, fmt.Sprint(item))
			}
		case string:
			args = strings.Fields(v)
		}
		for i := 0; i+1 < len(args); i++ {
			switch args[i] {
			case "-r":
				outer.Params["path"] = args[i+1]
			case "-Y":
				outer.Params["display_filter"] = args[i+1]
			case "-z":
				if strings.Contains(args[i+1], "io,phs") {
					outer.Params["mode"] = "protocol-hierarchy"
				}
			}
		}
	}
	if outer.Tool == "radare2" {
		if commands, ok := outer.Params["commands"].(string); ok {
			parts := strings.Split(commands, ";")
			cleaned := make([]any, 0, len(parts))
			for _, part := range parts {
				if part = strings.TrimSpace(part); part != "" {
					cleaned = append(cleaned, part)
				}
			}
			outer.Params["commands"] = cleaned
		}
	}
	if outer.Tool == "ghidra" {
		if functions, ok := outer.Params["functions"].(string); ok {
			parts := strings.Split(functions, ",")
			cleaned := make([]any, 0, len(parts))
			for _, part := range parts {
				if part = strings.TrimSpace(part); part != "" {
					cleaned = append(cleaned, part)
				}
			}
			outer.Params["functions"] = cleaned
		}
		if export, ok := outer.Params["export"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(export)) {
			case "decompile", "c", "pseudo":
				outer.Params["export"] = "pseudocode"
			case "string", "strings":
				outer.Params["export"] = "strings"
			case "xref", "xrefs":
				outer.Params["export"] = "xrefs"
			case "signature", "signatures":
				outer.Params["export"] = "signatures"
			}
		}
	}
	if outer.Tool == "rabin2" {
		if mode, ok := outer.Params["mode"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(mode)) {
			case "info", "metadata":
				outer.Params["mode"] = "info"
			case "imports":
				outer.Params["mode"] = "imports"
			case "exports":
				outer.Params["mode"] = "exports"
			case "sections":
				outer.Params["mode"] = "sections"
			case "symbols":
				outer.Params["mode"] = "symbols"
			case "strings":
				outer.Params["mode"] = "-z"
			}
		}
	}
	if outer.Tool == "objdump" {
		if mode, ok := outer.Params["mode"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(mode)) {
			case "-d", "disasm", "disassemble":
				outer.Params["mode"] = "disassemble"
			case "-x", "headers":
				outer.Params["mode"] = "headers"
			case "-h", "section-headers", "sections":
				outer.Params["mode"] = "section-headers"
			case "-p", "private-headers":
				outer.Params["mode"] = "private-headers"
			case "-s", "section-bytes":
				outer.Params["mode"] = "section-bytes"
			}
		}
	}
	if outer.Tool == "tshark" {
		if v, ok := outer.Params["mode"]; !ok || fmt.Sprint(v) == "" {
			if canonicalToolContracts() {
				return it, fmt.Errorf("tool tshark missing required canonical param \"mode\"")
			}
			if _, hasFields := outer.Params["fields"]; hasFields {
				outer.Params["mode"] = "fields"
			} else {
				outer.Params["mode"] = "display"
			}
		}
		if mode, ok := outer.Params["mode"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(mode)) {
			case "protocol_hierarchy", "protocol":
				outer.Params["mode"] = "protocol-hierarchy"
			case "conversation", "conversations":
				outer.Params["mode"] = "conversations"
			case "object", "objects":
				outer.Params["mode"] = "objects"
			case "field", "fields":
				outer.Params["mode"] = "fields"
			case "display", "summary", "read", "packets":
				outer.Params["mode"] = "display"
			}
		}
		if fields, ok := outer.Params["fields"].(string); ok {
			parts := strings.FieldsFunc(fields, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
			cleaned := make([]any, 0, len(parts))
			for _, part := range parts {
				if part = strings.TrimSpace(part); part != "" {
					cleaned = append(cleaned, part)
				}
			}
			outer.Params["fields"] = cleaned
		}
		if fmt.Sprint(outer.Params["mode"]) == "fields" {
			fields, ok := outer.Params["fields"].([]any)
			if !ok || len(fields) == 0 {
				return it, fmt.Errorf("tool tshark mode=fields requires non-empty fields")
			}
		}
		if limit, ok := outer.Params["limit"].(float64); ok && limit > 5000 {
			outer.Params["limit"] = 5000
		}
	}
	var schema struct {
		Required             []string                   `json:"required"`
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	if len(tool.InputSchema) > 0 {
		if err := json.Unmarshal(tool.InputSchema, &schema); err == nil {
			if canonicalToolContracts() && schema.AdditionalProperties != nil && !*schema.AdditionalProperties {
				for key := range outer.Params {
					if _, ok := schema.Properties[key]; !ok {
						return it, fmt.Errorf("tool %s unknown param %q", outer.Tool, key)
					}
				}
			}
			for _, key := range schema.Required {
				if v, ok := outer.Params[key]; !ok || v == nil || fmt.Sprint(v) == "" {
					return it, fmt.Errorf("tool %s missing required param %q", outer.Tool, key)
				}
			}
		}
	}
	payload, _ := json.Marshal(map[string]any{"tool": outer.Tool, "params": outer.Params})
	it.Payload = string(payload)
	return it, nil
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
		ChallengeID:        it.ChallengeID,
		IntentID:           it.ID,
		Tool:               r.Tool,
		ExitCode:           r.ExitCode,
		StdoutBytes:        r.StdoutBytes,
		StderrBytes:        r.StderrBytes,
		StderrErrorCount:   res.StderrErrors,
		StderrWarningCount: res.StderrWarnings,
		ErrorSignature:     res.ErrorSignature,
		RSSKB:              r.RSSKB,
		DurationMS:         r.DurationMS,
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
		Tool        string         `json:"tool"`
		Status      string         `json:"status"`
		StdoutPath  string         `json:"stdout_path"`
		StderrPath  string         `json:"stderr_path"`
		Summary     []string       `json:"summary"`
		Diagnostics map[string]any `json:"diagnostics"`
	}
	if err := json.Unmarshal(res.Result, &r); err != nil || len(r.Summary) == 0 {
		return
	}
	content := fmt.Sprintf("tool %s status=%s raw_evidence(stdout=%s stderr=%s): %s",
		r.Tool, r.Status, r.StdoutPath, r.StderrPath, strings.Join(r.Summary, " | "))
	if len(r.Diagnostics) > 0 {
		if b, err := json.Marshal(r.Diagnostics); err == nil {
			content += " diagnostics=" + string(b)
		}
	}
	if len(content) > 2400 {
		content = content[:2400] + "...[trimmed]"
	}
	factID, err := e.Board.AddFactReturningID(it.ChallengeID, content, fmt.Sprintf("intent#%d", it.ID), 0.7)
	if err != nil {
		e.Logger.Error("record fact", "id", it.ID, "err", err)
		return
	}
	if err := e.Board.LinkFactToArtifacts(it.ChallengeID, factID, it.ID); err != nil {
		e.Logger.Warn("link fact evidence", "id", it.ID, "fact_id", factID, "err", err)
	}
	if err := e.Board.ExtractFactGraphAssets(it.ChallengeID, factID, content); err != nil {
		e.Logger.Warn("extract fact graph assets", "id", it.ID, "fact_id", factID, "err", err)
	}
	if e.Session != nil {
		_ = e.Session.Append("fact/recorded", it.ChallengeID, map[string]any{
			"intent_id": it.ID, "fact_id": factID, "source": fmt.Sprintf("intent#%d", it.ID),
		})
	}
}

func (e *Executor) executeToolSchema(it blackboard.Intent) {
	var p struct {
		Tool string `json:"tool"`
	}
	if err := json.Unmarshal([]byte(it.Payload), &p); err != nil || p.Tool == "" {
		_ = e.Board.FailIntent(it.ID, "tool_schema requires {tool}")
		return
	}
	tool, ok := e.Opts.Tools.Lookup(p.Tool)
	if !ok {
		_ = e.Board.FailIntent(it.ID, "tool_schema unknown tool: "+p.Tool)
		return
	}
	result, _ := json.Marshal(map[string]any{
		"tool": tool.Name, "category": tool.Category, "tags": tool.Tags,
		"risk": tool.Risk, "timeout_s": tool.TimeoutS, "max_memory_mb": tool.MaxMemoryMB,
		"max_output_bytes": tool.MaxOutputBytes,
		"input_schema":     json.RawMessage(tool.InputSchema),
	})
	if err := e.Board.FinishIntent(it.ID, string(result)); err != nil {
		e.Logger.Error("finish tool schema", "id", it.ID, "err", err)
		return
	}
	if e.Session != nil {
		_ = e.Session.Append("tool/schema", it.ChallengeID, map[string]any{"intent_id": it.ID, "tool": p.Tool})
	}
}

func (e *Executor) executeReadEvidence(it blackboard.Intent) {
	var p struct {
		ArtifactID   string `json:"artifact_id"`
		Query        string `json:"query"`
		Tag          string `json:"tag"`
		Offset       int    `json:"offset"`
		Limit        int    `json:"limit"`
		ContextLines int    `json:"context_lines"`
	}
	if err := json.Unmarshal([]byte(it.Payload), &p); err != nil {
		_ = e.Board.FailIntent(it.ID, "read_evidence invalid payload")
		return
	}
	chunks, err := e.Board.SearchArtifactChunksAdvanced(it.ChallengeID, p.Query, p.Tag, p.ArtifactID, p.Offset, p.Limit)
	if err != nil {
		_ = e.Board.FailIntent(it.ID, "read_evidence search: "+err.Error())
		return
	}
	matches := make([]map[string]any, 0, len(chunks))
	for _, c := range chunks {
		if p.ArtifactID != "" && c.ArtifactID != p.ArtifactID {
			continue
		}
		text := c.Text
		if p.ContextLines > 0 {
			text = trimLines(text, p.ContextLines)
		}
		matches = append(matches, map[string]any{
			"artifact_id": c.ArtifactID, "ordinal": c.Ordinal,
			"start_offset": c.StartOffset, "end_offset": c.EndOffset,
			"tags": splitTags(c.Tags), "text": text, "tag": p.Tag, "offset": p.Offset,
		})
	}
	result, _ := json.Marshal(map[string]any{"matches": matches, "query": p.Query, "artifact_id": p.ArtifactID})
	if err := e.Board.FinishIntent(it.ID, string(result)); err != nil {
		e.Logger.Error("finish read_evidence", "id", it.ID, "err", err)
		return
	}
	if it.ChallengeID != "" {
		var b strings.Builder
		fmt.Fprintf(&b, "evidence read query=%q artifact=%q matches=%d", p.Query, p.ArtifactID, len(matches))
		const maxEvidenceFactBytes = 16000
		for i, chunk := range chunks {
			if b.Len() >= maxEvidenceFactBytes {
				break
			}
			fmt.Fprintf(&b, "\n--- match[%d] artifact=%s ordinal=%d offset=%d-%d tags=%s ---\n",
				i, chunk.ArtifactID, chunk.Ordinal, chunk.StartOffset, chunk.EndOffset, chunk.Tags)
			text := chunk.Text
			if p.ContextLines > 0 {
				text = trimLines(text, p.ContextLines)
			}
			remaining := maxEvidenceFactBytes - b.Len()
			if remaining <= 0 {
				break
			}
			if len(text) > remaining {
				text = text[:remaining] + "...[trimmed]"
			}
			b.WriteString(text)
			b.WriteByte('\n')
		}
		content := b.String()
		_ = e.Board.AddFact(it.ChallengeID, content, fmt.Sprintf("intent#%d", it.ID), 0.65)
	}
	if e.Session != nil {
		_ = e.Session.Append("evidence/read", it.ChallengeID, map[string]any{"intent_id": it.ID, "query": p.Query, "artifact_id": p.ArtifactID, "matches": len(matches)})
	}
}

func (e *Executor) indexToolOutputs(it blackboard.Intent, res RunResult) {
	if it.ChallengeID == "" {
		return
	}
	var r struct {
		Tool       string `json:"tool"`
		StdoutPath string `json:"stdout_path"`
		StderrPath string `json:"stderr_path"`
	}
	if err := json.Unmarshal(res.Result, &r); err != nil {
		return
	}
	if r.StdoutPath != "" {
		e.indexFile(it, "stdout", r.Tool, r.StdoutPath)
	}
	if r.StderrPath != "" {
		e.indexFile(it, "stderr", r.Tool, r.StderrPath)
	}
}

func (e *Executor) indexFile(it blackboard.Intent, stream, toolName, path string) {
	file, err := os.Open(path)
	if err != nil {
		e.Logger.Warn("index artifact read failed", "id", it.ID, "path", path, "err", err)
		return
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		e.Logger.Warn("index artifact stat failed", "id", it.ID, "path", path, "err", err)
		return
	}
	preview, err := io.ReadAll(io.LimitReader(file, 1<<20))
	if err != nil {
		e.Logger.Warn("index artifact preview failed", "id", it.ID, "path", path, "err", err)
		return
	}
	hasher := sha256.New()
	if _, err := hasher.Write(preview); err != nil {
		e.Logger.Warn("index artifact hash failed", "id", it.ID, "path", path, "err", err)
		return
	}
	if _, err := io.Copy(hasher, file); err != nil {
		e.Logger.Warn("index artifact hash tail failed", "id", it.ID, "path", path, "err", err)
		return
	}
	sum := hasher.Sum(nil)
	artifactID := fmt.Sprintf("intent-%d-%s-%s", it.ID, toolName, stream)
	if _, err := e.Board.GetArtifact(artifactID); err == nil {
		return
	}
	binaryFormat := sniffBinaryFormat(preview)
	meta := map[string]any{
		"tool": toolName, "stream": stream, "preview_bytes": len(preview),
		"total_bytes": stat.Size(), "binary": binaryFormat != "",
	}
	if binaryFormat != "" {
		meta["binary_format"] = binaryFormat
	}
	metaJSON, _ := json.Marshal(meta)
	if _, err := e.Board.AddArtifact(blackboard.Artifact{
		ArtifactID: artifactID, ChallengeID: it.ChallengeID, IntentID: it.ID,
		Kind: "tool_" + stream, Path: path, SHA256: hex.EncodeToString(sum),
		Bytes: stat.Size(), Metadata: string(metaJSON),
	}); err != nil {
		e.Logger.Warn("index artifact insert failed", "id", it.ID, "err", err)
		return
	}
	for i, chunk := range chunkText(string(preview), 64, 8192) {
		_ = e.Board.AddArtifactChunk(blackboard.ArtifactChunk{
			ArtifactID: artifactID, ChallengeID: it.ChallengeID, Ordinal: i,
			StartOffset: chunk.start, EndOffset: chunk.end, Text: chunk.text,
			Tags: strings.Join(tagsFor(chunk.text), ","),
		})
	}
	if e.Session != nil {
		_ = e.Session.Append("evidence/indexed", it.ChallengeID, map[string]any{
			"intent_id": it.ID, "artifact_id": artifactID, "kind": "tool_" + stream,
			"path": path, "sha256": hex.EncodeToString(sum), "bytes": stat.Size(),
			"indexed_bytes": len(preview),
		})
	}
}

// sniffBinaryFormat recognises executable/container magic so graph extraction
// can classify a tool-produced file as a binary asset. It is intentionally
// narrow: unknown bytes stay a plain file.
func sniffBinaryFormat(preview []byte) string {
	switch {
	case len(preview) >= 4 && preview[0] == 0x7f && preview[1] == 'E' && preview[2] == 'L' && preview[3] == 'F':
		return "elf"
	case len(preview) >= 2 && preview[0] == 'M' && preview[1] == 'Z':
		return "pe"
	case len(preview) >= 4 && (string(preview[:4]) == "\xcf\xfa\xed\xfe" || string(preview[:4]) == "\xfe\xed\xfa\xcf" || string(preview[:4]) == "\xca\xfe\xba\xbe"):
		return "macho"
	}
	return ""
}

type textChunk struct {
	text       string
	start, end int
}

func chunkText(s string, maxLines, maxBytes int) []textChunk {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	var out []textChunk
	var b strings.Builder
	start := 0
	offset := 0
	lineCount := 0
	for _, line := range lines {
		if b.Len() > 0 && (lineCount >= maxLines || b.Len()+len(line) > maxBytes) {
			out = append(out, textChunk{text: b.String(), start: start, end: offset})
			b.Reset()
			start = offset
			lineCount = 0
		}
		b.WriteString(line)
		offset += len(line)
		lineCount++
	}
	if b.Len() > 0 {
		out = append(out, textChunk{text: b.String(), start: start, end: offset})
	}
	return out
}

func tagsFor(s string) []string {
	low := strings.ToLower(s)
	checks := map[string][]string{
		"flag":       {"flag{"},
		"credential": {"authorization", "password", "passwd", "secret", "token", "api_key"},
		"url":        {"http://", "https://"},
		"path":       {"/home/", "/tmp/", "c:\\"},
		"base64":     {"base64"},
		"hex":        {"deadbeef", "0x"},
		"archive":    {".zip", ".tar", ".gz", ".7z"},
		"pcap":       {".pcap", "wireshark"},
		"error":      {"error", "traceback", "exception", "failed"},
	}
	var out []string
	for tag, needles := range checks {
		for _, needle := range needles {
			if strings.Contains(low, needle) {
				out = append(out, tag)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

func splitTags(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func trimLines(s string, max int) string {
	if max <= 0 {
		return s
	}
	lines := strings.SplitAfter(s, "\n")
	if len(lines) <= max {
		return s
	}
	return strings.Join(lines[:max], "")
}

func (e *Executor) executeRemember(it blackboard.Intent) {
	var p struct {
		Kind    string `json:"kind"`
		Scope   string `json:"scope"`
		Content string `json:"content"`
		Source  string `json:"source"`
	}
	if err := json.Unmarshal([]byte(it.Payload), &p); err != nil || strings.TrimSpace(p.Content) == "" {
		_ = e.Board.FailIntent(it.ID, "remember requires content")
		return
	}
	if p.Kind == "" {
		p.Kind = "method"
	}
	if p.Scope == "" {
		p.Scope = "global"
	}
	mem := blackboard.Memory{Kind: p.Kind, Scope: p.Scope, Content: p.Content, Source: p.Source, SHA256: harness.StableHash(p.Content)}
	if err := e.Board.AddMemory(mem); err != nil {
		_ = e.Board.FailIntent(it.ID, "remember: "+err.Error())
		return
	}
	if err := e.Board.FinishIntent(it.ID, `{"stored":true}`); err != nil {
		if !errors.Is(err, blackboard.ErrIntentNotRunning) {
			e.Logger.Error("finish remember", "id", it.ID, "err", err)
		}
		return
	}
	if e.Session != nil {
		_ = e.Session.Append("memory/remember", it.ChallengeID, map[string]any{"intent_id": it.ID, "scope": p.Scope, "kind": p.Kind, "sha256": mem.SHA256})
	}
}

func (e *Executor) executeRecall(it blackboard.Intent) {
	var p struct {
		Query string `json:"query"`
		Scope string `json:"scope"`
		Limit int    `json:"limit"`
	}
	_ = json.Unmarshal([]byte(it.Payload), &p)
	memories, err := e.Board.SearchMemories(p.Query, p.Scope, p.Limit)
	if err != nil {
		_ = e.Board.FailIntent(it.ID, "recall: "+err.Error())
		return
	}
	result, _ := json.Marshal(map[string]any{"memories": memories})
	if err := e.Board.FinishIntent(it.ID, string(result)); err != nil {
		if !errors.Is(err, blackboard.ErrIntentNotRunning) {
			e.Logger.Error("finish recall", "id", it.ID, "err", err)
		}
		return
	}
	if it.ChallengeID != "" && len(memories) > 0 {
		var lines []string
		for _, m := range memories {
			lines = append(lines, fmt.Sprintf("[%s/%s] %s", m.Kind, m.Scope, m.Content))
		}
		_ = e.Board.AddFact(it.ChallengeID, "recalled memories: "+strings.Join(lines, " | "), fmt.Sprintf("intent#%d", it.ID), 0.75)
	}
	if e.Session != nil {
		_ = e.Session.Append("memory/recall", it.ChallengeID, map[string]any{"intent_id": it.ID, "query": p.Query, "scope": p.Scope, "matches": len(memories)})
	}
}
