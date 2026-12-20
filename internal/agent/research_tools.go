package agent

// Research/outcome tool executors. Every one of these tools is registered in
// BuildTools and executed through ToolBroker so tool runs, events, audit and
// evidence governance apply. Logic adapted from prtseek v2.1.0
// agent/research_memory.go, agent/research_progress.go, agent/ctf_research.go and
// server/ctf_outcome.go (AGPL-3.0), rewritten for Cobble core.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cobble/internal/blackboard"
)

type outcomeEvidenceRef struct {
	SessionID string `json:"session_id,omitempty"`
	ID        string `json:"id"`
}

type outcomeReport struct {
	State              string               `json:"state"`
	Summary            string               `json:"summary,omitempty"`
	Criterion          string               `json:"criterion,omitempty"`
	Verification       string               `json:"verification,omitempty"`
	Evidence           []outcomeEvidenceRef `json:"evidence,omitempty"`
	Artifacts          []string             `json:"artifacts,omitempty"`
	VerificationLevel  string               `json:"verification_level,omitempty"`
	ExperimentID       string               `json:"experiment_id,omitempty"`
	BaselineEvidence   *outcomeEvidenceRef  `json:"baseline_evidence,omitempty"`
	ResultEvidence     *outcomeEvidenceRef  `json:"result_evidence,omitempty"`
	AcceptanceEvidence *outcomeEvidenceRef  `json:"acceptance_evidence,omitempty"`
}

