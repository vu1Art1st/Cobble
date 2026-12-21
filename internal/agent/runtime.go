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
	"github.com/Autumn-27/norma/tool"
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

	sessionID       string
	role            string
	parentSessionID string
	rootSessionID   string
	depth           int
	leaseID         string

	ctx       context.Context
	deadline  time.Time
	workflow  *workflow
	research  *researchRun
	memory    *ResearchMemory
	chatOnly  bool
	finalText string

	mu         sync.Mutex
	stopStatus string
	stopDetail string
}

func (a *activeRun) setStop(status, detail string) {
	a.mu.Lock()
	a.stopStatus, a.stopDetail = status, detail
	a.mu.Unlock()
}

func (a *activeRun) stop() (string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stopStatus, a.stopDetail
}

func (a *activeRun) setFinal(text string) {
	if text == "" {
		return
	}
	a.mu.Lock()
	a.finalText = text
	a.mu.Unlock()
}

func (a *activeRun) final() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.finalText
}

// Engine owns the native Cobble agent runtime: sessions, turns, runs, events,
// approvals, research memory, delegation workflows and the governed
// ToolBroker. Core is the only writer.
type Engine struct {
	cfg     Config
	board   *blackboard.Blackboard
	broker  *ToolBroker
	secrets *secretstore.Store
	owner   string
	now     func() time.Time
	eco     *ecosystem

	mu        sync.Mutex
	active    map[string]*activeRun
	subs      map[string]map[chan struct{}]struct{}
	workflows map[string]*workflow

	modelMu     sync.Mutex
	limiters    map[string]*modelRateLimiter
	archiveMu   sync.Mutex
	lastArchive map[string]int64

	btwMu      sync.Mutex
	btwActive  map[string]int
	btwCancels map[string]context.CancelFunc
	btwWG      sync.WaitGroup
}

// NewEngine builds the runtime and recovers runs interrupted by a crash/restart.
func NewEngine(cfg Config, secrets *secretstore.Store) (*Engine, error) {
	if cfg.Board == nil {
		return nil, fmt.Errorf("agent: board is required")
	}
	if cfg.CallBudget <= 0 {
		cfg.CallBudget = 200
	}
	if cfg.ArchiveDir == "" && cfg.SessionsDir != "" {
		cfg.ArchiveDir = filepath.Join(filepath.Dir(strings.TrimSuffix(cfg.SessionsDir, string(os.PathSeparator))), "archives")
	}
	e := &Engine{
		cfg: cfg, board: cfg.Board, secrets: secrets,
		owner:       fmt.Sprintf("core-%d-%s", os.Getpid(), newID("o")),
		active:      map[string]*activeRun{},
		subs:        map[string]map[chan struct{}]struct{}{},
		workflows:   map[string]*workflow{},
		limiters:    map[string]*modelRateLimiter{},
		lastArchive: map[string]int64{},
		btwActive:   map[string]int{},
		btwCancels:  map[string]context.CancelFunc{},
		now:         time.Now,
	}
	if cfg.Now != nil {
		e.now = cfg.Now
	}
	e.broker = &ToolBroker{board: cfg.Board, cfg: cfg, emit: e.emitEvent, engine: e}
	e.eco = newEcosystem(e)
	if err := e.recoverStale(); err != nil {
		return nil, err
	}
	return e, nil
}

// Config exposes the resolved configuration (read-only use).
func (e *Engine) Config() Config { return e.cfg }

// Close stops the core egress/traffic proxy and kills PTY/browser/MCP helper
// processes owned by this engine.
func (e *Engine) Close() {
	// Cancel and wait for in-flight /btw side questions before closing the
	// ecosystem: they write side-question status/audit rows through the board.
	// Waiting here keeps shutdown deterministic (and prevents test TempDir
	// cleanup racing the final audit write).
	e.btwMu.Lock()
	for _, cancel := range e.btwCancels {
		cancel()
	}
	e.btwMu.Unlock()
	if e.eco != nil {
		e.eco.Close()
	}
	e.btwWG.Wait()
}

// Board exposes the blackboard for API read helpers.
func (e *Engine) Board() *blackboard.Blackboard { return e.board }

