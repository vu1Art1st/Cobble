package agent

// Multi-agent delegation workflow: one root workflow owns a shared model-call
// budget, a shared root deadline and a tree of child sessions. Adapted from
// prtseek v2.1.0 server/ctf_execution.go (AGPL-3.0) and rewritten for Cobble
// core: children are real agent_sessions rows with their own workspace,
// research memory, transcript and approvals; all tools execute through
// ToolBroker; the root turn drains every descendant before finishing.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"cobble/internal/blackboard"
)

const (
	ctfMaxActive = 8
	ctfMaxJobs   = 24
	ctfMaxDepth  = 4
)

type workflow struct {
	rootSessionID string
	ctx           context.Context
	cancel        context.CancelFunc
	deadline      time.Time
	budget        *RunBudget

	mu      sync.Mutex
	jobs    map[string]*job
	active  int
	total   int
	closed  bool
	changed chan struct{}
	wg      sync.WaitGroup
}

type job struct {
	sessionID string
	parentID  string
	role      string
	task      string
	runID     string
	state     string
	result    string
	failure   string
	done      chan struct{}
	cancel    context.CancelCauseFunc
	delivered bool
	createdAt int64
}

func newWorkflow(rootSessionID string, ctx context.Context, cancel context.CancelFunc, deadline time.Time, limit int64) *workflow {
	if limit <= 0 {
		limit = 200
	}
	return &workflow{
		rootSessionID: rootSessionID, ctx: ctx, cancel: cancel, deadline: deadline,
		budget: &RunBudget{Limit: limit}, jobs: map[string]*job{}, changed: make(chan struct{}),
	}
}

func (w *workflow) signalLocked() {
	close(w.changed)
	w.changed = make(chan struct{})
}

