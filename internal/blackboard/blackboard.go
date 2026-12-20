// Package blackboard is the SQLite-backed state store: intents with
// claim/requeue/finish semantics, plus challenge/fact/tool-run bookkeeping.
package blackboard

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, no CGO
)

// ErrIntentNotRunning means a terminal update lost a race with abandonment,
// expiry, or another writer. Callers must not persist results from it.
var ErrIntentNotRunning = errors.New("blackboard: intent is not running")

// Intent is a unit of work for the control plane.
type Intent struct {
	ID            int64   `json:"id"`
	ChallengeID   string  `json:"challenge_id,omitempty"`
	Generation    int     `json:"generation,omitempty"`
	Direction     string  `json:"direction,omitempty"` // explore | reason | submit
	Kind          string  `json:"kind"`
	Payload       string  `json:"payload"`
	Status        string  `json:"status"` // pending | running | done | failed | blocked | abandoned | expired
	Attempts      int     `json:"attempts"`
	Result        string  `json:"result,omitempty"`
	Error         string  `json:"error,omitempty"`
	DependsOn     []int64 `json:"depends_on,omitempty"`
	BlockedReason string  `json:"blocked_reason,omitempty"`
	LeaseOwner    string  `json:"lease_owner,omitempty"`
	LeaseUntil    int64   `json:"lease_until,omitempty"`
	CreatedAt     int64   `json:"created_at"`
	UpdatedAt     int64   `json:"updated_at"`
}