// executeResearchTool handles research_* and report_outcome calls. The caller
// (ToolBroker) has already applied idempotency, policy, audit and evidence.
func (e *Engine) executeResearchTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, Status: "failed"}, nil
	}
	sess, ok, err := e.board.GetAgentSession(call.SessionID)
	if err != nil {
		return ToolOutcome{}, err
	}
	if !ok {
		return fail("unknown session")
	}
	roleKey := sess.AgentKey
	if roleKey == "" {
		roleKey = "triage"
	}
	ar := e.activeRunByRunID(call.RunID)
	memory, merr := NewResearchMemory(e.sessionDir(call.SessionID))
	switch call.ToolName {
	case "research_record":
		if merr != nil {
			return fail("研究记忆暂不可读：" + merr.Error())
		}
		if len(call.Input) > researchMaxInputBytes {
			return fail("record input exceeds 32 KiB")
		}
		var req ResearchRecordInput
		if err := strictResearchJSON(call.Input, &req); err != nil {
			return fail("invalid research_record arguments: unknown field, wrong type or malformed JSON; no record saved. " + researchRecordShapeHint + " " + researchEvidenceIDHint)
		}
		res, err := memory.Record(ctx, req)
		if err != nil {
			return fail(err.Error())
		}
		if ar != nil && ar.research != nil && req.Entry != nil && req.Entry.Kind == "decision" && !res.Duplicate && res.EntryID != "" {
			ar.research.unlockDecision(res.EntryID, req.Entry.EvidenceIDs)
		}
		if ar != nil {
			e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "research.recorded", map[string]any{
				"entry_id": res.EntryID, "kind": func() string {
					if req.Entry != nil {
						return req.Entry.Kind
					}
					return ""
				}(), "revision": res.Revision, "duplicate": res.Duplicate,
			})
		}
		b, _ := json.Marshal(res)
		return ToolOutcome{Output: string(b)}, nil

	case "research_recall":
		if merr != nil {
			return fail("研究记忆暂不可读：" + merr.Error())
		}
		if len(call.Input) > researchMaxInputBytes {
			return fail("recall input exceeds limit")
		}
		var req ResearchRecallInput
		if err := strictResearchJSON(call.Input, &req); err != nil {
			return fail(`invalid research_recall arguments; use only query, ids, kind, limit and verify_evidence. Example: {"limit":20,"verify_evidence":true}. Input was not executed.`)
		}
		out, err := memory.Recall(ctx, req)
		if err != nil {
			return fail(err.Error())
		}
		b, _ := json.Marshal(out)
		return ToolOutcome{Output: string(b)}, nil

	case "research_experiment":
		if merr != nil {
			return fail("研究记忆暂不可读：" + merr.Error())
		}
		if len(call.Input) > 6000 {
			return fail("需要简短假设、改变变量和预期观测（最多6000字节）")
		}
		var in struct {
			Hypothesis      string `json:"hypothesis"`
			ChangedVariable string `json:"changed_variable"`
			Prediction      string `json:"prediction"`
		}
		if err := strictResearchJSON(call.Input, &in); err != nil || strings.TrimSpace(in.Hypothesis) == "" || strings.TrimSpace(in.ChangedVariable) == "" || strings.TrimSpace(in.Prediction) == "" {
			return fail("需要简短假设、改变变量和预期观测（最多6000字节）")
		}
		id := "exp-" + strings.TrimPrefix(newID("x"), "x-")
		rel := filepath.ToSlash(filepath.Join(".research", "experiments", id))
		dir := filepath.Join(e.sessionDir(call.SessionID), ".research", "experiments", id)
		if !withinRoot(filepath.Join(e.sessionDir(call.SessionID), ".research"), dir) {
			return fail("experiment path escapes research root")
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fail(err.Error())
		}
		summary := in.Hypothesis + "；改变变量：" + in.ChangedVariable + "；预期：" + in.Prediction
		if _, err := memory.Record(ctx, ResearchRecordInput{Entry: &ResearchEntryInput{Kind: "hypothesis", Scope: id, Summary: summary}}); err != nil {
			return fail(err.Error())
		}
		if ar != nil {
			e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "research.experiment", map[string]any{
				"experiment_id": id, "artifact_dir": rel, "hypothesis": in.Hypothesis,
				"changed_variable": in.ChangedVariable, "prediction": in.Prediction,
			})
		}
		b, _ := json.Marshal(map[string]string{
			"experiment_id": id, "artifact_dir": rel, "artifact_prefix": id,
			"next": "先检查本实验唯一产物不存在并记录基线；远程实验使用此唯一前缀或经验证的状态复位。重新读取已有产物只能证明观察可重复，不能声称独立复现。",
		})
		return ToolOutcome{Output: string(b)}, nil

	case "research_status":
		if !requiresResearchGate(roleKey) {
			return fail("research_status 仅 triage/command/solver 可用")
		}
		if ar == nil || ar.research == nil {
			return fail("research_status 仅可用于当前运行中的研究会话")
		}
		if len(call.Input) > 16000 || researchContainsSecret(string(call.Input)) {
			return fail("invalid research status or possible credentials")
		}
		var in researchStatusInput
		if err := strictResearchJSON(call.Input, &in); err != nil {
			return fail("invalid research_status arguments; use only status, summary, evidence_ids, blocker and resume_when")
		}
		if err := ctx.Err(); err != nil {
			return fail(err.Error())
		}
		if err := validateResearchStatus(memory, ar.research.startEvidence, in, ar.research.completionCheck); err != nil {
			return fail(err.Error())
		}
		rr := ar.research
		rr.mu.Lock()
		rr.state.Status, rr.state.Summary = in.Status, researchClip(RedactResearchText(in.Summary), 2400)
		rr.state.EvidenceIDs, rr.state.Blocker, rr.state.ResumeWhen = in.EvidenceIDs, in.Blocker, in.ResumeWhen
		if err := rr.persist(); err != nil {
			rr.state.Status = "active"
			rr.mu.Unlock()
			return fail(err.Error())
		}
		st := rr.state
		rr.mu.Unlock()
		e.emitResearchState(ar, st)
		_ = e.board.AppendAgentAudit(ar.sessionID, "runtime", "research.status", ar.runID, mustJSON(map[string]any{
			"status": in.Status, "evidence_ids": in.EvidenceIDs, "blocker": in.Blocker,
		}))
		return ToolOutcome{Output: "研究状态已保存：" + in.Status + "。证据链接已检查，结论仍须由真实验证支撑。"}, nil

	case "report_outcome":
		if len(call.Input) > 16384 {
			return fail("invalid outcome")
		}
		var out outcomeReport
		if err := strictResearchJSON(call.Input, &out); err != nil {
			return fail("invalid outcome: " + err.Error())
		}
		if err := e.validateOutcome(ctx, call.SessionID, &out); err != nil {
			return fail(err.Error())
		}
		evidenceJSON, _ := json.Marshal(out.Evidence)
		artifactsJSON, _ := json.Marshal(out.Artifacts)
		baselineJSON, resultJSON, acceptanceJSON := "", "", ""
		if out.BaselineEvidence != nil {
			b, _ := json.Marshal(out.BaselineEvidence)
			baselineJSON = string(b)
		}
		if out.ResultEvidence != nil {
			b, _ := json.Marshal(out.ResultEvidence)
			resultJSON = string(b)
		}
		if out.AcceptanceEvidence != nil {
			b, _ := json.Marshal(out.AcceptanceEvidence)
			acceptanceJSON = string(b)
		}
		now := time.Now().Unix()
		row := blackboard.AgentOutcome{
			ID: newID("out"), SessionID: call.SessionID, RunID: call.RunID, TurnID: call.TurnID,
			Status: out.State, Confidence: out.VerificationLevel, State: out.State,
			VerificationLevel: out.VerificationLevel, Summary: out.Summary, Criterion: out.Criterion,
			Verification: out.Verification, EvidenceJSON: string(evidenceJSON), ArtifactsJSON: string(artifactsJSON),
			ExperimentID: out.ExperimentID, BaselineEvidenceJSON: baselineJSON, ResultEvidenceJSON: resultJSON,
			AcceptanceEvidenceJSON: acceptanceJSON, CreatedAt: now, UpdatedAt: now,
		}
		if err := e.board.InsertAgentOutcome(row); err != nil {
			return fail("无法保存目标状态")
		}
		if ar != nil {
			e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "outcome.updated", map[string]any{
				"outcome_id": row.ID, "session_id": call.SessionID, "state": out.State,
				"verification_level": out.VerificationLevel, "summary": out.Summary,
				"criterion": out.Criterion, "verification": out.Verification,
				"evidence": out.Evidence, "artifacts": out.Artifacts, "experiment_id": out.ExperimentID,
				"baseline_evidence": out.BaselineEvidence, "result_evidence": out.ResultEvidence,
				"acceptance_evidence": out.AcceptanceEvidence, "created_at": now,
			})
			_ = e.board.AppendAgentAudit(ar.sessionID, "runtime", "outcome.reported", row.ID, mustJSON(map[string]any{
				"state": out.State, "verification_level": out.VerificationLevel, "evidence_count": len(out.Evidence),
			}))
		}
		if sess.ParentSessionID != "" {
			e.notifyParent(sess.ParentSessionID, "delegation.updated", map[string]any{
				"child_session_id": sess.ID, "agent_key": sess.AgentKey, "state": "running",
				"outcome": outcomeResponse(row),
			})
		}
		b, _ := json.Marshal(out)
		return ToolOutcome{Output: string(b)}, nil
	}
	return fail("unknown research tool " + call.ToolName)
}

