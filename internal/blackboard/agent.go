package blackboard

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Agent runtime schema (v17). All agent/session/turn/run/tool/approval/evidence
// facts are written by Cobble core only; the BFF proxies these rows and keeps
// no second copy (ADR-0034).

const agentSchema = `
CREATE TABLE IF NOT EXISTS agent_sessions (
    id               TEXT PRIMARY KEY,
    title            TEXT NOT NULL DEFAULT '',
    model_profile_id TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'idle',
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS agent_turns (
    id              TEXT PRIMARY KEY,
    session_id      TEXT NOT NULL,
    seq             INTEGER NOT NULL DEFAULT 0,
    idempotency_key TEXT NOT NULL DEFAULT '',
    user_input      TEXT NOT NULL DEFAULT '',
    attachments_json TEXT NOT NULL DEFAULT '[]',
    status          TEXT NOT NULL DEFAULT 'queued',
    run_id          TEXT NOT NULL DEFAULT '',
    model           TEXT NOT NULL DEFAULT '',
    usage_json      TEXT NOT NULL DEFAULT '{}',
    error           TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE(session_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_agent_turns_session ON agent_turns(session_id, seq);
CREATE TABLE IF NOT EXISTS agent_runs (
    id              TEXT PRIMARY KEY,
    session_id      TEXT NOT NULL,
    turn_id         TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'running',
    terminal_reason TEXT NOT NULL DEFAULT '',
    error           TEXT NOT NULL DEFAULT '',
    model           TEXT NOT NULL DEFAULT '',
    turns           INTEGER NOT NULL DEFAULT 0,
    usage_json      TEXT NOT NULL DEFAULT '{}',
    started_at      INTEGER NOT NULL,
    ended_at        INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_runs_session ON agent_runs(session_id, started_at);
CREATE TABLE IF NOT EXISTS agent_messages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id   TEXT NOT NULL,
    turn_id      TEXT NOT NULL DEFAULT '',
    run_id       TEXT NOT NULL DEFAULT '',
    role         TEXT NOT NULL,
    blocks_json  TEXT NOT NULL DEFAULT '[]',
    usage_json   TEXT NOT NULL DEFAULT '{}',
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_messages_session ON agent_messages(session_id, id);
CREATE TABLE IF NOT EXISTS agent_events (
    seq          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id   TEXT NOT NULL,
    run_id       TEXT NOT NULL DEFAULT '',
    turn_id      TEXT NOT NULL DEFAULT '',
    type         TEXT NOT NULL,
    payload_json TEXT NOT NULL DEFAULT '{}',
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_events_session ON agent_events(session_id, seq);
CREATE TABLE IF NOT EXISTS agent_tool_runs (
    id              TEXT PRIMARY KEY,
    session_id      TEXT NOT NULL,
    run_id          TEXT NOT NULL DEFAULT '',
    turn_id         TEXT NOT NULL DEFAULT '',
    tool_use_id     TEXT NOT NULL DEFAULT '',
    tool_name       TEXT NOT NULL,
    input_json      TEXT NOT NULL DEFAULT '{}',
    output          TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'pending',
    policy          TEXT NOT NULL DEFAULT '',
    approval_id     TEXT NOT NULL DEFAULT '',
    lease_id        TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL DEFAULT '',
    artifact_id     TEXT NOT NULL DEFAULT '',
    evidence_id     TEXT NOT NULL DEFAULT '',
    exit_code       INTEGER NOT NULL DEFAULT 0,
    duration_ms     INTEGER NOT NULL DEFAULT 0,
    bytes_out       INTEGER NOT NULL DEFAULT 0,
    sha256          TEXT NOT NULL DEFAULT '',
    error           TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE(session_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS idx_agent_tool_runs_session ON agent_tool_runs(session_id, created_at);
CREATE TABLE IF NOT EXISTS agent_evidence (
    id           TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL,
    tool_run_id  TEXT NOT NULL DEFAULT '',
    kind         TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL DEFAULT '',
    sha256       TEXT NOT NULL DEFAULT '',
    artifact_id  TEXT NOT NULL DEFAULT '',
    content      TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_evidence_session ON agent_evidence(session_id, created_at);
CREATE TABLE IF NOT EXISTS agent_approvals (
    id            TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL,
    run_id        TEXT NOT NULL DEFAULT '',
    tool_run_id   TEXT NOT NULL DEFAULT '',
    tool_name     TEXT NOT NULL,
    input_json    TEXT NOT NULL DEFAULT '{}',
    input_sha256  TEXT NOT NULL DEFAULT '',
    summary       TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'pending',
    decided_by    TEXT NOT NULL DEFAULT '',
    decision_note TEXT NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL,
    decided_at    INTEGER NOT NULL DEFAULT 0,
    expires_at    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_approvals_session ON agent_approvals(session_id, created_at);
CREATE TABLE IF NOT EXISTS agent_leases (
    id          TEXT PRIMARY KEY,
    session_id  TEXT NOT NULL,
    owner       TEXT NOT NULL,
    acquired_at INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL,
    released_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_leases_session ON agent_leases(session_id, released_at);
CREATE TABLE IF NOT EXISTS agent_outcomes (
    id            TEXT PRIMARY KEY,
    session_id    TEXT NOT NULL,
    run_id        TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT '',
    confidence    TEXT NOT NULL DEFAULT '',
    summary       TEXT NOT NULL DEFAULT '',
    evidence_json TEXT NOT NULL DEFAULT '[]',
    created_at    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_outcomes_session ON agent_outcomes(session_id, created_at);
CREATE TABLE IF NOT EXISTS agent_audit (
    seq          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id   TEXT NOT NULL DEFAULT '',
    actor        TEXT NOT NULL DEFAULT '',
    action       TEXT NOT NULL,
    subject      TEXT NOT NULL DEFAULT '',
    payload_json TEXT NOT NULL DEFAULT '{}',
    prev_hash    TEXT NOT NULL DEFAULT '',
    hash         TEXT NOT NULL,
    created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_audit_session ON agent_audit(session_id, seq);
CREATE TABLE IF NOT EXISTS agent_model_profiles (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    format      TEXT NOT NULL DEFAULT 'openai',
    base_url    TEXT NOT NULL DEFAULT '',
    model       TEXT NOT NULL DEFAULT '',
    secret_name TEXT NOT NULL DEFAULT '',
    is_default  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);
`

