package blackboard

// Schema v21 (phase 5): unified model-profile metadata, provider health/usage,
// thinking-effort probes, optional raw model records, approval side questions,
// automatic archives, session pinning and traffic FTS5. Additive only: v17-v20
// rows remain readable and a backup of var/data/cobble.db is the rollback path
// (the previous binary ignores the added tables/columns after restore).

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const agentV21Schema = `
CREATE TABLE IF NOT EXISTS agent_model_health (
    profile_id           TEXT PRIMARY KEY,
    state                TEXT NOT NULL DEFAULT 'unknown',
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    hard_failure         INTEGER NOT NULL DEFAULT 0,
    cooldown_until       INTEGER NOT NULL DEFAULT 0,
    last_error_class     TEXT NOT NULL DEFAULT '',
    last_error           TEXT NOT NULL DEFAULT '',
    last_attempt_at      INTEGER NOT NULL DEFAULT 0,
    last_success_at      INTEGER NOT NULL DEFAULT 0,
    latency_ms           INTEGER NOT NULL DEFAULT 0,
    updated_at           INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agent_model_usage (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id         TEXT NOT NULL DEFAULT '',
    run_id             TEXT NOT NULL DEFAULT '',
    profile_id         TEXT NOT NULL DEFAULT '',
    model              TEXT NOT NULL DEFAULT '',
    attempt            INTEGER NOT NULL DEFAULT 0,
    status             TEXT NOT NULL DEFAULT '',
    error_class        TEXT NOT NULL DEFAULT '',
    transferred_from   TEXT NOT NULL DEFAULT '',
    started_at         INTEGER NOT NULL DEFAULT 0,
    ended_at           INTEGER NOT NULL DEFAULT 0,
    latency_ms         INTEGER NOT NULL DEFAULT 0,
    input_tokens       INTEGER NOT NULL DEFAULT 0,
    output_tokens      INTEGER NOT NULL DEFAULT 0,
    cache_read_tokens  INTEGER NOT NULL DEFAULT 0,
    cache_write_tokens INTEGER NOT NULL DEFAULT 0,
    reasoning_tokens   INTEGER NOT NULL DEFAULT 0,
    request_chars      INTEGER NOT NULL DEFAULT 0,
    response_chars     INTEGER NOT NULL DEFAULT 0,
    created_at         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_model_usage_session ON agent_model_usage(session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_agent_model_usage_profile ON agent_model_usage(profile_id, created_at);
CREATE TABLE IF NOT EXISTS agent_model_effort_probes (
    profile_id    TEXT NOT NULL,
    format        TEXT NOT NULL,
    model         TEXT NOT NULL,
    key_hash      TEXT NOT NULL,
    effort        TEXT NOT NULL,
    thinking_type TEXT NOT NULL DEFAULT '',
    supported     INTEGER NOT NULL DEFAULT 0,
    detail        TEXT NOT NULL DEFAULT '',
    checked_at    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(profile_id, format, model, key_hash, effort, thinking_type)
);
CREATE TABLE IF NOT EXISTS agent_model_records (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  TEXT NOT NULL DEFAULT '',
    run_id      TEXT NOT NULL DEFAULT '',
    profile_id  TEXT NOT NULL DEFAULT '',
    model       TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT '',
    request     TEXT NOT NULL DEFAULT '',
    response    TEXT NOT NULL DEFAULT '',
    truncated   INTEGER NOT NULL DEFAULT 0,
    redacted    INTEGER NOT NULL DEFAULT 1,
    created_at  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_model_records_session ON agent_model_records(session_id, created_at);
CREATE TABLE IF NOT EXISTS agent_side_questions (
    id          TEXT PRIMARY KEY,
    session_id  TEXT NOT NULL,
    approval_id TEXT NOT NULL DEFAULT '',
    run_id      TEXT NOT NULL DEFAULT '',
    question    TEXT NOT NULL DEFAULT '',
    answer      TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'queued',
    error       TEXT NOT NULL DEFAULT '',
    model       TEXT NOT NULL DEFAULT '',
    usage_json  TEXT NOT NULL DEFAULT '{}',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    completed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_side_questions_session ON agent_side_questions(session_id, created_at);
CREATE TABLE IF NOT EXISTS agent_archives (
    id           TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL,
    root_session_id TEXT NOT NULL DEFAULT '',
    reason       TEXT NOT NULL DEFAULT '',
    filename     TEXT NOT NULL,
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    sha256       TEXT NOT NULL DEFAULT '',
    item_count   INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_archives_session ON agent_archives(session_id, created_at DESC);
CREATE VIRTUAL TABLE IF NOT EXISTS agent_traffic_fts USING fts5(
    url, req_body_text, resp_body_text, host, content='agent_traffic_entries', content_rowid='id', tokenize='unicode61'
);
CREATE TRIGGER IF NOT EXISTS agent_traffic_ai AFTER INSERT ON agent_traffic_entries BEGIN
    INSERT INTO agent_traffic_fts(rowid, url, req_body_text, resp_body_text, host)
    VALUES (new.id, new.url, new.req_body_text, new.resp_body_text, new.host);
END;
CREATE TRIGGER IF NOT EXISTS agent_traffic_ad AFTER DELETE ON agent_traffic_entries BEGIN
    INSERT INTO agent_traffic_fts(agent_traffic_fts, rowid, url, req_body_text, resp_body_text, host)
    VALUES ('delete', old.id, old.url, old.req_body_text, old.resp_body_text, old.host);
END;
CREATE TRIGGER IF NOT EXISTS agent_traffic_au AFTER UPDATE ON agent_traffic_entries BEGIN
    INSERT INTO agent_traffic_fts(agent_traffic_fts, rowid, url, req_body_text, resp_body_text, host)
    VALUES ('delete', old.id, old.url, old.req_body_text, old.resp_body_text, old.host);
    INSERT INTO agent_traffic_fts(rowid, url, req_body_text, resp_body_text, host)
    VALUES (new.id, new.url, new.req_body_text, new.resp_body_text, new.host);
END;
`

