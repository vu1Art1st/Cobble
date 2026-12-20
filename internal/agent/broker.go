package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cobble/internal/blackboard"
)

// ToolCall is one governed tool invocation requested by the model.
type ToolCall struct {
	SessionID string
	RunID     string
	TurnID    string
	LeaseID   string
	ToolUseID string
	ToolName  string
	Input     json.RawMessage
	Workdir   string
	// OperatorApproved marks an operator-initiated test run from the tools
	// management API: the human pressing "test" is the approver, but the call
	// still goes through policy, role checks, the safety floor, ToolRun, audit
	// and evidence like any other call.
	OperatorApproved bool
	// CustomSpec lets the management API test an unsaved custom tool through
	// the same policy/executor path without persisting it.
	CustomSpec *blackboard.AgentCustomTool
	// TestRun marks an operator-initiated tool test: ToolRun/artifact/evidence
	// and audit are still written, but no research t... observation is created so
	// a test can never be cited as solving evidence.
	TestRun bool
}

// ToolOutcome is the broker's normalized result.
type ToolOutcome struct {
	Output     string
	IsError    bool
	ExitCode   int
	ToolRunID  string
	ArtifactID string
	EvidenceID string
	SHA256     string
	DurationMS int64
	Status     string
	Cached     bool
}

// ToolBroker is the single execution gate for agent tools. Every tool call is
// policy-checked, optionally approved, leased, idempotent, audited, and
// materialized as an artifact + evidence row before its result is returned to
// the model (ADR-0034).
type ToolBroker struct {
	board  *blackboard.Blackboard
	cfg    Config
	emit   func(sessionID, runID, turnID, typ string, payload any) blackboard.AgentEvent
	engine *Engine
}

func (b *ToolBroker) event(call ToolCall, typ string, payload any) {
	if b.emit != nil {
		b.emit(call.SessionID, call.RunID, call.TurnID, typ, payload)
	}
}

func (b *ToolBroker) sessionDir(sessionID string) string {
	return filepath.Join(b.cfg.SessionsDir, sessionID)
}