func (b *Blackboard) migrateV17() error {
	if _, err := b.db.Exec(agentSchema); err != nil {
		return fmt.Errorf("migrate v17 agent runtime: %w", err)
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, currentSchemaVersion); err != nil {
		return err
	}
	return nil
}

// ---- agent row types ----

type AgentSession struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	ModelProfileID  string `json:"model_profile_id"`
	Status          string `json:"status"`
	AgentKey        string `json:"agent_key"`
	ParentSessionID string `json:"parent_session_id"`
	RootSessionID   string `json:"root_session_id"`
	Depth           int    `json:"depth"`
	PinnedAt        int64  `json:"pinned_at"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

type AgentTurn struct {
	ID              string `json:"id"`
	SessionID       string `json:"session_id"`
	Seq             int    `json:"seq"`
	IdempotencyKey  string `json:"idempotency_key"`
	UserInput       string `json:"user_input"`
	AttachmentsJSON string `json:"attachments_json"`
	Status          string `json:"status"`
	RunID           string `json:"run_id"`
	Model           string `json:"model"`
	UsageJSON       string `json:"usage_json"`
	Error           string `json:"error"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

type AgentRun struct {
	ID             string `json:"id"`
	SessionID      string `json:"session_id"`
	TurnID         string `json:"turn_id"`
	Status         string `json:"status"`
	TerminalReason string `json:"terminal_reason"`
	Error          string `json:"error"`
	Model          string `json:"model"`
	Turns          int    `json:"turns"`
	UsageJSON      string `json:"usage_json"`
	StartedAt      int64  `json:"started_at"`
	EndedAt        int64  `json:"ended_at"`
}

type AgentMessage struct {
	ID         int64  `json:"id"`
	SessionID  string `json:"session_id"`
	TurnID     string `json:"turn_id"`
	RunID      string `json:"run_id"`
	Role       string `json:"role"`
	BlocksJSON string `json:"blocks_json"`
	UsageJSON  string `json:"usage_json"`
	CreatedAt  int64  `json:"created_at"`
}

type AgentEvent struct {
	Seq         int64  `json:"seq"`
	SessionID   string `json:"session_id"`
	RunID       string `json:"run_id"`
	TurnID      string `json:"turn_id"`
	Type        string `json:"type"`
	PayloadJSON string `json:"payload_json"`
	CreatedAt   int64  `json:"created_at"`
}

type AgentToolRun struct {
	ID             string `json:"id"`
	SessionID      string `json:"session_id"`
	RunID          string `json:"run_id"`
	TurnID         string `json:"turn_id"`
	ToolUseID      string `json:"tool_use_id"`
	ToolName       string `json:"tool_name"`
	InputJSON      string `json:"input_json"`
	Output         string `json:"output"`
	Status         string `json:"status"`
	Policy         string `json:"policy"`
	ApprovalID     string `json:"approval_id"`
	LeaseID        string `json:"lease_id"`
	IdempotencyKey string `json:"idempotency_key"`
	ArtifactID     string `json:"artifact_id"`
	EvidenceID     string `json:"evidence_id"`
	ExitCode       int    `json:"exit_code"`
	DurationMS     int64  `json:"duration_ms"`
	BytesOut       int64  `json:"bytes_out"`
	SHA256         string `json:"sha256"`
	Error          string `json:"error"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

type AgentEvidence struct {
	ID         string `json:"id"`
	SessionID  string `json:"session_id"`
	ToolRunID  string `json:"tool_run_id"`
	Kind       string `json:"kind"`
	Summary    string `json:"summary"`
	SHA256     string `json:"sha256"`
	ArtifactID string `json:"artifact_id"`
	Content    string `json:"content"`
	CreatedAt  int64  `json:"created_at"`
}

type AgentApproval struct {
	ID           string `json:"id"`
	SessionID    string `json:"session_id"`
	RunID        string `json:"run_id"`
	ToolRunID    string `json:"tool_run_id"`
	ToolName     string `json:"tool_name"`
	InputJSON    string `json:"input_json"`
	InputSHA256  string `json:"input_sha256"`
	Summary      string `json:"summary"`
	Status       string `json:"status"`
	DecidedBy    string `json:"decided_by"`
	DecisionNote string `json:"decision_note"`
	CreatedAt    int64  `json:"created_at"`
	DecidedAt    int64  `json:"decided_at"`
	ExpiresAt    int64  `json:"expires_at"`
	Risk         string `json:"risk"`
	Rule         string `json:"rule"`
	DetailJSON   string `json:"detail_json"`
}

type AgentLease struct {
	ID         string `json:"id"`
	SessionID  string `json:"session_id"`
	Owner      string `json:"owner"`
	AcquiredAt int64  `json:"acquired_at"`
	ExpiresAt  int64  `json:"expires_at"`
	ReleasedAt int64  `json:"released_at"`
}

type AgentOutcome struct {
	ID                     string `json:"id"`
	SessionID              string `json:"session_id"`
	RunID                  string `json:"run_id"`
	TurnID                 string `json:"turn_id"`
	Status                 string `json:"status"`
	Confidence             string `json:"confidence"`
	State                  string `json:"state"`
	VerificationLevel      string `json:"verification_level"`
	Summary                string `json:"summary"`
	Criterion              string `json:"criterion"`
	Verification           string `json:"verification"`
	EvidenceJSON           string `json:"evidence_json"`
	ArtifactsJSON          string `json:"artifacts_json"`
	ExperimentID           string `json:"experiment_id"`
	BaselineEvidenceJSON   string `json:"baseline_evidence_json"`
	ResultEvidenceJSON     string `json:"result_evidence_json"`
	AcceptanceEvidenceJSON string `json:"acceptance_evidence_json"`
	CreatedAt              int64  `json:"created_at"`
	UpdatedAt              int64  `json:"updated_at"`
}

type AgentAuditEntry struct {
	Seq         int64  `json:"seq"`
	SessionID   string `json:"session_id"`
	Actor       string `json:"actor"`
	Action      string `json:"action"`
	Subject     string `json:"subject"`
	PayloadJSON string `json:"payload_json"`
	PrevHash    string `json:"prev_hash"`
	Hash        string `json:"hash"`
	CreatedAt   int64  `json:"created_at"`
}

type AgentModelProfile struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Format           string `json:"format"`
	BaseURL          string `json:"base_url"`
	Model            string `json:"model"`
	SecretName       string `json:"secret_name"`
	IsDefault        bool   `json:"is_default"`
	ContextWindow    int    `json:"context_window"`
	MaxTokens        int    `json:"max_tokens"`
	ReasoningEffort  string `json:"reasoning_effort"`
	ThinkingType     string `json:"thinking_type"`
	RequestTimeoutMS int    `json:"request_timeout_ms"`
	MaxRetries       int    `json:"max_retries"`
	RetryIntervalMS  int    `json:"retry_interval_ms"`
	Proxy            string `json:"proxy"`
	Priority         int    `json:"priority"`
	PoolEnabled      bool   `json:"pool_enabled"`
	Enabled          bool   `json:"enabled"`
	RateLimitPerSec  int    `json:"rate_limit_per_sec"`
	RateLimitPerMin  int    `json:"rate_limit_per_min"`
	SessionHeaderKey string `json:"session_header_key"`
	CacheEnabled     bool   `json:"cache_enabled"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
}

