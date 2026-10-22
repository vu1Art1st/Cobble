// Package blackboard is the SQLite-backed state store: intents with
// claim/requeue/finish semantics, plus challenge/fact/tool-run bookkeeping.
package blackboard

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, no CGO
)

// Intent is a unit of work for the control plane.
type Intent struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id,omitempty"`
	Direction   string `json:"direction,omitempty"` // explore | reason | submit
	Kind        string `json:"kind"`
	Payload     string `json:"payload"`
	Status      string `json:"status"` // pending | running | done | failed | abandoned | expired
	Attempts    int    `json:"attempts"`
	Result      string `json:"result,omitempty"`
	Error       string `json:"error,omitempty"`
	LeaseUntil  int64  `json:"lease_until,omitempty"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// Challenge is one round challenge and its lifecycle state.
type Challenge struct {
	PID           string `json:"pid"`
	Title         string `json:"title"`
	Type          string `json:"type"`
	Score         int    `json:"score"`
	Status        string `json:"status"` // active | solved | abandoned | expired
	AbandonReason string `json:"abandon_reason,omitempty"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

// Fact is one piece of evidence about a challenge.
type Fact struct {
	ID          int64   `json:"id"`
	ChallengeID string  `json:"challenge_id"`
	Content     string  `json:"content"`
	Source      string  `json:"source"`
	Confidence  float64 `json:"confidence"`
	CreatedAt   int64   `json:"created_at"`
}

// ToolRun records one worker/tool execution for audit and scheduling.
type ToolRun struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id"`
	IntentID    int64  `json:"intent_id"`
	Tool        string `json:"tool"`
	ExitCode    int    `json:"exit_code"`
	StdoutBytes int64  `json:"stdout_bytes"`
	StderrBytes int64  `json:"stderr_bytes"`
	RSSKB       int64  `json:"rss_kb"`
	DurationMS  int64  `json:"duration_ms"`
}

// Artifact is immutable raw evidence produced by a tool or control action.
type Artifact struct {
	ID          int64  `json:"id"`
	ArtifactID  string `json:"artifact_id"`
	ChallengeID string `json:"challenge_id"`
	IntentID    int64  `json:"intent_id"`
	Kind        string `json:"kind"`
	Path        string `json:"path"`
	SHA256      string `json:"sha256"`
	Bytes       int64  `json:"bytes"`
	Metadata    string `json:"metadata_json"`
	CreatedAt   int64  `json:"created_at"`
}

// ArtifactChunk is a searchable slice of an artifact.
type ArtifactChunk struct {
	ID          int64  `json:"id"`
	ArtifactID  string `json:"artifact_id"`
	ChallengeID string `json:"challenge_id"`
	Ordinal     int    `json:"ordinal"`
	StartOffset int    `json:"start_offset"`
	EndOffset   int    `json:"end_offset"`
	Text        string `json:"text"`
	Tags        string `json:"tags"`
}