func (b *Blackboard) columnExists(table, column string) (bool, error) {
	rows, err := b.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (b *Blackboard) addColumnIfMissing(table, column, definition string) error {
	ok, err := b.columnExists(table, column)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	_, err = b.db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, definition))
	return err
}

func (b *Blackboard) migrateV21() error {
	if _, err := b.db.Exec(agentV21Schema); err != nil {
		return fmt.Errorf("migrate v21 phase5 tables: %w", err)
	}
	columns := []struct{ table, column, def string }{
		{"agent_model_profiles", "context_window", "INTEGER NOT NULL DEFAULT 131072"},
		{"agent_model_profiles", "max_tokens", "INTEGER NOT NULL DEFAULT 8192"},
		{"agent_model_profiles", "reasoning_effort", "TEXT NOT NULL DEFAULT ''"},
		{"agent_model_profiles", "thinking_type", "TEXT NOT NULL DEFAULT ''"},
		{"agent_model_profiles", "request_timeout_ms", "INTEGER NOT NULL DEFAULT 120000"},
		{"agent_model_profiles", "max_retries", "INTEGER NOT NULL DEFAULT 3"},
		{"agent_model_profiles", "retry_interval_ms", "INTEGER NOT NULL DEFAULT 0"},
		{"agent_model_profiles", "proxy", "TEXT NOT NULL DEFAULT ''"},
		{"agent_model_profiles", "priority", "INTEGER NOT NULL DEFAULT 100"},
		{"agent_model_profiles", "pool_enabled", "INTEGER NOT NULL DEFAULT 1"},
		{"agent_model_profiles", "enabled", "INTEGER NOT NULL DEFAULT 1"},
		{"agent_model_profiles", "rate_limit_per_sec", "INTEGER NOT NULL DEFAULT 0"},
		{"agent_model_profiles", "rate_limit_per_min", "INTEGER NOT NULL DEFAULT 0"},
		{"agent_model_profiles", "session_header_key", "TEXT NOT NULL DEFAULT ''"},
		{"agent_model_profiles", "cache_enabled", "INTEGER NOT NULL DEFAULT 1"},
		{"agent_model_profiles", "secret_name", "TEXT NOT NULL DEFAULT ''"},
		{"agent_sessions", "pinned_at", "INTEGER NOT NULL DEFAULT 0"},
	}
	for _, c := range columns {
		if err := b.addColumnIfMissing(c.table, c.column, c.def); err != nil {
			return fmt.Errorf("migrate v21 column %s.%s: %w", c.table, c.column, err)
		}
	}
	// Backfill the FTS index once; the triggers keep it in sync afterwards.
	var ftsCount, entryCount int
	if err := b.db.QueryRow(`SELECT COUNT(*) FROM agent_traffic_fts`).Scan(&ftsCount); err != nil {
		return err
	}
	if err := b.db.QueryRow(`SELECT COUNT(*) FROM agent_traffic_entries`).Scan(&entryCount); err != nil {
		return err
	}
	if ftsCount == 0 && entryCount > 0 {
		if _, err := b.db.Exec(`INSERT INTO agent_traffic_fts(rowid, url, req_body_text, resp_body_text, host)
			SELECT id, url, req_body_text, resp_body_text, host FROM agent_traffic_entries`); err != nil {
			return fmt.Errorf("migrate v21 traffic FTS backfill: %w", err)
		}
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, currentSchemaVersion); err != nil {
		return err
	}
	return nil
}