// resolveOutcomeArtifact normalizes and verifies an artifact path inside the
// current session's workspace (real regular file, no traversal/symlink escape).
func (e *Engine) resolveOutcomeArtifact(sessionID, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "\\") || strings.Contains(rel, "\x00") {
		return "", errors.New("产物必须使用工作目录内的相对路径")
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("产物必须使用工作目录内的相对路径")
	}
	clean = strings.TrimPrefix(clean, "workspace/")
	workspace := filepath.Join(e.sessionDir(sessionID), "workspace")
	target := filepath.Join(workspace, filepath.FromSlash(clean))
	if !withinRoot(workspace, target) {
		return "", errors.New("产物必须使用工作目录内的相对路径")
	}
	realPath, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("产物 %s 不存在或不是普通文件", rel)
	}
	realRoot, err := filepath.EvalSymlinks(workspace)
	if err != nil || !withinRoot(realRoot, realPath) {
		return "", fmt.Errorf("产物 %s 不存在或不是普通文件", rel)
	}
	info, err := os.Stat(realPath)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("产物 %s 不存在或不是普通文件", rel)
	}
	return "workspace/" + clean, nil
}

func (e *Engine) validateOutcome(ctx context.Context, sessionID string, o *outcomeReport) error {
	if o.VerificationLevel == "" {
		o.VerificationLevel = "inference"
		if o.State == "verified" {
			o.VerificationLevel = "observed"
		}
	}
	switch o.VerificationLevel {
	case "inference", "observed", "reproduced", "accepted":
	default:
		return errors.New("invalid verification_level")
	}
	if o.State == "verified" && o.VerificationLevel == "inference" {
		return errors.New("仅推断不能标记 verified")
	}
	if o.VerificationLevel != "inference" && (len(o.Evidence) == 0 || strings.TrimSpace(o.Verification) == "") {
		return errors.New("观察或更高等级需要验证说明与工具证据")
	}
	switch o.State {
	case "unverified", "partial", "blocked", "verified":
	default:
		return errors.New("invalid outcome state")
	}
	if strings.TrimSpace(o.Summary) == "" || strings.TrimSpace(o.Criterion) == "" || len(o.Summary) > 4000 || len(o.Criterion) > 2000 || len(o.Verification) > 4000 || len(o.Evidence) > 16 || len(o.Artifacts) > 16 {
		return errors.New("填写简短结论与验收条件；证据和产物各最多16项")
	}
	if o.State == "verified" && (strings.TrimSpace(o.Verification) == "" || len(o.Evidence) == 0) {
		return errors.New("verified 需要实际验证说明和成功工具证据；证据不足请用 partial/unverified")
	}
	subtree, err := e.board.ListAgentSessionSubtree(sessionID)
	if err != nil {
		return err
	}
	allowed := map[string]bool{}
	for _, s := range subtree {
		allowed[s.ID] = true
	}
	success := false
	for i := range o.Evidence {
		ref := &o.Evidence[i]
		if ref.SessionID == "" {
			ref.SessionID = sessionID
		}
		if !allowed[ref.SessionID] {
			return fmt.Errorf("证据会话 %s 不属于当前会话或其后代委派树", ref.SessionID)
		}
		if strings.TrimSpace(ref.ID) == "" {
			return errors.New("证据编号不能为空；请用 research_recall 查询真实 t... 编号")
		}
		mem, err := NewResearchMemory(e.sessionDir(ref.SessionID))
		if err != nil {
			return errors.New("无法读取证据目录")
		}
		state, err := mem.Snapshot()
		if err != nil {
			return err
		}
		found := false
		for _, obs := range state.Observations {
			if obs.ID != ref.ID {
				continue
			}
			health := mem.localEvidenceHealth(obs.Path, obs.SHA256, obs.Bytes)
			if health != "current" {
				return fmt.Errorf("证据 %s 内容发生变化或不可读取", ref.ID)
			}
			found = true
			if !obs.IsError && !researchOrDelegationTool(obs.Tool) {
				success = true
			}
			break
		}
		if !found {
			return fmt.Errorf("证据 %s 不存在，请用 research_recall 查询真实编号", ref.ID)
		}
	}
	if o.State == "verified" && !success {
		return errors.New("verified 需要成功的实际工具观察，不能只引用派发或报告")
	}
	if o.VerificationLevel == "reproduced" || o.VerificationLevel == "accepted" {
		if err := e.validateVerificationLevel(ctx, sessionID, o, allowed); err != nil {
			return err
		}
	}
	normalized := make([]string, 0, len(o.Artifacts))
	for _, p := range o.Artifacts {
		clean, err := e.resolveOutcomeArtifact(sessionID, p)
		if err != nil {
			return err
		}
		normalized = append(normalized, clean)
	}
	o.Artifacts = normalized
	o.Summary = RedactResearchText(o.Summary)
	o.Criterion = RedactResearchText(o.Criterion)
	o.Verification = RedactResearchText(o.Verification)
	return nil
}

