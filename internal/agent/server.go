package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"cobble/internal/blackboard"
)

const MaxUploadBytes = 64 << 20

// Server exposes the core-owned agent runtime over a local HTTP/SSE API.
type Server struct {
	engine *Engine
	mux    *http.ServeMux
}

func NewServer(engine *Engine) *Server {
	s := &Server{engine: engine, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// This API is meant for the local BFF/UI; never cache JSON responses.
		w.Header().Set("Cache-Control", "no-store")
		s.mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func apiError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
	case errors.Is(err, ErrUnknownSession):
		writeError(w, http.StatusNotFound, "agent.session_not_found", err.Error())
	case errors.Is(err, ErrUnknownRun):
		writeError(w, http.StatusNotFound, "agent.run_not_found", err.Error())
	case errors.Is(err, ErrUnknownApproval):
		writeError(w, http.StatusNotFound, "agent.approval_not_found", err.Error())
	case errors.Is(err, ErrSessionBusy):
		writeError(w, http.StatusConflict, "agent.session_busy", "该会话正在运行中，请先停止当前回复")
	case errors.Is(err, ErrApprovalResolved):
		writeError(w, http.StatusConflict, "agent.approval_resolved", "该审批已被处理")
	default:
		writeError(w, http.StatusInternalServerError, "agent.internal_error", err.Error())
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	if limit <= 0 {
		limit = 2 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_json", "请求体不是合法 JSON: "+err.Error())
		return false
	}
	return true
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/agent/health", s.handleHealth)
	m.HandleFunc("GET /api/v1/agent/models", s.handleModels)
	m.HandleFunc("GET /api/v1/agent/roles", s.handleRoles)

	m.HandleFunc("GET /api/v1/agent/sessions", s.handleListSessions)
	m.HandleFunc("POST /api/v1/agent/sessions", s.handleCreateSession)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}", s.handleGetSession)
	m.HandleFunc("PATCH /api/v1/agent/sessions/{id}", s.handleUpdateSession)
	m.HandleFunc("DELETE /api/v1/agent/sessions/{id}", s.handleDeleteSession)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/messages", s.handleSendMessage)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/stop", s.handleStopSession)
	m.HandleFunc("POST /api/v1/agent/runs/{run_id}/stop", s.handleStopRun)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/messages", s.handleListMessages)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/turns", s.handleListTurns)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/events", s.handleListEvents)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/stream", s.handleStream)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/tool-runs", s.handleListToolRuns)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/tool-runs/{run_id}", s.handleGetToolRun)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/approvals", s.handleListApprovals)
	m.HandleFunc("POST /api/v1/agent/approvals/{approval_id}/decision", s.handleDecideApproval)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/uploads", s.handleListFiles)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/uploads", s.handleUploads)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/files", s.handleListFiles)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/files/content", s.handleFileContent)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/files/download", s.handleFileDownload)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/overview", s.handleOverview)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/evidence", s.handleListEvidence)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/outcomes", s.handleListOutcomes)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/children", s.handleListChildren)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/children/{child_id}/cancel", s.handleCancelChild)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/research", s.handleGetResearch)
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/audit", s.handleAudit)
	m.HandleFunc("GET /api/v1/agent/audit/verify", s.handleAuditVerify)
	s.phase3Routes()
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "service": "cobble-core", "agent_runtime": "norma-v0.4.3", "schema_version": "19",
		"tools": append([]string{"Read", "Write", "Edit", "MultiEdit", "LS", "Glob", "Grep", "Shell", "WebFetch",
			"research_record", "research_recall", "research_experiment", "research_status", "report_outcome",
			"delegate_agent", "delegate_agents", "wait_agents", "cancel_agent",
			"traffic_search", "traffic_get", "traffic_blob", "web_search", "Skill", "tool_search", "mcp_discover",
			"browser", "shell_open", "shell_send", "shell_read", "shell_close", "shell_list"},
			workerToolNamesSorted()...),
		"proxy": s.engine.proxyStatus(),
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	profiles, err := s.engine.ModelProfiles()
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles})
}