// ---- sessions ----

func (b *Blackboard) CreateAgentSession(s AgentSession) error {
	now := time.Now().Unix()
	if s.CreatedAt == 0 {
		s.CreatedAt = now
	}
	if s.UpdatedAt == 0 {
		s.UpdatedAt = s.CreatedAt
	}
	if s.Status == "" {
		s.Status = "idle"
	}
	if s.AgentKey == "" {
		s.AgentKey = "triage"
	}
	if s.RootSessionID == "" {
		s.RootSessionID = s.ID
	}
	_, err := b.db.Exec(`INSERT INTO agent_sessions(id, title, model_profile_id, status, agent_key, parent_session_id, root_session_id, depth, pinned_at, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, s.Title, s.ModelProfileID, s.Status, s.AgentKey, s.ParentSessionID, s.RootSessionID, s.Depth, s.PinnedAt, s.CreatedAt, s.UpdatedAt)
	return err
}

func (b *Blackboard) GetAgentSession(id string) (AgentSession, bool, error) {
	var s AgentSession
	err := b.db.QueryRow(`SELECT id, title, model_profile_id, status, agent_key, parent_session_id, root_session_id, depth, pinned_at, created_at, updated_at FROM agent_sessions WHERE id=?`, id).
		Scan(&s.ID, &s.Title, &s.ModelProfileID, &s.Status, &s.AgentKey, &s.ParentSessionID, &s.RootSessionID, &s.Depth, &s.PinnedAt, &s.CreatedAt, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentSession{}, false, nil
	}
	if err != nil {
		return AgentSession{}, false, err
	}
	return s, true, nil
}

func (b *Blackboard) ListAgentSessions(limit int) ([]AgentSession, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := b.db.Query(`SELECT id, title, model_profile_id, status, agent_key, parent_session_id, root_session_id, depth, pinned_at, created_at, updated_at FROM agent_sessions ORDER BY (CASE WHEN pinned_at>0 THEN 0 ELSE 1 END), pinned_at DESC, updated_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentSession
	for rows.Next() {
		var s AgentSession
		if err := rows.Scan(&s.ID, &s.Title, &s.ModelProfileID, &s.Status, &s.AgentKey, &s.ParentSessionID, &s.RootSessionID, &s.Depth, &s.PinnedAt, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (b *Blackboard) UpdateAgentSession(s AgentSession) error {
	s.UpdatedAt = time.Now().Unix()
	_, err := b.db.Exec(`UPDATE agent_sessions SET title=?, model_profile_id=?, status=?, updated_at=? WHERE id=?`,
		s.Title, s.ModelProfileID, s.Status, s.UpdatedAt, s.ID)
	return err
}

func (b *Blackboard) TouchAgentSession(id, status string) error {
	now := time.Now().Unix()
	if status != "" {
		_, err := b.db.Exec(`UPDATE agent_sessions SET status=?, updated_at=? WHERE id=?`, status, now, id)
		return err
	}
	_, err := b.db.Exec(`UPDATE agent_sessions SET updated_at=? WHERE id=?`, now, id)
	return err
}

func (b *Blackboard) DeleteAgentSession(id string) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tables := []string{"agent_messages", "agent_events", "agent_tool_runs", "agent_evidence", "agent_approvals", "agent_leases", "agent_outcomes", "agent_runs", "agent_turns", "agent_side_questions", "agent_archives", "agent_model_usage", "agent_model_records", "agent_audit", "agent_sessions"}
	for _, table := range tables {
		col := "session_id"
		if table == "agent_sessions" {
			col = "id"
		}
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE "+col+"=?", id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM agent_delegations WHERE child_session_id=? OR parent_session_id=?`, id, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM agent_workflow_runs WHERE root_session_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- turns ----

func (b *Blackboard) CreateAgentTurn(t AgentTurn) (AgentTurn, bool, error) {
	if t.IdempotencyKey != "" {
		existing, ok, err := b.getAgentTurnByIdempotency(t.SessionID, t.IdempotencyKey)
		if err != nil {
			return AgentTurn{}, false, err
		}
		if ok {
			return existing, false, nil
		}
	}
	now := time.Now().Unix()
	if t.CreatedAt == 0 {
		t.CreatedAt = now
	}
	if t.UpdatedAt == 0 {
		t.UpdatedAt = t.CreatedAt
	}
	if t.Status == "" {
		t.Status = "queued"
	}
	if t.UsageJSON == "" {
		t.UsageJSON = "{}"
	}
	if t.Seq == 0 {
		_ = b.db.QueryRow(`SELECT COALESCE(MAX(seq),0)+1 FROM agent_turns WHERE session_id=?`, t.SessionID).Scan(&t.Seq)
	}
	_, err := b.db.Exec(`INSERT INTO agent_turns(id, session_id, seq, idempotency_key, user_input, attachments_json, status, run_id, model, usage_json, error, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.SessionID, t.Seq, t.IdempotencyKey, t.UserInput, t.AttachmentsJSON, t.Status, t.RunID, t.Model, t.UsageJSON, t.Error, t.CreatedAt, t.UpdatedAt)
	if err != nil {
		return AgentTurn{}, false, err
	}
	return t, true, nil
}

func (b *Blackboard) getAgentTurnByIdempotency(sessionID, key string) (AgentTurn, bool, error) {
	var t AgentTurn
	err := b.db.QueryRow(`SELECT id, session_id, seq, idempotency_key, user_input, attachments_json, status, run_id, model, usage_json, error, created_at, updated_at
		FROM agent_turns WHERE session_id=? AND idempotency_key=?`, sessionID, key).
		Scan(&t.ID, &t.SessionID, &t.Seq, &t.IdempotencyKey, &t.UserInput, &t.AttachmentsJSON, &t.Status, &t.RunID, &t.Model, &t.UsageJSON, &t.Error, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentTurn{}, false, nil
	}
	if err != nil {
		return AgentTurn{}, false, err
	}
	return t, true, nil
}

func (b *Blackboard) GetAgentTurn(id string) (AgentTurn, bool, error) {
	var t AgentTurn
	err := b.db.QueryRow(`SELECT id, session_id, seq, idempotency_key, user_input, attachments_json, status, run_id, model, usage_json, error, created_at, updated_at
		FROM agent_turns WHERE id=?`, id).
		Scan(&t.ID, &t.SessionID, &t.Seq, &t.IdempotencyKey, &t.UserInput, &t.AttachmentsJSON, &t.Status, &t.RunID, &t.Model, &t.UsageJSON, &t.Error, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentTurn{}, false, nil
	}
	if err != nil {
		return AgentTurn{}, false, err
	}
	return t, true, nil
}

func (b *Blackboard) UpdateAgentTurn(t AgentTurn) error {
	t.UpdatedAt = time.Now().Unix()
	_, err := b.db.Exec(`UPDATE agent_turns SET status=?, run_id=?, model=?, usage_json=?, error=?, updated_at=? WHERE id=?`,
		t.Status, t.RunID, t.Model, t.UsageJSON, t.Error, t.UpdatedAt, t.ID)
	return err
}

func (b *Blackboard) ListAgentTurns(sessionID string, limit int) ([]AgentTurn, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := b.db.Query(`SELECT id, session_id, seq, idempotency_key, user_input, attachments_json, status, run_id, model, usage_json, error, created_at, updated_at
		FROM agent_turns WHERE session_id=? ORDER BY seq ASC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentTurn
	for rows.Next() {
		var t AgentTurn
		if err := rows.Scan(&t.ID, &t.SessionID, &t.Seq, &t.IdempotencyKey, &t.UserInput, &t.AttachmentsJSON, &t.Status, &t.RunID, &t.Model, &t.UsageJSON, &t.Error, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- runs ----

func (b *Blackboard) CreateAgentRun(r AgentRun) error {
	if r.StartedAt == 0 {
		r.StartedAt = time.Now().Unix()
	}
	if r.Status == "" {
		r.Status = "running"
	}
	if r.UsageJSON == "" {
		r.UsageJSON = "{}"
	}
	_, err := b.db.Exec(`INSERT INTO agent_runs(id, session_id, turn_id, status, terminal_reason, error, model, turns, usage_json, started_at, ended_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.SessionID, r.TurnID, r.Status, r.TerminalReason, r.Error, r.Model, r.Turns, r.UsageJSON, r.StartedAt, r.EndedAt)
	return err
}

func (b *Blackboard) UpdateAgentRun(r AgentRun) error {
	_, err := b.db.Exec(`UPDATE agent_runs SET status=?, terminal_reason=?, error=?, model=?, turns=?, usage_json=?, ended_at=? WHERE id=?`,
		r.Status, r.TerminalReason, r.Error, r.Model, r.Turns, r.UsageJSON, r.EndedAt, r.ID)
	return err
}

func (b *Blackboard) GetAgentRun(id string) (AgentRun, bool, error) {
	var r AgentRun
	err := b.db.QueryRow(`SELECT id, session_id, turn_id, status, terminal_reason, error, model, turns, usage_json, started_at, ended_at FROM agent_runs WHERE id=?`, id).
		Scan(&r.ID, &r.SessionID, &r.TurnID, &r.Status, &r.TerminalReason, &r.Error, &r.Model, &r.Turns, &r.UsageJSON, &r.StartedAt, &r.EndedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentRun{}, false, nil
	}
	if err != nil {
		return AgentRun{}, false, err
	}
	return r, true, nil
}

// GetLatestAgentRun returns the newest run row for a session.
func (b *Blackboard) GetLatestAgentRun(sessionID string) (AgentRun, bool, error) {
	var r AgentRun
	err := b.db.QueryRow(`SELECT id, session_id, turn_id, status, terminal_reason, error, model, turns, usage_json, started_at, ended_at FROM agent_runs WHERE session_id=? ORDER BY started_at DESC, rowid DESC LIMIT 1`, sessionID).
		Scan(&r.ID, &r.SessionID, &r.TurnID, &r.Status, &r.TerminalReason, &r.Error, &r.Model, &r.Turns, &r.UsageJSON, &r.StartedAt, &r.EndedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentRun{}, false, nil
	}
	if err != nil {
		return AgentRun{}, false, err
	}
	return r, true, nil
}

func (b *Blackboard) ListRunningAgentRuns() ([]AgentRun, error) {
	rows, err := b.db.Query(`SELECT id, session_id, turn_id, status, terminal_reason, error, model, turns, usage_json, started_at, ended_at
		FROM agent_runs WHERE status IN ('running','queued') ORDER BY started_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentRun
	for rows.Next() {
		var r AgentRun
		if err := rows.Scan(&r.ID, &r.SessionID, &r.TurnID, &r.Status, &r.TerminalReason, &r.Error, &r.Model, &r.Turns, &r.UsageJSON, &r.StartedAt, &r.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- messages ----

func (b *Blackboard) AddAgentMessage(m AgentMessage) (int64, error) {
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	if m.BlocksJSON == "" {
		m.BlocksJSON = "[]"
	}
	if m.UsageJSON == "" {
		m.UsageJSON = "{}"
	}
	res, err := b.db.Exec(`INSERT INTO agent_messages(session_id, turn_id, run_id, role, blocks_json, usage_json, created_at) VALUES(?,?,?,?,?,?,?)`,
		m.SessionID, m.TurnID, m.RunID, m.Role, m.BlocksJSON, m.UsageJSON, m.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (b *Blackboard) ListAgentMessages(sessionID string, afterID int64, limit int) ([]AgentMessage, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := b.db.Query(`SELECT id, session_id, turn_id, run_id, role, blocks_json, usage_json, created_at
		FROM agent_messages WHERE session_id=? AND id>? ORDER BY id ASC LIMIT ?`, sessionID, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentMessage
	for rows.Next() {
		var m AgentMessage
		if err := rows.Scan(&m.ID, &m.SessionID, &m.TurnID, &m.RunID, &m.Role, &m.BlocksJSON, &m.UsageJSON, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---- events ----

func (b *Blackboard) AddAgentEvent(e AgentEvent) (AgentEvent, error) {
	if e.CreatedAt == 0 {
		e.CreatedAt = time.Now().Unix()
	}
	if e.PayloadJSON == "" {
		e.PayloadJSON = "{}"
	}
	res, err := b.db.Exec(`INSERT INTO agent_events(session_id, run_id, turn_id, type, payload_json, created_at) VALUES(?,?,?,?,?,?)`,
		e.SessionID, e.RunID, e.TurnID, e.Type, e.PayloadJSON, e.CreatedAt)
	if err != nil {
		return AgentEvent{}, err
	}
	e.Seq, _ = res.LastInsertId()
	return e, nil
}

func (b *Blackboard) ListAgentEvents(sessionID string, afterSeq int64, limit int) ([]AgentEvent, error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	rows, err := b.db.Query(`SELECT seq, session_id, run_id, turn_id, type, payload_json, created_at
		FROM agent_events WHERE session_id=? AND seq>? ORDER BY seq ASC LIMIT ?`, sessionID, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentEvent
	for rows.Next() {
		var e AgentEvent
		if err := rows.Scan(&e.Seq, &e.SessionID, &e.RunID, &e.TurnID, &e.Type, &e.PayloadJSON, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---- tool runs ----

func (b *Blackboard) CreateAgentToolRun(t AgentToolRun) error {
	now := time.Now().Unix()
	if t.CreatedAt == 0 {
		t.CreatedAt = now
	}
	if t.UpdatedAt == 0 {
		t.UpdatedAt = t.CreatedAt
	}
	if t.Status == "" {
		t.Status = "pending"
	}
	if t.InputJSON == "" {
		t.InputJSON = "{}"
	}
	_, err := b.db.Exec(`INSERT INTO agent_tool_runs(id, session_id, run_id, turn_id, tool_use_id, tool_name, input_json, output, status, policy, approval_id, lease_id, idempotency_key, artifact_id, evidence_id, exit_code, duration_ms, bytes_out, sha256, error, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.SessionID, t.RunID, t.TurnID, t.ToolUseID, t.ToolName, t.InputJSON, t.Output, t.Status, t.Policy, t.ApprovalID, t.LeaseID, t.IdempotencyKey, t.ArtifactID, t.EvidenceID, t.ExitCode, t.DurationMS, t.BytesOut, t.SHA256, t.Error, t.CreatedAt, t.UpdatedAt)
	if err != nil {
		return err
	}
	return nil
}

func (b *Blackboard) UpdateAgentToolRun(t AgentToolRun) error {
	t.UpdatedAt = time.Now().Unix()
	_, err := b.db.Exec(`UPDATE agent_tool_runs SET output=?, status=?, policy=?, approval_id=?, lease_id=?, artifact_id=?, evidence_id=?, exit_code=?, duration_ms=?, bytes_out=?, sha256=?, error=?, updated_at=? WHERE id=?`,
		t.Output, t.Status, t.Policy, t.ApprovalID, t.LeaseID, t.ArtifactID, t.EvidenceID, t.ExitCode, t.DurationMS, t.BytesOut, t.SHA256, t.Error, t.UpdatedAt, t.ID)
	return err
}

const agentToolRunColumns = `id, session_id, run_id, turn_id, tool_use_id, tool_name, input_json, output, status, policy, approval_id, lease_id, idempotency_key, artifact_id, evidence_id, exit_code, duration_ms, bytes_out, sha256, error, created_at, updated_at`

func scanAgentToolRun(sc interface{ Scan(...any) error }) (AgentToolRun, error) {
	var t AgentToolRun
	err := sc.Scan(&t.ID, &t.SessionID, &t.RunID, &t.TurnID, &t.ToolUseID, &t.ToolName, &t.InputJSON, &t.Output, &t.Status, &t.Policy, &t.ApprovalID, &t.LeaseID, &t.IdempotencyKey, &t.ArtifactID, &t.EvidenceID, &t.ExitCode, &t.DurationMS, &t.BytesOut, &t.SHA256, &t.Error, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func (b *Blackboard) GetAgentToolRun(id string) (AgentToolRun, bool, error) {
	t, err := scanAgentToolRun(b.db.QueryRow(`SELECT `+agentToolRunColumns+` FROM agent_tool_runs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentToolRun{}, false, nil
	}
	if err != nil {
		return AgentToolRun{}, false, err
	}
	return t, true, nil
}

func (b *Blackboard) FindAgentToolRunByIdempotency(sessionID, key string) (AgentToolRun, bool, error) {
	if key == "" {
		return AgentToolRun{}, false, nil
	}
	t, err := scanAgentToolRun(b.db.QueryRow(`SELECT `+agentToolRunColumns+` FROM agent_tool_runs WHERE session_id=? AND idempotency_key=?`, sessionID, key))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentToolRun{}, false, nil
	}
	if err != nil {
		return AgentToolRun{}, false, err
	}
	return t, true, nil
}

func (b *Blackboard) ListAgentToolRuns(sessionID string, limit int) ([]AgentToolRun, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := b.db.Query(`SELECT `+agentToolRunColumns+` FROM agent_tool_runs WHERE session_id=? ORDER BY created_at ASC, id ASC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentToolRun
	for rows.Next() {
		t, err := scanAgentToolRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- evidence ----

func (b *Blackboard) InsertAgentEvidence(e AgentEvidence) error {
	if e.CreatedAt == 0 {
		e.CreatedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT INTO agent_evidence(id, session_id, tool_run_id, kind, summary, sha256, artifact_id, content, created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		e.ID, e.SessionID, e.ToolRunID, e.Kind, e.Summary, e.SHA256, e.ArtifactID, e.Content, e.CreatedAt)
	return err
}

func (b *Blackboard) ListAgentEvidence(sessionID string, limit int) ([]AgentEvidence, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := b.db.Query(`SELECT id, session_id, tool_run_id, kind, summary, sha256, artifact_id, content, created_at
		FROM agent_evidence WHERE session_id=? ORDER BY created_at ASC, id ASC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentEvidence
	for rows.Next() {
		var e AgentEvidence
		if err := rows.Scan(&e.ID, &e.SessionID, &e.ToolRunID, &e.Kind, &e.Summary, &e.SHA256, &e.ArtifactID, &e.Content, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---- approvals ----

func (b *Blackboard) CreateAgentApproval(a AgentApproval) error {
	if a.CreatedAt == 0 {
		a.CreatedAt = time.Now().Unix()
	}
	if a.Status == "" {
		a.Status = "pending"
	}
	_, err := b.db.Exec(`INSERT INTO agent_approvals(id, session_id, run_id, tool_run_id, tool_name, input_json, input_sha256, summary, status, decided_by, decision_note, created_at, decided_at, expires_at, risk, rule, detail_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.SessionID, a.RunID, a.ToolRunID, a.ToolName, a.InputJSON, a.InputSHA256, a.Summary, a.Status, a.DecidedBy, a.DecisionNote, a.CreatedAt, a.DecidedAt, a.ExpiresAt, a.Risk, a.Rule, a.DetailJSON)
	return err
}

func (b *Blackboard) GetAgentApproval(id string) (AgentApproval, bool, error) {
	var a AgentApproval
	err := b.db.QueryRow(`SELECT id, session_id, run_id, tool_run_id, tool_name, input_json, input_sha256, summary, status, decided_by, decision_note, created_at, decided_at, expires_at, risk, rule, detail_json
		FROM agent_approvals WHERE id=?`, id).
		Scan(&a.ID, &a.SessionID, &a.RunID, &a.ToolRunID, &a.ToolName, &a.InputJSON, &a.InputSHA256, &a.Summary, &a.Status, &a.DecidedBy, &a.DecisionNote, &a.CreatedAt, &a.DecidedAt, &a.ExpiresAt, &a.Risk, &a.Rule, &a.DetailJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentApproval{}, false, nil
	}
	if err != nil {
		return AgentApproval{}, false, err
	}
	return a, true, nil
}

func (b *Blackboard) ListAgentApprovals(sessionID string, limit int) ([]AgentApproval, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := b.db.Query(`SELECT id, session_id, run_id, tool_run_id, tool_name, input_json, input_sha256, summary, status, decided_by, decision_note, created_at, decided_at, expires_at, risk, rule, detail_json
		FROM agent_approvals WHERE session_id=? ORDER BY created_at ASC, id ASC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentApproval
	for rows.Next() {
		var a AgentApproval
		if err := rows.Scan(&a.ID, &a.SessionID, &a.RunID, &a.ToolRunID, &a.ToolName, &a.InputJSON, &a.InputSHA256, &a.Summary, &a.Status, &a.DecidedBy, &a.DecisionNote, &a.CreatedAt, &a.DecidedAt, &a.ExpiresAt, &a.Risk, &a.Rule, &a.DetailJSON); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DecideAgentApproval atomically resolves a pending approval. It returns false
// when the row was already decided (no overwrite).
func (b *Blackboard) DecideAgentApproval(id, status, decidedBy, note string) (bool, error) {
	now := time.Now().Unix()
	res, err := b.db.Exec(`UPDATE agent_approvals SET status=?, decided_by=?, decision_note=?, decided_at=? WHERE id=? AND status='pending'`,
		status, decidedBy, note, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ---- leases ----

func (b *Blackboard) AcquireAgentLease(sessionID, owner string, ttl time.Duration) (AgentLease, bool, error) {
	now := time.Now().Unix()
	expires := now + int64(ttl.Seconds())
	tx, err := b.db.Begin()
	if err != nil {
		return AgentLease{}, false, err
	}
	defer tx.Rollback()
	var existing AgentLease
	err = tx.QueryRow(`SELECT id, session_id, owner, acquired_at, expires_at, released_at FROM agent_leases WHERE session_id=? AND released_at=0 AND expires_at>? ORDER BY acquired_at DESC LIMIT 1`, sessionID, now).
		Scan(&existing.ID, &existing.SessionID, &existing.Owner, &existing.AcquiredAt, &existing.ExpiresAt, &existing.ReleasedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return AgentLease{}, false, err
	}
	if err == nil && existing.Owner != owner {
		return existing, false, nil
	}
	if err == nil {
		// Same owner re-enters: extend the existing lease.
		if _, err := tx.Exec(`UPDATE agent_leases SET expires_at=? WHERE id=?`, expires, existing.ID); err != nil {
			return AgentLease{}, false, err
		}
		existing.ExpiresAt = expires
		if err := tx.Commit(); err != nil {
			return AgentLease{}, false, err
		}
		return existing, true, nil
	}
	lease := AgentLease{ID: fmt.Sprintf("lease-%d", time.Now().UnixNano()), SessionID: sessionID, Owner: owner, AcquiredAt: now, ExpiresAt: expires}
	if _, err := tx.Exec(`INSERT INTO agent_leases(id, session_id, owner, acquired_at, expires_at, released_at) VALUES(?,?,?,?,?,0)`,
		lease.ID, lease.SessionID, lease.Owner, lease.AcquiredAt, lease.ExpiresAt); err != nil {
		return AgentLease{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return AgentLease{}, false, err
	}
	return lease, true, nil
}

func (b *Blackboard) ReleaseAgentLease(id string) error {
	_, err := b.db.Exec(`UPDATE agent_leases SET released_at=? WHERE id=?`, time.Now().Unix(), id)
	return err
}

func (b *Blackboard) ReleaseExpiredAgentLeases() error {
	_, err := b.db.Exec(`UPDATE agent_leases SET released_at=? WHERE released_at=0 AND expires_at<=?`, time.Now().Unix(), time.Now().Unix())
	return err
}

// ---- outcomes ----

func (b *Blackboard) InsertAgentOutcome(o AgentOutcome) error {
	now := time.Now().Unix()
	if o.CreatedAt == 0 {
		o.CreatedAt = now
	}
	if o.UpdatedAt == 0 {
		o.UpdatedAt = o.CreatedAt
	}
	if o.EvidenceJSON == "" {
		o.EvidenceJSON = "[]"
	}
	if o.ArtifactsJSON == "" {
		o.ArtifactsJSON = "[]"
	}
	if o.State == "" {
		o.State = o.Status
	}
	if o.Status == "" {
		o.Status = o.State
	}
	if o.VerificationLevel == "" {
		o.VerificationLevel = o.Confidence
	}
	if o.Confidence == "" {
		o.Confidence = o.VerificationLevel
	}
	_, err := b.db.Exec(`INSERT INTO agent_outcomes(id, session_id, run_id, turn_id, status, confidence, state, verification_level, summary, criterion, verification, evidence_json, artifacts_json, experiment_id, baseline_evidence_json, result_evidence_json, acceptance_evidence_json, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		o.ID, o.SessionID, o.RunID, o.TurnID, o.Status, o.Confidence, o.State, o.VerificationLevel, o.Summary, o.Criterion, o.Verification, o.EvidenceJSON, o.ArtifactsJSON, o.ExperimentID, o.BaselineEvidenceJSON, o.ResultEvidenceJSON, o.AcceptanceEvidenceJSON, o.CreatedAt, o.UpdatedAt)
	return err
}

const agentOutcomeColumns = `id, session_id, run_id, turn_id, status, confidence, state, verification_level, summary, criterion, verification, evidence_json, artifacts_json, experiment_id, baseline_evidence_json, result_evidence_json, acceptance_evidence_json, created_at, updated_at`

func scanAgentOutcome(sc interface{ Scan(...any) error }) (AgentOutcome, error) {
	var o AgentOutcome
	err := sc.Scan(&o.ID, &o.SessionID, &o.RunID, &o.TurnID, &o.Status, &o.Confidence, &o.State, &o.VerificationLevel, &o.Summary, &o.Criterion, &o.Verification, &o.EvidenceJSON, &o.ArtifactsJSON, &o.ExperimentID, &o.BaselineEvidenceJSON, &o.ResultEvidenceJSON, &o.AcceptanceEvidenceJSON, &o.CreatedAt, &o.UpdatedAt)
	if err == nil {
		if o.State == "" {
			o.State = o.Status
		}
		if o.VerificationLevel == "" {
			o.VerificationLevel = o.Confidence
		}
	}
	return o, err
}

func (b *Blackboard) ListAgentOutcomes(sessionID string) ([]AgentOutcome, error) {
	rows, err := b.db.Query(`SELECT `+agentOutcomeColumns+` FROM agent_outcomes WHERE session_id=? ORDER BY created_at ASC, rowid ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentOutcome
	for rows.Next() {
		o, err := scanAgentOutcome(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// GetLatestAgentOutcome returns the newest reported outcome for a session.
func (b *Blackboard) GetLatestAgentOutcome(sessionID string) (AgentOutcome, bool, error) {
	o, err := scanAgentOutcome(b.db.QueryRow(`SELECT `+agentOutcomeColumns+` FROM agent_outcomes WHERE session_id=? ORDER BY created_at DESC, rowid DESC LIMIT 1`, sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentOutcome{}, false, nil
	}
	if err != nil {
		return AgentOutcome{}, false, err
	}
	return o, true, nil
}

// ---- model profiles (core-owned; secrets hold only a reference name) ----

const agentModelProfileCols = `id, name, format, base_url, model, secret_name, is_default,
	context_window, max_tokens, reasoning_effort, thinking_type, request_timeout_ms, max_retries,
	retry_interval_ms, proxy, priority, pool_enabled, enabled, rate_limit_per_sec, rate_limit_per_min,
	session_header_key, cache_enabled, created_at, updated_at`

func scanAgentModelProfile(sc interface{ Scan(...any) error }) (AgentModelProfile, error) {
	var p AgentModelProfile
	var def, pool, enabled, cache int
	err := sc.Scan(&p.ID, &p.Name, &p.Format, &p.BaseURL, &p.Model, &p.SecretName, &def,
		&p.ContextWindow, &p.MaxTokens, &p.ReasoningEffort, &p.ThinkingType, &p.RequestTimeoutMS, &p.MaxRetries,
		&p.RetryIntervalMS, &p.Proxy, &p.Priority, &pool, &enabled, &p.RateLimitPerSec, &p.RateLimitPerMin,
		&p.SessionHeaderKey, &cache, &p.CreatedAt, &p.UpdatedAt)
	p.IsDefault = def == 1
	p.PoolEnabled = pool == 1
	p.Enabled = enabled == 1
	p.CacheEnabled = cache == 1
	return p, err
}

func (b *Blackboard) UpsertAgentModelProfile(p AgentModelProfile) error {
	now := time.Now().Unix()
	if p.CreatedAt == 0 {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	if p.ContextWindow <= 0 {
		p.ContextWindow = 131072
	}
	if p.MaxTokens <= 0 {
		p.MaxTokens = 8192
	}
	if p.RequestTimeoutMS <= 0 {
		p.RequestTimeoutMS = 120000
	}
	// MaxRetries is not defaulted here: 0 disables per-profile retries and is a
	// valid persisted value. Create paths default it to 3 when the caller omits
	// max_retries.
	if p.Priority == 0 {
		p.Priority = 100
	}
	_, err := b.db.Exec(`INSERT INTO agent_model_profiles(id, name, format, base_url, model, secret_name, is_default,
		context_window, max_tokens, reasoning_effort, thinking_type, request_timeout_ms, max_retries,
		retry_interval_ms, proxy, priority, pool_enabled, enabled, rate_limit_per_sec, rate_limit_per_min,
		session_header_key, cache_enabled, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, format=excluded.format, base_url=excluded.base_url,
		model=excluded.model, secret_name=excluded.secret_name, is_default=excluded.is_default,
		context_window=excluded.context_window, max_tokens=excluded.max_tokens,
		reasoning_effort=excluded.reasoning_effort, thinking_type=excluded.thinking_type,
		request_timeout_ms=excluded.request_timeout_ms, max_retries=excluded.max_retries,
		retry_interval_ms=excluded.retry_interval_ms, proxy=excluded.proxy, priority=excluded.priority,
		pool_enabled=excluded.pool_enabled, enabled=excluded.enabled,
		rate_limit_per_sec=excluded.rate_limit_per_sec, rate_limit_per_min=excluded.rate_limit_per_min,
		session_header_key=excluded.session_header_key, cache_enabled=excluded.cache_enabled,
		updated_at=excluded.updated_at`,
		p.ID, p.Name, p.Format, p.BaseURL, p.Model, p.SecretName, boolInt(p.IsDefault),
		p.ContextWindow, p.MaxTokens, p.ReasoningEffort, p.ThinkingType, p.RequestTimeoutMS, p.MaxRetries,
		p.RetryIntervalMS, p.Proxy, p.Priority, boolInt(p.PoolEnabled), boolInt(p.Enabled),
		p.RateLimitPerSec, p.RateLimitPerMin, p.SessionHeaderKey, boolInt(p.CacheEnabled), p.CreatedAt, p.UpdatedAt)
	return err
}

// SetDefaultAgentModelProfile marks one profile as the DB default and clears
// every other default flag in the same transaction. Empty id clears the DB
// default (the environment-backed "default" acts as fallback).
func (b *Blackboard) SetDefaultAgentModelProfile(id string) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE agent_model_profiles SET is_default=0, updated_at=? WHERE is_default=1`, time.Now().Unix()); err != nil {
		return err
	}
	if id != "" {
		res, err := tx.Exec(`UPDATE agent_model_profiles SET is_default=1, updated_at=? WHERE id=?`, time.Now().Unix(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("model profile %q not found", id)
		}
	}
	return tx.Commit()
}

func (b *Blackboard) DeleteAgentModelProfile(id string) error {
	_, err := b.db.Exec(`DELETE FROM agent_model_profiles WHERE id=?`, id)
	return err
}

func (b *Blackboard) ListAgentModelProfiles() ([]AgentModelProfile, error) {
	rows, err := b.db.Query(`SELECT ` + agentModelProfileCols + ` FROM agent_model_profiles ORDER BY is_default DESC, priority ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentModelProfile
	for rows.Next() {
		p, err := scanAgentModelProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (b *Blackboard) GetAgentModelProfile(id string) (AgentModelProfile, bool, error) {
	p, err := scanAgentModelProfile(b.db.QueryRow(`SELECT `+agentModelProfileCols+` FROM agent_model_profiles WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentModelProfile{}, false, nil
	}
	if err != nil {
		return AgentModelProfile{}, false, err
	}
	return p, true, nil
}

// ---- audit hash chain ----

func (b *Blackboard) AppendAgentAudit(sessionID, actor, action, subject, payloadJSON string) error {
	if payloadJSON == "" {
		payloadJSON = "{}"
	}
	now := time.Now().Unix()
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var prev string
	err = tx.QueryRow(`SELECT hash FROM agent_audit ORDER BY seq DESC LIMIT 1`).Scan(&prev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	hash := AuditHash(prev, sessionID, actor, action, subject, payloadJSON, now)
	if _, err := tx.Exec(`INSERT INTO agent_audit(session_id, actor, action, subject, payload_json, prev_hash, hash, created_at) VALUES(?,?,?,?,?,?,?,?)`,
		sessionID, actor, action, subject, payloadJSON, prev, hash, now); err != nil {
		return err
	}
	return tx.Commit()
}

// AuditHash computes the chain hash for one entry. Kept small and canonical so
// an operator can recompute it from the exposed rows.
func AuditHash(prev, sessionID, actor, action, subject, payloadJSON string, createdAt int64) string {
	return sha256Hex(strings.Join([]string{prev, sessionID, actor, action, subject, payloadJSON, fmt.Sprintf("%d", createdAt)}, "|"))
}

func (b *Blackboard) ListAgentAudit(sessionID string, limit int) ([]AgentAuditEntry, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	query := `SELECT seq, session_id, actor, action, subject, payload_json, prev_hash, hash, created_at FROM agent_audit`
	args := []any{}
	if sessionID != "" {
		query += ` WHERE session_id=?`
		args = append(args, sessionID)
	}
	query += ` ORDER BY seq ASC LIMIT ?`
	args = append(args, limit)
	rows, err := b.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentAuditEntry
	for rows.Next() {
		var e AgentAuditEntry
		if err := rows.Scan(&e.Seq, &e.SessionID, &e.Actor, &e.Action, &e.Subject, &e.PayloadJSON, &e.PrevHash, &e.Hash, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// VerifyAgentAudit walks the stored chain and reports the first broken row.
func (b *Blackboard) VerifyAgentAudit() (bool, int64, error) {
	rows, err := b.db.Query(`SELECT seq, session_id, actor, action, subject, payload_json, prev_hash, hash, created_at FROM agent_audit ORDER BY seq ASC`)
	if err != nil {
		return false, 0, err
	}
	defer rows.Close()
	prev := ""
	for rows.Next() {
		var e AgentAuditEntry
		if err := rows.Scan(&e.Seq, &e.SessionID, &e.Actor, &e.Action, &e.Subject, &e.PayloadJSON, &e.PrevHash, &e.Hash, &e.CreatedAt); err != nil {
			return false, 0, err
		}
		want := AuditHash(prev, e.SessionID, e.Actor, e.Action, e.Subject, e.PayloadJSON, e.CreatedAt)
		if e.PrevHash != prev || e.Hash != want {
			return false, e.Seq, nil
		}
		prev = e.Hash
	}
	return true, 0, rows.Err()
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// ReleaseAllAgentLeases clears every active session lease. Called once at core
// startup: any lease left behind by a previous process is stale by definition.
func (b *Blackboard) ReleaseAllAgentLeases() error {
	_, err := b.db.Exec(`UPDATE agent_leases SET released_at=? WHERE released_at=0`, time.Now().Unix())
	return err
}