// Execute runs one tool through the governance pipeline.
func (b *ToolBroker) Execute(ctx context.Context, call ToolCall) (ToolOutcome, error) {
	sess, ok, err := b.board.GetAgentSession(call.SessionID)
	if err != nil {
		return ToolOutcome{}, err
	} else if !ok {
		return ToolOutcome{}, fmt.Errorf("agent: unknown session %s", call.SessionID)
	}
	if len(call.Input) == 0 {
		call.Input = json.RawMessage("{}")
	}
	if !json.Valid(call.Input) {
		return ToolOutcome{Output: "invalid tool input JSON", IsError: true}, nil
	}
	keyBase := call.ToolUseID
	if keyBase == "" {
		keyBase = newID("call")
	}
	idem := sha256HexString(call.RunID + "|" + call.ToolName + "|" + keyBase + "|" + string(call.Input))
	if existing, ok, err := b.board.FindAgentToolRunByIdempotency(call.SessionID, idem); err != nil {
		return ToolOutcome{}, err
	} else if ok {
		switch existing.Status {
		case "completed", "failed", "denied", "rejected", "cancelled", "expired":
			return outcomeFromRun(existing, true), nil
		case "awaiting_approval":
			// A replay of an already-approved-but-not-finished call waits on the
			// existing approval rather than asking again.
			if existing.ApprovalID != "" {
				ok, err := b.waitForApproval(ctx, existing.ApprovalID)
				if err != nil {
					return b.finishDenied(call, existing, "cancelled", err.Error())
				}
				if !ok {
					return b.finishDenied(call, existing, "denied", "approval rejected or expired")
				}
			}
		}
	}

	decision := b.policy(ctx, call, sess)
	policy, approvalRequired, denyReason := decision.Policy, decision.Approval, decision.Deny
	if denyReason == "" && b.engine != nil {
		if ar := b.engine.activeRunByRunID(call.RunID); ar != nil && ar.research != nil {
			if block := ar.research.preToolBlock(call.ToolName, call.Input); block != "" {
				policy = "deny_repeat_failure"
				approvalRequired = false
				denyReason = block
			}
		}
	}
	now := time.Now().Unix()
	run := blackboard.AgentToolRun{
		ID:             newID("tr"),
		SessionID:      call.SessionID,
		RunID:          call.RunID,
		TurnID:         call.TurnID,
		ToolUseID:      call.ToolUseID,
		ToolName:       call.ToolName,
		InputJSON:      string(call.Input),
		Status:         "pending",
		Policy:         policy,
		LeaseID:        call.LeaseID,
		IdempotencyKey: idem,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if denyReason != "" {
		run.Status = "denied"
		run.Error = denyReason
		run.Output = denyReason
	}
	if err := b.board.CreateAgentToolRun(run); err != nil {
		return ToolOutcome{}, err
	}
	b.event(call, "tool.requested", map[string]any{
		"tool_run_id": run.ID, "tool_use_id": call.ToolUseID, "tool_name": call.ToolName,
		"input": redactJSONInput(call.Input), "policy": policy, "risk": decision.Risk,
		"rule": decision.Rule, "source": decision.Source, "judge": decision.Judge,
		"approval_required": approvalRequired && denyReason == "",
	})
	if denyReason != "" {
		out, err := b.finalize(ctx, call, run, ToolOutcome{Output: denyReason, IsError: true, ExitCode: -1, Status: "denied"}, nil)
		return out, err
	}

	if approvalRequired {
		approval, err := b.createApproval(ctx, call, run, decision)
		if err != nil {
			return ToolOutcome{}, err
		}
		run.ApprovalID = approval.ID
		run.Status = "awaiting_approval"
		if err := b.board.UpdateAgentToolRun(run); err != nil {
			return ToolOutcome{}, err
		}
		var detail any = map[string]any{}
		_ = json.Unmarshal([]byte(approval.DetailJSON), &detail)
		b.event(call, "approval.requested", map[string]any{
			"approval_id": approval.ID, "tool_run_id": run.ID, "tool_use_id": call.ToolUseID,
			"tool_name": call.ToolName, "input": redactJSONInput(call.Input),
			"summary": approval.Summary, "input_sha256": approval.InputSHA256,
			"risk": approval.Risk, "rule": approval.Rule, "detail": detail,
			"expires_at": approval.ExpiresAt,
		})
		approved, err := b.waitForApproval(ctx, approval.ID)
		if err != nil {
			return b.finishDenied(call, run, "cancelled", err.Error())
		}
		if !approved {
			approvedRow, _, _ := b.board.GetAgentApproval(approval.ID)
			msg := "approval rejected"
			if approvedRow.Status == "expired" {
				msg = "approval expired"
			}
			return b.finishDenied(call, run, "denied", msg)
		}
	}

	run.Status = "running"
	_ = b.board.UpdateAgentToolRun(run)
	b.event(call, "tool.started", map[string]any{
		"tool_run_id": run.ID, "tool_use_id": call.ToolUseID, "tool_name": call.ToolName,
	})
	start := time.Now()
	outcome, execErr := b.executeTool(ctx, call, run)
	outcome.DurationMS = time.Since(start).Milliseconds()
	if execErr != nil {
		if ctx.Err() != nil {
			outcome = ToolOutcome{Output: "cancelled: " + ctx.Err().Error(), IsError: true, ExitCode: -1, Status: "cancelled"}
		} else {
			outcome = ToolOutcome{Output: execErr.Error(), IsError: true, ExitCode: -1}
		}
	}
	if outcome.Status == "" {
		if outcome.IsError {
			outcome.Status = "failed"
		} else {
			outcome.Status = "completed"
		}
	}
	final, err := b.finalize(ctx, call, run, outcome, nil)
	if err != nil {
		return final, err
	}
	if call.TestRun {
		return final, nil
	}
	return b.observeResearch(call, final), nil
}

// observeResearch records a host-created t... observation for every real
// non-research/non-delegation tool result and appends the ID note to the result
// returned to the model. Failed tool runs are recorded too but never count as
// success evidence. Denied/rejected/cancelled tool calls do not create t rows.
func (b *ToolBroker) observeResearch(call ToolCall, out ToolOutcome) ToolOutcome {
	if b.engine == nil || out.Cached {
		return out
	}
	if researchOrDelegationTool(call.ToolName) {
		return out
	}
	if out.Status != "completed" && out.Status != "failed" {
		return out
	}
	mem, err := NewResearchMemory(b.engine.sessionDir(call.SessionID))
	if err != nil {
		out.Output += "\n\n研究证据保存失败：" + err.Error() + "；不能把本次结果标记为已落盘。"
		return out
	}
	id, oerr := mem.ObserveToolRecord(context.Background(), call.ToolName, call.Input, out.Output, out.IsError, ResearchObserveMeta{
		ToolRunID: out.ToolRunID, EvidenceID: out.EvidenceID, ArtifactID: out.ArtifactID,
	})
	note := ""
	if id != "" {
		note = "[研究证据 evidence_id=" + id + "；仅供 research_record.entry.evidence_ids 与 report_outcome.evidence 引用，不替代原工具的业务编号] "
	}
	if oerr != nil {
		note += "研究证据保存失败：" + oerr.Error() + "；不能把本次结果标记为已落盘。"
	}
	if ar := b.engine.activeRunByRunID(call.RunID); ar != nil && ar.research != nil {
		if extra := ar.research.observeTool(context.Background(), call.ToolName, call.Input, out.Output, id, out.IsError); extra != "" {
			note += "\n" + extra
		}
	}
	if note != "" {
		out.Output += "\n\n" + note
	}
	return out
}

func (b *ToolBroker) executeTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	sessionDir := b.sessionDir(call.SessionID)
	switch call.ToolName {
	case "Read", "Write", "Edit", "MultiEdit", "LS", "Glob", "Grep":
		return executeFileToolRoots(call.ToolName, call.Input, sessionDir, filepath.Join(sessionDir, "workspace"), b.engine.sessionReadRoots(call.SessionID))
	case "Shell":
		return b.executeShell(ctx, call, sessionDir)
	case "WebFetch":
		return b.executeWebFetch(ctx, call, sessionDir)
	case "research_record", "research_recall", "research_experiment", "research_status", "report_outcome":
		return b.engine.executeResearchTool(ctx, call, run)
	case platformAcceptanceTool:
		return b.engine.executePlatformAcceptance(ctx, call, run)
	case "delegate_agent", "delegate_agents", "wait_agents", "cancel_agent":
		return b.engine.executeDelegationTool(ctx, call, run)
	case "traffic_search", "traffic_get", "traffic_blob":
		return b.executeTrafficTool(ctx, call, run)
	case "Skill":
		return b.executeSkillTool(ctx, call, run)
	case "tool_search":
		return b.executeToolSearch(ctx, call, run)
	case "web_search":
		return b.executeWebSearch(ctx, call, run)
	case "browser":
		return b.executeBrowser(ctx, call, run)
	case "shell_open", "shell_send", "shell_read", "shell_close", "shell_list":
		return b.executePTYTool(ctx, call, run)
	case "mcp_discover":
		return b.executeMCPDiscover(ctx, call, run)
	default:
		if isWorkerToolName(call.ToolName) {
			return b.executeWorkerTool(ctx, call, run)
		}
		if strings.HasPrefix(call.ToolName, "custom__") {
			return b.executeCustomTool(ctx, call, run)
		}
		if strings.HasPrefix(call.ToolName, "mcp__") {
			return b.executeMCPTool(ctx, call, run)
		}
		if isDeviceTool(call.ToolName) {
			return b.executeDeviceTool(ctx, call, run)
		}
		return ToolOutcome{Output: "denied: tool " + call.ToolName + " is not governed/enabled", IsError: true, ExitCode: -1, Status: "denied"}, nil
	}
}

