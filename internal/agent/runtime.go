package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/norma/agentcore"
	"github.com/Autumn-27/norma/compaction"
	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/hook"
	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/permission"
	"github.com/Autumn-27/norma/transcript"

	"cobble/internal/blackboard"
	"cobble/internal/secretstore"
)

var (
	ErrSessionBusy      = errors.New("agent: session is busy")
	ErrUnknownSession   = errors.New("agent: unknown session")
	ErrUnknownRun       = errors.New("agent: unknown run")
	ErrUnknownApproval  = errors.New("agent: unknown approval")
	ErrInvalidInput     = errors.New("agent: invalid input")
	ErrApprovalResolved = errors.New("agent: approval already resolved")
)

type activeRun struct {
	runID  string
	turnID string
	cancel context.CancelFunc
	done   chan struct{}
}

// Engine owns the native Cobble agent runtime: sessions, turns, runs, events,
// approvals and the governed ToolBroker. Core is the only writer.
type Engine struct {
	cfg     Config
	board   *blackboard.Blackboard
	broker  *ToolBroker
	secrets *secretstore.Store
	owner   string

	mu     sync.Mutex
	active map[string]*activeRun
	subs   map[string]map[chan struct{}]struct{}
}

// NewEngine builds the runtime and recovers runs interrupted by a crash/restart.
func NewEngine(cfg Config, secrets *secretstore.Store) (*Engine, error) {
	if cfg.Board == nil {
		return nil, fmt.Errorf("agent: board is required")
	}
	e := &Engine{
		cfg: cfg, board: cfg.Board, secrets: secrets,
		owner:  fmt.Sprintf("core-%d-%s", os.Getpid(), newID("o")),
		active: map[string]*activeRun{},
		subs:   map[string]map[chan struct{}]struct{}{},
	}
	e.broker = &ToolBroker{board: cfg.Board, cfg: cfg, emit: e.emitEvent}
	if err := e.recoverStale(); err != nil {
		return nil, err
	}
	return e, nil
}

// Config exposes the resolved configuration (read-only use).
func (e *Engine) Config() Config { return e.cfg }

// Board exposes the blackboard for API read helpers.
func (e *Engine) Board() *blackboard.Blackboard { return e.board }

func (e *Engine) recoverStale() error {
	if err := e.board.ReleaseAllAgentLeases(); err != nil {
		return err
	}
	runs, err := e.board.ListRunningAgentRuns()
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, run := range runs {
		run.Status = "interrupted"
		run.TerminalReason = "server_restart"
		run.Error = "core restarted before the run finished; send a new message to continue"
		run.EndedAt = now
		_ = e.board.UpdateAgentRun(run)
		if turn, ok, _ := e.board.GetAgentTurn(run.TurnID); ok {
			turn.Status = "interrupted"
			turn.Error = run.Error
			_ = e.board.UpdateAgentTurn(turn)
		}
		_ = e.board.TouchAgentSession(run.SessionID, "idle")
		e.emitEvent(run.SessionID, run.ID, run.TurnID, "run.interrupted", map[string]any{
			"run_id": run.ID, "turn_id": run.TurnID, "status": "interrupted", "reason": "server_restart",
		})
	}
	return nil
}