// Challenge is one round challenge and its lifecycle state.
type Challenge struct {
	PID            string  `json:"pid"`
	Title          string  `json:"title"`
	Type           string  `json:"type"`
	Score          int     `json:"score"`
	Generation     int     `json:"generation"`
	SecondaryTypes string  `json:"secondary_types,omitempty"`
	TypeConfidence float64 `json:"type_confidence,omitempty"`
	Status         string  `json:"status"` // active | solved | abandoned | expired
	AbandonReason  string  `json:"abandon_reason,omitempty"`
	CreatedAt      int64   `json:"created_at"`
	UpdatedAt      int64   `json:"updated_at"`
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
	ID                 int64  `json:"id"`
	ChallengeID        string `json:"challenge_id"`
	IntentID           int64  `json:"intent_id"`
	Tool               string `json:"tool"`
	ExitCode           int    `json:"exit_code"`
	StdoutBytes        int64  `json:"stdout_bytes"`
	StderrBytes        int64  `json:"stderr_bytes"`
	StderrErrorCount   int    `json:"stderr_error_count"`
	StderrWarningCount int    `json:"stderr_warning_count"`
	ErrorSignature     string `json:"error_signature"`
	RSSKB              int64  `json:"rss_kb"`
	DurationMS         int64  `json:"duration_ms"`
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

// EvidenceEdge links a fact to the raw artifact slice that supports it.
type EvidenceEdge struct {
	ID          int64  `json:"id"`
	ChallengeID string `json:"challenge_id"`
	FactID      int64  `json:"fact_id"`
	ArtifactID  string `json:"artifact_id"`
	ChunkID     int64  `json:"chunk_id,omitempty"`
	StartOffset int    `json:"start_offset,omitempty"`
	EndOffset   int    `json:"end_offset,omitempty"`
	Relation    string `json:"relation"`
	CreatedAt   int64  `json:"created_at"`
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
	CacheObserved    bool   `json:"cache_observed"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	CacheHitTokens   int    `json:"cache_hit_tokens"`
	CacheMissTokens  int    `json:"cache_miss_tokens"`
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

// SelfHealIncident is one deduplicated runtime failure investigation.
type SelfHealIncident struct {
	ID            int64  `json:"id"`
	RoundID       string `json:"round_id"`
	Kind          string `json:"kind"`
	Signature     string `json:"signature"`
	Status        string `json:"status"`
	Trigger       string `json:"trigger"`
	ContextJSON   string `json:"context_json"`
	DiagnosisJSON string `json:"diagnosis_json"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

// SelfHealRepair records one bounded patch/validation attempt.
type SelfHealRepair struct {
	ID               int64  `json:"id"`
	IncidentID       int64  `json:"incident_id"`
	Attempt          int    `json:"attempt"`
	PatchPath        string `json:"patch_path"`
	BackupPath       string `json:"backup_path"`
	ValidationStatus string `json:"validation_status"`
	ValidationLog    string `json:"validation_log"`
	CreatedAt        int64  `json:"created_at"`
}

// Blackboard wraps the SQLite database.
type Blackboard struct {
	db *sql.DB
}

// Open opens (and migrates) the database at path.
func Open(path string) (*Blackboard, error) {
	// The control plane drives core through short-lived processes, so several
	// writers can overlap. A busy timeout makes those writes wait for the lock
	// instead of failing with SQLITE_BUSY.
	dsn := path
	if path != ":memory:" && !strings.Contains(path, "?") {
		dsn = "file:" + path + "?_pragma=busy_timeout(5000)"
	}
	db, err := sql.Open("sqlite", dsn)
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
	versionNumber, _ := strconv.Atoi(version)
	if versionNumber >= 3 {
		if err := b.migrateV5(); err != nil {
			return err
		}
		if err := b.migrateV6(); err != nil {
			return err
		}
		if err := b.migrateV7(); err != nil {
			return err
		}
		if err := b.migrateV8(); err != nil {
			return err
		}
		if err := b.migrateV9(); err != nil {
			return err
		}
		if err := b.migrateV10(); err != nil {
			return err
		}
		if err := b.migrateV11(); err != nil {
			return err
		}
		if err := b.migrateV12(); err != nil {
			return err
		}
		if err := b.migrateV13(); err != nil {
			return err
		}
		if err := b.migrateV14(); err != nil {
			return err
		}
		if err := b.migrateV15(); err != nil {
			return err
		}
		if err := b.migrateV16(); err != nil {
			return err
		}
		if err := b.migrateV17(); err != nil {
			return err
		}
		if err := b.migrateV18(); err != nil {
			return err
		}
		if err := b.migrateV19(); err != nil {
			return err
		}
		if err := b.migrateV20(); err != nil {
			return err
		}
		return b.migrateV21()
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
	if err := b.migrateV5(); err != nil {
		return err
	}
	if err := b.migrateV6(); err != nil {
		return err
	}
	if err := b.migrateV7(); err != nil {
		return err
	}
	if err := b.migrateV8(); err != nil {
		return err
	}
	if err := b.migrateV9(); err != nil {
		return err
	}
	if err := b.migrateV10(); err != nil {
		return err
	}
	if err := b.migrateV11(); err != nil {
		return err
	}
	if err := b.migrateV12(); err != nil {
		return err
	}
	if err := b.migrateV13(); err != nil {
		return err
	}
	if err := b.migrateV14(); err != nil {
		return err
	}
	if err := b.migrateV15(); err != nil {
		return err
	}
	if err := b.migrateV16(); err != nil {
		return err
	}
	if err := b.migrateV17(); err != nil {
		return err
	}
	if err := b.migrateV18(); err != nil {
		return err
	}
	if err := b.migrateV19(); err != nil {
		return err
	}
	if err := b.migrateV20(); err != nil {
		return err
	}
	return b.migrateV21()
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

func (b *Blackboard) migrateV6() error {
	if _, err := b.db.Exec(`CREATE TABLE IF NOT EXISTS tool_runs (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		challenge_id TEXT NOT NULL,
		intent_id    INTEGER NOT NULL,
		tool         TEXT NOT NULL,
		exit_code    INTEGER NOT NULL DEFAULT 0,
		stdout_bytes INTEGER NOT NULL DEFAULT 0,
		stderr_bytes INTEGER NOT NULL DEFAULT 0,
		rss_kb       INTEGER NOT NULL DEFAULT 0,
		duration_ms  INTEGER NOT NULL DEFAULT 0,
		created_at   INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("migrate tool_runs table: %w", err)
	}
	if err := b.ensureColumn("tool_runs", "stderr_error_count", `INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("migrate tool_runs error count: %w", err)
	}
	if err := b.ensureColumn("tool_runs", "stderr_warning_count", `INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("migrate tool_runs warning count: %w", err)
	}
	if err := b.ensureColumn("tool_runs", "error_signature", `TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("migrate tool_runs signature: %w", err)
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS selfheal_incidents (
			id             INTEGER PRIMARY KEY AUTOINCREMENT,
			round_id       TEXT NOT NULL DEFAULT '',
			kind           TEXT NOT NULL,
			signature      TEXT NOT NULL,
			status         TEXT NOT NULL DEFAULT 'open',
			trigger        TEXT NOT NULL DEFAULT '',
			context_json   TEXT NOT NULL DEFAULT '{}',
			diagnosis_json TEXT NOT NULL DEFAULT '{}',
			created_at     INTEGER NOT NULL,
			updated_at     INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_selfheal_incidents_signature ON selfheal_incidents(signature, created_at)`,
		`CREATE TABLE IF NOT EXISTS selfheal_repairs (
			id                INTEGER PRIMARY KEY AUTOINCREMENT,
			incident_id       INTEGER NOT NULL,
			attempt           INTEGER NOT NULL,
			patch_path        TEXT NOT NULL DEFAULT '',
			backup_path       TEXT NOT NULL DEFAULT '',
			validation_status TEXT NOT NULL DEFAULT '',
			validation_log    TEXT NOT NULL DEFAULT '',
			created_at        INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_selfheal_repairs_incident ON selfheal_repairs(incident_id, attempt)`,
		`CREATE INDEX IF NOT EXISTS idx_intents_status_updated ON intents(status, updated_at)`,
		`CREATE INDEX IF NOT EXISTS idx_tool_runs_created ON tool_runs(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_model_calls_created ON model_calls(created_at)`,
		`UPDATE meta SET value='6' WHERE key='schema_version'`,
	}
	for _, stmt := range stmts {
		if _, err := b.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate to v6: %w", err)
		}
	}
	return nil
}

func (b *Blackboard) migrateV7() error {
	columns := []struct {
		name       string
		definition string
	}{
		{"cache_observed", `INTEGER NOT NULL DEFAULT 0`},
		{"cache_read_tokens", `INTEGER NOT NULL DEFAULT 0`},
		{"cache_write_tokens", `INTEGER NOT NULL DEFAULT 0`},
		{"cache_hit_tokens", `INTEGER NOT NULL DEFAULT 0`},
		{"cache_miss_tokens", `INTEGER NOT NULL DEFAULT 0`},
	}
	for _, column := range columns {
		if err := b.ensureColumn("model_calls", column.name, column.definition); err != nil {
			return fmt.Errorf("migrate model_calls %s: %w", column.name, err)
		}
	}
	if _, err := b.db.Exec(`UPDATE meta SET value='7' WHERE key='schema_version'`); err != nil {
		return fmt.Errorf("migrate to v7: %w", err)
	}
	return nil
}

func (b *Blackboard) migrateV8() error {
	if _, err := b.db.Exec(`CREATE TABLE IF NOT EXISTS challenges (
		pid            TEXT PRIMARY KEY,
		title          TEXT NOT NULL DEFAULT '',
		type           TEXT NOT NULL DEFAULT '',
		score          INTEGER NOT NULL DEFAULT 0,
		generation     INTEGER NOT NULL DEFAULT 1,
		status         TEXT NOT NULL DEFAULT 'active',
		abandon_reason TEXT NOT NULL DEFAULT '',
		created_at     INTEGER NOT NULL,
		updated_at     INTEGER NOT NULL
	)`); err != nil {
		return fmt.Errorf("migrate challenges table: %w", err)
	}
	if err := b.ensureColumn("challenges", "generation", `INTEGER NOT NULL DEFAULT 1`); err != nil {
		return fmt.Errorf("migrate challenges generation: %w", err)
	}
	if err := b.ensureColumn("intents", "generation", `INTEGER NOT NULL DEFAULT 1`); err != nil {
		return fmt.Errorf("migrate intents generation: %w", err)
	}
	if _, err := b.db.Exec(`UPDATE meta SET value='8' WHERE key='schema_version'`); err != nil {
		return fmt.Errorf("migrate to v8: %w", err)
	}
	return nil
}

func (b *Blackboard) migrateV9() error {
	columns := []struct {
		table      string
		name       string
		definition string
	}{
		{"intents", "depends_on_json", `TEXT NOT NULL DEFAULT '[]'`},
		{"intents", "blocked_reason", `TEXT NOT NULL DEFAULT ''`},
		{"intents", "lease_owner", `TEXT NOT NULL DEFAULT ''`},
	}
	for _, column := range columns {
		if err := b.ensureColumn(column.table, column.name, column.definition); err != nil {
			return fmt.Errorf("migrate %s.%s: %w", column.table, column.name, err)
		}
	}
	if _, err := b.db.Exec(`UPDATE meta SET value='9' WHERE key='schema_version'`); err != nil {
		return fmt.Errorf("migrate to v9: %w", err)
	}
	return nil
}

func (b *Blackboard) migrateV10() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS evidence_edges (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id TEXT NOT NULL DEFAULT '',
			fact_id      INTEGER NOT NULL,
			artifact_id  TEXT NOT NULL,
			chunk_id     INTEGER NOT NULL DEFAULT 0,
			relation     TEXT NOT NULL DEFAULT 'supports',
			created_at   INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_evidence_edges_fact ON evidence_edges(fact_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_evidence_edges_artifact ON evidence_edges(artifact_id, id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_evidence_edges_unique ON evidence_edges(fact_id, artifact_id, chunk_id, relation)`,
		`UPDATE meta SET value='10' WHERE key='schema_version'`,
	}
	for _, stmt := range stmts {
		if _, err := b.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate to v10: %w", err)
		}
	}
	return nil
}

func (b *Blackboard) migrateV11() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS progress_state (
			challenge_id      TEXT PRIMARY KEY,
			state_json        TEXT NOT NULL DEFAULT '{}',
			first_evidence_at INTEGER NOT NULL DEFAULT 0,
			last_evidence_at  INTEGER NOT NULL DEFAULT 0,
			updated_at        INTEGER NOT NULL
		)`,
		`UPDATE meta SET value='11' WHERE key='schema_version'`,
	}
	for _, stmt := range stmts {
		if _, err := b.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate to v11: %w", err)
		}
	}
	return nil
}

func (b *Blackboard) migrateV12() error {
	if err := b.ensureColumn("challenges", "secondary_types", `TEXT NOT NULL DEFAULT '[]'`); err != nil {
		return fmt.Errorf("migrate challenges secondary_types: %w", err)
	}
	if err := b.ensureColumn("challenges", "type_confidence", `REAL NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("migrate challenges type_confidence: %w", err)
	}
	if _, err := b.db.Exec(`UPDATE meta SET value='12' WHERE key='schema_version'`); err != nil {
		return fmt.Errorf("migrate to v12: %w", err)
	}
	return nil
}

func (b *Blackboard) ensureColumn(table, column, definition string) error {
	rows, err := b.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = b.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + definition)
	return err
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
	return b.AddChallengeIntentGeneration(challengeID, 0, direction, kind, payload, rationale)
}

// AddChallengeIntentGeneration binds an intent to a challenge generation.
// A zero generation resolves the current generation from the challenges table.
func (b *Blackboard) AddChallengeIntentGeneration(challengeID string, generation int, direction, kind, payload, rationale string) (int64, error) {
	return b.AddChallengeIntentDAG(challengeID, generation, direction, kind, payload, rationale, nil)
}

// AddChallengeIntentDAG appends an intent with explicit DB-id dependencies.
func (b *Blackboard) AddChallengeIntentDAG(challengeID string, generation int, direction, kind, payload, rationale string, dependsOn []int64) (int64, error) {
	if payload == "" {
		payload = "{}"
	}
	depsJSON, err := json.Marshal(dependsOn)
	if err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	if challengeID != "" && generation <= 0 {
		err = b.db.QueryRow(`SELECT generation FROM challenges WHERE pid=?`, challengeID).Scan(&generation)
		if errors.Is(err, sql.ErrNoRows) {
			generation = 1
		} else if err != nil {
			return 0, err
		}
	}
	res, err := b.db.Exec(
		`INSERT INTO intents(challenge_id, generation, direction, kind, payload, status, attempts, depends_on_json, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, 'pending', 0, ?, ?, ?)`,
		challengeID, generation, direction, kind, payload, string(depsJSON), now, now)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if rationale != "" && challengeID != "" {
		factResult, err := b.db.Exec(`INSERT INTO facts(challenge_id, content, source, confidence, created_at) VALUES(?, ?, ?, 0.9, ?)`,
			challengeID, "intent#"+fmt.Sprint(id)+" rationale: "+rationale, "model", now)
		if err != nil {
			return id, err
		}
		if factID, err := factResult.LastInsertId(); err == nil && factID > 0 {
			if err := b.autoGraphIntent(challengeID, id, factID); err != nil {
				return id, err
			}
		}
	} else if challengeID != "" {
		if err := b.autoGraphIntent(challengeID, id, 0); err != nil {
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
	return b.ClaimPendingWithLease("", 5*time.Minute)
}

// ClaimPendingWithLease claims the oldest runnable pending intent. An intent
// is runnable only when every dependency is done and its challenge is active.
func (b *Blackboard) ClaimPendingWithLease(owner string, lease time.Duration) (Intent, bool, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return Intent{}, false, err
	}
	defer tx.Rollback()

	now := time.Now().Unix()
	rows, err := tx.Query(`
		SELECT i.id, i.challenge_id, i.generation, i.direction, i.kind, i.payload, i.status, i.attempts,
		       i.result, i.error, i.depends_on_json, i.blocked_reason, i.lease_owner, i.lease_until,
		       i.created_at, i.updated_at
		FROM intents i
		LEFT JOIN challenges c ON c.pid=i.challenge_id
		WHERE i.status='pending'
		  AND (i.challenge_id='' OR (c.pid IS NOT NULL AND c.status='active' AND c.generation=i.generation))
		ORDER BY i.id`)
	if err != nil {
		return Intent{}, false, err
	}
	var pending []Intent
	for rows.Next() {
		it, scanErr := scanIntentRow(rows)
		if scanErr != nil {
			rows.Close()
			return Intent{}, false, scanErr
		}
		pending = append(pending, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Intent{}, false, err
	}
	if err := rows.Close(); err != nil {
		return Intent{}, false, err
	}

	var claimed *Intent
	for i := range pending {
		ready, err := dependenciesDone(tx, pending[i].DependsOn)
		if err != nil {
			return Intent{}, false, err
		}
		if ready {
			claimed = &pending[i]
			break
		}
	}
	if claimed == nil {
		return Intent{}, false, nil
	}
	it := *claimed
	if owner == "" {
		owner = "local"
	}
	leaseUntil := int64(0)
	if lease > 0 {
		leaseUntil = time.Now().Add(lease).Unix()
	}

	res, err := tx.Exec(
		`UPDATE intents SET status='running', attempts=attempts+1, lease_owner=?, lease_until=?, updated_at=?
		 WHERE id=? AND status='pending'`,
		owner, leaseUntil, now, it.ID)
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
	it.LeaseOwner = owner
	it.LeaseUntil = leaseUntil
	return it, true, nil
}

// RenewIntentLease extends a running intent lease owned by the caller.
func (b *Blackboard) RenewIntentLease(id int64, owner string, lease time.Duration) error {
	if owner == "" || lease <= 0 {
		return fmt.Errorf("blackboard: invalid lease renewal")
	}
	now := time.Now()
	res, err := b.db.Exec(`UPDATE intents SET lease_until=?, updated_at=?
		WHERE id=? AND status='running' AND lease_owner=?`,
		now.Add(lease).Unix(), now.Unix(), id, owner)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("blackboard: intent %d lease is no longer owned by %s", id, owner)
	}
	return nil
}

func dependenciesDone(tx *sql.Tx, dependencies []int64) (bool, error) {
	for _, dependency := range dependencies {
		var status string
		err := tx.QueryRow(`SELECT status FROM intents WHERE id=?`, dependency).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if status != "done" {
			return false, nil
		}
	}
	return true, nil
}

// RequeueIntent puts a timed-out intent back to pending for another attempt.
func (b *Blackboard) RequeueIntent(id int64) error {
	_, err := b.db.Exec(`UPDATE intents SET status='pending', lease_owner='', lease_until=0, updated_at=? WHERE id=? AND status='running'`, time.Now().Unix(), id)
	return err
}

// RecoverRunningIntents repairs intents stranded by a killed process. It is
// called at the start of every full round before new work is claimed.
func (b *Blackboard) RecoverRunningIntents(maxAttempts int) (int, int, error) {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	now := time.Now().Unix()
	if _, err := b.db.Exec(`
		UPDATE intents
		SET status='abandoned', error='challenge inactive or generation changed during recovery',
		    lease_owner='', lease_until=0, updated_at=?
		WHERE status='running' AND challenge_id<>''
		  AND NOT EXISTS (
			SELECT 1 FROM challenges c
			WHERE c.pid=intents.challenge_id AND c.status='active' AND c.generation=intents.generation
		  )`, now); err != nil {
		return 0, 0, err
	}
	rows, err := b.db.Query(`SELECT id, attempts FROM intents WHERE status='running' ORDER BY id`)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	requeue := []int64{}
	fail := []int64{}
	for rows.Next() {
		var id int64
		var attempts int
		if err := rows.Scan(&id, &attempts); err != nil {
			return 0, 0, err
		}
		if attempts < maxAttempts {
			requeue = append(requeue, id)
		} else {
			fail = append(fail, id)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, 0, err
	}
	for _, id := range requeue {
		if _, err := b.db.Exec(`UPDATE intents SET status='pending', lease_owner='', lease_until=0, updated_at=? WHERE id=? AND status='running'`, now, id); err != nil {
			return 0, 0, err
		}
	}
	for _, id := range fail {
		if _, err := b.db.Exec(`UPDATE intents SET status='failed', error=?, lease_owner='', lease_until=0, updated_at=? WHERE id=? AND status='running'`, "recovered stranded intent after max attempts", now, id); err != nil {
			return 0, 0, err
		}
		if err := b.blockDependents(id, "dependency failed after crash recovery"); err != nil {
			return 0, 0, err
		}
	}
	return len(requeue), len(fail), nil
}

// FailIntent marks an intent permanently failed with a message.
func (b *Blackboard) FailIntent(id int64, msg string) error {
	res, err := b.db.Exec(`UPDATE intents SET status='failed', error=?, lease_owner='', lease_until=0, updated_at=? WHERE id=? AND status='running'`, msg, time.Now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return b.blockDependents(id, "dependency failed: "+msg)
	}
	return nil
}

// FinishIntent marks an intent done with a JSON result.
func (b *Blackboard) FinishIntent(id int64, result string) error {
	res, err := b.db.Exec(`UPDATE intents SET status='done', result=?, lease_owner='', lease_until=0, updated_at=? WHERE id=? AND status='running'`, result, time.Now().Unix(), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrIntentNotRunning
	}
	return nil
}

// AbandonIntent marks one pending/running intent abandoned.
func (b *Blackboard) AbandonIntent(id int64, reason string) error {
	res, err := b.db.Exec(`UPDATE intents SET status='abandoned', error=?, lease_owner='', lease_until=0, updated_at=? WHERE id=? AND status IN ('pending','running','blocked')`,
		reason, time.Now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return b.blockDependents(id, "dependency abandoned: "+reason)
	}
	return nil
}

// AbandonChallengeIntents marks pending and running intents abandoned.
func (b *Blackboard) AbandonChallengeIntents(challengeID, reason string) error {
	_, err := b.db.Exec(`UPDATE intents SET status='abandoned', error=?, lease_owner='', lease_until=0, updated_at=? WHERE challenge_id=? AND status IN ('pending','running','blocked')`,
		reason, time.Now().Unix(), challengeID)
	return err
}

// ExpireRound marks every unfinished intent expired (round boundary hard stop).
func (b *Blackboard) ExpireRound() error {
	_, err := b.db.Exec(`UPDATE intents SET status='expired', lease_owner='', lease_until=0, updated_at=? WHERE status IN ('pending','running','blocked')`, time.Now().Unix())
	return err
}

// blockDependents marks pending intents whose dependency just failed/abandoned.
func (b *Blackboard) blockDependents(failedID int64, reason string) error {
	frontier := []int64{failedID}
	for len(frontier) > 0 {
		rows, err := b.db.Query(`SELECT id, depends_on_json FROM intents WHERE status='pending'`)
		if err != nil {
			return err
		}
		var blocked []int64
		for rows.Next() {
			var id int64
			var raw string
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return err
			}
			var dependencies []int64
			if raw != "" && raw != "null" && json.Unmarshal([]byte(raw), &dependencies) == nil {
				for _, dependency := range dependencies {
					if containsInt64(frontier, dependency) {
						blocked = append(blocked, id)
						break
					}
				}
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(blocked) == 0 {
			return nil
		}
		now := time.Now().Unix()
		for _, id := range blocked {
			if _, err := b.db.Exec(`UPDATE intents SET status='blocked', blocked_reason=?, updated_at=? WHERE id=? AND status='pending'`,
				reason, now, id); err != nil {
				return err
			}
		}
		frontier = blocked
	}
	return nil
}

func containsInt64(values []int64, target int64) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// ListIntents returns all intents, oldest first.
func (b *Blackboard) ListIntents() ([]Intent, error) {
	rows, err := b.db.Query(`
		SELECT id, challenge_id, generation, direction, kind, payload, status, attempts, result, error,
		       depends_on_json, blocked_reason, lease_owner, lease_until, created_at, updated_at
		FROM intents ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Intent
	for rows.Next() {
		it, err := scanIntentRow(rows)
		if err != nil {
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
	if c.SecondaryTypes == "" {
		c.SecondaryTypes = "[]"
	}
	_, err := b.db.Exec(`
		INSERT INTO challenges(pid, title, type, score, generation, secondary_types, type_confidence, status, created_at, updated_at)
		VALUES(?, ?, ?, ?, 1, ?, ?, 'active', ?, ?)
		ON CONFLICT(pid) DO UPDATE SET
			title=excluded.title, type=excluded.type, score=excluded.score,
			secondary_types=excluded.secondary_types, type_confidence=excluded.type_confidence,
			status=CASE WHEN challenges.status IN ('detail_failed','bootstrap_failed') THEN 'active' ELSE challenges.status END,
			updated_at=excluded.updated_at`,
		c.PID, c.Title, c.Type, c.Score, c.SecondaryTypes, c.TypeConfidence, now, now)
	return err
}

// ListChallengesByStatus returns challenges in the given lifecycle state.
func (b *Blackboard) ListChallengesByStatus(status string) ([]Challenge, error) {
	rows, err := b.db.Query(`SELECT pid, title, type, score, generation, secondary_types, type_confidence,
		status, abandon_reason, created_at, updated_at FROM challenges WHERE status=? ORDER BY pid`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Challenge
	for rows.Next() {
		var c Challenge
		if err := rows.Scan(&c.PID, &c.Title, &c.Type, &c.Score, &c.Generation, &c.SecondaryTypes, &c.TypeConfidence,
			&c.Status, &c.AbandonReason, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetChallenge returns one challenge and whether it exists.
func (b *Blackboard) GetChallenge(pid string) (Challenge, bool, error) {
	var c Challenge
	err := b.db.QueryRow(`SELECT pid, title, type, score, generation, secondary_types, type_confidence,
		status, abandon_reason, created_at, updated_at FROM challenges WHERE pid=?`, pid).
		Scan(&c.PID, &c.Title, &c.Type, &c.Score, &c.Generation, &c.SecondaryTypes, &c.TypeConfidence,
			&c.Status, &c.AbandonReason, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Challenge{}, false, nil
	}
	if err != nil {
		return Challenge{}, false, err
	}
	return c, true, nil
}

var challengeStatusTransitions = map[string]map[string]bool{
	"active":           {"active": true, "solved": true, "abandoned": true, "expired": true, "detail_failed": true, "bootstrap_failed": true},
	"detail_failed":    {"active": true, "expired": true},
	"bootstrap_failed": {"active": true, "abandoned": true, "expired": true},
	"solved":           {"solved": true},
	"abandoned":        {"abandoned": true},
	"expired":          {"expired": true},
}

// MarkChallenge moves a challenge through its bounded lifecycle.
func (b *Blackboard) MarkChallenge(pid, status, reason string) error {
	if _, ok := challengeStatusTransitions[status]; !ok {
		return fmt.Errorf("blackboard: invalid challenge status %q", status)
	}
	var current string
	err := b.db.QueryRow(`SELECT status FROM challenges WHERE pid=?`, pid).Scan(&current)
	if err != nil {
		return err
	}
	if !challengeStatusTransitions[current][status] {
		return fmt.Errorf("blackboard: invalid challenge transition %q -> %q for %s", current, status, pid)
	}
	_, err = b.db.Exec(`UPDATE challenges SET status=?, abandon_reason=?, updated_at=? WHERE pid=?`, status, reason, time.Now().Unix(), pid)
	return err
}

// ---- facts ----

// AddFact records one piece of evidence.
func (b *Blackboard) AddFact(challengeID, content, source string, confidence float64) error {
	_, err := b.AddFactReturningID(challengeID, content, source, confidence)
	return err
}

// AddFactReturningID records one fact and returns its row id for evidence links.
func (b *Blackboard) AddFactReturningID(challengeID, content, source string, confidence float64) (int64, error) {
	res, err := b.db.Exec(`INSERT INTO facts(challenge_id, content, source, confidence, created_at) VALUES(?, ?, ?, ?, ?)`,
		challengeID, content, source, confidence, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := b.autoGraphFact(challengeID, source, id); err != nil {
		return id, err
	}
	return id, nil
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
	rows, err := b.db.Query(`SELECT id, challenge_id, intent_id, tool, exit_code, stdout_bytes, stderr_bytes, stderr_error_count, stderr_warning_count, error_signature, rss_kb, duration_ms FROM tool_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ToolRun
	for rows.Next() {
		var r ToolRun
		if err := rows.Scan(&r.ID, &r.ChallengeID, &r.IntentID, &r.Tool, &r.ExitCode, &r.StdoutBytes, &r.StderrBytes, &r.StderrErrorCount, &r.StderrWarningCount, &r.ErrorSignature, &r.RSSKB, &r.DurationMS); err != nil {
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
		INSERT INTO tool_runs(challenge_id, intent_id, tool, exit_code, stdout_bytes, stderr_bytes,
			stderr_error_count, stderr_warning_count, error_signature, rss_kb, duration_ms, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ChallengeID, r.IntentID, r.Tool, r.ExitCode, r.StdoutBytes, r.StderrBytes,
		r.StderrErrorCount, r.StderrWarningCount, r.ErrorSignature, r.RSSKB, r.DurationMS, time.Now().Unix())
	return err
}

// ListRecentFailedIntents returns failed intents in a bounded time window.
func (b *Blackboard) ListRecentFailedIntents(since time.Time, limit int) ([]Intent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := b.db.Query(`
		SELECT id, challenge_id, generation, direction, kind, payload, status, attempts, result, error,
		       depends_on_json, blocked_reason, lease_owner, lease_until, created_at, updated_at
		FROM intents WHERE status='failed' AND updated_at>=? ORDER BY updated_at DESC LIMIT ?`,
		since.Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIntents(rows)
}

// ListRecentToolErrors returns non-zero exits and classified stderr errors.
func (b *Blackboard) ListRecentToolErrors(since time.Time, limit int) ([]ToolRun, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := b.db.Query(`
		SELECT id, challenge_id, intent_id, tool, exit_code, stdout_bytes, stderr_bytes,
			stderr_error_count, stderr_warning_count, error_signature, rss_kb, duration_ms
		FROM tool_runs
		WHERE created_at>=? AND (exit_code<>0 OR stderr_error_count>0)
		ORDER BY id DESC LIMIT ?`, since.Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ToolRun
	for rows.Next() {
		var r ToolRun
		if err := rows.Scan(&r.ID, &r.ChallengeID, &r.IntentID, &r.Tool, &r.ExitCode,
			&r.StdoutBytes, &r.StderrBytes, &r.StderrErrorCount, &r.StderrWarningCount,
			&r.ErrorSignature, &r.RSSKB, &r.DurationMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountLogIssues returns classified stderr issue totals in a time window.
func (b *Blackboard) CountLogIssues(since time.Time) (errors, warnings int, err error) {
	err = b.db.QueryRow(`
		SELECT COALESCE(SUM(stderr_error_count), 0), COALESCE(SUM(stderr_warning_count), 0)
		FROM tool_runs WHERE created_at>=?`, since.Unix()).Scan(&errors, &warnings)
	return errors, warnings, err
}

// ListRecentModelErrors returns failed model calls in a bounded window.
func (b *Blackboard) ListRecentModelErrors(since time.Time, limit int) ([]ModelCall, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := b.db.Query(`
		SELECT call_id, session_id, challenge_id, phase, prompt_sha256,
			prompt_tokens, completion_tokens, total_tokens,
			cache_observed, cache_read_tokens, cache_write_tokens, cache_hit_tokens, cache_miss_tokens,
			duration_ms, attempts, status, created_at
		FROM model_calls
		WHERE created_at>=? AND status<>'ok'
		ORDER BY created_at DESC LIMIT ?`, since.Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelCall
	for rows.Next() {
		var call ModelCall
		if err := rows.Scan(&call.CallID, &call.SessionID, &call.ChallengeID,
			&call.Phase, &call.PromptSHA256, &call.PromptTokens,
			&call.CompletionTokens, &call.TotalTokens,
			&call.CacheObserved, &call.CacheReadTokens, &call.CacheWriteTokens,
			&call.CacheHitTokens, &call.CacheMissTokens,
			&call.DurationMS, &call.Attempts, &call.Status, &call.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, call)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanIntentRow(scanner rowScanner) (Intent, error) {
	var it Intent
	var dependencies string
	err := scanner.Scan(
		&it.ID, &it.ChallengeID, &it.Generation, &it.Direction, &it.Kind, &it.Payload,
		&it.Status, &it.Attempts, &it.Result, &it.Error, &dependencies,
		&it.BlockedReason, &it.LeaseOwner, &it.LeaseUntil, &it.CreatedAt, &it.UpdatedAt,
	)
	if err != nil {
		return Intent{}, err
	}
	if dependencies != "" && dependencies != "null" {
		if err := json.Unmarshal([]byte(dependencies), &it.DependsOn); err != nil {
			return Intent{}, fmt.Errorf("decode intent %d dependencies: %w", it.ID, err)
		}
	}
	return it, nil
}

func scanIntents(rows *sql.Rows) ([]Intent, error) {
	var out []Intent
	for rows.Next() {
		it, err := scanIntentRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// UpsertSelfHealIncident deduplicates incidents sharing a signature inside the
// configured window and otherwise inserts a new audit row.
func (b *Blackboard) UpsertSelfHealIncident(inc SelfHealIncident, dedupeWindow time.Duration) (int64, bool, error) {
	now := time.Now()
	if dedupeWindow > 0 {
		var id int64
		err := b.db.QueryRow(`
			SELECT id FROM selfheal_incidents
			WHERE signature=? AND created_at>=?
			ORDER BY id DESC LIMIT 1`, inc.Signature, now.Add(-dedupeWindow).Unix()).Scan(&id)
		if err == nil {
			_, updateErr := b.db.Exec(`
				UPDATE selfheal_incidents
				SET trigger=?, context_json=?, updated_at=?
				WHERE id=?`, inc.Trigger, inc.ContextJSON, now.Unix(), id)
			return id, true, updateErr
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, false, err
		}
	}
	if inc.Status == "" {
		inc.Status = "open"
	}
	res, err := b.db.Exec(`
		INSERT INTO selfheal_incidents(round_id, kind, signature, status, trigger, context_json, diagnosis_json, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, '{}', ?, ?)`,
		inc.RoundID, inc.Kind, inc.Signature, inc.Status, inc.Trigger, inc.ContextJSON, now.Unix(), now.Unix())
	if err != nil {
		return 0, false, err
	}
	id, err := res.LastInsertId()
	return id, false, err
}

// UpdateSelfHealIncident persists the latest status and diagnosis.
func (b *Blackboard) UpdateSelfHealIncident(id int64, status, diagnosisJSON, contextJSON string) error {
	_, err := b.db.Exec(`
		UPDATE selfheal_incidents
		SET status=?, diagnosis_json=?, context_json=?, updated_at=?
		WHERE id=?`, status, diagnosisJSON, contextJSON, time.Now().Unix(), id)
	return err
}

// AddSelfHealRepair records one patch attempt.
func (b *Blackboard) AddSelfHealRepair(r SelfHealRepair) (int64, error) {
	res, err := b.db.Exec(`
		INSERT INTO selfheal_repairs(incident_id, attempt, patch_path, backup_path, validation_status, validation_log, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		r.IncidentID, r.Attempt, r.PatchPath, r.BackupPath, r.ValidationStatus, r.ValidationLog, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateSelfHealRepair stores the result of a patch validation.
func (b *Blackboard) UpdateSelfHealRepair(id int64, status, validationLog string) error {
	_, err := b.db.Exec(`
		UPDATE selfheal_repairs SET validation_status=?, validation_log=? WHERE id=?`,
		status, validationLog, id)
	return err
}

// UpdateSelfHealRepairArtifacts records where the diff and original-file
// backup were written after patch preparation.
func (b *Blackboard) UpdateSelfHealRepairArtifacts(id int64, patchPath, backupPath string) error {
	_, err := b.db.Exec(`
		UPDATE selfheal_repairs SET patch_path=?, backup_path=? WHERE id=?`,
		patchPath, backupPath, id)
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

// LinkFactToArtifacts links a fact to every artifact produced by its intent.
func (b *Blackboard) LinkFactToArtifacts(challengeID string, factID, intentID int64) error {
	rows, err := b.db.Query(`SELECT artifact_id FROM artifacts WHERE challenge_id=? AND intent_id=? ORDER BY id`, challengeID, intentID)
	if err != nil {
		return err
	}
	var artifacts []string
	for rows.Next() {
		var artifactID string
		if err := rows.Scan(&artifactID); err != nil {
			rows.Close()
			return err
		}
		artifacts = append(artifacts, artifactID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	now := time.Now().Unix()
	for _, artifactID := range artifacts {
		if _, err := b.db.Exec(`INSERT OR IGNORE INTO evidence_edges(challenge_id, fact_id, artifact_id, chunk_id, relation, created_at)
			VALUES(?, ?, ?, 0, 'produced', ?)`, challengeID, factID, artifactID, now); err != nil {
			return err
		}
		if challenge, found, findErr := b.findWorkbenchChallenge(b.db, challengeID); findErr == nil && found {
			artifact, artifactErr := b.GetArtifact(artifactID)
			if artifactErr == nil {
				identity := strings.TrimSpace(artifact.SHA256)
				if identity == "" {
					identity = artifact.ArtifactID
				}
				payload, _ := json.Marshal(map[string]any{
					"artifact_id": artifact.ArtifactID, "kind": artifact.Kind, "bytes": artifact.Bytes,
				})
				if asset, assetErr := b.UpsertAsset(challengeID, "artifact", identity, artifact.ArtifactID, string(payload)); assetErr == nil {
					_ = b.AnchorAsset(asset.ID, "fact", fmt.Sprint(factID))
				}
				if extractErr := b.extractArtifactAssetsForChallenge(challenge, artifact, factID); extractErr != nil {
					return extractErr
				}
			}
		}
	}
	return nil
}

// LinkFactToMatchingArtifacts links a fact to raw chunks containing needle.
func (b *Blackboard) LinkFactToMatchingArtifacts(challengeID string, factID int64, needle string) error {
	needle = strings.TrimSpace(needle)
	if needle == "" {
		return nil
	}
	rows, err := b.db.Query(`
		SELECT artifact_id, id, start_offset, end_offset, text FROM artifact_chunks
		WHERE challenge_id=? AND instr(lower(text), lower(?)) > 0
		ORDER BY id DESC LIMIT 8`, challengeID, needle)
	if err != nil {
		return err
	}
	type match struct {
		artifactID  string
		chunkID     int64
		startOffset int
		endOffset   int
		text        string
	}
	var matches []match
	for rows.Next() {
		var item match
		if err := rows.Scan(&item.artifactID, &item.chunkID, &item.startOffset, &item.endOffset, &item.text); err != nil {
			rows.Close()
			return err
		}
		matches = append(matches, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	now := time.Now().Unix()
	needleLower := strings.ToLower(needle)
	for _, item := range matches {
		relative := strings.Index(strings.ToLower(item.text), needleLower)
		if relative < 0 {
			continue
		}
		startOffset := item.startOffset + relative
		endOffset := startOffset + len(needle)
		if _, err := b.db.Exec(`INSERT OR IGNORE INTO evidence_edges(
			challenge_id, fact_id, artifact_id, chunk_id, start_offset, end_offset, relation, created_at)
			VALUES(?, ?, ?, ?, ?, ?, 'supports', ?)`,
			challengeID, factID, item.artifactID, item.chunkID, startOffset, endOffset, now); err != nil {
			return err
		}
	}
	return nil
}

// LinkFactToSupportingFacts copies evidence edges from earlier facts that
// contain one of the supplied needles. Tool summaries are generated by the
// worker and linked to their raw artifacts, so a model-proposed final flag can
// inherit that evidence chain when the worker already surfaced the same value.
func (b *Blackboard) LinkFactToSupportingFacts(challengeID string, factID int64, needles []string) error {
	cleaned := make([]string, 0, len(needles))
	seen := make(map[string]bool, len(needles))
	for _, needle := range needles {
		needle = strings.TrimSpace(needle)
		if needle == "" || seen[needle] {
			continue
		}
		seen[needle] = true
		cleaned = append(cleaned, needle)
	}
	if len(cleaned) == 0 {
		return nil
	}

	var query strings.Builder
	query.WriteString(`SELECT DISTINCT e.artifact_id, e.chunk_id, e.start_offset, e.end_offset, e.relation FROM evidence_edges e JOIN facts f ON f.id=e.fact_id WHERE e.challenge_id=? AND e.fact_id<>? AND (`)
	args := make([]any, 0, len(cleaned)+2)
	args = append(args, challengeID, factID)
	for i, needle := range cleaned {
		if i > 0 {
			query.WriteString(" OR ")
		}
		query.WriteString("instr(f.content, ?) > 0")
		args = append(args, needle)
	}
	query.WriteString(") ORDER BY e.id DESC LIMIT 32")

	rows, err := b.db.Query(query.String(), args...)
	if err != nil {
		return err
	}
	type edge struct {
		artifactID  string
		chunkID     int64
		startOffset int
		endOffset   int
		relation    string
	}
	var edges []edge
	for rows.Next() {
		var item edge
		if err := rows.Scan(&item.artifactID, &item.chunkID, &item.startOffset, &item.endOffset, &item.relation); err != nil {
			rows.Close()
			return err
		}
		edges = append(edges, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	now := time.Now().Unix()
	for _, item := range edges {
		relation := item.relation
		if relation == "" {
			relation = "supports"
		}
		if _, err := b.db.Exec(`INSERT OR IGNORE INTO evidence_edges(
			challenge_id, fact_id, artifact_id, chunk_id, start_offset, end_offset, relation, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			challengeID, factID, item.artifactID, item.chunkID, item.startOffset, item.endOffset, relation, now); err != nil {
			return err
		}
	}
	return nil
}

// FactHasEvidence reports whether a fact has at least one raw artifact edge.
func (b *Blackboard) FactHasEvidence(factID int64) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT COUNT(*) FROM evidence_edges WHERE fact_id=?`, factID).Scan(&n)
	return n > 0, err
}

// ListEvidenceEdges returns evidence links for a challenge and/or fact.
func (b *Blackboard) ListEvidenceEdges(challengeID string, factID int64, limit int) ([]EvidenceEdge, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, fact_id, artifact_id, chunk_id, start_offset, end_offset, relation, created_at
		FROM evidence_edges
		WHERE (? = '' OR challenge_id = ?) AND (? = 0 OR fact_id = ?)
		ORDER BY id DESC LIMIT ?`, challengeID, challengeID, factID, factID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EvidenceEdge
	for rows.Next() {
		var edge EvidenceEdge
		if err := rows.Scan(&edge.ID, &edge.ChallengeID, &edge.FactID, &edge.ArtifactID, &edge.ChunkID,
			&edge.StartOffset, &edge.EndOffset, &edge.Relation, &edge.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, edge)
	}
	return out, rows.Err()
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
	_, err := b.db.Exec(`INSERT OR REPLACE INTO model_calls(call_id, session_id, challenge_id, phase, prompt_sha256, prompt_tokens, completion_tokens, total_tokens, cache_observed, cache_read_tokens, cache_write_tokens, cache_hit_tokens, cache_miss_tokens, duration_ms, attempts, status, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.CallID, m.SessionID, m.ChallengeID, m.Phase, m.PromptSHA256, m.PromptTokens, m.CompletionTokens, m.TotalTokens, m.CacheObserved, m.CacheReadTokens, m.CacheWriteTokens, m.CacheHitTokens, m.CacheMissTokens, m.DurationMS, m.Attempts, m.Status, m.CreatedAt)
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
	res, err := b.db.Exec(`INSERT INTO submissions(challenge_id, flag, status, score, created_at) VALUES(?, ?, 'unknown', 0, ?)`,
		challengeID, flag, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateSubmission records the outcome of a submission attempt.
func (b *Blackboard) UpdateSubmission(id int64, status string, score int) error {
	switch status {
	case "accepted", "rejected", "error", "unknown":
	default:
		return fmt.Errorf("blackboard: invalid submission status %q", status)
	}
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

// WasFlagSubmitted reports whether this exact flag received a definitive
// accepted or rejected outcome. Unknown/error attempts stay retryable.
func (b *Blackboard) WasFlagSubmitted(challengeID, flag string) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE challenge_id=? AND flag=? AND status IN ('accepted','rejected')`, challengeID, flag).Scan(&n)
	return n > 0, err
}

// ListSubmissions returns the recent submission ledger for one challenge.
// An empty challengeID lists all challenges.
func (b *Blackboard) ListSubmissions(challengeID string, limit int) ([]Submission, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if challengeID == "" {
		rows, err = b.db.Query(`SELECT id, challenge_id, flag, status, score, created_at FROM submissions ORDER BY id DESC LIMIT ?`, limit)
	} else {
		rows, err = b.db.Query(`SELECT id, challenge_id, flag, status, score, created_at FROM submissions WHERE challenge_id=? ORDER BY id DESC LIMIT ?`, challengeID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Submission
	for rows.Next() {
		var s Submission
		if err := rows.Scan(&s.ID, &s.ChallengeID, &s.Flag, &s.Status, &s.Score, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// LatestAcceptedSubmission returns the newest accepted ledger row for one
// challenge key. It is used by the host-attested acceptance receipt so the
// lookup is never truncated by a list limit.
func (b *Blackboard) LatestAcceptedSubmission(challengeID string) (Submission, bool, error) {
	var s Submission
	err := b.db.QueryRow(`SELECT id, challenge_id, flag, status, score, created_at FROM submissions WHERE challenge_id=? AND status='accepted' ORDER BY id DESC LIMIT 1`, challengeID).
		Scan(&s.ID, &s.ChallengeID, &s.Flag, &s.Status, &s.Score, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Submission{}, false, nil
	}
	if err != nil {
		return Submission{}, false, err
	}
	return s, true, nil
}

// GetSubmission reads one submission ledger row by id.
func (b *Blackboard) GetSubmission(id int64) (Submission, bool, error) {
	var s Submission
	err := b.db.QueryRow(`SELECT id, challenge_id, flag, status, score, created_at FROM submissions WHERE id=?`, id).
		Scan(&s.ID, &s.ChallengeID, &s.Flag, &s.Status, &s.Score, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Submission{}, false, nil
	}
	if err != nil {
		return Submission{}, false, err
	}
	return s, true, nil
}

// FindWorkbenchChallengeByExternalID reads the newest workbench challenge that
// maps to one platform problem id (pid).
func (b *Blackboard) FindWorkbenchChallengeByExternalID(externalID string) (WorkbenchChallenge, bool, error) {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" {
		return WorkbenchChallenge{}, false, nil
	}
	row := b.db.QueryRow(`SELECT `+workbenchChallengeColumns+` FROM workbench_challenges WHERE external_id=? ORDER BY updated_at DESC, id LIMIT 1`, externalID)
	c, err := scanWorkbenchChallenge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkbenchChallenge{}, false, nil
	}
	if err != nil {
		return WorkbenchChallenge{}, false, err
	}
	return c, true, nil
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

// SaveProgressState persists a harness progress snapshot.
func (b *Blackboard) SaveProgressState(challengeID, stateJSON string, firstEvidenceAt, lastEvidenceAt int64) error {
	_, err := b.db.Exec(`
		INSERT INTO progress_state(challenge_id, state_json, first_evidence_at, last_evidence_at, updated_at)
		VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(challenge_id) DO UPDATE SET
			state_json=excluded.state_json,
			first_evidence_at=excluded.first_evidence_at,
			last_evidence_at=excluded.last_evidence_at,
			updated_at=excluded.updated_at`,
		challengeID, stateJSON, firstEvidenceAt, lastEvidenceAt, time.Now().Unix())
	return err
}

// LoadProgressState returns one persisted progress snapshot.
func (b *Blackboard) LoadProgressState(challengeID string) (stateJSON string, firstEvidenceAt, lastEvidenceAt int64, ok bool, err error) {
	err = b.db.QueryRow(`SELECT state_json, first_evidence_at, last_evidence_at FROM progress_state WHERE challenge_id=?`, challengeID).
		Scan(&stateJSON, &firstEvidenceAt, &lastEvidenceAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, 0, false, nil
	}
	if err != nil {
		return "", 0, 0, false, err
	}
	return stateJSON, firstEvidenceAt, lastEvidenceAt, true, nil
}

// MetricsSummary is a compact runtime-quality summary.
type MetricsSummary struct {
	ModelCalls         int      `json:"model_calls"`
	PromptTokens       int      `json:"prompt_tokens"`
	CompletionTokens   int      `json:"completion_tokens"`
	TotalTokens        int      `json:"total_tokens"`
	CacheObservedCalls int      `json:"cache_observed_calls"`
	CacheReadTokens    int      `json:"cache_read_tokens"`
	CacheWriteTokens   int      `json:"cache_write_tokens"`
	CacheHitTokens     int      `json:"cache_hit_tokens"`
	CacheMissTokens    int      `json:"cache_miss_tokens"`
	CacheHitRate       *float64 `json:"cache_hit_rate"`
	ToolMetrics        int      `json:"tool_metrics"`
	YieldedActions     int      `json:"yielded_actions"`
	TotalActions       int      `json:"total_actions"`
}

// MetricsSummary aggregates model and tool metrics.
func (b *Blackboard) MetricsSummary() (MetricsSummary, error) {
	var m MetricsSummary
	if err := b.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0), COALESCE(SUM(total_tokens),0), COALESCE(SUM(cache_observed),0), COALESCE(SUM(cache_read_tokens),0), COALESCE(SUM(cache_write_tokens),0), COALESCE(SUM(cache_hit_tokens),0), COALESCE(SUM(cache_miss_tokens),0) FROM model_calls`).
		Scan(&m.ModelCalls, &m.PromptTokens, &m.CompletionTokens, &m.TotalTokens, &m.CacheObservedCalls, &m.CacheReadTokens, &m.CacheWriteTokens, &m.CacheHitTokens, &m.CacheMissTokens); err != nil {
		return m, err
	}
	if denominator := m.CacheHitTokens + m.CacheMissTokens; denominator > 0 {
		rate := float64(m.CacheHitTokens) / float64(denominator)
		m.CacheHitRate = &rate
	}
	if err := b.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(yielded),0) FROM tool_metrics`).Scan(&m.ToolMetrics, &m.YieldedActions); err != nil {
		return m, err
	}
	m.TotalActions = m.ToolMetrics
	return m, nil
}