func (w *workflow) completionCheck(parentID string) string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var ids []string
	for _, j := range w.jobs {
		if j.parentID == parentID && (j.state == "running" || !j.delivered) {
			ids = append(ids, j.sessionID)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return fmt.Sprintf("子任务 %v 尚在执行或结果尚未收取。使用 wait_agents 等待并读取真实结果；不再需要的分支用 cancel_agent 停止，再收取结果。不能在交付前遗留运行中的子任务。", ids)
}

func (e *Engine) activeRunByRunID(runID string) *activeRun {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, ar := range e.active {
		if ar.runID == runID {
			return ar
		}
	}
	return nil
}

func (e *Engine) workflowForRoot(rootID string) *workflow {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.workflows[rootID]
}

// notifyParent emits an event on the parent session so the UI rail can react.
func (e *Engine) notifyParent(parentSessionID, typ string, payload any) {
	if parentSessionID == "" {
		return
	}
	e.emitEvent(parentSessionID, "", "", typ, payload)
}

func (e *Engine) latestOutcomeView(sessionID string) any {
	o, ok, err := e.board.GetLatestAgentOutcome(sessionID)
	if err != nil || !ok {
		return nil
	}
	return outcomeResponse(o)
}

type delegationJobView struct {
	SessionID string `json:"session_id"`
	AgentKey  string `json:"agent_key"`
	State     string `json:"state"`
	Result    string `json:"result,omitempty"`
	Error     string `json:"error,omitempty"`
	Outcome   any    `json:"outcome,omitempty"`
}

func (e *Engine) jobView(j *job) delegationJobView {
	v := delegationJobView{SessionID: j.sessionID, AgentKey: j.role, State: j.state, Result: j.result, Error: j.failure}
	v.Outcome = e.latestOutcomeView(j.sessionID)
	return v
}

// startDelegatedChild creates a real child session, turn, run and job, and
// starts its goroutine. Parent workflow capacity/depth/role rules are enforced
// before any row is created.
func (e *Engine) startDelegatedChild(parentAr *activeRun, parentSess blackboard.AgentSession, roleKey, task string) (*job, error) {
	if parentAr == nil || parentAr.workflow == nil {
		return nil, fmt.Errorf("workflow runtime unavailable")
	}
	wf := parentAr.workflow
	roleKey = strings.TrimSpace(roleKey)
	task = strings.TrimSpace(task)
	if roleKey == parentSess.AgentKey {
		return nil, fmt.Errorf("不能派发给自身角色")
	}
	if parentSess.Depth >= ctfMaxDepth {
		return nil, fmt.Errorf("派发深度已达 %d，请直接分析或返回现有证据", ctfMaxDepth)
	}
	childRole, ok, err := e.board.GetAgentRole(roleKey)
	if err != nil {
		return nil, err
	}
	if !ok || !childRole.Enabled || !childRole.Builtin {
		return nil, fmt.Errorf("目标角色不可用或不是内建 CTF 角色")
	}
	if task == "" || len(task) > 64000 {
		return nil, fmt.Errorf("task is empty or too long")
	}
	if wf.ctx.Err() != nil {
		return nil, fmt.Errorf("workflow cancelled")
	}
	wf.mu.Lock()
	if wf.closed || wf.active >= ctfMaxActive || wf.total >= ctfMaxJobs {
		wf.mu.Unlock()
		return nil, fmt.Errorf("本轮派发达到上限：同时 %d，总计 %d；先等待已有任务", ctfMaxActive, ctfMaxJobs)
	}
	wf.active++
	wf.total++
	wf.wg.Add(1)
	wf.mu.Unlock()
	started := false
	defer func() {
		if !started {
			wf.mu.Lock()
			wf.active--
			wf.total--
			wf.mu.Unlock()
			wf.wg.Done()
		}
	}()

	deadline := e.now().Add(time.Duration(childRole.RunSeconds) * time.Second)
	if childRole.RunSeconds <= 0 {
		deadline = e.now().Add(30 * time.Minute)
	}
	if e.cfg.MaxDuration > 0 {
		capAt := e.now().Add(e.cfg.MaxDuration)
		if capAt.Before(deadline) {
			deadline = capAt
		}
	}
	if !wf.deadline.IsZero() && wf.deadline.Before(deadline) {
		deadline = wf.deadline
	}
	realDur := deadline.Sub(e.now())
	if realDur <= 0 {
		return nil, fmt.Errorf("派发时运行预算已耗尽")
	}
	parentCtx := parentAr.ctx
	if parentCtx == nil {
		parentCtx = wf.ctx
	}
	baseCtx, timeoutCancel := context.WithTimeout(parentCtx, realDur)
	childCtx, cancelCause := context.WithCancelCause(baseCtx)
	cleanupCtx := func() {
		timeoutCancel()
		cancelCause(nil)
	}

	parentRole := e.roleFor(parentSess)
	effectiveModel := e.EffectiveModelProfileID(parentSess, parentRole)
	childID := newID("s")
	if err := e.ensureSessionDirs(childID); err != nil {
		cleanupCtx()
		return nil, err
	}
	titleRunes := []rune(firstLineTitle(task))
	if len(titleRunes) > 80 {
		titleRunes = titleRunes[:80]
	}
	now := time.Now().Unix()
	rootID := parentSess.RootSessionID
	if rootID == "" {
		rootID = wf.rootSessionID
	}
	childSess := blackboard.AgentSession{
		ID: childID, Title: string(titleRunes), ModelProfileID: effectiveModel, Status: "running",
		AgentKey: roleKey, ParentSessionID: parentSess.ID, RootSessionID: rootID, Depth: parentSess.Depth + 1,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := e.board.CreateAgentSession(childSess); err != nil {
		cleanupCtx()
		return nil, err
	}
	_ = e.board.AppendAgentAudit(childID, "operator", "session.created", childID, mustJSON(map[string]any{
		"agent_key": roleKey, "parent_session_id": parentSess.ID, "model_profile_id": effectiveModel, "delegated": true,
	}))
	if err := e.board.CreateAgentDelegation(blackboard.AgentDelegation{
		ChildSessionID: childID, ParentSessionID: parentSess.ID, RootSessionID: rootID,
		AgentKey: roleKey, Task: task, State: "running", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		cleanupCtx()
		return nil, err
	}
	turnID := newID("t")
	runID := newID("r")
	turn, _, err := e.board.CreateAgentTurn(blackboard.AgentTurn{
		ID: turnID, SessionID: childID, IdempotencyKey: newID("idem"), UserInput: task,
		AttachmentsJSON: "[]", Status: "running", RunID: runID, Model: effectiveModel,
	})
	if err != nil {
		cleanupCtx()
		return nil, err
	}
	_ = turn
	childPrompt := task + "\n\n父会话材料目录（只读引用，产物写自己的工作目录）：" + e.sessionDir(parentSess.ID) +
		"\n根会话材料目录（只读）：" + e.sessionDir(rootID) +
		"\n先核对真实文件。"
	if requiresResearchGate(roleKey) {
		childPrompt += "结束前使用 research_status 返回目标状态（completed 需引用本次运行的新成功工具证据），并使用 report_outcome 返回目标状态、验收条件与证据；正常回答结束并不等于目标完成。"
	} else {
		childPrompt += "结束前使用 report_outcome 返回目标状态、验收条件与证据；正常回答结束并不等于目标完成。"
	}
	blocks, _ := json.Marshal([]map[string]any{{"type": "text", "text": task}})
	msgID, _ := e.board.AddAgentMessage(blackboard.AgentMessage{
		SessionID: childID, TurnID: turnID, RunID: runID, Role: "user", BlocksJSON: string(blocks), UsageJSON: "{}",
	})
	e.emitEvent(childID, runID, turnID, "message.user", map[string]any{
		"message_id": msgID, "turn_id": turnID, "run_id": runID, "text": task, "attachments": []any{}, "created_at": now,
	})
	run := blackboard.AgentRun{ID: runID, SessionID: childID, TurnID: turnID, Status: "running", Model: effectiveModel, StartedAt: now}
	if err := e.board.CreateAgentRun(run); err != nil {
		cleanupCtx()
		return nil, err
	}
	leaseTTL := time.Duration(childRole.RunSeconds) * time.Second
	if leaseTTL <= 0 {
		leaseTTL = 30 * time.Minute
	}
	if e.cfg.MaxDuration > 0 && e.cfg.MaxDuration+time.Minute < leaseTTL {
		leaseTTL = e.cfg.MaxDuration + time.Minute
	}
	lease, acquired, err := e.board.AcquireAgentLease(childID, e.owner, leaseTTL+time.Minute)
	if err != nil || !acquired {
		cleanupCtx()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("子会话正忙")
	}
	childAr := &activeRun{
		runID: runID, turnID: turnID, cancel: func() { cancelCause(context.Canceled) }, done: make(chan struct{}),
		sessionID: childID, role: roleKey, parentSessionID: parentSess.ID, rootSessionID: rootID,
		depth: childSess.Depth, leaseID: lease.ID, ctx: childCtx, deadline: deadline, workflow: wf,
	}
	e.mu.Lock()
	e.active[childID] = childAr
	e.mu.Unlock()
	j := &job{
		sessionID: childID, parentID: parentSess.ID, role: roleKey, task: task, runID: runID,
		state: "running", done: make(chan struct{}), cancel: cancelCause, createdAt: now,
	}
	wf.mu.Lock()
	if wf.closed {
		wf.mu.Unlock()
		e.mu.Lock()
		delete(e.active, childID)
		e.mu.Unlock()
		_ = e.board.ReleaseAgentLease(lease.ID)
		cleanupCtx()
		return nil, fmt.Errorf("workflow cancelled")
	}
	wf.jobs[childID] = j
	wf.signalLocked()
	wf.mu.Unlock()

	started = true
	_ = e.board.TouchAgentSession(childID, "running")
	e.notifyParent(parentSess.ID, "delegation.created", map[string]any{
		"child_session_id": childID, "parent_session_id": parentSess.ID, "agent_key": roleKey,
		"task": researchClip(task, 1200), "state": "running", "created_at": now,
	})
	_ = e.board.AppendAgentAudit(parentSess.ID, "runtime", "delegation.created", childID, mustJSON(map[string]any{
		"child_session_id": childID, "agent_key": roleKey, "task_chars": len(task),
	}))

	go func() {
		defer wf.wg.Done()
		defer timeoutCancel()
		defer cancelCause(nil)
		defer close(j.done)
		errText := ""
		func() {
			defer func() {
				if r := recover(); r != nil {
					errText = fmt.Sprintf("child run panicked: %v", r)
				}
			}()
			e.runSession(childCtx, childAr, childSess, childPrompt, wf)
		}()
		// Drain this child's own descendants before marking the job done.
		e.cancelDescendantsAndWait(wf, childID)
		runRow, _, _ := e.board.GetAgentRun(runID)
		state := runRow.Status
		if state == "" {
			state = "failed"
		}
		if state == "timeout" {
			state = "timed_out"
		}
		if errText != "" {
			state = "failed"
			if runRow.Error == "" {
				runRow.Error = errText
			}
		}
		result := childAr.final()
		_ = e.board.UpdateAgentDelegationState(childID, state, nil)
		wf.mu.Lock()
		j.state, j.result, j.failure = state, result, runRow.Error
		wf.active--
		wf.signalLocked()
		wf.mu.Unlock()
		_ = e.board.AppendAgentAudit(parentSess.ID, "runtime", "delegation.finished", childID, mustJSON(map[string]any{
			"child_session_id": childID, "agent_key": roleKey, "state": state, "error": runRow.Error,
		}))
		e.notifyParent(parentSess.ID, "delegation.updated", map[string]any{
			"child_session_id": childID, "parent_session_id": parentSess.ID, "agent_key": roleKey,
			"state": state, "result_preview": researchClip(result, 600), "error": runRow.Error,
			"outcome": e.latestOutcomeView(childID), "updated_at": time.Now().Unix(),
		})
	}()
	return j, nil
}

func (e *Engine) cancelDescendantsAndWait(wf *workflow, sessionID string) {
	if wf == nil {
		return
	}
	wf.mu.Lock()
	var direct []*job
	for _, j := range wf.jobs {
		if j.parentID == sessionID {
			direct = append(direct, j)
		}
	}
	wf.mu.Unlock()
	for _, j := range direct {
		if j.cancel != nil {
			j.cancel(context.Canceled)
		}
	}
	for _, j := range direct {
		<-j.done
	}
}

// ---- delegated tool executors ----

func jsonToolResult(v any, isError bool) ToolOutcome {
	b, _ := json.Marshal(v)
	return ToolOutcome{Output: string(b), IsError: isError}
}

func (e *Engine) executeDelegationTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	parentSess, ok, err := e.board.GetAgentSession(call.SessionID)
	if err != nil {
		return ToolOutcome{}, err
	}
	if !ok {
		return ToolOutcome{Output: "unknown session", IsError: true, Status: "failed"}, nil
	}
	if call.ToolName == "delegate_agents" && parentSess.AgentKey != "command" {
		return ToolOutcome{Output: "delegate_agents 仅 command 角色可用", IsError: true, Status: "failed"}, nil
	}
	ar := e.activeRunByRunID(call.RunID)
	if ar == nil || ar.workflow == nil {
		return ToolOutcome{Output: "workflow runtime unavailable", IsError: true, Status: "failed"}, nil
	}
	wf := ar.workflow
	switch call.ToolName {
	case "delegate_agent":
		var req struct {
			AgentKey string `json:"agent_key"`
			Task     string `json:"task"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return ToolOutcome{Output: "invalid delegation", IsError: true, Status: "failed"}, nil
		}
		j, err := e.startDelegatedChild(ar, parentSess, req.AgentKey, req.Task)
		if err != nil {
			return ToolOutcome{Output: err.Error(), IsError: true, Status: "failed"}, nil
		}
		select {
		case <-j.done:
		case <-ctx.Done():
			if j.cancel != nil {
				j.cancel(context.Canceled)
			}
			return ToolOutcome{Output: "waiting for child cancelled: " + ctx.Err().Error(), IsError: true, Status: "cancelled"}, nil
		}
		wf.mu.Lock()
		j.delivered = true
		v := e.jobView(j)
		wf.mu.Unlock()
		delivered := true
		_ = e.board.UpdateAgentDelegationState(j.sessionID, v.State, &delivered)
		isErr := v.State == "failed" || v.State == "timed_out" || v.State == "budget_exhausted" || v.State == "stalled" || v.State == "cancelled"
		return jsonToolResult(v, isErr), nil

	case "delegate_agents":
		if parentSess.AgentKey != "command" {
			return ToolOutcome{Output: "delegate_agents 仅 command 角色可用", IsError: true, Status: "failed"}, nil
		}
		var req struct {
			Tasks []struct {
				AgentKey string `json:"agent_key"`
				Task     string `json:"task"`
			} `json:"tasks"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil || len(req.Tasks) < 1 || len(req.Tasks) > 6 {
			return ToolOutcome{Output: "tasks must contain 1 to 6 items", IsError: true, Status: "failed"}, nil
		}
		seen := map[string]bool{}
		for _, task := range req.Tasks {
			q := strings.TrimSpace(task.Task)
			if task.AgentKey != "solver" || q == "" || len(q) > 64000 || seen[q] {
				return ToolOutcome{Output: "tasks must be distinct solver assignments, 1..64000 bytes each", IsError: true, Status: "failed"}, nil
			}
			seen[q] = true
		}
		wf.mu.Lock()
		capacity := wf.active+len(req.Tasks) <= ctfMaxActive && wf.total+len(req.Tasks) <= ctfMaxJobs
		wf.mu.Unlock()
		if !capacity {
			return ToolOutcome{Output: fmt.Sprintf("本轮子任务容量不足，请先等待已有任务；总任务上限 %d，同时执行上限 %d", ctfMaxJobs, ctfMaxActive), IsError: true, Status: "failed"}, nil
		}
		var jobs []delegationJobView
		for _, task := range req.Tasks {
			j, err := e.startDelegatedChild(ar, parentSess, task.AgentKey, task.Task)
			if err != nil {
				return jsonToolResult(map[string]any{"jobs": jobs, "error": err.Error()}, true), nil
			}
			jobs = append(jobs, delegationJobView{SessionID: j.sessionID, AgentKey: j.role, State: "running"})
		}
		return jsonToolResult(map[string]any{"jobs": jobs, "next": "wait_agents"}, false), nil

	case "wait_agents":
		var req struct {
			IDs     []string `json:"ids"`
			Timeout int      `json:"timeout_seconds"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return ToolOutcome{Output: "invalid wait", IsError: true, Status: "failed"}, nil
		}
		if req.Timeout == 0 {
			req.Timeout = 20
		}
		if req.Timeout < 1 || req.Timeout > 30 {
			return ToolOutcome{Output: "timeout_seconds must be 1..30", IsError: true, Status: "failed"}, nil
		}
		timer := time.NewTimer(time.Duration(req.Timeout) * time.Second)
		defer timer.Stop()
		expired := false
		for {
			wf.mu.Lock()
			selected := req.IDs
			if len(selected) == 0 {
				for id, j := range wf.jobs {
					if j.parentID == parentSess.ID {
						selected = append(selected, id)
					}
				}
			}
			ready, active := false, false
			for _, id := range selected {
				j := wf.jobs[id]
				if j == nil || j.parentID != parentSess.ID {
					wf.mu.Unlock()
					return ToolOutcome{Output: fmt.Sprintf("unknown child session %s", id), IsError: true, Status: "failed"}, nil
				}
				if j.state == "running" {
					active = true
				} else if !j.delivered {
					ready = true
				}
			}
			if ready || !active || expired {
				views := make([]delegationJobView, 0, len(selected))
				for _, id := range selected {
					j := wf.jobs[id]
					if j.state != "running" {
						j.delivered = true
					}
					views = append(views, e.jobView(j))
				}
				wf.mu.Unlock()
				for _, id := range selected {
					if j := wf.jobs[id]; j != nil && j.state != "running" {
						delivered := true
						_ = e.board.UpdateAgentDelegationState(id, j.state, &delivered)
					}
				}
				return jsonToolResult(map[string]any{"jobs": views, "pending": active}, false), nil
			}
			changed := wf.changed
			wf.mu.Unlock()
			select {
			case <-ctx.Done():
				return ToolOutcome{Output: "wait cancelled", IsError: true, Status: "cancelled"}, nil
			case <-timer.C:
				expired = true
			case <-changed:
			}
		}

	case "cancel_agent":
		var req struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil || strings.TrimSpace(req.ID) == "" {
			return ToolOutcome{Output: "invalid cancellation", IsError: true, Status: "failed"}, nil
		}
		wf.mu.Lock()
		j := wf.jobs[req.ID]
		if j == nil || j.parentID != parentSess.ID {
			wf.mu.Unlock()
			return ToolOutcome{Output: "not a child of this conversation", IsError: true, Status: "failed"}, nil
		}
		if j.cancel != nil {
			j.cancel(context.Canceled)
		}
		wf.mu.Unlock()
		return jsonToolResult(map[string]any{"session_id": req.ID, "status": "stopping"}, false), nil
	}
	return ToolOutcome{Output: "unknown delegation tool " + call.ToolName, IsError: true, Status: "failed"}, nil
}

// ---- children API helpers ----

type childSessionView struct {
	SessionID          string   `json:"session_id"`
	AgentKey           string   `json:"agent_key"`
	Title              string   `json:"title"`
	State              string   `json:"state"`
	Task               string   `json:"task,omitempty"`
	Result             string   `json:"result,omitempty"`
	Error              string   `json:"error,omitempty"`
	Outcome            any      `json:"outcome,omitempty"`
	Delivered          bool     `json:"delivered"`
	PendingApprovals   int      `json:"pending_approvals"`
	PendingApprovalIDs []string `json:"pending_approval_ids,omitempty"`
	LastActivity       string   `json:"last_activity,omitempty"`
	UpdatedAt          int64    `json:"updated_at"`
	Depth              int      `json:"depth"`
}

func (e *Engine) ListChildren(parentID string) ([]childSessionView, error) {
	sessions, err := e.board.ListAgentChildren(parentID)
	if err != nil {
		return nil, err
	}
	parent, _, _ := e.board.GetAgentSession(parentID)
	rootID := parent.RootSessionID
	if rootID == "" {
		rootID = parent.ID
	}
	var wf *workflow
	if parent.ParentSessionID != "" || parent.ID != "" {
		wf = e.workflowForRoot(rootID)
	}
	out := make([]childSessionView, 0, len(sessions))
	for _, s := range sessions {
		v := childSessionView{SessionID: s.ID, AgentKey: s.AgentKey, Title: s.Title, State: s.Status, UpdatedAt: s.UpdatedAt, Depth: s.Depth}
		if d, ok, _ := e.board.GetAgentDelegation(s.ID); ok {
			v.Task = d.Task
			v.State = d.State
			v.Delivered = d.Delivered
		}
		if wf != nil {
			wf.mu.Lock()
			j := wf.jobs[s.ID]
			if j != nil {
				v.State = j.state
				v.Result = j.result
				v.Error = j.failure
				v.Delivered = j.delivered
				v.Task = j.task
			}
			wf.mu.Unlock()
		}
		if v.Result == "" {
			if run, ok, _ := e.board.GetLatestAgentRun(s.ID); ok {
				v.Result = e.lastAssistantText(s.ID, run.ID)
				if v.Error == "" {
					v.Error = run.Error
				}
			}
		}
		if o, ok, _ := e.board.GetLatestAgentOutcome(s.ID); ok {
			v.Outcome = outcomeResponse(o)
		}
		if approvals, _ := e.board.ListAgentApprovals(s.ID, 200); len(approvals) > 0 {
			for _, a := range approvals {
				if a.Status == "pending" {
					v.PendingApprovals++
					v.PendingApprovalIDs = append(v.PendingApprovalIDs, a.ID)
				}
			}
		}
		if evs, _ := e.board.ListAgentEvents(s.ID, 0, 500); len(evs) > 0 {
			v.LastActivity = evs[len(evs)-1].Type
		}
		out = append(out, v)
	}
	return out, nil
}

// lastAssistantText returns the last non-empty assistant text message of a run.
func (e *Engine) lastAssistantText(sessionID, runID string) string {
	msgs, _ := e.board.ListAgentMessages(sessionID, 0, 1000)
	text := ""
	for _, m := range msgs {
		if m.Role != "assistant" || (runID != "" && m.RunID != runID) {
			continue
		}
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(m.BlocksJSON), &blocks) != nil {
			continue
		}
		var sb strings.Builder
		for _, b := range blocks {
			if b.Type == "text" {
				sb.WriteString(b.Text)
			}
		}
		if strings.TrimSpace(sb.String()) != "" {
			text = sb.String()
		}
	}
	return text
}

// CancelChild cancels one direct child session (operator action from the parent
// rail). Non-direct children are rejected to prevent cross-session authority.
func (e *Engine) CancelChild(parentID, childID string) (string, bool, error) {
	child, ok, err := e.board.GetAgentSession(childID)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, ErrUnknownSession
	}
	if child.ParentSessionID != parentID {
		return "", false, fmt.Errorf("%w: session %s is not a direct child of %s", ErrInvalidInput, childID, parentID)
	}
	wf := e.workflowForRoot(child.RootSessionID)
	if wf != nil {
		wf.mu.Lock()
		j := wf.jobs[childID]
		if j != nil && j.cancel != nil {
			j.cancel(context.Canceled)
			wf.mu.Unlock()
			return j.runID, true, nil
		}
		wf.mu.Unlock()
	}
	runID, active := e.cancelActive(childID)
	return runID, active, nil
}
