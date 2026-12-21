package agent

// Phase 5 approval side questions (/btw). A side question is an independent,
// tool-less model call over the approval snapshot, current-round summary and a
// bounded history of recent side questions. It never writes the session
// transcript/research memory, never consumes the main run's shared call budget,
// never dispatches a child session, and uses its own timeout/concurrency cap.
// Concept adapted from prtseek v2.1.0 server/side_questions.go,
// agent/side_questions.go and web side-question-workspace (AGPL-3.0).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

const (
	btwMaxConcurrent = 2
	btwMaxQuestion   = 8000
	btwHistoryLimit  = 20
	btwHistoryChars  = 8000
)

var ErrSideQuestionBusy = errors.New("agent: side question concurrency limit reached")

func (e *Engine) sideQuestionTimeout() time.Duration {
	if e.cfg.SideQuestionTimeout > 0 {
		return e.cfg.SideQuestionTimeout
	}
	return 120 * time.Second
}

func (e *Engine) cancelSideQuestions(sessionID string) {
	questions, err := e.board.ListAgentSideQuestions(sessionID, 200)
	if err != nil {
		return
	}
	e.btwMu.Lock()
	defer e.btwMu.Unlock()
	for _, q := range questions {
		if cancel := e.btwCancels[q.ID]; cancel != nil {
			cancel()
		}
	}
}

func sideQuestionResponse(q blackboard.AgentSideQuestion) map[string]any {
	var usage any = map[string]any{}
	_ = json.Unmarshal([]byte(q.UsageJSON), &usage)
	return map[string]any{
		"id": q.ID, "session_id": q.SessionID, "approval_id": q.ApprovalID, "run_id": q.RunID,
		"question": q.Question, "answer": q.Answer, "status": q.Status, "error": q.Error,
		"model": q.Model, "usage": usage, "created_at": q.CreatedAt, "updated_at": q.UpdatedAt,
		"completed_at": q.CompletedAt,
	}
}

// StartSideQuestion persists the question and runs the isolated model call in
// the background. The returned row is queued; clients poll GET/list or cancel.
func (e *Engine) StartSideQuestion(sessionID, approvalID, question string) (blackboard.AgentSideQuestion, error) {
	sess, ok, err := e.board.GetAgentSession(sessionID)
	if err != nil {
		return blackboard.AgentSideQuestion{}, err
	}
	if !ok {
		return blackboard.AgentSideQuestion{}, ErrUnknownSession
	}
	_ = sess
	question = strings.TrimSpace(question)
	if question == "" || utf8.RuneCountInString(question) > btwMaxQuestion {
		return blackboard.AgentSideQuestion{}, fmt.Errorf("%w: question must be 1-%d characters", ErrInvalidInput, btwMaxQuestion)
	}
	approvalID = strings.TrimSpace(approvalID)
	if approvalID != "" {
		a, ok, err := e.board.GetAgentApproval(approvalID)
		if err != nil {
			return blackboard.AgentSideQuestion{}, err
		}
		if !ok {
			return blackboard.AgentSideQuestion{}, ErrUnknownApproval
		}
		if a.SessionID != sessionID {
			return blackboard.AgentSideQuestion{}, fmt.Errorf("%w: approval does not belong to this session", ErrInvalidInput)
		}
	}
	e.btwMu.Lock()
	if e.btwActive == nil {
		e.btwActive = map[string]int{}
	}
	if e.btwActive[sessionID] >= btwMaxConcurrent {
		e.btwMu.Unlock()
		return blackboard.AgentSideQuestion{}, ErrSideQuestionBusy
	}
	e.btwActive[sessionID]++
	e.btwMu.Unlock()
	id := newID("btw")
	ctx, cancel := context.WithTimeout(context.Background(), e.sideQuestionTimeout())
	e.btwMu.Lock()
	if e.btwCancels == nil {
		e.btwCancels = map[string]context.CancelFunc{}
	}
	e.btwCancels[id] = cancel
	e.btwMu.Unlock()
	q := blackboard.AgentSideQuestion{
		ID: id, SessionID: sessionID, ApprovalID: approvalID, Question: question,
		Status: "queued", UsageJSON: "{}", CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
	}
	if err := e.board.CreateAgentSideQuestion(q); err != nil {
		cancel()
		e.btwMu.Lock()
		delete(e.btwCancels, id)
		if e.btwActive[sessionID] > 0 {
			e.btwActive[sessionID]--
		}
		e.btwMu.Unlock()
		return blackboard.AgentSideQuestion{}, err
	}
	_ = e.board.AppendAgentAudit(sessionID, "operator", "side_question.created", id, mustJSON(map[string]any{
		"approval_id": approvalID, "question_chars": utf8.RuneCountInString(question),
	}))
	e.btwWG.Add(1)
	go e.runSideQuestion(ctx, id, cancel)
	return q, nil
}