func (e *Engine) validateVerificationLevel(ctx context.Context, sessionID string, o *outcomeReport, allowed map[string]bool) error {
	if o.VerificationLevel == "accepted" {
		return e.validateAcceptedOutcome(ctx, sessionID, o, allowed)
	}
	refs := []*outcomeEvidenceRef{o.BaselineEvidence, o.ResultEvidence}
	for _, ref := range refs {
		if ref == nil || ref.ID == "" {
			return errors.New("独立复现需要 baseline_evidence/result_evidence")
		}
		if ref.SessionID == "" {
			ref.SessionID = sessionID
		}
		found := false
		for _, ev := range o.Evidence {
			cid := ev.SessionID
			if cid == "" {
				cid = sessionID
			}
			if cid == ref.SessionID && ev.ID == ref.ID {
				found = true
			}
		}
		if !found {
			return errors.New("分级验证证据必须同时列入 evidence")
		}
		mem, err := NewResearchMemory(e.sessionDir(ref.SessionID))
		if err != nil {
			return err
		}
		state, err := mem.Snapshot()
		if err != nil {
			return err
		}
		success := false
		for _, obs := range state.Observations {
			if obs.ID == ref.ID && !obs.IsError && !researchOrDelegationTool(obs.Tool) {
				success = true
			}
		}
		if !success {
			return errors.New("分级验证必须引用实际成功工具观察")
		}
	}
	if o.VerificationLevel == "reproduced" {
		if o.BaselineEvidence.SessionID != sessionID || o.ResultEvidence.SessionID != sessionID || o.BaselineEvidence.ID == o.ResultEvidence.ID {
			return errors.New("独立复现需要本会话两次不同的基线与结果观察")
		}
		mem, err := NewResearchMemory(e.sessionDir(sessionID))
		if err != nil {
			return err
		}
		state, err := mem.Snapshot()
		if err != nil {
			return err
		}
		baseline, result := -1, -1
		for i, obs := range state.Observations {
			if obs.ID == o.BaselineEvidence.ID {
				baseline = i
			}
			if obs.ID == o.ResultEvidence.ID {
				result = i
			}
		}
		if baseline < 0 || result <= baseline {
			return errors.New("基线观察必须先于结果验证")
		}
		if !strings.HasPrefix(o.ExperimentID, "exp-") || strings.ContainsAny(o.ExperimentID, "/\\.") {
			return errors.New("独立复现需要 research_experiment 创建的实验编号")
		}
		foundEntry := false
		for _, entry := range state.Entries {
			if entry.Scope == o.ExperimentID {
				foundEntry = true
				break
			}
		}
		if !foundEntry {
			return errors.New("独立复现需要 research_experiment 创建的实验编号")
		}
		expDir := filepath.Join(e.sessionDir(sessionID), ".research", "experiments", o.ExperimentID)
		info, err := os.Stat(expDir)
		if err != nil || !info.IsDir() || !withinRoot(filepath.Join(e.sessionDir(sessionID), ".research", "experiments"), expDir) {
			return errors.New("隔离实验目录不可用")
		}
	}
	return nil
}