func (e *Engine) recoverStale() error {
	if err := e.board.ReleaseAllAgentLeases(); err != nil {
		return err
	}
	if err := e.board.MarkRunningAgentWorkflowsInterrupted(); err != nil {
		return err
	}
	if err := e.board.MarkRunningAgentDelegationsInterrupted(); err != nil {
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
		// Persist run.interrupted before the terminal run row becomes visible,
		// mirroring the run.finished ordering in runSession/failRun. A failure
		// to write the event is reported but never leaves the stale run row
		// running.
		eventErr := e.appendEventWithRetry(run.SessionID, run.ID, run.TurnID, "run.interrupted", map[string]any{
			"run_id": run.ID, "turn_id": run.TurnID, "status": "interrupted", "reason": "server_restart",
		})
		if eventErr != nil {
			fmt.Fprintf(os.Stderr, "cobble: agent run %s run.interrupted event not persisted: %v\n", run.ID, eventErr)
		}
		if turn, ok, _ := e.board.GetAgentTurn(run.TurnID); ok {
			turn.Status = "interrupted"
			turn.Error = run.Error
			_ = e.board.UpdateAgentTurn(turn)
		}
		_ = e.board.TouchAgentSession(run.SessionID, "idle")
		e.updateRunTerminal(run)
		if eventErr == nil {
			e.wakeSession(run.SessionID)
		}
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
	e.wakeSession(sessionID)
	return ev
}

// wakeSession notifies stream subscribers that at least one new event row was
// committed. It is split out of emitEvent so terminating runs can persist
// run.finished and commit the terminal run row before subscribers are woken.
func (e *Engine) wakeSession(sessionID string) {
	e.mu.Lock()
	for ch := range e.subs[sessionID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	e.mu.Unlock()
}

// runTerminalWriteAttempts bounds retries for terminal run bookkeeping. SQLite
// is opened with a single connection and a busy timeout; retrying transient
// errors keeps a finished run from being left in running or losing its
// terminal event.
const runTerminalWriteAttempts = 3

func retryRunWrite(op func() error) error {
	var err error
	for attempt := 0; attempt < runTerminalWriteAttempts; attempt++ {
		if err = op(); err == nil {
			return nil
		}
		if attempt+1 < runTerminalWriteAttempts {
			time.Sleep(time.Duration(attempt+1) * 10 * time.Millisecond)
		}
	}
	return err
}

// appendEventWithRetry persists an event row without waking subscribers.
func (e *Engine) appendEventWithRetry(sessionID, runID, turnID, typ string, payload any) error {
	ev := blackboard.AgentEvent{
		SessionID: sessionID, RunID: runID, TurnID: turnID, Type: typ, PayloadJSON: mustJSON(payload),
	}
	return retryRunWrite(func() error {
		_, err := e.board.AddAgentEvent(ev)
		return err
	})
}

// updateRunTerminal writes the terminal agent_runs row with bounded retries.
// Callers must persist the terminal event first so an observer that sees
// ended_at > 0 can already read run.finished/run.interrupted.
func (e *Engine) updateRunTerminal(run blackboard.AgentRun) {
	if err := retryRunWrite(func() error { return e.board.UpdateAgentRun(run) }); err != nil {
		fmt.Fprintf(os.Stderr, "cobble: agent run %s terminal state not persisted: %v\n", run.ID, err)
	}
}

// persistRunFinished writes the run.finished audit and event rows in that
// order without waking subscribers, and reports whether the event was
// persisted. Callers then update turn/session state and the terminal run row
// (updateRunTerminal), and finally call wakeSession so push consumers only see
// run.finished after the terminal state is visible. If the event write fails
// after retries the caller still terminalizes the run: a DB hiccup must not
// leave the run stuck in running. The audit/event write is retried, and a
// failure is reported on stderr instead of being silently dropped.
func (e *Engine) persistRunFinished(sessionID, runID, turnID string, eventPayload, auditPayload map[string]any) bool {
	auditJSON := mustJSON(auditPayload)
	if err := retryRunWrite(func() error {
		return e.board.AppendAgentAudit(sessionID, "runtime", "run.finished", runID, auditJSON)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "cobble: agent run %s run.finished audit not persisted: %v\n", runID, err)
	}
	if err := e.appendEventWithRetry(sessionID, runID, turnID, "run.finished", eventPayload); err != nil {
		fmt.Fprintf(os.Stderr, "cobble: agent run %s run.finished event not persisted: %v\n", runID, err)
		return false
	}
	return true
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
	row, ok, err := e.board.GetAgentModelProfile(profileID)
	if err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("%w: unknown model profile %q", ErrInvalidInput, profileID)
	}
	if !row.Enabled {
		return fmt.Errorf("%w: model profile %q is disabled", ErrInvalidInput, profileID)
	}
	return nil
}

func (e *Engine) roleFor(session blackboard.AgentSession) blackboard.AgentRole {
	key := session.AgentKey
	if key == "" {
		key = "triage"
	}
	role, ok, err := e.board.GetAgentRole(key)
	if err != nil || !ok {
		return blackboard.AgentRole{Key: key, Name: key, RunSeconds: 14400, MaxTurns: 200, Enabled: true}
	}
	return role
}

// EffectiveModelProfileID resolves session override > role default >
// global default (DB profile flagged is_default) > environment default.
func (e *Engine) EffectiveModelProfileID(sess blackboard.AgentSession, role blackboard.AgentRole) string {
	if p := strings.TrimSpace(sess.ModelProfileID); p != "" && p != "default" {
		return p
	}
	if p := strings.TrimSpace(role.DefaultModelProfileID); p != "" {
		return p
	}
	if rows, err := e.board.ListAgentModelProfiles(); err == nil {
		for _, row := range rows {
			if row.IsDefault && row.Enabled {
				return row.ID
			}
		}
	}
	return "default"
}

// CreateSession creates a core-owned session with the default triage role.
func (e *Engine) CreateSession(title, modelProfileID string) (blackboard.AgentSession, error) {
	return e.CreateSessionWithRole(title, modelProfileID, "")
}

// CreateSessionWithRole creates a root session bound to a role (immutable after
// creation) and its workspace tree.
func (e *Engine) CreateSessionWithRole(title, modelProfileID, roleKey string) (blackboard.AgentSession, error) {
	roleKey = strings.TrimSpace(roleKey)
	if roleKey == "" {
		roleKey = "triage"
	}
	role, ok, err := e.board.GetAgentRole(roleKey)
	if err != nil {
		return blackboard.AgentSession{}, err
	}
	if !ok || !role.Enabled {
		return blackboard.AgentSession{}, fmt.Errorf("%w: unknown or disabled agent role %q", ErrInvalidInput, roleKey)
	}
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
	s := blackboard.AgentSession{
		ID: id, Title: strings.TrimSpace(title), ModelProfileID: modelProfileID, Status: "idle",
		AgentKey: roleKey, ParentSessionID: "", RootSessionID: id, Depth: 0, CreatedAt: now, UpdatedAt: now,
	}
	if s.Title == "" {
		s.Title = "新对话"
	}
	if err := e.board.CreateAgentSession(s); err != nil {
		return blackboard.AgentSession{}, err
	}
	_ = e.board.AppendAgentAudit(id, "operator", "session.created", id, mustJSON(map[string]any{"model_profile_id": modelProfileID, "agent_key": roleKey}))
	e.emitEvent(id, "", "", "session.created", map[string]any{"session_id": id, "title": s.Title, "agent_key": roleKey})
	return s, nil
}

// UpdateSession renames a session and/or switches its model profile. The agent
// role is immutable after creation.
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

// DeleteSession removes the session, its delegated descendants and each
// working directory. Any active run in the subtree refuses the delete. Only
// the target subtree is touched; shared/global workspace roots are never deleted.
func (e *Engine) DeleteSession(id string) error {
	if _, ok, err := e.board.GetAgentSession(id); err != nil {
		return err
	} else if !ok {
		return ErrUnknownSession
	}
	subtree, err := e.board.ListAgentSessionSubtree(id)
	if err != nil {
		return err
	}
	e.mu.Lock()
	for _, sess := range subtree {
		if _, running := e.active[sess.ID]; running {
			e.mu.Unlock()
			return ErrSessionBusy
		}
	}
	e.mu.Unlock()
	for _, sess := range subtree {
		e.cancelSideQuestions(sess.ID)
	}
	// Deepest descendants first so parent rows/delegations never dangle.
	for i := 0; i < len(subtree); i++ {
		for j := i + 1; j < len(subtree); j++ {
			if subtree[j].Depth > subtree[i].Depth {
				subtree[i], subtree[j] = subtree[j], subtree[i]
			}
		}
	}
	for _, sess := range subtree {
		e.deleteSessionFiles(sess.ID)
		if err := e.board.DeleteAgentSession(sess.ID); err != nil {
			return err
		}
	}
	_ = e.board.AppendAgentAudit("", "operator", "session.deleted", id, mustJSON(map[string]any{
		"session_id": id, "deleted_sessions": len(subtree),
	}))
	return nil
}

// deleteSessionFiles removes only the per-session directory (within the
// configured sessions root) and any archives belonging to the session.
func (e *Engine) deleteSessionFiles(sessionID string) {
	dir := e.sessionDir(sessionID)
	if withinRoot(e.cfg.SessionsDir, dir) {
		_ = os.RemoveAll(dir)
	}
	if archives, err := e.board.ListAgentArchives(sessionID); err == nil {
		for _, archive := range archives {
			e.removeArchiveFile(archive)
		}
	}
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
	role := e.roleFor(sess)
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
	effectiveModel := e.EffectiveModelProfileID(sess, role)
	leaseTTL := time.Duration(role.RunSeconds) * time.Second
	if leaseTTL <= 0 {
		leaseTTL = 4 * time.Hour
	}
	if e.cfg.MaxDuration > 0 && e.cfg.MaxDuration+time.Minute < leaseTTL {
		leaseTTL = e.cfg.MaxDuration + time.Minute
	}
	leaseTTL += time.Minute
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
		AttachmentsJSON: attachmentsJSON, Status: "queued", RunID: runID, Model: effectiveModel,
	})
	if err != nil {
		_ = e.board.ReleaseAgentLease(lease.ID)
		return blackboard.AgentTurn{}, "", err
	}
	if !created {
		_ = e.board.ReleaseAgentLease(lease.ID)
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
	run := blackboard.AgentRun{ID: runID, SessionID: sessionID, TurnID: turnID, Status: "running", Model: effectiveModel, StartedAt: time.Now().Unix()}
	if err := e.board.CreateAgentRun(run); err != nil {
		_ = e.board.ReleaseAgentLease(lease.ID)
		return blackboard.AgentTurn{}, "", err
	}
	turn.Status = "running"
	turn.Model = effectiveModel
	_ = e.board.UpdateAgentTurn(turn)
	_ = e.board.AppendAgentAudit(sessionID, "operator", "message.submitted", turnID, mustJSON(map[string]any{
		"turn_id": turnID, "run_id": runID, "attachments": len(attachments), "chars": len(content), "agent_key": role.Key,
	}))

	prompt := buildPrompt(content, attachments)
	runCtx, cancel := context.WithCancel(context.Background())
	ar = &activeRun{
		runID: runID, turnID: turnID, cancel: cancel, done: make(chan struct{}),
		sessionID: sessionID, role: role.Key, parentSessionID: sess.ParentSessionID,
		rootSessionID: sess.RootSessionID, depth: sess.Depth, leaseID: lease.ID, ctx: runCtx,
	}
	e.mu.Lock()
	e.active[sessionID] = ar
	e.mu.Unlock()
	go func() {
		defer close(ar.done)
		e.runSession(runCtx, ar, sess, prompt, nil)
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

func runStatusFromTerminal(reason harness.TerminalReason) (status, terminalReason string) {
	switch reason {
	case harness.ReasonCompleted:
		return "completed", "completed"
	case harness.ReasonMaxTurns:
		return "max_turns", string(reason)
	case harness.ReasonAbortedStreaming, harness.ReasonAbortedTools:
		return "cancelled", string(reason)
	case harness.ReasonTimeout:
		return "timeout", string(reason)
	case harness.ReasonStopHookPrevented, harness.ReasonHookStopped:
		return "stopped", string(reason)
	default:
		return "failed", string(reason)
	}
}

func maxTurnsFor(role blackboard.AgentRole, cfg Config) int {
	mt := role.MaxTurns
	if mt <= 0 {
		mt = 200
	}
	if cfg.MaxTurns > 0 && (mt <= 0 || cfg.MaxTurns < mt) {
		mt = cfg.MaxTurns
	}
	return mt
}

// runSession executes one run (root or delegated child) through the norma loop,
// research completion gate, shared budget/deadline and ToolBroker tools.
func (e *Engine) runSession(ctx context.Context, ar *activeRun, sess blackboard.AgentSession, prompt string, inherited *workflow) {
	defer func() {
		if ar.leaseID != "" {
			_ = e.board.ReleaseAgentLease(ar.leaseID)
		}
		e.mu.Lock()
		if cur, ok := e.active[ar.sessionID]; ok && cur.runID == ar.runID {
			delete(e.active, ar.sessionID)
		}
		e.mu.Unlock()
		// Kill PTY/browser/MCP helper processes owned by this run. The traffic
		// proxy is a long-lived core service and stays up.
		if e.eco != nil {
			e.eco.cleanupSession(ar.sessionID)
		}
	}()
	start := time.Now()
	run, _, _ := e.board.GetAgentRun(ar.runID)
	role := e.roleFor(sess)
	if ar.role == "" {
		ar.role = role.Key
	}
	modelProfileID := e.EffectiveModelProfileID(sess, role)
	terminalReason := ""
	runErr := ""
	status := "failed"
	usageJSON := "{}"
	finalTurns := 0

	researchRoot := e.sessionDir(ar.sessionID)
	workspaceDir := filepath.Join(researchRoot, "workspace")
	uploadsDir := filepath.Join(researchRoot, "uploads")
	if err := e.ensureSessionDirs(ar.sessionID); err != nil {
		e.failRun(ar, sess, run, start, "storage_error", err.Error())
		return
	}
	deadline := e.now().Add(time.Duration(role.RunSeconds) * time.Second)
	if role.RunSeconds <= 0 {
		deadline = e.now().Add(4 * time.Hour)
	}
	if e.cfg.MaxDuration > 0 {
		capAt := e.now().Add(e.cfg.MaxDuration)
		if capAt.Before(deadline) {
			deadline = capAt
		}
	}
	var wf *workflow
	isRoot := sess.ParentSessionID == ""
	if inherited != nil {
		wf = inherited
		if !wf.deadline.IsZero() && wf.deadline.Before(deadline) {
			deadline = wf.deadline
		}
	} else {
		wfCtx, wfCancel := context.WithCancel(ctx)
		wf = newWorkflow(sess.ID, wfCtx, wfCancel, deadline, int64(e.cfg.CallBudget))
		wf.budget.OnCall = func(count int64) {
			_ = e.board.UpdateAgentWorkflowCalls(sess.ID, int(count), int(wf.budget.Limit))
		}
		e.mu.Lock()
		e.workflows[sess.ID] = wf
		e.mu.Unlock()
		_ = e.board.UpsertAgentWorkflowRun(blackboard.AgentWorkflowRun{
			RootSessionID: sess.ID, State: "running", ModelCalls: 0, BudgetLimit: e.cfg.CallBudget,
			DeadlineAt: deadline.Unix(), StartedAt: time.Now().Unix(),
		})
		ar.ctx = wf.ctx
	}
	ar.workflow = wf
	ar.deadline = deadline
	if inherited != nil {
		// Child context already carries the parent's cancellation/deadline.
		ar.ctx = ctx
	}

	// Research memory is mounted for every role; the completion gate (run.json)
	// only for triage/command/solver. If the memory cannot be read the session
	// degrades to a single text-only request (chat_only) instead of failing.
	memory, memErr := NewResearchMemory(researchRoot)
	if memErr != nil {
		ar.chatOnly = true
	} else {
		ar.memory = memory
		if requiresResearchGate(role.Key) {
			var startEvidence uint64
			if snap, err := memory.Snapshot(); err == nil {
				startEvidence = snap.NextID
			} else {
				ar.chatOnly = true
			}
			if !ar.chatOnly {
				if snap, err := memory.Snapshot(); err == nil && strings.TrimSpace(snap.Objective) == "" {
					// Best-effort initial objective; a failure is non-fatal because the
					// run can record its own objective later.
					objective := researchClip(RedactResearchText(prompt), 2800)
					_, _ = memory.Record(ctx, ResearchRecordInput{Objective: &objective})
				}
				ar.research = newResearchRun(memory, role.Key, prompt, startEvidence, deadline, e.now, func() string {
					return wf.completionCheck(ar.sessionID)
				})
				ar.research.mu.Lock()
				_ = ar.research.persist()
				ar.research.mu.Unlock()
				e.emitResearchState(ar, ar.research.snapshot())
			}
		}
	}
	if ar.chatOnly && isRoot {
		wf.budget.Limit = 1
	}

	e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "run.started", map[string]any{
		"run_id": ar.runID, "turn_id": ar.turnID, "model_profile_id": modelProfileID,
		"agent_key": role.Key, "max_turns": maxTurnsFor(role, e.cfg),
		"max_duration_ms": time.Until(deadline).Milliseconds(), "deadline_at": deadline.Unix(),
		"call_budget": wf.budget.Limit, "chat_only": ar.chatOnly,
	})

	provider, profile, err := e.ProviderPoolFor(ar.sessionID, ar.runID, ar.turnID, modelProfileID)
	if err != nil {
		e.failRun(ar, sess, run, start, "model_not_configured", err.Error())
		return
	}
	run.Model = profile.Model
	_ = e.board.UpdateAgentRun(run)
	if turn, ok, _ := e.board.GetAgentTurn(ar.turnID); ok {
		turn.Model = profile.Model
		_ = e.board.UpdateAgentTurn(turn)
	}
	trStore := transcript.NewStore(filepath.Join(researchRoot, "transcript"))
	mainPath := trStore.MainPath(ar.sessionID)
	beforeRecords, _ := trStore.Load(mainPath)
	beforeCount := len(beforeRecords)

	ancestors, _ := e.board.ListAgentSessionToRoot(ar.sessionID)
	ancestorDirs := make([]string, 0, len(ancestors))
	for _, a := range ancestors {
		ancestorDirs = append(ancestorDirs, e.sessionDir(a.ID))
	}
	rolePrompt := role.SystemPrompt
	promptVars := rolePromptVarsFor(sess, role.Key, workspaceDir, e.now())
	systemPrompt, promptErr := buildRoleSystemPromptWithVars(rolePrompt, role.Key, ar.sessionID, workspaceDir, uploadsDir, researchRoot, ancestorDirs, promptVars)
	if promptErr != nil {
		e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "prompt.template_error", map[string]any{
			"role": role.Key, "error": truncateText(RedactResearchText(promptErr.Error()), 300),
			"fallback": "default_role_prompt",
		})
		_ = e.board.AppendAgentAudit(ar.sessionID, "runtime", "prompt.template_fallback", role.Key, mustJSON(map[string]any{
			"role": role.Key, "error": truncateText(RedactResearchText(promptErr.Error()), 300),
		}))
	}
	if ar.chatOnly {
		systemPrompt += "\n注意：研究记忆目录当前不可读，本轮降级为仅文字回复（无工具），不要声称已恢复或保存研究检查点，也不要伪造研究状态。"
	}
	hooks := hook.NewRegistry()
	hooks.On(hook.UserPromptSubmit, func(context.Context, hook.Event) hook.Result {
		return hook.Result{AdditionalContext: "Cobble ToolBroker 已启用：所有工具调用都会被治理、审计并生成证据。"}
	})

	var tools []tool.CoreTool
	if !ar.chatOnly {
		tools = BuildTools(e.broker, ar.sessionID, ar.runID, ar.turnID, ar.leaseID, role.Key)
	}
	wrapped := &runProvider{Provider: provider, engine: e, ar: ar}
	remaining := deadline.Sub(e.now())
	if remaining <= 0 {
		remaining = time.Millisecond
	}
	opts := agentcore.Options{
		Provider:               wrapped,
		SystemPrompt:           []string{systemPrompt},
		DynamicBoundary:        1,
		Tools:                  tools,
		PermissionMode:         permission.ModeBypass, // ToolBroker is the single governance authority
		Hooks:                  hooks,
		MaxTurns:               maxTurnsFor(role, e.cfg),
		MaxDuration:            remaining,
		MaxTokens:              e.cfg.MaxTokens,
		MaxConcurrency:         4,
		WorkingDir:             workspaceDir,
		ToolOutputDir:          filepath.Join(researchRoot, "artifacts", "tool-output"),
		MaxToolOutputChars:     e.cfg.MaxOutputChars,
		Compaction:             &compaction.Config{ContextWindow: e.cfg.ContextTokens, MaxOutputTokens: e.cfg.MaxTokens, KeepRecent: 8},
		Transcript:             trStore,
		SessionID:              ar.sessionID,
		DisableBackgroundTasks: true,
		BashEnv:                e.broker.shellEnvFor(ar.sessionID, researchRoot),
	}
	if ar.chatOnly {
		opts.MaxTurns = 1
	}
	if requiresResearchGate(role.Key) && !ar.chatOnly {
		opts.Settlement = &harness.Settlement{
			Prompt:        "预算即将用尽：请停止调用新工具，用简短中文总结已完成的工作、关键证据与未完成事项。",
			MaxTurns:      2,
			DisabledTools: []string{"Shell", "Write", "Edit", "MultiEdit"},
		}
	}
	session := agentcore.NewSession(opts)
	defer session.Close()
	if _, statErr := os.Stat(mainPath); statErr == nil {
		if err := session.Resume(ar.sessionID); err != nil {
			e.failRun(ar, sess, run, start, "transcript_unreadable", "cannot resume transcript: "+err.Error())
			return
		}
	}
	hardCtx, hardCancel := context.WithTimeout(ctx, remaining+2*time.Minute)
	defer hardCancel()

	currentInput := prompt
	var textAcc strings.Builder
	var lastText string
	for {
		if err := ctx.Err(); err != nil {
			break
		}
		var terminal *harness.Terminal
		var iterErr error
		textAcc.Reset()
		for ev, err := range session.Prompt(hardCtx, currentInput) {
			if err != nil {
				iterErr = err
				break
			}
			switch ev.Kind {
			case harness.KindThinking:
				if ev.Text != "" {
					e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "assistant.thinking_delta", map[string]any{"text": ev.Text})
				}
			case harness.KindText:
				if ev.Text != "" {
					textAcc.WriteString(ev.Text)
					e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "assistant.text_delta", map[string]any{"text": ev.Text})
				}
			case harness.KindProgress:
				if ev.Text != "" {
					e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "tool.progress", map[string]any{"text": ev.Text})
				}
			case harness.KindUsage:
				if ev.Usage != nil {
					usageJSON = mustJSON(ev.Usage)
					e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "run.usage", map[string]any{"usage": ev.Usage})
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
		if s := textAcc.String(); s != "" {
			lastText = s
		}
		if terminal != nil {
			if terminal.Usage != (llm.Usage{}) || usageJSON == "{}" {
				usageJSON = mustJSON(terminal.Usage)
			}
			finalTurns = terminal.Turns
			if terminal.Err != nil {
				runErr = terminal.Err.Error()
			}
			status, terminalReason = runStatusFromTerminal(terminal.Reason)
			var modelErr error
			if terminal.Err != nil {
				modelErr = terminal.Err
			}
			if modelErr != nil {
				if stopStatus, stopDetail := ar.stop(); stopStatus != "" {
					status, terminalReason, runErr = stopStatus, stopStatus, stopDetail
				}
			}
		} else {
			status = "failed"
			if iterErr != nil {
				runErr = iterErr.Error()
			}
			if stopStatus, stopDetail := ar.stop(); stopStatus != "" {
				status, terminalReason, runErr = stopStatus, stopStatus, stopDetail
			} else if iterErr != nil {
				var inc *ResearchIncompleteError
				if errors.As(iterErr, &inc) {
					status, terminalReason, runErr = inc.Status, inc.Status, inc.Detail
				}
			}
		}
		if stopStatus, stopDetail := ar.stop(); stopStatus == "budget_exhausted" || stopStatus == "timeout" {
			status, terminalReason, runErr = stopStatus, stopStatus, stopDetail
			break
		}
		if ar.research != nil {
			st := ar.research.snapshot()
			if st.Status == "completed" || st.Status == "blocked" {
				status, terminalReason = st.Status, st.Status
				break
			}
			if status == "completed" {
				note, err := ar.research.continuation()
				if err != nil {
					var inc *ResearchIncompleteError
					if errors.As(err, &inc) {
						status, terminalReason, runErr = inc.Status, inc.Status, inc.Detail
					} else {
						status, terminalReason, runErr = "failed", "research_checkpoint_failed", err.Error()
					}
					break
				}
				if note != "" {
					st := ar.research.snapshot()
					e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "research.continuation", map[string]any{
						"continuation": st.Continuations, "idle_stops": st.IdleStops,
						"summary": "自然文本结束但研究状态仍为 active，宿主注入续研检查点。",
					})
					e.emitResearchState(ar, st)
					currentInput = note
					continue
				}
				break
			}
			break
		}
		break
	}
	if ar.chatOnly && runErr == "" {
		status, terminalReason = "chat_only", "chat_only"
	}
	if ctx.Err() == context.Canceled && status != "budget_exhausted" && status != "timeout" {
		if ar.stopStatusSafe() != "budget_exhausted" && ar.stopStatusSafe() != "timeout" {
			status = "cancelled"
			if terminalReason == "" {
				terminalReason = "cancelled_by_operator"
			}
		}
	}
	if hardCtx.Err() == context.DeadlineExceeded && status == "cancelled" {
		status, terminalReason = "timeout", "timeout"
	}
	ar.setFinal(lastText)

	// Finalize research state (stalled/budget/timeout/cancelled/interrupted).
	if ar.research != nil {
		st := ar.research.snapshot()
		if st.Status != "completed" && st.Status != "blocked" && st.Status != "stalled" {
			resStatus := status
			detail := runErr
			if detail == "" {
				detail = st.Summary
			}
			if detail == "" {
				detail = "研究未完成，状态：" + status
			}
			_ = ar.research.end(resStatus, detail)
		}
		e.emitResearchState(ar, ar.research.snapshot())
	}

	// Persist the new transcript messages for API/history reads.
	if after, err := trStore.Load(mainPath); err == nil {
		for i := beforeCount; i < len(after); i++ {
			rec := after[i]
			if rec.Type != "message" || rec.Message == nil {
				continue
			}
			if rec.Message.Role == llm.RoleUser && isPlainTextMessage(*rec.Message) {
				text := strings.TrimSpace(rec.Message.Text())
				if text == strings.TrimSpace(prompt) && i == beforeCount {
					continue
				}
				if strings.HasPrefix(text, "目标尚未通过完成检查") {
					continue
				}
			}
			blocks, _ := json.Marshal(rec.Message.Content)
			usage := "{}"
			if rec.Usage != nil {
				usage = mustJSON(rec.Usage)
			}
			_, _ = e.board.AddAgentMessage(blackboard.AgentMessage{
				SessionID: ar.sessionID, TurnID: ar.turnID, RunID: ar.runID, Role: string(rec.Message.Role),
				BlocksJSON: string(blocks), UsageJSON: usage,
			})
		}
	}

	// A root turn ending for any reason cancels and drains every descendant
	// before the root run is marked finished (no orphan runs).
	if isRoot && wf != nil {
		wf.cancel()
		wf.wg.Wait()
		wfState := "completed"
		switch status {
		case "completed", "blocked", "max_turns", "chat_only":
			wfState = "completed"
		case "cancelled":
			wfState = "cancelled"
		case "timeout":
			wfState = "timed_out"
		default:
			wfState = status
		}
		_ = e.board.FinishAgentWorkflowRun(sess.ID, wfState, int(wf.budget.Calls()))
		e.mu.Lock()
		if cur, ok := e.workflows[sess.ID]; ok && cur == wf {
			delete(e.workflows, sess.ID)
		}
		e.mu.Unlock()
	}

	e.detachActive(ar)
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
	turnStatus := "completed"
	if status != "completed" && status != "max_turns" && status != "blocked" && status != "chat_only" {
		turnStatus = "failed"
	}
	if status == "cancelled" {
		turnStatus = "cancelled"
	}
	sessionStatus := "idle"
	if status == "failed" {
		sessionStatus = "error"
	}
	// Terminal-visibility ordering (P1-3): commit the run.finished audit and
	// event rows first, then the terminal turn/session rows, and write the
	// terminal agent_runs row (status/ended_at) last. Any observer that sees
	// run.EndedAt > 0 therefore also sees run.finished and the terminal
	// turn/session state already persisted. Subscribers are woken only after
	// the run row is updated, so SSE/push consumers never receive
	// run.finished while the run still reads as running. An event poller can
	// still observe the event row in the tiny window before the run row is
	// updated; that is the trade-off for keeping blackboard's per-statement
	// APIs, and it is strictly smaller than the previous terminal-row-first
	// window. If event persistence fails after retries we still terminalize
	// the run below so a DB failure cannot leave it stuck in running.
	eventPersisted := e.persistRunFinished(ar.sessionID, ar.runID, ar.turnID, map[string]any{
		"run_id": ar.runID, "turn_id": ar.turnID, "status": status, "terminal_reason": terminalReason,
		"error": runErr, "turns": finalTurns, "usage": json.RawMessage(usageJSON),
		"duration_ms": time.Since(start).Milliseconds(), "model": profile.Model,
	}, map[string]any{
		"status": status, "terminal_reason": terminalReason, "turns": finalTurns, "usage": json.RawMessage(usageJSON), "error": runErr,
	})
	if turn, ok, _ := e.board.GetAgentTurn(ar.turnID); ok {
		turn.Status = turnStatus
		turn.Model = profile.Model
		turn.UsageJSON = usageJSON
		turn.Error = runErr
		if status != "completed" && status != "max_turns" && status != "blocked" && status != "chat_only" && turn.Error == "" {
			turn.Error = status
		}
		_ = e.board.UpdateAgentTurn(turn)
	}
	_ = e.board.TouchAgentSession(ar.sessionID, sessionStatus)
	e.updateRunTerminal(run)
	if eventPersisted {
		e.wakeSession(ar.sessionID)
	}
	if isRoot {
		e.maybeAutoArchive(ar.sessionID, status, terminalReason, start, e.now())
	}
}