// ---- session pinning ----

func (b *Blackboard) SetAgentSessionPinned(id string, pinned bool) (bool, error) {
	var ts int64
	if pinned {
		ts = time.Now().Unix()
	}
	res, err := b.db.Exec(`UPDATE agent_sessions SET pinned_at=?, updated_at=? WHERE id=?`, ts, time.Now().Unix(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ---- model health ----

type AgentModelHealth struct {
	ProfileID           string `json:"profile_id"`
	State               string `json:"state"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	HardFailure         bool   `json:"hard_failure"`
	CooldownUntil       int64  `json:"cooldown_until"`
	LastErrorClass      string `json:"last_error_class"`
	LastError           string `json:"last_error"`
	LastAttemptAt       int64  `json:"last_attempt_at"`
	LastSuccessAt       int64  `json:"last_success_at"`
	LatencyMS           int64  `json:"latency_ms"`
	UpdatedAt           int64  `json:"updated_at"`
}

const agentModelHealthCols = `profile_id, state, consecutive_failures, hard_failure, cooldown_until,
	last_error_class, last_error, last_attempt_at, last_success_at, latency_ms, updated_at`

func scanAgentModelHealth(sc interface{ Scan(...any) error }) (AgentModelHealth, error) {
	var h AgentModelHealth
	var hard int
	err := sc.Scan(&h.ProfileID, &h.State, &h.ConsecutiveFailures, &hard, &h.CooldownUntil,
		&h.LastErrorClass, &h.LastError, &h.LastAttemptAt, &h.LastSuccessAt, &h.LatencyMS, &h.UpdatedAt)
	h.HardFailure = hard == 1
	return h, err
}

func (b *Blackboard) GetAgentModelHealth(profileID string) (AgentModelHealth, bool, error) {
	h, err := scanAgentModelHealth(b.db.QueryRow(`SELECT `+agentModelHealthCols+` FROM agent_model_health WHERE profile_id=?`, profileID))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentModelHealth{}, false, nil
	}
	if err != nil {
		return AgentModelHealth{}, false, err
	}
	return h, true, nil
}

func (b *Blackboard) ListAgentModelHealth() ([]AgentModelHealth, error) {
	rows, err := b.db.Query(`SELECT ` + agentModelHealthCols + ` FROM agent_model_health ORDER BY profile_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentModelHealth
	for rows.Next() {
		h, err := scanAgentModelHealth(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (b *Blackboard) UpsertAgentModelHealth(h AgentModelHealth) error {
	if h.UpdatedAt == 0 {
		h.UpdatedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT INTO agent_model_health(profile_id, state, consecutive_failures, hard_failure, cooldown_until,
		last_error_class, last_error, last_attempt_at, last_success_at, latency_ms, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(profile_id) DO UPDATE SET state=excluded.state, consecutive_failures=excluded.consecutive_failures,
		hard_failure=excluded.hard_failure, cooldown_until=excluded.cooldown_until,
		last_error_class=excluded.last_error_class, last_error=excluded.last_error,
		last_attempt_at=excluded.last_attempt_at, last_success_at=excluded.last_success_at,
		latency_ms=excluded.latency_ms, updated_at=excluded.updated_at`,
		h.ProfileID, h.State, h.ConsecutiveFailures, boolInt(h.HardFailure), h.CooldownUntil,
		h.LastErrorClass, h.LastError, h.LastAttemptAt, h.LastSuccessAt, h.LatencyMS, h.UpdatedAt)
	return err
}

// ---- model usage ----

type AgentModelUsage struct {
	ID               int64  `json:"id"`
	SessionID        string `json:"session_id"`
	RunID            string `json:"run_id"`
	ProfileID        string `json:"profile_id"`
	Model            string `json:"model"`
	Attempt          int    `json:"attempt"`
	Status           string `json:"status"`
	ErrorClass       string `json:"error_class"`
	TransferredFrom  string `json:"transferred_from"`
	StartedAt        int64  `json:"started_at"`
	EndedAt          int64  `json:"ended_at"`
	LatencyMS        int64  `json:"latency_ms"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	ReasoningTokens  int    `json:"reasoning_tokens"`
	RequestChars     int    `json:"request_chars"`
	ResponseChars    int    `json:"response_chars"`
	CreatedAt        int64  `json:"created_at"`
}

func (b *Blackboard) InsertAgentModelUsage(u AgentModelUsage) error {
	if u.CreatedAt == 0 {
		u.CreatedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT INTO agent_model_usage(session_id, run_id, profile_id, model, attempt, status,
		error_class, transferred_from, started_at, ended_at, latency_ms, input_tokens, output_tokens,
		cache_read_tokens, cache_write_tokens, reasoning_tokens, request_chars, response_chars, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.SessionID, u.RunID, u.ProfileID, u.Model, u.Attempt, u.Status, u.ErrorClass, u.TransferredFrom,
		u.StartedAt, u.EndedAt, u.LatencyMS, u.InputTokens, u.OutputTokens, u.CacheReadTokens,
		u.CacheWriteTokens, u.ReasoningTokens, u.RequestChars, u.ResponseChars, u.CreatedAt)
	return err
}

func (b *Blackboard) ListAgentModelUsage(sessionID string, limit int) ([]AgentModelUsage, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	query := `SELECT id, session_id, run_id, profile_id, model, attempt, status, error_class, transferred_from,
		started_at, ended_at, latency_ms, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens,
		reasoning_tokens, request_chars, response_chars, created_at FROM agent_model_usage`
	args := []any{}
	if strings.TrimSpace(sessionID) != "" {
		query += ` WHERE session_id=?`
		args = append(args, sessionID)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := b.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentModelUsage
	for rows.Next() {
		var u AgentModelUsage
		if err := rows.Scan(&u.ID, &u.SessionID, &u.RunID, &u.ProfileID, &u.Model, &u.Attempt, &u.Status,
			&u.ErrorClass, &u.TransferredFrom, &u.StartedAt, &u.EndedAt, &u.LatencyMS, &u.InputTokens,
			&u.OutputTokens, &u.CacheReadTokens, &u.CacheWriteTokens, &u.ReasoningTokens, &u.RequestChars,
			&u.ResponseChars, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// AgentUsageTotals aggregates token/cost-free usage per profile.
type AgentUsageTotals struct {
	ProfileID        string `json:"profile_id"`
	Calls            int    `json:"calls"`
	Failures         int    `json:"failures"`
	Transfers        int    `json:"transfers"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	ReasoningTokens  int    `json:"reasoning_tokens"`
}

func (b *Blackboard) AgentModelUsageTotals() ([]AgentUsageTotals, error) {
	rows, err := b.db.Query(`SELECT profile_id, COUNT(*), SUM(CASE WHEN status!='ok' THEN 1 ELSE 0 END),
		SUM(CASE WHEN transferred_from!='' THEN 1 ELSE 0 END), COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
		COALESCE(SUM(cache_read_tokens),0), COALESCE(SUM(cache_write_tokens),0), COALESCE(SUM(reasoning_tokens),0)
		FROM agent_model_usage GROUP BY profile_id ORDER BY profile_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentUsageTotals
	for rows.Next() {
		var t AgentUsageTotals
		if err := rows.Scan(&t.ProfileID, &t.Calls, &t.Failures, &t.Transfers, &t.InputTokens, &t.OutputTokens,
			&t.CacheReadTokens, &t.CacheWriteTokens, &t.ReasoningTokens); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- reasoning-effort probes ----

type AgentEffortProbe struct {
	ProfileID    string `json:"profile_id"`
	Format       string `json:"format"`
	Model        string `json:"model"`
	KeyHash      string `json:"key_hash"`
	Effort       string `json:"effort"`
	ThinkingType string `json:"thinking_type"`
	Supported    bool   `json:"supported"`
	Detail       string `json:"detail"`
	CheckedAt    int64  `json:"checked_at"`
}

func (b *Blackboard) UpsertAgentEffortProbe(p AgentEffortProbe) error {
	if p.CheckedAt == 0 {
		p.CheckedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT INTO agent_model_effort_probes(profile_id, format, model, key_hash, effort, thinking_type, supported, detail, checked_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(profile_id, format, model, key_hash, effort, thinking_type) DO UPDATE SET
		supported=excluded.supported, detail=excluded.detail, checked_at=excluded.checked_at`,
		p.ProfileID, p.Format, p.Model, p.KeyHash, p.Effort, p.ThinkingType, boolInt(p.Supported), p.Detail, p.CheckedAt)
	return err
}

func (b *Blackboard) GetAgentEffortProbe(profileID, format, model, keyHash, effort, thinkingType string) (AgentEffortProbe, bool, error) {
	var p AgentEffortProbe
	var sup int
	err := b.db.QueryRow(`SELECT profile_id, format, model, key_hash, effort, thinking_type, supported, detail, checked_at
		FROM agent_model_effort_probes WHERE profile_id=? AND format=? AND model=? AND key_hash=? AND effort=? AND thinking_type=?`,
		profileID, format, model, keyHash, effort, thinkingType).
		Scan(&p.ProfileID, &p.Format, &p.Model, &p.KeyHash, &p.Effort, &p.ThinkingType, &sup, &p.Detail, &p.CheckedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentEffortProbe{}, false, nil
	}
	if err != nil {
		return AgentEffortProbe{}, false, err
	}
	p.Supported = sup == 1
	return p, true, nil
}

func (b *Blackboard) ListAgentEffortProbes(profileID string) ([]AgentEffortProbe, error) {
	rows, err := b.db.Query(`SELECT profile_id, format, model, key_hash, effort, thinking_type, supported, detail, checked_at
		FROM agent_model_effort_probes WHERE profile_id=? ORDER BY checked_at DESC`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentEffortProbe
	for rows.Next() {
		var p AgentEffortProbe
		var sup int
		if err := rows.Scan(&p.ProfileID, &p.Format, &p.Model, &p.KeyHash, &p.Effort, &p.ThinkingType, &sup, &p.Detail, &p.CheckedAt); err != nil {
			return nil, err
		}
		p.Supported = sup == 1
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---- optional raw model records ----

type AgentModelRecord struct {
	ID        int64  `json:"id"`
	SessionID string `json:"session_id"`
	RunID     string `json:"run_id"`
	ProfileID string `json:"profile_id"`
	Model     string `json:"model"`
	Kind      string `json:"kind"`
	Request   string `json:"request"`
	Response  string `json:"response"`
	Truncated bool   `json:"truncated"`
	Redacted  bool   `json:"redacted"`
	CreatedAt int64  `json:"created_at"`
}

func (b *Blackboard) InsertAgentModelRecord(r AgentModelRecord) error {
	if r.CreatedAt == 0 {
		r.CreatedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT INTO agent_model_records(session_id, run_id, profile_id, model, kind, request, response, truncated, redacted, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, r.SessionID, r.RunID, r.ProfileID, r.Model, r.Kind, r.Request, r.Response,
		boolInt(r.Truncated), boolInt(r.Redacted), r.CreatedAt)
	return err
}

func (b *Blackboard) ListAgentModelRecords(sessionID string, limit int) ([]AgentModelRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT id, session_id, run_id, profile_id, model, kind, request, response, truncated, redacted, created_at FROM agent_model_records`
	args := []any{}
	if strings.TrimSpace(sessionID) != "" {
		query += ` WHERE session_id=?`
		args = append(args, sessionID)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := b.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentModelRecord
	for rows.Next() {
		var r AgentModelRecord
		var trunc, red int
		if err := rows.Scan(&r.ID, &r.SessionID, &r.RunID, &r.ProfileID, &r.Model, &r.Kind, &r.Request, &r.Response, &trunc, &red, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.Truncated = trunc == 1
		r.Redacted = red == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (b *Blackboard) PruneAgentModelRecords(maxRows int) error {
	if maxRows <= 0 {
		return nil
	}
	_, err := b.db.Exec(`DELETE FROM agent_model_records WHERE id NOT IN (SELECT id FROM agent_model_records ORDER BY id DESC LIMIT ?)`, maxRows)
	return err
}

// ---- approval side questions (/btw) ----

type AgentSideQuestion struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	ApprovalID  string `json:"approval_id"`
	RunID       string `json:"run_id"`
	Question    string `json:"question"`
	Answer      string `json:"answer"`
	Status      string `json:"status"`
	Error       string `json:"error"`
	Model       string `json:"model"`
	UsageJSON   string `json:"usage_json"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
	CompletedAt int64  `json:"completed_at"`
}

const agentSideQuestionCols = `id, session_id, approval_id, run_id, question, answer, status, error, model, usage_json, created_at, updated_at, completed_at`

func scanAgentSideQuestion(sc interface{ Scan(...any) error }) (AgentSideQuestion, error) {
	var q AgentSideQuestion
	err := sc.Scan(&q.ID, &q.SessionID, &q.ApprovalID, &q.RunID, &q.Question, &q.Answer, &q.Status, &q.Error,
		&q.Model, &q.UsageJSON, &q.CreatedAt, &q.UpdatedAt, &q.CompletedAt)
	return q, err
}

func (b *Blackboard) CreateAgentSideQuestion(q AgentSideQuestion) error {
	now := time.Now().Unix()
	if q.CreatedAt == 0 {
		q.CreatedAt = now
	}
	if q.UpdatedAt == 0 {
		q.UpdatedAt = now
	}
	if q.Status == "" {
		q.Status = "queued"
	}
	if q.UsageJSON == "" {
		q.UsageJSON = "{}"
	}
	_, err := b.db.Exec(`INSERT INTO agent_side_questions(id, session_id, approval_id, run_id, question, answer, status, error, model, usage_json, created_at, updated_at, completed_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, q.ID, q.SessionID, q.ApprovalID, q.RunID, q.Question, q.Answer, q.Status,
		q.Error, q.Model, q.UsageJSON, q.CreatedAt, q.UpdatedAt, q.CompletedAt)
	return err
}

func (b *Blackboard) GetAgentSideQuestion(id string) (AgentSideQuestion, bool, error) {
	q, err := scanAgentSideQuestion(b.db.QueryRow(`SELECT `+agentSideQuestionCols+` FROM agent_side_questions WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentSideQuestion{}, false, nil
	}
	if err != nil {
		return AgentSideQuestion{}, false, err
	}
	return q, true, nil
}

func (b *Blackboard) ListAgentSideQuestions(sessionID string, limit int) ([]AgentSideQuestion, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := b.db.Query(`SELECT `+agentSideQuestionCols+` FROM agent_side_questions WHERE session_id=? ORDER BY created_at DESC, rowid DESC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentSideQuestion
	for rows.Next() {
		q, err := scanAgentSideQuestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (b *Blackboard) UpdateAgentSideQuestion(q AgentSideQuestion) error {
	q.UpdatedAt = time.Now().Unix()
	if q.CompletedAt == 0 && (q.Status == "completed" || q.Status == "failed" || q.Status == "cancelled" || q.Status == "timeout") {
		q.CompletedAt = q.UpdatedAt
	}
	_, err := b.db.Exec(`UPDATE agent_side_questions SET approval_id=?, question=?, answer=?, status=?, error=?, model=?, usage_json=?, updated_at=?, completed_at=? WHERE id=?`,
		q.ApprovalID, q.Question, q.Answer, q.Status, q.Error, q.Model, q.UsageJSON, q.UpdatedAt, q.CompletedAt, q.ID)
	return err
}

// ---- archives ----

type AgentArchive struct {
	ID            string `json:"id"`
	SessionID     string `json:"session_id"`
	RootSessionID string `json:"root_session_id"`
	Reason        string `json:"reason"`
	Filename      string `json:"filename"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256"`
	ItemCount     int    `json:"item_count"`
	CreatedAt     int64  `json:"created_at"`
}

const agentArchiveCols = `id, session_id, root_session_id, reason, filename, size_bytes, sha256, item_count, created_at`

func (b *Blackboard) InsertAgentArchive(a AgentArchive) error {
	if a.CreatedAt == 0 {
		a.CreatedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT INTO agent_archives(id, session_id, root_session_id, reason, filename, size_bytes, sha256, item_count, created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, a.ID, a.SessionID, a.RootSessionID, a.Reason, a.Filename, a.SizeBytes, a.SHA256, a.ItemCount, a.CreatedAt)
	return err
}

func (b *Blackboard) ListAgentArchives(sessionID string) ([]AgentArchive, error) {
	query := `SELECT ` + agentArchiveCols + ` FROM agent_archives`
	args := []any{}
	if strings.TrimSpace(sessionID) != "" {
		query += ` WHERE session_id=?`
		args = append(args, sessionID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT 200`
	rows, err := b.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentArchive
	for rows.Next() {
		a, err := scanAgentArchive(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func scanAgentArchive(sc interface{ Scan(...any) error }) (AgentArchive, error) {
	var a AgentArchive
	err := sc.Scan(&a.ID, &a.SessionID, &a.RootSessionID, &a.Reason, &a.Filename, &a.SizeBytes, &a.SHA256, &a.ItemCount, &a.CreatedAt)
	return a, err
}

func (b *Blackboard) GetAgentArchive(id string) (AgentArchive, bool, error) {
	a, err := scanAgentArchive(b.db.QueryRow(`SELECT `+agentArchiveCols+` FROM agent_archives WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentArchive{}, false, nil
	}
	if err != nil {
		return AgentArchive{}, false, err
	}
	return a, true, nil
}

func (b *Blackboard) DeleteAgentArchive(id string) error {
	_, err := b.db.Exec(`DELETE FROM agent_archives WHERE id=?`, id)
	return err
}

// DeleteAgentSideQuestions removes one session's side-question history.
func (b *Blackboard) DeleteAgentSideQuestions(sessionID string) error {
	_, err := b.db.Exec(`DELETE FROM agent_side_questions WHERE session_id=?`, sessionID)
	return err
}