func sessionResponse(s blackboard.AgentSession) map[string]any {
	root := s.RootSessionID
	if root == "" {
		root = s.ID
	}
	key := s.AgentKey
	if key == "" {
		key = "triage"
	}
	return map[string]any{
		"id": s.ID, "title": s.Title, "model_profile_id": s.ModelProfileID,
		"status": s.Status, "agent_key": key, "parent_session_id": s.ParentSessionID,
		"root_session_id": root, "depth": s.Depth, "created_at": s.CreatedAt, "updated_at": s.UpdatedAt,
	}
}

func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.engine.board.ListAgentRoles()
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		out = append(out, map[string]any{
			"key": role.Key, "name": role.Name, "description": role.Description,
			"run_seconds": role.RunSeconds, "max_turns": role.MaxTurns,
			"default_model_profile_id": role.DefaultModelProfileID,
			"enabled":                  role.Enabled, "builtin": role.Builtin,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": out})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	sessions, err := s.engine.board.ListAgentSessions(limit)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(sessions))
	for _, sess := range sessions {
		item := sessionResponse(sess)
		turns, _ := s.engine.board.ListAgentTurns(sess.ID, 1000)
		item["turn_count"] = len(turns)
		var tokens int
		for _, t := range turns {
			var u map[string]any
			if json.Unmarshal([]byte(t.UsageJSON), &u) == nil {
				tokens += intFromAny(u["input_tokens"]) + intFromAny(u["output_tokens"])
			}
		}
		item["tokens"] = tokens
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

func intFromAny(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title          string `json:"title"`
		ModelProfileID string `json:"model_profile_id"`
		AgentKey       string `json:"agent_key"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in, 1<<20) {
			return
		}
	}
	sess, err := s.engine.CreateSessionWithRole(in.Title, in.ModelProfileID, in.AgentKey)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"session": sessionResponse(sess)})
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok, err := s.engine.board.GetAgentSession(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	s.muActive(id)
	writeJSON(w, http.StatusOK, map[string]any{"session": sessionResponse(sess), "running": s.engine.isActive(id)})
}

func (s *Server) muActive(id string) {}

func (s *Server) handleUpdateSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Title          *string `json:"title"`
		ModelProfileID string  `json:"model_profile_id"`
		AgentKey       *string `json:"agent_key"`
	}
	if !decodeJSON(w, r, &in, 1<<20) {
		return
	}
	if in.AgentKey != nil {
		current, ok, err := s.engine.board.GetAgentSession(id)
		if err != nil {
			apiError(w, err)
			return
		}
		if !ok {
			apiError(w, ErrUnknownSession)
			return
		}
		key := current.AgentKey
		if key == "" {
			key = "triage"
		}
		if strings.TrimSpace(*in.AgentKey) != key {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", "会话角色创建后不可修改")
			return
		}
	}
	sess, err := s.engine.UpdateSession(id, in.Title, in.ModelProfileID)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sessionResponse(sess)})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.DeleteSession(r.PathValue("id")); err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in SendMessageInput
	if !decodeJSON(w, r, &in, 4<<20) {
		return
	}
	turn, runID, err := s.engine.SendMessage(id, in)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"session_id": id, "turn": turnResponse(turn), "run_id": runID})
}

func turnResponse(t blackboard.AgentTurn) map[string]any {
	var att []any
	_ = json.Unmarshal([]byte(t.AttachmentsJSON), &att)
	if att == nil {
		att = []any{}
	}
	usageJSON := t.UsageJSON
	if !json.Valid([]byte(usageJSON)) {
		usageJSON = "{}"
	}
	return map[string]any{
		"id": t.ID, "session_id": t.SessionID, "seq": t.Seq, "user_input": t.UserInput,
		"attachments": att, "status": t.Status, "run_id": t.RunID, "model": t.Model,
		"usage": json.RawMessage(usageJSON), "error": t.Error, "created_at": t.CreatedAt,
		"updated_at": t.UpdatedAt,
	}
}

func (s *Server) handleStopSession(w http.ResponseWriter, r *http.Request) {
	runID, active, err := s.engine.StopSession(r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"session_id": r.PathValue("id"), "run_id": runID, "stopping": active})
}

func (s *Server) handleStopRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("run_id")
	sid, active := s.engine.StopRun(runID)
	writeJSON(w, http.StatusAccepted, map[string]any{"run_id": runID, "session_id": sid, "stopping": active})
}

func (s *Server) handleListTurns(w http.ResponseWriter, r *http.Request) {
	turns, err := s.engine.board.ListAgentTurns(r.PathValue("id"), 500)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(turns))
	for _, t := range turns {
		out = append(out, turnResponse(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"turns": out})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	messages, err := s.engine.board.ListAgentMessages(sessionID, afterID, limit)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(messages))
	var next int64 = afterID
	for _, m := range messages {
		var blocks []map[string]any
		_ = json.Unmarshal([]byte(m.BlocksJSON), &blocks)
		if blocks == nil {
			blocks = []map[string]any{}
		}
		var usage map[string]any
		_ = json.Unmarshal([]byte(m.UsageJSON), &usage)
		if usage == nil {
			usage = map[string]any{}
		}
		out = append(out, map[string]any{
			"id": m.ID, "session_id": m.SessionID, "turn_id": m.TurnID, "run_id": m.RunID,
			"role": m.Role, "blocks": blocks, "usage": usage, "created_at": m.CreatedAt,
		})
		if m.ID > next {
			next = m.ID
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out, "next_after_id": next})
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	after, _ := strconv.ParseInt(r.URL.Query().Get("after_seq"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events, err := s.engine.board.ListAgentEvents(sessionID, after, limit)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(events))
	next := after
	for _, ev := range events {
		out = append(out, eventResponse(ev))
		if ev.Seq > next {
			next = ev.Seq
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out, "next_seq": next})
}

func eventResponse(ev blackboard.AgentEvent) map[string]any {
	var payload any = map[string]any{}
	_ = json.Unmarshal([]byte(ev.PayloadJSON), &payload)
	return map[string]any{
		"seq": ev.Seq, "type": ev.Type, "session_id": ev.SessionID, "run_id": ev.RunID,
		"turn_id": ev.TurnID, "payload": payload, "created_at": ev.CreatedAt,
	}
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after_seq"), 10, 64)
	if after == 0 {
		if last := strings.TrimSpace(r.Header.Get("Last-Event-ID")); last != "" {
			after, _ = strconv.ParseInt(last, 10, 64)
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "agent.stream_unsupported", "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, ": connected after_seq=%d\n\n", after)
	flusher.Flush()
	sub, unsub := s.engine.Subscribe(sessionID)
	defer unsub()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		events, err := s.engine.board.ListAgentEvents(sessionID, after, 1000)
		if err != nil {
			return
		}
		for _, ev := range events {
			data, _ := json.Marshal(eventResponse(ev))
			fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.Seq, ev.Type, data)
			after = ev.Seq
		}
		if len(events) > 0 {
			flusher.Flush()
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-sub:
		case <-ticker.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func toolRunSummary(t blackboard.AgentToolRun) map[string]any {
	preview := t.Output
	if len(preview) > 2000 {
		preview = preview[:2000] + "…"
	}
	var input any = map[string]any{}
	_ = json.Unmarshal([]byte(t.InputJSON), &input)
	return map[string]any{
		"id": t.ID, "session_id": t.SessionID, "run_id": t.RunID, "turn_id": t.TurnID,
		"tool_use_id": t.ToolUseID, "tool_name": t.ToolName, "input": input, "output_preview": preview,
		"status": t.Status, "policy": t.Policy, "approval_id": t.ApprovalID, "lease_id": t.LeaseID,
		"artifact_id": t.ArtifactID, "evidence_id": t.EvidenceID, "exit_code": t.ExitCode,
		"duration_ms": t.DurationMS, "bytes_out": t.BytesOut, "sha256": t.SHA256,
		"error": t.Error, "created_at": t.CreatedAt, "updated_at": t.UpdatedAt,
	}
}

func (s *Server) handleListToolRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.engine.board.ListAgentToolRuns(r.PathValue("id"), 300)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(runs))
	for _, t := range runs {
		out = append(out, toolRunSummary(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tool_runs": out})
}

func (s *Server) handleGetToolRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("run_id")
	tr, ok, err := s.engine.board.GetAgentToolRun(runID)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.tool_run_not_found", "tool run not found")
		return
	}
	var input any = map[string]any{}
	_ = json.Unmarshal([]byte(tr.InputJSON), &input)
	detail := map[string]any{
		"id": tr.ID, "session_id": tr.SessionID, "run_id": tr.RunID, "turn_id": tr.TurnID,
		"tool_use_id": tr.ToolUseID, "tool_name": tr.ToolName, "input": input, "output": tr.Output,
		"status": tr.Status, "policy": tr.Policy, "approval_id": tr.ApprovalID, "lease_id": tr.LeaseID,
		"idempotency_key": tr.IdempotencyKey, "artifact_id": tr.ArtifactID, "evidence_id": tr.EvidenceID,
		"exit_code": tr.ExitCode, "duration_ms": tr.DurationMS, "bytes_out": tr.BytesOut,
		"sha256": tr.SHA256, "error": tr.Error, "created_at": tr.CreatedAt, "updated_at": tr.UpdatedAt,
	}
	if evidence, err := s.engine.board.ListAgentEvidence(tr.SessionID, 500); err == nil {
		for _, ev := range evidence {
			if ev.ID == tr.EvidenceID {
				detail["evidence"] = map[string]any{
					"id": ev.ID, "kind": ev.Kind, "summary": ev.Summary, "sha256": ev.SHA256,
					"artifact_id": ev.ArtifactID, "content": ev.Content, "created_at": ev.CreatedAt,
				}
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tool_run": detail})
}

func approvalResponse(a blackboard.AgentApproval) map[string]any {
	var input any = map[string]any{}
	_ = json.Unmarshal([]byte(redactJSONInput(json.RawMessage(a.InputJSON))), &input)
	var detail any = map[string]any{}
	if strings.TrimSpace(a.DetailJSON) != "" {
		_ = json.Unmarshal([]byte(a.DetailJSON), &detail)
	}
	return map[string]any{
		"id": a.ID, "session_id": a.SessionID, "run_id": a.RunID, "tool_run_id": a.ToolRunID,
		"tool_name": a.ToolName, "input": input, "input_sha256": a.InputSHA256, "summary": a.Summary,
		"status": a.Status, "decided_by": a.DecidedBy, "decision_note": a.DecisionNote,
		"risk": a.Risk, "rule": a.Rule, "detail": detail,
		"created_at": a.CreatedAt, "decided_at": a.DecidedAt, "expires_at": a.ExpiresAt,
	}
}

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	approvals, err := s.engine.board.ListAgentApprovals(r.PathValue("id"), 300)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(approvals))
	for _, a := range approvals {
		out = append(out, approvalResponse(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": out})
}

func (s *Server) handleDecideApproval(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if !decodeJSON(w, r, &in, 1<<20) {
		return
	}
	actor := strings.TrimSpace(r.Header.Get("X-Cobble-Actor"))
	if actor == "" {
		actor = "operator"
	}
	approval, err := s.engine.DecideApproval(r.PathValue("approval_id"), in.Decision, actor, in.Note)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approval": approvalResponse(approval)})
}

// ---- uploads & files ----

func (e *Engine) resolveSessionFile(sessionID, relPath string) (string, error) {
	base := e.sessionDir(sessionID)
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return "", fmt.Errorf("%w: path is required", ErrInvalidInput)
	}
	relPath = strings.TrimPrefix(filepath.ToSlash(relPath), "/")
	target := filepath.Join(base, filepath.FromSlash(relPath))
	if !withinRoot(base, target) {
		return "", fmt.Errorf("%w: path escapes the session directory", ErrInvalidInput)
	}
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("%w: file not found", ErrInvalidInput)
	}
	if !withinRoot(base, real) {
		return "", fmt.Errorf("%w: path escapes the session directory", ErrInvalidInput)
	}
	if info, err := os.Stat(real); err != nil || info.IsDir() {
		return "", fmt.Errorf("%w: not a file", ErrInvalidInput)
	}
	return real, nil
}

func (s *Server) handleUploads(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "Content-Type must be multipart/form-data")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4*MaxUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "agent.upload_too_large", "上传失败: "+err.Error())
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "没有收到文件（字段名 files）")
		return
	}
	uploadsDir := filepath.Join(s.engine.sessionDir(sessionID), "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		apiError(w, err)
		return
	}
	var out []AttachmentRef
	for _, header := range files {
		original := filepath.Base(strings.TrimSpace(header.Filename))
		if original == "" || original == "." || original == "/" {
			original = "upload.bin"
		}
		original = strings.ReplaceAll(original, string(os.PathSeparator), "_")
		stored := uniqueUploadName(uploadsDir, original)
		src, err := header.Open()
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.upload_failed", "无法读取上传文件: "+err.Error())
			return
		}
		dstPath := filepath.Join(uploadsDir, stored)
		dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if err != nil {
			src.Close()
			apiError(w, err)
			return
		}
		limited := io.LimitReader(src, MaxUploadBytes+1)
		written, copyErr := io.Copy(dst, limited)
		closeErr := dst.Close()
		src.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(dstPath)
			writeError(w, http.StatusInternalServerError, "agent.upload_failed", "写入上传文件失败")
			return
		}
		if written > MaxUploadBytes {
			_ = os.Remove(dstPath)
			writeError(w, http.StatusBadRequest, "agent.upload_too_large", fmt.Sprintf("%s 超过 64MiB 上限", original))
			return
		}
		data, _ := os.ReadFile(dstPath)
		sum := sha256.Sum256(data)
		sha := hex.EncodeToString(sum[:])
		_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "file.uploaded", stored, mustJSON(map[string]any{
			"name": stored, "original_name": original, "size": written, "sha256": sha,
		}))
		out = append(out, AttachmentRef{
			ID: stored, Name: original, OriginalName: original, Size: written,
			Path: dstPath, SHA256: sha,
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uploads": out})
}

func uniqueUploadName(dir, name string) string {
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		candidate := fmt.Sprintf("%s-%d%s", base, i, ext)
		if _, err := os.Stat(filepath.Join(dir, candidate)); err != nil {
			return candidate
		}
	}
	return newID("upload") + ext
}

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	sess, ok, err := s.engine.board.GetAgentSession(sessionID)
	if err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	type fileInfo struct {
		Path        string `json:"path"`
		Kind        string `json:"kind"`
		Size        int64  `json:"size"`
		ModifiedAt  int64  `json:"modified_at"`
		SessionID   string `json:"session_id,omitempty"`
		SessionRole string `json:"session_role,omitempty"`
	}
	var files []fileInfo
	sessions := []blackboard.AgentSession{sess}
	if r.URL.Query().Get("include_children") == "1" {
		if tree, terr := s.engine.board.ListAgentSessionSubtree(sessionID); terr == nil {
			sessions = tree
		}
	}
	for _, target := range sessions {
		base := s.engine.sessionDir(target.ID)
		_ = filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				switch d.Name() {
				case "transcript", "tmp", "home", ".research":
					if p != base {
						return filepath.SkipDir
					}
				}
				return nil
			}
			rel, err := filepath.Rel(base, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			kind := strings.SplitN(rel, "/", 2)[0]
			info, _ := d.Info()
			size := int64(0)
			mod := int64(0)
			if info != nil {
				size = info.Size()
				mod = info.ModTime().Unix()
			}
			item := fileInfo{Path: rel, Kind: kind, Size: size, ModifiedAt: mod}
			if target.ID != sessionID {
				item.SessionID = target.ID
				item.SessionRole = target.AgentKey
			}
			files = append(files, item)
			if len(files) >= 2000 {
				return filepath.SkipAll
			}
			return nil
		})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].SessionID != files[j].SessionID {
			return files[i].SessionID < files[j].SessionID
		}
		return files[i].Path < files[j].Path
	})
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleFileContent(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	path, err := s.engine.resolveSessionFile(sessionID, r.URL.Query().Get("path"))
	if err != nil {
		apiError(w, err)
		return
	}
	info, _ := os.Stat(path)
	limit := int64(128 * 1024)
	truncated := false
	var data []byte
	if info != nil && info.Size() > limit {
		truncated = true
		f, ferr := os.Open(path)
		if ferr != nil {
			apiError(w, ferr)
			return
		}
		data = make([]byte, limit)
		n, _ := io.ReadFull(f, data)
		data = data[:n]
		f.Close()
	} else {
		data, err = os.ReadFile(path)
		if err != nil {
			apiError(w, err)
			return
		}
	}
	binary := isBinaryBytes(data)
	content := ""
	if !binary {
		content = string(data)
	}
	rel, _ := filepath.Rel(s.engine.sessionDir(sessionID), path)
	writeJSON(w, http.StatusOK, map[string]any{
		"path": filepath.ToSlash(rel), "size": info.Size(), "truncated": truncated,
		"binary": binary, "content": content, "sha256": sha256HexBytes(data),
	})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	path, err := s.engine.resolveSessionFile(sessionID, r.URL.Query().Get("path"))
	if err != nil {
		apiError(w, err)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		apiError(w, err)
		return
	}
	defer f.Close()
	info, _ := f.Stat()
	name := filepath.Base(path)
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(name, "\"", "")+"\"")
	if info != nil {
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	}
	_, _ = io.Copy(w, f)
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	sess, ok, err := s.engine.board.GetAgentSession(sessionID)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	turns, _ := s.engine.board.ListAgentTurns(sessionID, 1000)
	usage := map[string]int{"input_tokens": 0, "output_tokens": 0, "cache_read_tokens": 0, "cache_write_tokens": 0}
	for _, t := range turns {
		var u map[string]any
		if json.Unmarshal([]byte(t.UsageJSON), &u) == nil {
			usage["input_tokens"] += intFromAny(u["input_tokens"])
			usage["output_tokens"] += intFromAny(u["output_tokens"])
			usage["cache_read_tokens"] += intFromAny(u["cache_read_tokens"])
			usage["cache_write_tokens"] += intFromAny(u["cache_write_tokens"])
		}
	}
	usage["total_tokens"] = usage["input_tokens"] + usage["output_tokens"]
	var latestRun map[string]any
	var durationMS int64
	if len(turns) > 0 {
		last := turns[len(turns)-1]
		if last.RunID != "" {
			if run, ok, _ := s.engine.board.GetAgentRun(last.RunID); ok {
				latestRun = runResponse(run)
				if run.EndedAt > 0 && run.StartedAt > 0 {
					durationMS = (run.EndedAt - run.StartedAt) * 1000
				} else if run.StartedAt > 0 {
					durationMS = (time.Now().Unix() - run.StartedAt) * 1000
				}
			}
		}
	}
	approvals, _ := s.engine.board.ListAgentApprovals(sessionID, 300)
	pending := 0
	for _, a := range approvals {
		if a.Status == "pending" {
			pending++
		}
	}
	toolRuns, _ := s.engine.board.ListAgentToolRuns(sessionID, 300)
	evidence, _ := s.engine.board.ListAgentEvidence(sessionID, 500)

	role := s.engine.roleFor(sess)
	rootID := sess.RootSessionID
	if rootID == "" {
		rootID = sess.ID
	}
	workflowInfo := map[string]any{}
	if wf := s.engine.workflowForRoot(rootID); wf != nil {
		wf.mu.Lock()
		active, total := wf.active, wf.total
		wf.mu.Unlock()
		workflowInfo["active_children"] = active
		workflowInfo["total_children"] = total
		workflowInfo["model_calls_used"] = int(wf.budget.Calls())
		workflowInfo["model_call_budget"] = int(wf.budget.Limit)
		workflowInfo["deadline_at"] = wf.deadline.Unix()
		workflowInfo["state"] = "running"
	} else if row, ok, _ := s.engine.board.GetAgentWorkflowRun(rootID); ok {
		workflowInfo["model_calls_used"] = row.ModelCalls
		workflowInfo["model_call_budget"] = row.BudgetLimit
		workflowInfo["deadline_at"] = row.DeadlineAt
		workflowInfo["state"] = row.State
	} else {
		workflowInfo["model_calls_used"] = 0
		workflowInfo["model_call_budget"] = s.engine.cfg.CallBudget
		workflowInfo["state"] = "idle"
	}
	workflowInfo["root_session_id"] = rootID
	children, _ := s.engine.ListChildren(sessionID)
	activeChildren := 0
	childPendingApprovals := 0
	for _, c := range children {
		if c.State == "running" {
			activeChildren++
		}
		childPendingApprovals += c.PendingApprovals
	}
	workflowInfo["direct_children"] = len(children)
	workflowInfo["active_direct_children"] = activeChildren
	workflowInfo["child_pending_approvals"] = childPendingApprovals

	var latestOutcome any = map[string]any{
		"state": "unverified", "verification_level": "inference", "summary": "", "criterion": "",
		"verification": "", "evidence": []any{}, "artifacts": []any{},
	}
	if o, ok, _ := s.engine.board.GetLatestAgentOutcome(sessionID); ok {
		latestOutcome = outcomeResponse(o)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session": sessionResponse(sess), "running": s.engine.isActive(sessionID),
		"latest_run": latestRun, "usage": usage, "duration_ms": durationMS,
		"tool_calls": len(toolRuns), "pending_approvals": pending, "evidence_count": len(evidence),
		"turns":     len(turns),
		"agent_key": role.Key, "role": map[string]any{
			"key": role.Key, "name": role.Name, "description": role.Description,
			"run_seconds": role.RunSeconds, "max_turns": role.MaxTurns,
		},
		"research":       s.engine.ResearchOverview(sessionID),
		"latest_outcome": latestOutcome,
		"workflow":       workflowInfo,
	})
}

func runResponse(run blackboard.AgentRun) map[string]any {
	var usage any = map[string]any{}
	_ = json.Unmarshal([]byte(run.UsageJSON), &usage)
	return map[string]any{
		"id": run.ID, "session_id": run.SessionID, "turn_id": run.TurnID, "status": run.Status,
		"terminal_reason": run.TerminalReason, "error": run.Error, "model": run.Model,
		"turns": run.Turns, "usage": usage, "started_at": run.StartedAt, "ended_at": run.EndedAt,
	}
}

func (s *Server) handleListEvidence(w http.ResponseWriter, r *http.Request) {
	evidence, err := s.engine.board.ListAgentEvidence(r.PathValue("id"), 500)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(evidence))
	for _, e := range evidence {
		out = append(out, map[string]any{
			"id": e.ID, "tool_run_id": e.ToolRunID, "kind": e.Kind, "summary": e.Summary,
			"sha256": e.SHA256, "artifact_id": e.ArtifactID, "created_at": e.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"evidence": out})
}

func (s *Server) handleListOutcomes(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	outcomes, err := s.engine.board.ListAgentOutcomes(sessionID)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(outcomes))
	for _, o := range outcomes {
		out = append(out, outcomeResponse(o))
	}
	var latest any
	if o, ok, _ := s.engine.board.GetLatestAgentOutcome(sessionID); ok {
		latest = outcomeResponse(o)
	}
	writeJSON(w, http.StatusOK, map[string]any{"outcomes": out, "latest": latest})
}

func (s *Server) handleListChildren(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	children, err := s.engine.ListChildren(sessionID)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"children": children})
}

func (s *Server) handleCancelChild(w http.ResponseWriter, r *http.Request) {
	parentID := r.PathValue("id")
	childID := r.PathValue("child_id")
	if _, ok, err := s.engine.board.GetAgentSession(parentID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	runID, active, err := s.engine.CancelChild(parentID, childID)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"child_session_id": childID, "run_id": runID, "stopping": active})
}

func (s *Server) handleGetResearch(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"research": s.engine.ResearchOverview(sessionID)})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	entries, err := s.engine.board.ListAgentAudit(r.PathValue("id"), 1000)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) handleAuditVerify(w http.ResponseWriter, r *http.Request) {
	ok, broken, err := s.engine.board.VerifyAgentAudit()
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": ok, "broken_seq": broken})
}

func (e *Engine) isActive(sessionID string) bool {
	e.mu.Lock()
	_, ok := e.active[sessionID]
	e.mu.Unlock()
	return ok
}

// ActiveRunID returns the run id currently executing for a session, if any.
func (e *Engine) ActiveRunID(sessionID string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ar, ok := e.active[sessionID]; ok {
		return ar.runID
	}
	return ""
}

var _ = context.Background