func (m *ResearchMemory) localEvidenceHealth(path, wantHash string, wantBytes int64) string {
	ev, err := m.localEvidence(ResearchEvidenceInput{Path: path})
	if err != nil {
		return "missing_or_inaccessible"
	}
	if ev.SHA256 != wantHash || (wantBytes > 0 && ev.Bytes != wantBytes) {
		return "changed"
	}
	return "current"
}

// outcomeResponse renders an outcome row for APIs and events. Legacy fields
// (status/confidence/evidence) are retained alongside the phase-2 schema.
func outcomeResponse(o blackboard.AgentOutcome) map[string]any {
	var evidence any = []any{}
	_ = json.Unmarshal([]byte(o.EvidenceJSON), &evidence)
	var artifacts any = []any{}
	_ = json.Unmarshal([]byte(o.ArtifactsJSON), &artifacts)
	var baseline, result, acceptance any
	if o.BaselineEvidenceJSON != "" {
		var v any
		if json.Unmarshal([]byte(o.BaselineEvidenceJSON), &v) == nil {
			baseline = v
		}
	}
	if o.ResultEvidenceJSON != "" {
		var v any
		if json.Unmarshal([]byte(o.ResultEvidenceJSON), &v) == nil {
			result = v
		}
	}
	if o.AcceptanceEvidenceJSON != "" {
		var v any
		if json.Unmarshal([]byte(o.AcceptanceEvidenceJSON), &v) == nil {
			acceptance = v
		}
	}
	state := o.State
	if state == "" {
		state = o.Status
	}
	level := o.VerificationLevel
	if level == "" {
		level = o.Confidence
	}
	return map[string]any{
		"id": o.ID, "session_id": o.SessionID, "run_id": o.RunID, "turn_id": o.TurnID,
		"state": state, "verification_level": level, "summary": o.Summary,
		"criterion": o.Criterion, "verification": o.Verification,
		"evidence": evidence, "artifacts": artifacts, "experiment_id": o.ExperimentID,
		"baseline_evidence": baseline, "result_evidence": result, "acceptance_evidence": acceptance,
		"status": o.Status, "confidence": o.Confidence, "created_at": o.CreatedAt, "updated_at": o.UpdatedAt,
	}
}