func (b *ToolBroker) createApproval(ctx context.Context, call ToolCall, run blackboard.AgentToolRun, dec policyDecision) (blackboard.AgentApproval, error) {
	sum := sha256.Sum256(call.Input)
	risk := b.classifyTool(call)
	detail, summary := b.buildApprovalDetail(call, dec, risk)
	detailJSON, _ := json.Marshal(detail)
	ttl := b.approvalTimeout(dec)
	a := blackboard.AgentApproval{
		ID:          newID("ap"),
		SessionID:   call.SessionID,
		RunID:       call.RunID,
		ToolRunID:   run.ID,
		ToolName:    call.ToolName,
		InputJSON:   string(call.Input),
		InputSHA256: hex.EncodeToString(sum[:]),
		Summary:     summary,
		Status:      "pending",
		CreatedAt:   time.Now().Unix(),
		ExpiresAt:   time.Now().Add(ttl).Unix(),
		Risk:        dec.Risk,
		Rule:        dec.Rule,
		DetailJSON:  string(detailJSON),
	}
	if err := b.board.CreateAgentApproval(a); err != nil {
		return blackboard.AgentApproval{}, err
	}
	_ = b.board.AppendAgentAudit(call.SessionID, "toolbroker", "approval.requested", a.ID, mustJSON(map[string]any{
		"tool": call.ToolName, "risk": dec.Risk, "rule": dec.Rule, "input_sha256": a.InputSHA256,
		"detail": detail,
	}))
	return a, nil
}