func (e *Engine) emitEvent(sessionID, runID, turnID, typ string, payload any) blackboard.AgentEvent {
	ev, err := e.board.AddAgentEvent(blackboard.AgentEvent{
		SessionID: sessionID, RunID: runID, TurnID: turnID, Type: typ, PayloadJSON: mustJSON(payload),
	})
	if err != nil {
		return blackboard.AgentEvent{}
	}
	e.mu.Lock()
	for ch := range e.subs[sessionID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	e.mu.Unlock()
	return ev
}

// Subscribe wakes the caller whenever a new event lands for the session.
func (e *Engine) Subscribe(sessionID string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	e.mu.Lock()
	if e.subs[sessionID] == nil {
		e.subs[sessionID] = map[chan struct{}]struct{}{}
	}
	e.subs[sessionID][ch] = struct{}{}
	e.mu.Unlock()
	return ch, func() {
		e.mu.Lock()
		delete(e.subs[sessionID], ch)
		if len(e.subs[sessionID]) == 0 {
			delete(e.subs, sessionID)
		}
		e.mu.Unlock()
	}
}

func (e *Engine) sessionDir(id string) string { return filepath.Join(e.cfg.SessionsDir, id) }

func (e *Engine) ensureSessionDirs(id string) error {
	base := e.sessionDir(id)
	for _, sub := range []string{"", "workspace", "uploads", "artifacts", "artifacts/tool-runs", "artifacts/http", "evidence", "transcript", "tmp", "home"} {
		if err := os.MkdirAll(filepath.Join(base, sub), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) validateModelProfile(profileID string) error {
	if profileID == "" || profileID == "default" {
		return nil
	}
	if profileID == "fake" {
		if !e.cfg.EnableFake {
			return fmt.Errorf("%w: fake provider is disabled", ErrInvalidInput)
		}
		return nil
	}
	if _, ok, err := e.board.GetAgentModelProfile(profileID); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("%w: unknown model profile %q", ErrInvalidInput, profileID)
	}
	return nil
}

// CreateSession creates a core-owned session and its workspace tree.
func (e *Engine) CreateSession(title, modelProfileID string) (blackboard.AgentSession, error) {
	if modelProfileID == "" {
		modelProfileID = "default"
	}
	if err := e.validateModelProfile(modelProfileID); err != nil {
		return blackboard.AgentSession{}, err
	}
	id := newID("s")
	if err := e.ensureSessionDirs(id); err != nil {
		return blackboard.AgentSession{}, err
	}
	now := time.Now().Unix()
	s := blackboard.AgentSession{ID: id, Title: strings.TrimSpace(title), ModelProfileID: modelProfileID, Status: "idle", CreatedAt: now, UpdatedAt: now}
	if s.Title == "" {
		s.Title = "新对话"
	}
	if err := e.board.CreateAgentSession(s); err != nil {
		return blackboard.AgentSession{}, err
	}
	_ = e.board.AppendAgentAudit(id, "operator", "session.created", id, mustJSON(map[string]any{"model_profile_id": modelProfileID}))
	e.emitEvent(id, "", "", "session.created", map[string]any{"session_id": id, "title": s.Title})
	return s, nil
}

// UpdateSession renames a session and/or switches its model profile.
func (e *Engine) UpdateSession(id string, title *string, modelProfileID string) (blackboard.AgentSession, error) {
	s, ok, err := e.board.GetAgentSession(id)
	if err != nil {
		return s, err
	}
	if !ok {
		return s, ErrUnknownSession
	}
	if title != nil {
		trimmed := strings.TrimSpace(*title)
		if trimmed == "" {
			return s, fmt.Errorf("%w: title must not be empty", ErrInvalidInput)
		}
		if len([]rune(trimmed)) > 120 {
			trimmed = string([]rune(trimmed)[:120])
		}
		s.Title = trimmed
	}
	if modelProfileID != "" {
		if err := e.validateModelProfile(modelProfileID); err != nil {
			return s, err
		}
		s.ModelProfileID = modelProfileID
	}
	if err := e.board.UpdateAgentSession(s); err != nil {
		return s, err
	}
	_ = e.board.AppendAgentAudit(id, "operator", "session.updated", id, mustJSON(map[string]any{"title": s.Title, "model_profile_id": s.ModelProfileID}))
	e.emitEvent(id, "", "", "session.updated", map[string]any{"session_id": id, "title": s.Title, "model_profile_id": s.ModelProfileID})
	return s, nil
}

// DeleteSession removes the session rows and its working directory.
func (e *Engine) DeleteSession(id string) error {
	if _, ok, err := e.board.GetAgentSession(id); err != nil {
		return err
	} else if !ok {
		return ErrUnknownSession
	}
	e.mu.Lock()
	_, running := e.active[id]
	e.mu.Unlock()
	if running {
		return ErrSessionBusy
	}
	dir := e.sessionDir(id)
	if withinRoot(e.cfg.SessionsDir, dir) {
		_ = os.RemoveAll(dir)
	}
	return e.board.DeleteAgentSession(id)
}

// AttachmentRef identifies one uploaded file attached to a user message.
type AttachmentRef struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	OriginalName string `json:"original_name,omitempty"`
	Size         int64  `json:"size"`
	Path         string `json:"path"`
	SHA256       string `json:"sha256,omitempty"`
}

// SendMessageInput is the body accepted by POST /sessions/{id}/messages.
type SendMessageInput struct {
	Content        string          `json:"content"`
	IdempotencyKey string          `json:"idempotency_key"`
	Attachments    []AttachmentRef `json:"attachments"`
	Interrupt      bool            `json:"interrupt"`
	ModelProfileID string          `json:"model_profile_id"`
}

func (e *Engine) resolveAttachments(sessionID string, refs []AttachmentRef) ([]AttachmentRef, error) {
	out := make([]AttachmentRef, 0, len(refs))
	uploads := filepath.Join(e.sessionDir(sessionID), "uploads")
	for _, ref := range refs {
		name := strings.TrimSpace(ref.ID)
		if name == "" {
			name = strings.TrimSpace(ref.Name)
		}
		name = filepath.Base(name)
		if name == "." || name == "/" || name == "" || strings.Contains(name, "..") {
			return nil, fmt.Errorf("%w: invalid attachment name", ErrInvalidInput)
		}
		path := filepath.Join(uploads, name)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return nil, fmt.Errorf("%w: attachment %q was not uploaded to this session", ErrInvalidInput, name)
		}
		showName := strings.TrimSpace(ref.OriginalName)
		if showName == "" {
			showName = strings.TrimSpace(ref.Name)
		}
		if showName == "" {
			showName = name
		}
		out = append(out, AttachmentRef{ID: name, Name: showName, OriginalName: showName, Size: info.Size(), Path: path})
	}
	return out, nil
}