// ResearchOverview returns a bounded snapshot for the workbench overview: run
// state plus the latest research objective/criteria/next steps/entries.
func (e *Engine) ResearchOverview(sessionID string) map[string]any {
	out := map[string]any{}
	mem, err := NewResearchMemory(e.sessionDir(sessionID))
	if err != nil {
		out["error"] = "研究记忆暂不可读"
		return out
	}
	if st, err := mem.RunState(); err == nil && st != nil {
		out["run"] = st
	}
	recall, err := mem.Recall(context.Background(), ResearchRecallInput{Limit: 12})
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	out["objective"] = recall.Objective
	out["completion_criteria"] = recall.CompletionCriteria
	out["next_steps"] = recall.NextSteps
	type entryView struct {
		ID          string   `json:"id"`
		Kind        string   `json:"kind"`
		Summary     string   `json:"summary"`
		Scope       string   `json:"scope,omitempty"`
		EvidenceIDs []string `json:"evidence_ids,omitempty"`
		CreatedAt   string   `json:"created_at"`
	}
	entries := make([]entryView, 0, len(recall.Entries))
	for i := len(recall.Entries) - 1; i >= 0 && len(entries) < 12; i-- {
		en := recall.Entries[i]
		entries = append(entries, entryView{ID: en.ID, Kind: en.Kind, Summary: researchClip(en.Summary, 400), Scope: en.Scope, EvidenceIDs: en.EvidenceIDs, CreatedAt: en.CreatedAt})
	}
	out["entries"] = entries
	out["revision"] = recall.Diagnostics.Revision
	out["records"] = recall.Diagnostics.Records
	out["tool_observations"] = recall.Diagnostics.ToolObservations
	if recall.More {
		out["more"] = true
	}
	return out
}