// ModelCall records one model request for audit and token metrics.
type ModelCall struct {
	CallID           string `json:"call_id"`
	SessionID        string `json:"session_id"`
	ChallengeID      string `json:"challenge_id"`
	Phase            string `json:"phase"`
	PromptSHA256     string `json:"prompt_sha256"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	DurationMS       int64  `json:"duration_ms"`
	Attempts         int    `json:"attempts"`
	Status           string `json:"status"`
	CreatedAt        int64  `json:"created_at"`
}

// ToolMetric records action yield for progress/dedup analysis.
type ToolMetric struct {
	ID               int64  `json:"id"`
	ChallengeID      string `json:"challenge_id"`
	IntentID         int64  `json:"intent_id"`
	ActionSignature  string `json:"action_signature"`
	Yielded          int    `json:"yielded"`
	NewFactCount     int    `json:"new_fact_count"`
	NewArtifactCount int    `json:"new_artifact_count"`
	CreatedAt        int64  `json:"created_at"`
}

// Blackboard wraps the SQLite database.
type Blackboard struct {
	db *sql.DB
}

// Open opens (and migrates) the database at path.
func Open(path string) (*Blackboard, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Serialize all access: the target box is 1 vCPU and SQLite wins with a
	// single writer anyway.
	db.SetMaxOpenConns(1)
	b := &Blackboard{db: db}
	if err := b.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return b, nil
}

// Close closes the database.
func (b *Blackboard) Close() error { return b.db.Close() }

// v1Schema is the original M0 layout, kept verbatim for in-place upgrades.
const v1Schema = `
CREATE TABLE IF NOT EXISTS intents (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	kind       TEXT    NOT NULL,
	payload    TEXT    NOT NULL DEFAULT '{}',
	status     TEXT    NOT NULL DEFAULT 'pending',
	attempts   INTEGER NOT NULL DEFAULT 0,
	result     TEXT    NOT NULL DEFAULT '',
	error      TEXT    NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_intents_status ON intents(status);
`

// migrate brings any database (fresh or legacy) to the current schema version.
func (b *Blackboard) migrate() error {
	if _, err := b.db.Exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return err
	}
	var version string
	err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := b.db.Exec(`INSERT INTO meta(key, value) VALUES('schema_version', '1')`); err != nil {
			return err
		}
		version = "1"
	} else if err != nil {
		return err
	}
	if version >= "3" {
		return b.migrateV5()
	}

	// Bring the DB to v1 shape (no-op for existing v1 databases).
	if _, err := b.db.Exec(v1Schema); err != nil {
		return err
	}

	// v2: challenge-scoped intents, challenges, facts, tool_runs.
	stmts := []string{
		`ALTER TABLE intents ADD COLUMN challenge_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE intents ADD COLUMN direction TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE intents ADD COLUMN lease_until INTEGER NOT NULL DEFAULT 0`,
		`CREATE TABLE IF NOT EXISTS challenges (
			pid            TEXT PRIMARY KEY,
			title          TEXT NOT NULL DEFAULT '',
			type           TEXT NOT NULL DEFAULT '',
			score          INTEGER NOT NULL DEFAULT 0,
			status         TEXT NOT NULL DEFAULT 'active',
			abandon_reason TEXT NOT NULL DEFAULT '',
			created_at     INTEGER NOT NULL,
			updated_at     INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS facts (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id TEXT NOT NULL,
			content      TEXT NOT NULL,
			source       TEXT NOT NULL DEFAULT '',
			confidence   REAL NOT NULL DEFAULT 0.5,
			created_at   INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_facts_challenge ON facts(challenge_id, id)`,
		`CREATE TABLE IF NOT EXISTS tool_runs (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id TEXT NOT NULL,
			intent_id    INTEGER NOT NULL,
			tool         TEXT NOT NULL,
			exit_code    INTEGER NOT NULL DEFAULT 0,
			stdout_bytes INTEGER NOT NULL DEFAULT 0,
			stderr_bytes INTEGER NOT NULL DEFAULT 0,
			rss_kb       INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0,
			created_at   INTEGER NOT NULL
		)`,
		`UPDATE meta SET value='2' WHERE key='schema_version'`,
	}
	for _, s := range stmts {
		if _, err := b.db.Exec(s); err != nil {
			return fmt.Errorf("migrate to v2: %w", err)
		}
	}
	version = "2"

	// v3: submissions ledger for kill-safe dedup (never resubmit an
	// accepted flag after a crash/restart).
	stmts3 := []string{
		`CREATE TABLE IF NOT EXISTS submissions (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id TEXT NOT NULL,
			flag         TEXT NOT NULL,
			status       TEXT NOT NULL DEFAULT 'submitted',
			score        INTEGER NOT NULL DEFAULT 0,
			created_at   INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_submissions_challenge ON submissions(challenge_id, status)`,
		`UPDATE meta SET value='3' WHERE key='schema_version'`,
	}
	for _, s := range stmts3 {
		if _, err := b.db.Exec(s); err != nil {
			return fmt.Errorf("migrate to v3: %w", err)
		}
	}
	return b.migrateV5()
}

func (b *Blackboard) migrateV5() error {
	if err := b.migrateV4(); err != nil {
		return err
	}
	stmts := []string{
		`CREATE VIRTUAL TABLE IF NOT EXISTS artifact_chunks_fts USING fts5(text, artifact_id UNINDEXED, challenge_id UNINDEXED, tokenize='unicode61')`,
		`INSERT INTO artifact_chunks_fts(rowid, text, artifact_id, challenge_id)
		 SELECT id, text, artifact_id, challenge_id FROM artifact_chunks c
		 WHERE NOT EXISTS (SELECT 1 FROM artifact_chunks_fts f WHERE f.rowid = c.id)`,
		`CREATE TABLE IF NOT EXISTS context_summaries (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id TEXT NOT NULL DEFAULT '',
			session_id   TEXT NOT NULL DEFAULT '',
			source_refs  TEXT NOT NULL DEFAULT '[]',
			summary      TEXT NOT NULL,
			sha256       TEXT NOT NULL DEFAULT '',
			created_at   INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_context_summaries_pid ON context_summaries(challenge_id, created_at)`,
		`CREATE TABLE IF NOT EXISTS memories (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			kind         TEXT NOT NULL DEFAULT '',
			scope        TEXT NOT NULL DEFAULT '',
			content      TEXT NOT NULL,
			source       TEXT NOT NULL DEFAULT '',
			sha256       TEXT NOT NULL DEFAULT '',
			created_at   INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_memories_scope ON memories(scope, created_at)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS memories_fts USING fts5(content, kind UNINDEXED, scope UNINDEXED, tokenize='unicode61')`,
		`UPDATE meta SET value='5' WHERE key='schema_version'`,
	}
	for _, stmt := range stmts {
		if _, err := b.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate to v5: %w", err)
		}
	}
	return nil
}

func (b *Blackboard) migrateV4() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS artifacts (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			artifact_id   TEXT NOT NULL UNIQUE,
			challenge_id  TEXT NOT NULL DEFAULT '',
			intent_id     INTEGER NOT NULL DEFAULT 0,
			kind          TEXT NOT NULL DEFAULT '',
			path          TEXT NOT NULL,
			sha256        TEXT NOT NULL DEFAULT '',
			bytes         INTEGER NOT NULL DEFAULT 0,
			metadata_json TEXT NOT NULL DEFAULT '{}',
			created_at    INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_artifacts_challenge ON artifacts(challenge_id, id)`,
		`CREATE TABLE IF NOT EXISTS artifact_chunks (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			artifact_id   TEXT NOT NULL,
			challenge_id  TEXT NOT NULL DEFAULT '',
			ordinal       INTEGER NOT NULL DEFAULT 0,
			start_offset  INTEGER NOT NULL DEFAULT 0,
			end_offset    INTEGER NOT NULL DEFAULT 0,
			text          TEXT NOT NULL,
			tags          TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_artifact_chunks_artifact ON artifact_chunks(artifact_id, ordinal)`,
		`CREATE INDEX IF NOT EXISTS idx_artifact_chunks_challenge ON artifact_chunks(challenge_id, id)`,
		`CREATE TABLE IF NOT EXISTS model_calls (
			call_id            TEXT PRIMARY KEY,
			session_id         TEXT NOT NULL DEFAULT '',
			challenge_id       TEXT NOT NULL DEFAULT '',
			phase              TEXT NOT NULL DEFAULT '',
			prompt_sha256      TEXT NOT NULL DEFAULT '',
			prompt_tokens      INTEGER NOT NULL DEFAULT 0,
			completion_tokens  INTEGER NOT NULL DEFAULT 0,
			total_tokens       INTEGER NOT NULL DEFAULT 0,
			duration_ms        INTEGER NOT NULL DEFAULT 0,
			attempts           INTEGER NOT NULL DEFAULT 0,
			status             TEXT NOT NULL DEFAULT '',
			created_at         INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_model_calls_challenge ON model_calls(challenge_id, created_at)`,
		`CREATE TABLE IF NOT EXISTS tool_metrics (
			id                 INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id       TEXT NOT NULL DEFAULT '',
			intent_id          INTEGER NOT NULL DEFAULT 0,
			action_signature   TEXT NOT NULL DEFAULT '',
			yielded            INTEGER NOT NULL DEFAULT 0,
			new_fact_count     INTEGER NOT NULL DEFAULT 0,
			new_artifact_count INTEGER NOT NULL DEFAULT 0,
			created_at         INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tool_metrics_challenge ON tool_metrics(challenge_id, created_at)`,
		`UPDATE meta SET value='4' WHERE key='schema_version'`,
	}
	for _, s := range stmts {
		if _, err := b.db.Exec(s); err != nil {
			return fmt.Errorf("migrate to v4: %w", err)
		}
	}
	return nil
}

// ---- intents ----

// AddIntent appends a new pending intent (M0 smoke-test entry point).
func (b *Blackboard) AddIntent(kind, payload string) (int64, error) {
	return b.AddChallengeIntent("", "", kind, payload, "")
}

// AddChallengeIntent appends a model-planned intent bound to a challenge.
func (b *Blackboard) AddChallengeIntent(challengeID, direction, kind, payload, rationale string) (int64, error) {
	if payload == "" {
		payload = "{}"
	}
	now := time.Now().Unix()
	res, err := b.db.Exec(
		`INSERT INTO intents(challenge_id, direction, kind, payload, status, attempts, created_at, updated_at)
		 VALUES(?, ?, ?, ?, 'pending', 0, ?, ?)`,
		challengeID, direction, kind, payload, now, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if rationale != "" && challengeID != "" {
		if _, err := b.db.Exec(`INSERT INTO facts(challenge_id, content, source, confidence, created_at) VALUES(?, ?, ?, 0.9, ?)`,
			challengeID, "intent#"+fmt.Sprint(id)+" rationale: "+rationale, "model", now); err != nil {
			return id, err
		}
	}
	return id, nil
}

// HasPendingIntents reports whether any intent is still waiting to execute.
// The machine uses this to defer model reasoning until a planned batch has
// drained, avoiding a model round-trip after every individual tool.
func (b *Blackboard) HasPendingIntents() (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM intents WHERE status='pending')`).Scan(&n)
	return n == 1, err
}

// ClaimPending atomically moves the oldest pending intent to running and
// returns it with Attempts already incremented. ok=false means no work.
func (b *Blackboard) ClaimPending() (Intent, bool, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return Intent{}, false, err
	}
	defer tx.Rollback()

	var it Intent
	now := time.Now().Unix()
	row := tx.QueryRow(`SELECT id, challenge_id, direction, kind, payload, status, attempts FROM intents WHERE status='pending' ORDER BY id LIMIT 1`)
	err = row.Scan(&it.ID, &it.ChallengeID, &it.Direction, &it.Kind, &it.Payload, &it.Status, &it.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return Intent{}, false, nil
	}
	if err != nil {
		return Intent{}, false, err
	}

	res, err := tx.Exec(
		`UPDATE intents SET status='running', attempts=attempts+1, updated_at=? WHERE id=? AND status='pending'`,
		now, it.ID)
	if err != nil {
		return Intent{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Intent{}, false, err
	}
	if n == 0 {
		return Intent{}, false, nil // lost the race; nothing to do this tick
	}
	if err := tx.Commit(); err != nil {
		return Intent{}, false, err
	}
	it.Status = "running"
	it.Attempts++
	return it, true, nil
}

// RequeueIntent puts a timed-out intent back to pending for another attempt.
func (b *Blackboard) RequeueIntent(id int64) error {
	_, err := b.db.Exec(`UPDATE intents SET status='pending', updated_at=? WHERE id=?`, time.Now().Unix(), id)
	return err
}

// FailIntent marks an intent permanently failed with a message.
func (b *Blackboard) FailIntent(id int64, msg string) error {
	_, err := b.db.Exec(`UPDATE intents SET status='failed', error=?, updated_at=? WHERE id=?`, msg, time.Now().Unix(), id)
	return err
}

// FinishIntent marks an intent done with a JSON result.
func (b *Blackboard) FinishIntent(id int64, result string) error {
	_, err := b.db.Exec(`UPDATE intents SET status='done', result=?, updated_at=? WHERE id=?`, result, time.Now().Unix(), id)
	return err
}

// AbandonChallengeIntents marks all pending intents of a challenge abandoned.
func (b *Blackboard) AbandonChallengeIntents(challengeID, reason string) error {
	_, err := b.db.Exec(`UPDATE intents SET status='abandoned', error=?, updated_at=? WHERE challenge_id=? AND status='pending'`,
		reason, time.Now().Unix(), challengeID)
	return err
}

// ExpireRound marks every pending intent expired (round boundary hard stop).
func (b *Blackboard) ExpireRound() error {
	_, err := b.db.Exec(`UPDATE intents SET status='expired', updated_at=? WHERE status='pending'`, time.Now().Unix())
	return err
}

// ListIntents returns all intents, oldest first.
func (b *Blackboard) ListIntents() ([]Intent, error) {
	rows, err := b.db.Query(`
		SELECT id, challenge_id, direction, kind, payload, status, attempts, result, error, lease_until, created_at, updated_at
		FROM intents ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Intent
	for rows.Next() {
		var it Intent
		if err := rows.Scan(&it.ID, &it.ChallengeID, &it.Direction, &it.Kind, &it.Payload, &it.Status, &it.Attempts, &it.Result, &it.Error, &it.LeaseUntil, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ---- challenges ----

// UpsertChallenge registers or refreshes a challenge from the platform.
func (b *Blackboard) UpsertChallenge(c Challenge) error {
	now := time.Now().Unix()
	_, err := b.db.Exec(`
		INSERT INTO challenges(pid, title, type, score, status, created_at, updated_at)
		VALUES(?, ?, ?, ?, 'active', ?, ?)
		ON CONFLICT(pid) DO UPDATE SET title=excluded.title, type=excluded.type, score=excluded.score, updated_at=excluded.updated_at`,
		c.PID, c.Title, c.Type, c.Score, now, now)
	return err
}

// ListChallengesByStatus returns challenges in the given lifecycle state.
func (b *Blackboard) ListChallengesByStatus(status string) ([]Challenge, error) {
	rows, err := b.db.Query(`SELECT pid, title, type, score, status, abandon_reason, created_at, updated_at FROM challenges WHERE status=? ORDER BY pid`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Challenge
	for rows.Next() {
		var c Challenge
		if err := rows.Scan(&c.PID, &c.Title, &c.Type, &c.Score, &c.Status, &c.AbandonReason, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// MarkChallenge updates a challenge status (solved/abandoned/expired).
func (b *Blackboard) MarkChallenge(pid, status, reason string) error {
	_, err := b.db.Exec(`UPDATE challenges SET status=?, abandon_reason=?, updated_at=? WHERE pid=?`, status, reason, time.Now().Unix(), pid)
	return err
}

// ---- facts ----

// AddFact records one piece of evidence.
func (b *Blackboard) AddFact(challengeID, content, source string, confidence float64) error {
	_, err := b.db.Exec(`INSERT INTO facts(challenge_id, content, source, confidence, created_at) VALUES(?, ?, ?, ?, ?)`,
		challengeID, content, source, confidence, time.Now().Unix())
	return err
}

// ListFacts returns the newest facts for one challenge (id ascending).
func (b *Blackboard) ListFacts(challengeID string, limit int) ([]Fact, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, content, source, confidence, created_at FROM facts WHERE challenge_id=? ORDER BY id DESC LIMIT ?`, challengeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Fact
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.ID, &f.ChallengeID, &f.Content, &f.Source, &f.Confidence, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	// Newest first is better for context trimming; reverse to chronological.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// ListToolRuns returns the most recent audit rows.
func (b *Blackboard) ListToolRuns(limit int) ([]ToolRun, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, intent_id, tool, exit_code, stdout_bytes, stderr_bytes, rss_kb, duration_ms FROM tool_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ToolRun
	for rows.Next() {
		var r ToolRun
		if err := rows.Scan(&r.ID, &r.ChallengeID, &r.IntentID, &r.Tool, &r.ExitCode, &r.StdoutBytes, &r.StderrBytes, &r.RSSKB, &r.DurationMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- tool runs ----

// RecordToolRun persists one execution audit row.
func (b *Blackboard) RecordToolRun(r ToolRun) error {
	_, err := b.db.Exec(`
		INSERT INTO tool_runs(challenge_id, intent_id, tool, exit_code, stdout_bytes, stderr_bytes, rss_kb, duration_ms, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ChallengeID, r.IntentID, r.Tool, r.ExitCode, r.StdoutBytes, r.StderrBytes, r.RSSKB, r.DurationMS, time.Now().Unix())
	return err
}

// CountFacts returns the number of facts for a challenge.
func (b *Blackboard) CountFacts(challengeID string) (int, error) {
	var n int
	err := b.db.QueryRow(`SELECT COUNT(*) FROM facts WHERE challenge_id=?`, challengeID).Scan(&n)
	return n, err
}

// AddArtifact inserts raw evidence metadata and returns its numeric id.
func (b *Blackboard) AddArtifact(a Artifact) (int64, error) {
	if a.CreatedAt == 0 {
		a.CreatedAt = time.Now().Unix()
	}
	if a.Metadata == "" {
		a.Metadata = "{}"
	}
	res, err := b.db.Exec(`INSERT OR IGNORE INTO artifacts(artifact_id, challenge_id, intent_id, kind, path, sha256, bytes, metadata_json, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, a.ArtifactID, a.ChallengeID, a.IntentID, a.Kind, a.Path, a.SHA256, a.Bytes, a.Metadata, a.CreatedAt)
	if err != nil {
		return 0, err
	}
	if id, err := res.LastInsertId(); err == nil && id > 0 {
		return id, nil
	}
	var id int64
	err = b.db.QueryRow(`SELECT id FROM artifacts WHERE artifact_id=?`, a.ArtifactID).Scan(&id)
	return id, err
}

// AddArtifactChunk inserts one searchable chunk.
func (b *Blackboard) AddArtifactChunk(c ArtifactChunk) error {
	res, err := b.db.Exec(`INSERT INTO artifact_chunks(artifact_id, challenge_id, ordinal, start_offset, end_offset, text, tags) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		c.ArtifactID, c.ChallengeID, c.Ordinal, c.StartOffset, c.EndOffset, c.Text, c.Tags)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil && id > 0 {
		_, _ = b.db.Exec(`INSERT INTO artifact_chunks_fts(rowid, text, artifact_id, challenge_id) VALUES(?, ?, ?, ?)`, id, c.Text, c.ArtifactID, c.ChallengeID)
	}
	return nil
}

// ListArtifacts returns recent artifacts for one challenge, newest first.
func (b *Blackboard) ListArtifacts(challengeID string, limit int) ([]Artifact, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := b.db.Query(`SELECT id, artifact_id, challenge_id, intent_id, kind, path, sha256, bytes, metadata_json, created_at FROM artifacts WHERE challenge_id=? ORDER BY id DESC LIMIT ?`, challengeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Artifact
	for rows.Next() {
		var a Artifact
		if err := rows.Scan(&a.ID, &a.ArtifactID, &a.ChallengeID, &a.IntentID, &a.Kind, &a.Path, &a.SHA256, &a.Bytes, &a.Metadata, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetArtifact looks up one artifact by artifact_id.
func (b *Blackboard) GetArtifact(artifactID string) (Artifact, error) {
	var a Artifact
	err := b.db.QueryRow(`SELECT id, artifact_id, challenge_id, intent_id, kind, path, sha256, bytes, metadata_json, created_at FROM artifacts WHERE artifact_id=?`, artifactID).
		Scan(&a.ID, &a.ArtifactID, &a.ChallengeID, &a.IntentID, &a.Kind, &a.Path, &a.SHA256, &a.Bytes, &a.Metadata, &a.CreatedAt)
	return a, err
}

// CountArtifacts returns artifact count for a challenge.
func (b *Blackboard) CountArtifacts(challengeID string) (int, error) {
	var n int
	err := b.db.QueryRow(`SELECT COUNT(*) FROM artifacts WHERE challenge_id=?`, challengeID).Scan(&n)
	return n, err
}

// SearchArtifactChunks returns chunks matching a simple case-insensitive query. Empty query returns latest chunks.
func (b *Blackboard) SearchArtifactChunks(challengeID, query string, limit int) ([]ArtifactChunk, error) {
	return b.SearchArtifactChunksAdvanced(challengeID, query, "", "", 0, limit)
}

// SearchArtifactChunksAdvanced searches chunks with optional tag/artifact filters.
func (b *Blackboard) SearchArtifactChunksAdvanced(challengeID, query, tag, artifactID string, offset, limit int) ([]ArtifactChunk, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	const cols = `id, artifact_id, challenge_id, ordinal, start_offset, end_offset, text, tags`
	var rows *sql.Rows
	var err error
	if query != "" {
		rows, err = b.db.Query(`SELECT c.`+"`id, c.artifact_id, c.challenge_id, c.ordinal, c.start_offset, c.end_offset, c.text, c.tags`"+` FROM artifact_chunks c JOIN artifact_chunks_fts f ON f.rowid=c.id WHERE c.challenge_id=? AND artifact_chunks_fts MATCH ? ORDER BY c.id DESC LIMIT ? OFFSET ?`, challengeID, query, limit*4, offset)
		if err != nil {
			like := "%" + strings.ToLower(query) + "%"
			rows, err = b.db.Query(`SELECT `+cols+` FROM artifact_chunks WHERE challenge_id=? AND lower(text) LIKE ? ORDER BY id DESC LIMIT ? OFFSET ?`, challengeID, like, limit*4, offset)
		}
	} else {
		rows, err = b.db.Query(`SELECT `+cols+` FROM artifact_chunks WHERE challenge_id=? ORDER BY id DESC LIMIT ? OFFSET ?`, challengeID, limit*4, offset)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ArtifactChunk
	for rows.Next() {
		var c ArtifactChunk
		if err := rows.Scan(&c.ID, &c.ArtifactID, &c.ChallengeID, &c.Ordinal, &c.StartOffset, &c.EndOffset, &c.Text, &c.Tags); err != nil {
			return nil, err
		}
		if artifactID != "" && c.ArtifactID != artifactID {
			continue
		}
		if tag != "" && !strings.Contains(","+c.Tags+",", ","+tag+",") {
			continue
		}
		out = append(out, c)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// AddModelCall records one model call metric row.
func (b *Blackboard) AddModelCall(m ModelCall) error {
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT OR REPLACE INTO model_calls(call_id, session_id, challenge_id, phase, prompt_sha256, prompt_tokens, completion_tokens, total_tokens, duration_ms, attempts, status, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.CallID, m.SessionID, m.ChallengeID, m.Phase, m.PromptSHA256, m.PromptTokens, m.CompletionTokens, m.TotalTokens, m.DurationMS, m.Attempts, m.Status, m.CreatedAt)
	return err
}

// AddToolMetric records action yield and stagnation signals.
func (b *Blackboard) AddToolMetric(m ToolMetric) error {
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	_, err := b.db.Exec(`INSERT INTO tool_metrics(challenge_id, intent_id, action_signature, yielded, new_fact_count, new_artifact_count, created_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		m.ChallengeID, m.IntentID, m.ActionSignature, m.Yielded, m.NewFactCount, m.NewArtifactCount, m.CreatedAt)
	return err
}

// ---- submissions ----

// AddSubmission records a flag submission attempt (before sending it).
func (b *Blackboard) AddSubmission(challengeID, flag string) (int64, error) {
	res, err := b.db.Exec(`INSERT INTO submissions(challenge_id, flag, status, score, created_at) VALUES(?, ?, 'submitted', 0, ?)`,
		challengeID, flag, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateSubmission records the outcome of a submission attempt.
func (b *Blackboard) UpdateSubmission(id int64, status string, score int) error {
	_, err := b.db.Exec(`UPDATE submissions SET status=?, score=? WHERE id=?`, status, score, id)
	return err
}

// Submission is one ledger row.
type Submission struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id"`
	Flag        string `json:"flag"`
	Status      string `json:"status"`
	Score       int    `json:"score"`
	CreatedAt   int64  `json:"created_at"`
}

// HasAcceptedSubmission reports whether the challenge already has an accepted
// flag (used to never double-submit after a crash).
func (b *Blackboard) HasAcceptedSubmission(challengeID string) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE challenge_id=? AND status='accepted'`, challengeID).Scan(&n)
	return n > 0, err
}

// WasFlagSubmitted reports whether this exact flag was already tried.
func (b *Blackboard) WasFlagSubmitted(challengeID, flag string) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE challenge_id=? AND flag=?`, challengeID, flag).Scan(&n)
	return n > 0, err
}

// ContextSummary is a persisted, source-linked compression result.
type ContextSummary struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id"`
	SessionID   string `json:"session_id"`
	SourceRefs  string `json:"source_refs"`
	Summary     string `json:"summary"`
	SHA256      string `json:"sha256"`
	CreatedAt   int64  `json:"created_at"`
}

// AddContextSummary stores one context compression result.
func (b *Blackboard) AddContextSummary(s ContextSummary) error {
	if s.CreatedAt == 0 {
		s.CreatedAt = time.Now().Unix()
	}
	if s.SourceRefs == "" {
		s.SourceRefs = "[]"
	}
	_, err := b.db.Exec(`INSERT INTO context_summaries(challenge_id, session_id, source_refs, summary, sha256, created_at) VALUES(?, ?, ?, ?, ?, ?)`,
		s.ChallengeID, s.SessionID, s.SourceRefs, s.Summary, s.SHA256, s.CreatedAt)
	return err
}

// Memory is a long-term, source-linked learning item.
type Memory struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Scope     string `json:"scope"`
	Content   string `json:"content"`
	Source    string `json:"source"`
	SHA256    string `json:"sha256"`
	CreatedAt int64  `json:"created_at"`
}

// AddMemory stores a long-term memory item.
func (b *Blackboard) AddMemory(m Memory) error {
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	res, err := b.db.Exec(`INSERT INTO memories(kind, scope, content, source, sha256, created_at) VALUES(?, ?, ?, ?, ?, ?)`,
		m.Kind, m.Scope, m.Content, m.Source, m.SHA256, m.CreatedAt)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil && id > 0 {
		_, _ = b.db.Exec(`INSERT INTO memories_fts(rowid, content, kind, scope) VALUES(?, ?, ?, ?)`, id, m.Content, m.Kind, m.Scope)
	}
	return nil
}

// SearchMemories searches long-term memories.
func (b *Blackboard) SearchMemories(query, scope string, limit int) ([]Memory, error) {
	if limit <= 0 {
		limit = 10
	}
	var rows *sql.Rows
	var err error
	if query != "" {
		rows, err = b.db.Query(`SELECT m.id, m.kind, m.scope, m.content, m.source, m.sha256, m.created_at FROM memories m JOIN memories_fts f ON f.rowid=m.id WHERE memories_fts MATCH ? AND (? = '' OR m.scope = ?) ORDER BY m.id DESC LIMIT ?`, query, scope, scope, limit)
		if err != nil {
			like := "%" + strings.ToLower(query) + "%"
			rows, err = b.db.Query(`SELECT id, kind, scope, content, source, sha256, created_at FROM memories WHERE lower(content) LIKE ? AND (? = '' OR scope = ?) ORDER BY id DESC LIMIT ?`, like, scope, scope, limit)
		}
	} else {
		rows, err = b.db.Query(`SELECT id, kind, scope, content, source, sha256, created_at FROM memories WHERE (? = '' OR scope = ?) ORDER BY id DESC LIMIT ?`, scope, scope, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Memory
	for rows.Next() {
		var m Memory
		if err := rows.Scan(&m.ID, &m.Kind, &m.Scope, &m.Content, &m.Source, &m.SHA256, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MetricsSummary is a compact runtime-quality summary.
type MetricsSummary struct {
	ModelCalls       int `json:"model_calls"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	ToolMetrics      int `json:"tool_metrics"`
	YieldedActions   int `json:"yielded_actions"`
	TotalActions     int `json:"total_actions"`
}

// MetricsSummary aggregates model and tool metrics.
func (b *Blackboard) MetricsSummary() (MetricsSummary, error) {
	var m MetricsSummary
	if err := b.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0) FROM model_calls`).
		Scan(&m.ModelCalls, &m.PromptTokens, &m.CompletionTokens, &m.TotalTokens); err != nil {
		return m, err
	}
	if err := b.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(yielded),0) FROM tool_metrics`).Scan(&m.ToolMetrics, &m.YieldedActions); err != nil {
		return m, err
	}
	m.TotalActions = m.ToolMetrics
	return m, nil
}

// ListArtifactChunks returns chunks for one artifact in ordinal order.
func (b *Blackboard) ListArtifactChunks(artifactID string, limit, offset int) ([]ArtifactChunk, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := b.db.Query(`SELECT id, artifact_id, challenge_id, ordinal, start_offset, end_offset, text, tags FROM artifact_chunks WHERE artifact_id=? ORDER BY ordinal LIMIT ? OFFSET ?`, artifactID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ArtifactChunk
	for rows.Next() {
		var c ArtifactChunk
		if err := rows.Scan(&c.ID, &c.ArtifactID, &c.ChallengeID, &c.Ordinal, &c.StartOffset, &c.EndOffset, &c.Text, &c.Tags); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