func (e *Engine) finishSideQuestion(q blackboard.AgentSideQuestion, status, answer, errMsg, model, usageJSON string) {
	if q.CreatedAt == 0 {
		q.CreatedAt = time.Now().Unix()
	}
	q.Status = status
	q.Answer = answer
	q.Error = errMsg
	q.Model = model
	q.UsageJSON = usageJSON
	q.UpdatedAt = time.Now().Unix()
	if status != "running" && status != "queued" {
		q.CompletedAt = q.UpdatedAt
	}
	_ = e.board.UpdateAgentSideQuestion(q)
}

func (e *Engine) runSideQuestion(ctx context.Context, id string, cancel context.CancelFunc) {
	defer e.btwWG.Done()
	defer cancel()
	q, ok, err := e.board.GetAgentSideQuestion(id)
	if err != nil || !ok {
		return
	}
	defer func() {
		e.btwMu.Lock()
		delete(e.btwCancels, id)
		if e.btwActive[q.SessionID] > 0 {
			e.btwActive[q.SessionID]--
		}
		e.btwMu.Unlock()
	}()
	if ctx.Err() != nil {
		status, detail := btwContextOutcome(ctx)
		e.finishSideQuestion(q, status, "", detail, "", "{}")
		e.auditSideQuestion(q, status, "", detail)
		return
	}
	q.Status = "running"
	q.UpdatedAt = time.Now().Unix()
	_ = e.board.UpdateAgentSideQuestion(q)
	sess, ok, err := e.board.GetAgentSession(q.SessionID)
	if err != nil || !ok {
		e.finishSideQuestion(q, "failed", "", "session no longer exists", "", "{}")
		return
	}
	role := e.roleFor(sess)
	effective := e.EffectiveModelProfileID(sess, role)
	contextText, cerr := e.sideQuestionContext(q, sess)
	if cerr != nil {
		e.finishSideQuestion(q, "failed", "", "could not build context: "+cerr.Error(), "", "{}")
		e.auditSideQuestion(q, "failed", "", "context")
		return
	}
	provider, info, perr := e.ProviderPoolFor("", "btw-"+q.ID, "", effective)
	if perr != nil {
		e.finishSideQuestion(q, "failed", "", "model unavailable: "+truncateText(RedactResearchText(perr.Error()), 300), "", "{}")
		e.auditSideQuestion(q, "failed", "", "model")
		return
	}
	system := "你是 Cobble 的审批旁路问答助手（/btw）。本次回答是完全独立的无工具问答：不得调用任何工具、不得读写文件、不得修改会话/研究记忆/预算、不得派发子 Agent。只依据提供的审批快照、当前轮摘要与有限历史旁路问答回答操作员的问题；信息不足时明确说明缺口，不要猜测或编造。\n\n" + contextText
	req := newNoToolCompletionRequest(system, q.Question)
	msg, _, usage, callErr := provider.Complete(ctx, req)
	usageJSON := mustJSON(map[string]any{
		"input_tokens": usage.InputTokens, "output_tokens": usage.OutputTokens,
		"cache_read_tokens": usage.CacheReadTokens, "cache_write_tokens": usage.CacheWriteTokens,
	})
	if callErr != nil {
		status, detail := btwContextOutcome(ctx)
		if status == "" {
			status = "failed"
			detail = truncateText(RedactResearchText(callErr.Error()), 500)
		}
		e.finishSideQuestion(q, status, "", detail, info.Model, usageJSON)
		e.auditSideQuestion(q, status, info.Model, detail)
		return
	}
	answer := strings.TrimSpace(msg.Text())
	if answer == "" {
		e.finishSideQuestion(q, "failed", "", "model returned an empty answer", info.Model, usageJSON)
		e.auditSideQuestion(q, "failed", info.Model, "empty answer")
		return
	}
	e.finishSideQuestion(q, "completed", answer, "", info.Model, usageJSON)
	e.auditSideQuestion(q, "completed", info.Model, "")
}