// sessionReadRoots lists read-only ancestor/root session directories for a
// delegated child session (root sessions have none).
func (e *Engine) sessionReadRoots(sessionID string) []string {
	ancestors, err := e.board.ListAgentSessionToRoot(sessionID)
	if err != nil {
		return nil
	}
	roots := make([]string, 0, len(ancestors))
	for _, a := range ancestors {
		roots = append(roots, e.sessionDir(a.ID))
	}
	return roots
}

func (a *activeRun) stopStatusSafe() string {
	s, _ := a.stop()
	return s
}

func (e *Engine) emitResearchState(ar *activeRun, st CTFResearchState) {
	if ar == nil {
		return
	}
	e.emitEvent(ar.sessionID, ar.runID, ar.turnID, "research.state", map[string]any{
		"status": st.Status, "objective": st.Objective, "summary": st.Summary,
		"evidence_ids": st.EvidenceIDs, "blocker": st.Blocker, "resume_when": st.ResumeWhen,
		"continuations": st.Continuations, "requests": st.Requests, "idle_stops": st.IdleStops,
		"updated_at": st.UpdatedAt, "role": st.Role,
		"deadline": st.Deadline,
	})
}

func (e *Engine) failRun(ar *activeRun, sess blackboard.AgentSession, run blackboard.AgentRun, start time.Time, code, msg string) {
	now := time.Now().Unix()
	run.Status = "failed"
	run.TerminalReason = code
	run.Error = msg
	run.EndedAt = now
	if sess.ParentSessionID == "" && ar.workflow != nil {
		ar.workflow.cancel()
		ar.workflow.wg.Wait()
		_ = e.board.FinishAgentWorkflowRun(sess.ID, "failed", int(ar.workflow.budget.Calls()))
		e.mu.Lock()
		if cur, ok := e.workflows[sess.ID]; ok && cur == ar.workflow {
			delete(e.workflows, sess.ID)
		}
		e.mu.Unlock()
	}
	e.detachActive(ar)
	// Same terminal-visibility ordering as the normal runSession tail: the
	// run.finished event/audit are persisted before the terminal run row, and
	// subscribers are woken afterwards. A failed event write is retried and
	// reported but still terminalizes the run.
	eventPersisted := e.persistRunFinished(ar.sessionID, ar.runID, ar.turnID, map[string]any{
		"run_id": ar.runID, "turn_id": ar.turnID, "status": "failed", "terminal_reason": code,
		"error": msg, "duration_ms": time.Since(start).Milliseconds(),
	}, map[string]any{
		"status": "failed", "terminal_reason": code, "error": msg,
	})
	if turn, ok, _ := e.board.GetAgentTurn(ar.turnID); ok {
		turn.Status = "failed"
		turn.Error = msg
		_ = e.board.UpdateAgentTurn(turn)
	}
	_ = e.board.TouchAgentSession(ar.sessionID, "error")
	e.updateRunTerminal(run)
	if eventPersisted {
		e.wakeSession(ar.sessionID)
	}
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
	if sess, ok, _ := e.board.GetAgentSession(a.SessionID); ok && sess.ParentSessionID != "" {
		e.notifyParent(sess.ParentSessionID, "delegation.updated", map[string]any{
			"child_session_id": sess.ID, "agent_key": sess.AgentKey, "state": "running",
			"pending_approvals": 0, "approval_resolved": a.ID, "approval_status": status,
		})
	}
	return a, nil
}