func (e *Engine) cancelActive(sessionID string) (string, bool) {
	e.mu.Lock()
	ar, ok := e.active[sessionID]
	e.mu.Unlock()
	if !ok {
		return "", false
	}
	ar.cancel()
	return ar.runID, true
}

// StopSession cancels the active run for a session (asynchronous; the run
// goroutine records the final cancelled status/event).
func (e *Engine) StopSession(sessionID string) (string, bool, error) {
	if _, ok, err := e.board.GetAgentSession(sessionID); err != nil {
		return "", false, err
	} else if !ok {
		return "", false, ErrUnknownSession
	}
	runID, active := e.cancelActive(sessionID)
	if !active {
		return "", false, nil
	}
	_ = e.board.AppendAgentAudit(sessionID, "operator", "run.stop_requested", runID, mustJSON(map[string]any{}))
	return runID, true, nil
}

// StopRun cancels one run by id.
func (e *Engine) StopRun(runID string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for sid, ar := range e.active {
		if ar.runID == runID {
			ar.cancel()
			_ = e.board.AppendAgentAudit(sid, "operator", "run.stop_requested", runID, mustJSON(map[string]any{}))
			return sid, true
		}
	}
	return "", false
}

// SendMessage persists the user message and starts one agent run.
func (e *Engine) SendMessage(sessionID string, in SendMessageInput) (blackboard.AgentTurn, string, error) {
	sess, ok, err := e.board.GetAgentSession(sessionID)
	if err != nil {
		return blackboard.AgentTurn{}, "", err
	}
	if !ok {
		return blackboard.AgentTurn{}, "", ErrUnknownSession
	}
	content := strings.TrimSpace(in.Content)
	if len(in.Attachments) > 0 && content == "" {
		content = "请分析以下附件。"
	}
	if content == "" {
		return blackboard.AgentTurn{}, "", fmt.Errorf("%w: message content is empty", ErrInvalidInput)
	}
	if len(content) > 100000 {
		return blackboard.AgentTurn{}, "", fmt.Errorf("%w: message is too long", ErrInvalidInput)
	}
	attachments, err := e.resolveAttachments(sessionID, in.Attachments)
	if err != nil {
		return blackboard.AgentTurn{}, "", err
	}
	if in.ModelProfileID != "" {
		if err := e.validateModelProfile(in.ModelProfileID); err != nil {
			return blackboard.AgentTurn{}, "", err
		}
	}
	// Busy handling: optionally interrupt-and-send (wait for the old run to release).
	e.mu.Lock()
	ar, active := e.active[sessionID]
	e.mu.Unlock()
	if active {
		if !in.Interrupt {
			return blackboard.AgentTurn{}, "", ErrSessionBusy
		}
		ar.cancel()
		select {
		case <-ar.done:
		case <-time.After(8 * time.Second):
			return blackboard.AgentTurn{}, "", ErrSessionBusy
		}
	}
	if in.ModelProfileID != "" && sess.ModelProfileID != in.ModelProfileID {
		sess.ModelProfileID = in.ModelProfileID
		if err := e.board.UpdateAgentSession(sess); err != nil {
			return blackboard.AgentTurn{}, "", err
		}
	}
	leaseTTL := e.cfg.MaxDuration + time.Minute
	lease, acquired, err := e.board.AcquireAgentLease(sessionID, e.owner, leaseTTL)
	if err != nil {
		return blackboard.AgentTurn{}, "", err
	}
	if !acquired {
		return blackboard.AgentTurn{}, "", ErrSessionBusy
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey == "" {
		idemKey = newID("idem")
	}
	turnID := newID("t")
	runID := newID("r")
	attachmentsJSON := mustJSON(attachments)
	turn, created, err := e.board.CreateAgentTurn(blackboard.AgentTurn{
		ID: turnID, SessionID: sessionID, IdempotencyKey: idemKey, UserInput: content,
		AttachmentsJSON: attachmentsJSON, Status: "queued", RunID: runID, Model: sess.ModelProfileID,
	})
	if err != nil {
		_ = e.board.ReleaseAgentLease(lease.ID)
		return blackboard.AgentTurn{}, "", err
	}
	if !created {
		_ = e.board.ReleaseAgentLease(lease.ID)
		// Idempotent replay: return the original turn/run without executing again.
		if turn.RunID != "" {
			runID = turn.RunID
		}
		return turn, runID, nil
	}
	_ = e.ensureSessionDirs(sessionID)
	if sess.Title == "" || sess.Title == "新对话" {
		title := firstLineTitle(content)
		sess.Title = title
		_ = e.board.UpdateAgentSession(sess)
	}
	// Persist the user message (original text, without the attachment appendix)
	// for display, and emit the user message event with attachment metadata.
	blocks, _ := json.Marshal([]llm.ContentBlock{llm.TextBlock(content)})
	msgID, _ := e.board.AddAgentMessage(blackboard.AgentMessage{
		SessionID: sessionID, TurnID: turnID, RunID: runID, Role: string(llm.RoleUser),
		BlocksJSON: string(blocks), UsageJSON: "{}",
	})
	e.emitEvent(sessionID, runID, turnID, "message.user", map[string]any{
		"message_id": msgID, "turn_id": turnID, "run_id": runID, "text": content,
		"attachments": attachments, "created_at": time.Now().Unix(),
	})
	_ = e.board.TouchAgentSession(sessionID, "running")
	run := blackboard.AgentRun{ID: runID, SessionID: sessionID, TurnID: turnID, Status: "running", Model: sess.ModelProfileID, StartedAt: time.Now().Unix()}
	if err := e.board.CreateAgentRun(run); err != nil {
		_ = e.board.ReleaseAgentLease(lease.ID)
		return blackboard.AgentTurn{}, "", err
	}
	turn.Status = "running"
	turn.Model = sess.ModelProfileID
	_ = e.board.UpdateAgentTurn(turn)
	_ = e.board.AppendAgentAudit(sessionID, "operator", "message.submitted", turnID, mustJSON(map[string]any{
		"turn_id": turnID, "run_id": runID, "attachments": len(attachments), "chars": len(content),
	}))

	prompt := buildPrompt(content, attachments)
	runCtx, cancel := context.WithCancel(context.Background())
	ar = &activeRun{runID: runID, turnID: turnID, cancel: cancel, done: make(chan struct{})}
	e.mu.Lock()
	e.active[sessionID] = ar
	e.mu.Unlock()
	go func() {
		defer close(ar.done)
		e.executeRun(runCtx, sessionID, turnID, runID, lease.ID, sess.ModelProfileID, prompt)
	}()
	return turn, runID, nil
}

func firstLineTitle(content string) string {
	line := strings.TrimSpace(strings.Split(strings.TrimSpace(content), "\n")[0])
	runes := []rune(line)
	if len(runes) > 40 {
		runes = runes[:40]
	}
	if len(runes) == 0 {
		return "新对话"
	}
	return string(runes)
}

func buildPrompt(content string, attachments []AttachmentRef) string {
	if len(attachments) == 0 {
		return content
	}
	var sb strings.Builder
	sb.WriteString(content)
	sb.WriteString("\n\n[用户上传的附件]\n")
	for _, a := range attachments {
		fmt.Fprintf(&sb, "- %s (%d bytes) -> %s\n", a.Name, a.Size, a.Path)
	}
	return sb.String()
}

func ctfSystemPrompt(sessionID, workspace, uploads string) string {
	return fmt.Sprintf(`你是 Cobble 的原生 CTF 研究 Agent（阶段 1 · 单 Agent 垂直切片）。
你通过受治理的工具完成多步 CTF 分析；所有工具调用都会经过 Cobble ToolBroker（策略、审批、租约、幂等、审计、证据）。

会话 ID: %s
可写工作区: %s
用户上传目录: %s
（文件工具的路径相对会话目录，写操作只能落在 workspace/ 内；上传目录只读。）

工具说明：
- Read / LS / Glob / Grep：只读检查会话文件，受路径限制与符号链接防护。
- Write / Edit / MultiEdit：在 workspace/ 内创建或修改文件。
- Shell：在工作区执行命令，需要操作员审批，受超时、CPU/内存上限与净化环境约束。
- WebFetch：观测式 HTTP 获取，受 SSRF/内网/元数据防护；返回状态、最终 URL、重定向、字节、SHA256、截断与原始产物路径。

工作要求：
1. 先理解题目与附件，再规划步骤；复杂问题分多步验证。
2. 结论必须基于工具真实输出；不要编造命令输出、文件内容或 flag。
3. 用中文给出清晰结论、关键证据（tool_run_id / evidence_id）与下一步建议。
4. 若工具被拒绝或审批失败，说明原因并换用合规方案。`, sessionID, workspace, uploads)
}

func (e *Engine) executeRun(ctx context.Context, sessionID, turnID, runID, leaseID, modelProfileID, prompt string) {
	defer func() {
		_ = e.board.ReleaseAgentLease(leaseID)
		e.mu.Lock()
		if ar, ok := e.active[sessionID]; ok && ar.runID == runID {
			delete(e.active, sessionID)
		}
		e.mu.Unlock()
	}()
	start := time.Now()
	run, _, _ := e.board.GetAgentRun(runID)
	terminalReason := ""
	runErr := ""
	status := "failed"
	usageJSON := "{}"
	var finalTurns int
	e.emitEvent(sessionID, runID, turnID, "run.started", map[string]any{
		"run_id": runID, "turn_id": turnID, "model_profile_id": modelProfileID,
		"max_turns": e.cfg.MaxTurns, "max_duration_ms": e.cfg.MaxDuration.Milliseconds(),
	})
	failRun := func(code, msg string) {
		now := time.Now().Unix()
		run.Status = "failed"
		run.TerminalReason = code
		run.Error = msg
		run.EndedAt = now
		_ = e.board.UpdateAgentRun(run)
		if turn, ok, _ := e.board.GetAgentTurn(turnID); ok {
			turn.Status = "failed"
			turn.Error = msg
			_ = e.board.UpdateAgentTurn(turn)
		}
		_ = e.board.TouchAgentSession(sessionID, "idle")
		e.emitEvent(sessionID, runID, turnID, "run.finished", map[string]any{
			"run_id": runID, "turn_id": turnID, "status": "failed", "terminal_reason": code,
			"error": msg, "duration_ms": time.Since(start).Milliseconds(),
		})
		_ = e.board.AppendAgentAudit(sessionID, "runtime", "run.finished", runID, mustJSON(map[string]any{
			"status": "failed", "terminal_reason": code, "error": msg,
		}))
	}
	provider, profile, err := e.ProviderFor(modelProfileID)
	if err != nil {
		failRun("model_not_configured", err.Error())
		return
	}
	run.Model = profile.Model
	_ = e.board.UpdateAgentRun(run)
	if turn, ok, _ := e.board.GetAgentTurn(turnID); ok {
		turn.Model = profile.Model
		_ = e.board.UpdateAgentTurn(turn)
	}
	sessionDir := e.sessionDir(sessionID)
	workspaceDir := filepath.Join(sessionDir, "workspace")
	uploadsDir := filepath.Join(sessionDir, "uploads")
	if err := e.ensureSessionDirs(sessionID); err != nil {
		failRun("storage_error", err.Error())
		return
	}
	trStore := transcript.NewStore(filepath.Join(sessionDir, "transcript"))
	mainPath := trStore.MainPath(sessionID)
	beforeRecords, _ := trStore.Load(mainPath)
	beforeCount := len(beforeRecords)

	hooks := hook.NewRegistry()
	hooks.On(hook.UserPromptSubmit, func(context.Context, hook.Event) hook.Result {
		return hook.Result{AdditionalContext: "Cobble ToolBroker 已启用：所有工具调用都会被治理、审计并生成证据。"}
	})
	_ = hooks

	tools := BuildTools(e.broker, sessionID, runID, turnID, leaseID)
	opts := agentcore.Options{
		Provider:               provider,
		SystemPrompt:           []string{ctfSystemPrompt(sessionID, workspaceDir, uploadsDir)},
		Tools:                  tools,
		PermissionMode:         permission.ModeBypass, // ToolBroker is the single governance authority
		Hooks:                  hooks,
		MaxTurns:               e.cfg.MaxTurns,
		MaxDuration:            e.cfg.MaxDuration,
		Settlement: &harness.Settlement{
			Prompt:        "预算即将用尽：请停止调用新工具，用简短中文总结已完成的工作、关键证据与未完成事项。",
			MaxTurns:      2,
			DisabledTools: []string{"Shell", "Write", "Edit", "MultiEdit"},
		},
		MaxTokens:              e.cfg.MaxTokens,
		MaxConcurrency:         4,
		WorkingDir:             workspaceDir,
		ToolOutputDir:          filepath.Join(sessionDir, "artifacts", "tool-output"),
		MaxToolOutputChars:     e.cfg.MaxOutputChars,
		Compaction:             &compaction.Config{ContextWindow: e.cfg.ContextTokens, MaxOutputTokens: e.cfg.MaxTokens, KeepRecent: 8},
		Transcript:             trStore,
		SessionID:              sessionID,
		DisableBackgroundTasks: true,
		BashEnv:                shellEnv(e.cfg, sessionDir),
	}
	sess := agentcore.NewSession(opts)
	defer sess.Close()
	if _, statErr := os.Stat(mainPath); statErr == nil {
		if err := sess.Resume(sessionID); err != nil {
			failRun("transcript_unreadable", "cannot resume transcript: "+err.Error())
			return
		}
	}
	hardCtx, hardCancel := context.WithTimeout(ctx, e.cfg.MaxDuration+2*time.Minute)
	defer hardCancel()

	var terminal *harness.Terminal
	var iterErr error
	var textAcc strings.Builder
	for ev, err := range sess.Prompt(hardCtx, prompt) {
		if err != nil {
			iterErr = err
			break
		}
		switch ev.Kind {
		case harness.KindThinking:
			if ev.Text != "" {
				e.emitEvent(sessionID, runID, turnID, "assistant.thinking_delta", map[string]any{"text": ev.Text})
			}
		case harness.KindText:
			if ev.Text != "" {
				textAcc.WriteString(ev.Text)
				e.emitEvent(sessionID, runID, turnID, "assistant.text_delta", map[string]any{"text": ev.Text})
			}
		case harness.KindProgress:
			if ev.Text != "" {
				e.emitEvent(sessionID, runID, turnID, "tool.progress", map[string]any{"text": ev.Text})
			}
		case harness.KindUsage:
			if ev.Usage != nil {
				usageJSON = mustJSON(ev.Usage)
				e.emitEvent(sessionID, runID, turnID, "run.usage", map[string]any{"usage": ev.Usage})
			}
		case harness.KindResult:
			if ev.Terminal != nil {
				terminal = ev.Terminal
				if ev.Terminal.Usage != (llm.Usage{}) {
					usageJSON = mustJSON(ev.Terminal.Usage)
				}
				finalTurns = ev.Terminal.Turns
			}
		}
	}
	if terminal != nil {
		terminalReason = string(terminal.Reason)
		finalTurns = terminal.Turns
		if terminal.Usage != (llm.Usage{}) || usageJSON == "{}" {
			usageJSON = mustJSON(terminal.Usage)
		}
		if terminal.Err != nil {
			runErr = terminal.Err.Error()
		}
		switch terminal.Reason {
		case harness.ReasonCompleted:
			status = "completed"
		case harness.ReasonMaxTurns:
			status = "max_turns"
		case harness.ReasonAbortedStreaming, harness.ReasonAbortedTools:
			status = "cancelled"
		case harness.ReasonTimeout:
			status = "timeout"
		case harness.ReasonStopHookPrevented, harness.ReasonHookStopped:
			status = "stopped"
		default:
			status = "failed"
		}
	} else {
		status = "failed"
		if iterErr != nil {
			runErr = iterErr.Error()
		}
	}
	if ctx.Err() == context.Canceled {
		status = "cancelled"
		if terminalReason == "" {
			terminalReason = "cancelled_by_operator"
		}
	} else if hardCtx.Err() == context.DeadlineExceeded && status == "cancelled" {
		status = "timeout"
		if terminalReason == "" {
			terminalReason = string(harness.ReasonTimeout)
		}
	}
	if runErr != "" && status == "failed" {
		// keep error text
	}
	// Persist the new transcript messages for API/history reads. The first new
	// record is the user prompt we already inserted as agent_messages.
	if after, err := trStore.Load(mainPath); err == nil {
		for i := beforeCount; i < len(after); i++ {
			rec := after[i]
			if rec.Type != "message" || rec.Message == nil {
				continue
			}
			if i == beforeCount && rec.Message.Role == llm.RoleUser && isPlainTextMessage(*rec.Message) {
				continue
			}
			blocks, _ := json.Marshal(rec.Message.Content)
			usage := "{}"
			if rec.Usage != nil {
				usage = mustJSON(rec.Usage)
			}
			_, _ = e.board.AddAgentMessage(blackboard.AgentMessage{
				SessionID: sessionID, TurnID: turnID, RunID: runID, Role: string(rec.Message.Role),
				BlocksJSON: string(blocks), UsageJSON: usage,
			})
		}
	}
	now := time.Now().Unix()
	run.Status = status
	run.TerminalReason = terminalReason
	run.Error = runErr
	run.Turns = finalTurns
	run.UsageJSON = usageJSON
	run.EndedAt = now
	if run.Model == "" {
		run.Model = profile.Model
	}
	_ = e.board.UpdateAgentRun(run)
	turnStatus := "completed"
	if status != "completed" && status != "max_turns" {
		turnStatus = "failed"
	}
	if status == "cancelled" {
		turnStatus = "cancelled"
	}
	if turn, ok, _ := e.board.GetAgentTurn(turnID); ok {
		turn.Status = turnStatus
		turn.Model = profile.Model
		turn.UsageJSON = usageJSON
		turn.Error = runErr
		if status != "completed" && status != "max_turns" && turn.Error == "" {
			turn.Error = status
		}
		_ = e.board.UpdateAgentTurn(turn)
	}
	sessionStatus := "idle"
	if status == "failed" {
		sessionStatus = "error"
	}
	_ = e.board.TouchAgentSession(sessionID, sessionStatus)
	_ = e.board.AppendAgentAudit(sessionID, "runtime", "run.finished", runID, mustJSON(map[string]any{
		"status": status, "terminal_reason": terminalReason, "turns": finalTurns, "usage": json.RawMessage(usageJSON), "error": runErr,
	}))
	e.emitEvent(sessionID, runID, turnID, "run.finished", map[string]any{
		"run_id": runID, "turn_id": turnID, "status": status, "terminal_reason": terminalReason,
		"error": runErr, "turns": finalTurns, "usage": json.RawMessage(usageJSON),
		"duration_ms": time.Since(start).Milliseconds(), "model": profile.Model,
	})
}

func isPlainTextMessage(m llm.Message) bool {
	for _, b := range m.Content {
		if b.Type != llm.BlockText {
			return false
		}
	}
	return true
}

// DecideApproval resolves a pending approval and wakes any waiting broker call.
func (e *Engine) DecideApproval(approvalID, decision, actor, note string) (blackboard.AgentApproval, error) {
	a, ok, err := e.board.GetAgentApproval(approvalID)
	if err != nil {
		return a, err
	}
	if !ok {
		return a, ErrUnknownApproval
	}
	if a.Status != "pending" {
		return a, ErrApprovalResolved
	}
	status := ""
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "approve", "approved", "allow":
		status = "approved"
	case "reject", "rejected", "deny":
		status = "rejected"
	default:
		return a, fmt.Errorf("%w: decision must be approve or reject", ErrInvalidInput)
	}
	if actor == "" {
		actor = "operator"
	}
	changed, err := e.board.DecideAgentApproval(approvalID, status, actor, strings.TrimSpace(note))
	if err != nil {
		return a, err
	}
	if !changed {
		return a, ErrApprovalResolved
	}
	a.Status = status
	a.DecidedBy = actor
	a.DecisionNote = strings.TrimSpace(note)
	a.DecidedAt = time.Now().Unix()
	e.emitEvent(a.SessionID, a.RunID, "", "approval.resolved", map[string]any{
		"approval_id": a.ID, "tool_run_id": a.ToolRunID, "tool_name": a.ToolName,
		"status": status, "decided_by": actor, "decision_note": a.DecisionNote,
	})
	_ = e.board.AppendAgentAudit(a.SessionID, actor, "approval."+status, a.ID, mustJSON(map[string]any{
		"approval_id": a.ID, "tool_name": a.ToolName, "input_sha256": a.InputSHA256, "decision_note": a.DecisionNote,
	}))
	return a, nil
}