func btwContextOutcome(ctx context.Context) (string, string) {
	if ctx.Err() == nil {
		return "", ""
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout", "side question timed out"
	}
	return "cancelled", "side question cancelled"
}

func (e *Engine) auditSideQuestion(q blackboard.AgentSideQuestion, status, model, detail string) {
	_ = e.board.AppendAgentAudit(q.SessionID, "runtime", "side_question."+status, q.ID, mustJSON(map[string]any{
		"status": status, "model": model, "approval_id": q.ApprovalID,
		"detail": truncateText(RedactResearchText(detail), 300),
	}))
}

// sideQuestionContext builds a bounded context from the approval snapshot, the
// latest round's user/research/outcome summary, and the last 20 completed side
// questions. The current question is excluded.
func (e *Engine) sideQuestionContext(q blackboard.AgentSideQuestion, sess blackboard.AgentSession) (string, error) {
	var sb strings.Builder
	if q.ApprovalID != "" {
		a, ok, err := e.board.GetAgentApproval(q.ApprovalID)
		if err != nil {
			return "", err
		}
		if ok {
			fmt.Fprintf(&sb, "## 审批快照\n- approval_id: %s\n- tool: %s\n- status: %s\n- summary: %s\n",
				a.ID, a.ToolName, a.Status, truncateText(a.Summary, 600))
			if a.Risk != "" || a.Rule != "" {
				fmt.Fprintf(&sb, "- risk: %s\n- rule: %s\n", a.Risk, a.Rule)
			}
			if a.DecisionNote != "" {
				fmt.Fprintf(&sb, "- decision_note: %s\n", truncateText(a.DecisionNote, 400))
			}
			fmt.Fprintf(&sb, "- input (redacted, bounded): %s\n", truncateText(redactJSONInput(json.RawMessage(a.InputJSON)), 2200))
			if strings.TrimSpace(a.DetailJSON) != "" && a.DetailJSON != "{}" {
				fmt.Fprintf(&sb, "- detail (redacted, bounded): %s\n", truncateText(redactJSONInput(json.RawMessage(a.DetailJSON)), 2200))
			}
			sb.WriteString("\n")
		}
	}
	turns, _ := e.board.ListAgentTurns(sess.ID, 1000)
	if len(turns) > 0 {
		last := turns[len(turns)-1]
		fmt.Fprintf(&sb, "## 当前第轮摘要\n- turn_id: %s\n- status: %s\n- user_input (bounded): %s\n",
			last.ID, last.Status, truncateText(RedactResearchText(last.UserInput), 1200))
		if last.Model != "" {
			fmt.Fprintf(&sb, "- model: %s\n", last.Model)
		}
		if last.Error != "" {
			fmt.Fprintf(&sb, "- error: %s\n", truncateText(RedactResearchText(last.Error), 300))
		}
		sb.WriteString("\n")
	}
	if ro := e.ResearchOverview(sess.ID); len(ro) > 0 {
		if run, ok := ro["run"].(map[string]any); ok && len(run) > 0 {
			fmt.Fprintf(&sb, "## 研究状态摘要\n- status: %v\n- objective: %v\n- summary: %v\n", run["status"], truncateText(fmt.Sprint(run["objective"]), 600), truncateText(fmt.Sprint(run["summary"]), 800))
		}
	}
	if o, ok, _ := e.board.GetLatestAgentOutcome(sess.ID); ok {
		fmt.Fprintf(&sb, "## 最近 outcome\n- state: %s\n- verification_level: %s\n- summary: %s\n", o.State, o.VerificationLevel, truncateText(o.Summary, 800))
	}
	// Bounded history, newest first from the DB then reversed for chronology.
	history, err := e.board.ListAgentSideQuestions(sess.ID, btwHistoryLimit+1)
	if err != nil {
		return "", err
	}
	var lines []string
	total := 0
	for _, item := range history {
		if item.ID == q.ID || (item.Status != "completed" && item.Status != "cancelled" && item.Status != "timeout") {
			continue
		}
		line := fmt.Sprintf("- Q: %s\n  A: %s\n", truncateText(item.Question, 500), truncateText(item.Answer, 700))
		if total+len(line) > btwHistoryChars {
			break
		}
		lines = append(lines, line)
		total += len(line)
		if len(lines) >= btwHistoryLimit {
			break
		}
	}
	if len(lines) > 0 {
		sb.WriteString("\n## 历史旁路问答（最近，最多 20 条）\n")
		for i := len(lines) - 1; i >= 0; i-- {
			sb.WriteString(lines[i])
		}
	}
	if sb.Len() > 12000 {
		return truncateText(sb.String(), 12000), nil
	}
	return sb.String(), nil
}