func (b *ToolBroker) waitForApproval(ctx context.Context, approvalID string) (bool, error) {
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for {
		a, ok, err := b.board.GetAgentApproval(approvalID)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, fmt.Errorf("unknown approval %s", approvalID)
		}
		switch a.Status {
		case "approved":
			return true, nil
		case "rejected":
			return false, nil
		case "pending":
			if a.ExpiresAt > 0 && time.Now().Unix() >= a.ExpiresAt {
				changed, _ := b.board.DecideAgentApproval(approvalID, "expired", "system", "approval timed out")
				if changed && b.emit != nil {
					b.emit(a.SessionID, a.RunID, "", "approval.resolved", map[string]any{
						"approval_id": a.ID, "status": "expired", "tool_name": a.ToolName, "decided_by": "system",
					})
				}
				return false, nil
			}
		default:
			return a.Status == "approved", nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (b *ToolBroker) finishDenied(call ToolCall, run blackboard.AgentToolRun, status, message string) (ToolOutcome, error) {
	run.Status = status
	run.Error = message
	run.Output = message
	out := ToolOutcome{Output: message, IsError: true, ExitCode: -1, Status: status, ToolRunID: run.ID}
	return b.finalize(context.Background(), call, run, out, errors.New(message))
}

// finalize persists the terminal tool run, artifact, evidence, audit row, and
// emits the tool.result event. The audit/evidence writes happen before the
// model sees the result.
func (b *ToolBroker) finalize(ctx context.Context, call ToolCall, run blackboard.AgentToolRun, outcome ToolOutcome, _ error) (ToolOutcome, error) {
	sessionDir := b.sessionDir(call.SessionID)
	if outcome.Status == "" {
		if outcome.IsError {
			outcome.Status = "failed"
		} else {
			outcome.Status = "completed"
		}
	}
	out := outcome.Output
	if len(out) > 1<<20 {
		out = truncateText(out, 1<<20)
	}
	record := map[string]any{
		"tool_run_id": run.ID, "session_id": call.SessionID, "run_id": call.RunID, "turn_id": call.TurnID,
		"tool_use_id": call.ToolUseID, "tool": call.ToolName, "input": json.RawMessage(call.Input),
		"output": out, "is_error": outcome.IsError, "exit_code": outcome.ExitCode,
		"status": outcome.Status, "duration_ms": outcome.DurationMS,
	}
	recordJSON, _ := json.Marshal(record)
	rawPath := filepath.Join(sessionDir, "artifacts", "tool-runs", run.ID+".json")
	artifactID := "agt-" + run.ID
	if err := os.MkdirAll(filepath.Dir(rawPath), 0o755); err == nil {
		_ = os.WriteFile(rawPath, recordJSON, 0o644)
		sum := sha256.Sum256(recordJSON)
		sha := hex.EncodeToString(sum[:])
		if _, err := b.board.AddArtifact(blackboard.Artifact{
			ArtifactID: artifactID, ChallengeID: call.SessionID, Kind: "agent.tool." + call.ToolName,
			Path: rawPath, SHA256: sha, Bytes: int64(len(recordJSON)),
			Metadata: mustJSON(map[string]any{"tool_run_id": run.ID, "tool": call.ToolName, "status": outcome.Status}),
		}); err == nil {
			run.ArtifactID = artifactID
		}
		evidenceID := "ev-" + run.ID
		evidence := blackboard.AgentEvidence{
			ID: evidenceID, SessionID: call.SessionID, ToolRunID: run.ID, Kind: call.ToolName,
			Summary: truncateText(strings.TrimSpace(out), 500), SHA256: sha, ArtifactID: artifactID,
			Content: truncateText(out, 16384),
		}
		if err := b.board.InsertAgentEvidence(evidence); err == nil {
			run.EvidenceID = evidenceID
		}
		outSum := sha256.Sum256([]byte(out))
		run.SHA256 = hex.EncodeToString(outSum[:])
		run.BytesOut = int64(len(out))
	}
	run.Output = out
	run.Status = outcome.Status
	run.ExitCode = outcome.ExitCode
	run.DurationMS = outcome.DurationMS
	if outcome.IsError {
		run.Error = truncateText(out, 500)
	}
	if err := b.board.UpdateAgentToolRun(run); err != nil {
		return ToolOutcome{}, err
	}
	_ = b.board.AppendAgentAudit(call.SessionID, "toolbroker", "tool.executed", run.ID, mustJSON(map[string]any{
		"tool": run.ToolName, "status": run.Status, "sha256": run.SHA256,
		"approval_id": run.ApprovalID, "artifact_id": run.ArtifactID, "evidence_id": run.EvidenceID,
	}))
	b.event(call, "tool.result", map[string]any{
		"tool_run_id": run.ID, "tool_use_id": call.ToolUseID, "tool_name": call.ToolName,
		"status": run.Status, "is_error": outcome.IsError, "output": truncateText(out, 4000),
		"output_chars": len(out), "exit_code": run.ExitCode, "duration_ms": run.DurationMS,
		"artifact_id": run.ArtifactID, "evidence_id": run.EvidenceID, "sha256": run.SHA256,
	})
	outcome.ToolRunID = run.ID
	outcome.ArtifactID = run.ArtifactID
	outcome.EvidenceID = run.EvidenceID
	outcome.Status = run.Status
	outcome.SHA256 = run.SHA256
	return outcome, nil
}

func outcomeFromRun(r blackboard.AgentToolRun, cached bool) ToolOutcome {
	return ToolOutcome{
		Output: r.Output, IsError: r.Status == "failed" || r.Status == "denied" || r.Status == "rejected" || r.Status == "cancelled" || r.Status == "expired",
		ExitCode: r.ExitCode, ToolRunID: r.ID, ArtifactID: r.ArtifactID, EvidenceID: r.EvidenceID,
		SHA256: r.SHA256, DurationMS: r.DurationMS, Status: r.Status, Cached: cached,
	}
}