// ---- API ----

func (s *Server) phase5BtwRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/side-questions", s.handleListSideQuestions)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/side-questions", s.handleCreateSideQuestion)
	m.HandleFunc("DELETE /api/v1/agent/sessions/{id}/side-questions", s.handleClearSideQuestions)
	m.HandleFunc("GET /api/v1/agent/side-questions/{id}", s.handleGetSideQuestion)
	m.HandleFunc("POST /api/v1/agent/side-questions/{id}/cancel", s.handleCancelSideQuestion)
}

func (s *Server) handleListSideQuestions(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	items, err := s.engine.board.ListAgentSideQuestions(sessionID, 50)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, q := range items {
		out = append(out, sideQuestionResponse(q))
	}
	writeJSON(w, http.StatusOK, map[string]any{"side_questions": out})
}

func (s *Server) handleCreateSideQuestion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Question   string `json:"question"`
		ApprovalID string `json:"approval_id"`
	}
	if !decodeJSON(w, r, &in, 64*1024) {
		return
	}
	q, err := s.engine.StartSideQuestion(r.PathValue("id"), in.ApprovalID, in.Question)
	if err != nil {
		if errors.Is(err, ErrSideQuestionBusy) {
			writeError(w, http.StatusTooManyRequests, "agent.side_question_busy", "该会话的旁路提问并发已达上限，请等待或取消后再试")
			return
		}
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"side_question": sideQuestionResponse(q)})
}

func (s *Server) handleGetSideQuestion(w http.ResponseWriter, r *http.Request) {
	q, ok, err := s.engine.board.GetAgentSideQuestion(r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.side_question_not_found", "side question not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"side_question": sideQuestionResponse(q)})
}

func (s *Server) handleCancelSideQuestion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q, ok, err := s.engine.board.GetAgentSideQuestion(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.side_question_not_found", "side question not found")
		return
	}
	requested := false
	if q.Status == "queued" || q.Status == "running" {
		s.engine.btwMu.Lock()
		cancel := s.engine.btwCancels[id]
		s.engine.btwMu.Unlock()
		if cancel != nil {
			cancel()
			requested = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancel_requested": requested, "side_question": sideQuestionResponse(q)})
}

func (s *Server) handleClearSideQuestions(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	s.engine.cancelSideQuestions(sessionID)
	if err := s.engine.board.DeleteAgentSideQuestions(sessionID); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "side_question.cleared", sessionID, mustJSON(map[string]any{}))
	writeJSON(w, http.StatusOK, map[string]any{"cleared": true})
}
