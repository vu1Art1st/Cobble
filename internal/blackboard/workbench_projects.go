package blackboard

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// This file owns the durable Workbench Project/WorkbenchChallenge domain tables that the
// Workbench BFF previously owned alone (backend Phase 3A). Cobble core is the
// fact source; the BFF keeps only a replayable projection.
//
// Naming note: core already has a runtime `challenges` table keyed by platform
// `pid` (round generation, status, abandon reason). The Workbench domain uses
// stable `prj_`/`chal_` identities and therefore gets its own table names so the
// runtime table keeps its exact semantics.

const workbenchSchemaVersion = "14"

const workbenchDomainSchema = `
CREATE TABLE IF NOT EXISTS projects (
    id                 TEXT PRIMARY KEY,
    schema_version     TEXT NOT NULL DEFAULT '1.0',
    name               TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 160),
    description        TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 8000),
    status             TEXT NOT NULL CHECK (status IN ('active', 'archived')),
    environment        TEXT NOT NULL CHECK (environment IN ('production', 'test')),
    default_model_id   TEXT NOT NULL DEFAULT '',
    default_agent_id   TEXT NOT NULL DEFAULT '',
    default_case_id    TEXT NOT NULL DEFAULT '',
    source             TEXT NOT NULL
        CHECK (source IN ('platform', 'local', 'import', 'legacy_case_projection')),
    external_id        TEXT NOT NULL DEFAULT '',
    source_id          TEXT NOT NULL,
    source_hash        TEXT NOT NULL
        CHECK (length(source_hash) = 64 AND source_hash NOT GLOB '*[^0-9a-f]*'),
    projection_version TEXT NOT NULL,
    revision           INTEGER NOT NULL CHECK (revision > 0),
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    UNIQUE (environment, source, source_id)
);

CREATE INDEX IF NOT EXISTS idx_projects_environment_updated
    ON projects (environment, updated_at DESC);

CREATE TABLE IF NOT EXISTS workbench_challenges (
    id                     TEXT PRIMARY KEY,
    schema_version         TEXT NOT NULL DEFAULT '1.0',
    project_id             TEXT NOT NULL REFERENCES projects (id),
    environment            TEXT NOT NULL CHECK (environment IN ('production', 'test')),
    source                 TEXT NOT NULL
        CHECK (source IN ('platform', 'local', 'import', 'legacy_case_projection')),
    external_id            TEXT NOT NULL DEFAULT '',
    title                  TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    category               TEXT NOT NULL DEFAULT '' CHECK (length(category) <= 128),
    description            TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 64000),
    score                  INTEGER NOT NULL DEFAULT 0 CHECK (score >= 0),
    status                 TEXT NOT NULL CHECK (status IN ('unseen', 'active', 'solved', 'failed', 'archived')),
    flag_format            TEXT NOT NULL DEFAULT '' CHECK (length(flag_format) <= 1000),
    submission_policy_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(submission_policy_json)),
    source_id              TEXT NOT NULL,
    source_hash            TEXT NOT NULL
        CHECK (length(source_hash) = 64 AND source_hash NOT GLOB '*[^0-9a-f]*'),
    projection_version     TEXT NOT NULL,
    revision               INTEGER NOT NULL CHECK (revision > 0),
    created_at             TEXT NOT NULL,
    updated_at             TEXT NOT NULL,
    UNIQUE (environment, source, project_id, source_id)
);

CREATE INDEX IF NOT EXISTS idx_workbench_challenges_project_updated
    ON workbench_challenges (environment, project_id, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_workbench_challenges_status_updated
    ON workbench_challenges (environment, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS workbench_challenge_attachments (
    id            TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL DEFAULT '1.0',
    challenge_id  TEXT NOT NULL REFERENCES workbench_challenges (id) ON DELETE CASCADE,
    artifact_id   TEXT NOT NULL,
    filename      TEXT NOT NULL CHECK (length(trim(filename)) BETWEEN 1 AND 512),
    ordinal       INTEGER NOT NULL CHECK (ordinal >= 0),
    created_at    TEXT NOT NULL,
    UNIQUE (challenge_id, artifact_id),
    UNIQUE (challenge_id, ordinal)
);

CREATE INDEX IF NOT EXISTS idx_workbench_attachments_challenge
    ON workbench_challenge_attachments (challenge_id, ordinal);

CREATE TABLE IF NOT EXISTS workbench_case_scopes (
    challenge_id TEXT NOT NULL REFERENCES workbench_challenges (id) ON DELETE CASCADE,
    case_id      TEXT NOT NULL,
    project_id   TEXT NOT NULL REFERENCES projects (id),
    environment  TEXT NOT NULL CHECK (environment IN ('production', 'test')),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    PRIMARY KEY (challenge_id, case_id)
);

CREATE INDEX IF NOT EXISTS idx_workbench_case_scopes_case
    ON workbench_case_scopes (case_id);

CREATE INDEX IF NOT EXISTS idx_workbench_case_scopes_project
    ON workbench_case_scopes (environment, project_id, case_id);

CREATE TABLE IF NOT EXISTS workbench_domain_events (
    seq          INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id     TEXT NOT NULL UNIQUE,
    stream_epoch TEXT NOT NULL,
    type         TEXT NOT NULL,
    scope_kind   TEXT NOT NULL CHECK (scope_kind IN ('project', 'challenge', 'case')),
    scope_id     TEXT NOT NULL,
    project_id   TEXT NOT NULL DEFAULT '',
    environment  TEXT NOT NULL DEFAULT '',
    payload      TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(payload)),
    created_at   TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_workbench_domain_events_scope
    ON workbench_domain_events (scope_kind, scope_id, seq);
`

// Project is one durable Workbench project.
type Project struct {
	ID                string `json:"id"`
	SchemaVersion     string `json:"schema_version"`
	Name              string `json:"name"`
	Description       string `json:"description"`
	Status            string `json:"status"`
	Environment       string `json:"environment"`
	DefaultModelID    string `json:"default_model_id"`
	DefaultAgentID    string `json:"default_agent_id"`
	DefaultCaseID     string `json:"default_case_id"`
	Source            string `json:"source"`
	ExternalID        string `json:"external_id"`
	SourceID          string `json:"source_id"`
	SourceHash        string `json:"source_hash"`
	ProjectionVersion string `json:"projection_version"`
	Revision          int64  `json:"revision"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

// WorkbenchChallenge is one durable Workbench challenge.
type WorkbenchChallenge struct {
	ID                   string `json:"id"`
	SchemaVersion        string `json:"schema_version"`
	ProjectID            string `json:"project_id"`
	Environment          string `json:"environment"`
	Source               string `json:"source"`
	ExternalID           string `json:"external_id"`
	Title                string `json:"title"`
	Category             string `json:"category"`
	Description          string `json:"description"`
	Score                int64  `json:"score"`
	Status               string `json:"status"`
	FlagFormat           string `json:"flag_format"`
	SubmissionPolicyJSON string `json:"submission_policy_json"`
	SourceID             string `json:"source_id"`
	SourceHash           string `json:"source_hash"`
	ProjectionVersion    string `json:"projection_version"`
	Revision             int64  `json:"revision"`
	CreatedAt            string `json:"created_at"`
	UpdatedAt            string `json:"updated_at"`
}

// WorkbenchChallengeAttachment links a challenge to one stored artifact.
type WorkbenchChallengeAttachment struct {
	ID            string `json:"id"`
	SchemaVersion string `json:"schema_version"`
	ChallengeID   string `json:"challenge_id"`
	ArtifactID    string `json:"artifact_id"`
	Filename      string `json:"filename"`
	Ordinal       int64  `json:"ordinal"`
	CreatedAt     string `json:"created_at"`
}

// WorkbenchCaseScope maps one case id onto its owning challenge scope.
type WorkbenchCaseScope struct {
	ChallengeID string `json:"challenge_id"`
	CaseID      string `json:"case_id"`
	ProjectID   string `json:"project_id"`
	Environment string `json:"environment"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// DomainEvent is one append-only Workbench domain event emitted by Cobble core.
type DomainEvent struct {
	Seq         int64  `json:"seq"`
	EventID     string `json:"event_id"`
	StreamEpoch string `json:"stream_epoch"`
	Type        string `json:"type"`
	ScopeKind   string `json:"scope_kind"`
	ScopeID     string `json:"scope_id"`
	ProjectID   string `json:"project_id"`
	Environment string `json:"environment"`
	Payload     string `json:"payload"`
	CreatedAt   string `json:"created_at"`
}

// WorkbenchNow renders the shared RFC3339 millisecond UTC timestamp format.
func WorkbenchNow() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func (b *Blackboard) migrateV14() error {
	if _, err := b.db.Exec(workbenchDomainSchema); err != nil {
		return fmt.Errorf("migrate v14 workbench domain: %w", err)
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, workbenchSchemaVersion); err != nil {
		return err
	}
	return nil
}

const projectColumns = `id, schema_version, name, description, status, environment,
	default_model_id, default_agent_id, default_case_id, source, external_id,
	source_id, source_hash, projection_version, revision, created_at, updated_at`

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var p Project
	err := row.Scan(&p.ID, &p.SchemaVersion, &p.Name, &p.Description, &p.Status, &p.Environment,
		&p.DefaultModelID, &p.DefaultAgentID, &p.DefaultCaseID, &p.Source, &p.ExternalID,
		&p.SourceID, &p.SourceHash, &p.ProjectionVersion, &p.Revision, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

// InsertProject inserts one project row.
func (b *Blackboard) InsertProject(p Project) error {
	_, err := b.db.Exec(`INSERT INTO projects (`+projectColumns+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, defaultSchemaVersion(p.SchemaVersion), p.Name, p.Description, p.Status, p.Environment,
		p.DefaultModelID, p.DefaultAgentID, p.DefaultCaseID, p.Source, p.ExternalID,
		p.SourceID, p.SourceHash, p.ProjectionVersion, p.Revision, p.CreatedAt, p.UpdatedAt)
	return err
}

// UpdateProject updates one project row by id.
func (b *Blackboard) UpdateProject(p Project) error {
	_, err := b.db.Exec(`UPDATE projects SET
		schema_version=?, name=?, description=?, status=?, environment=?,
		default_model_id=?, default_agent_id=?, default_case_id=?, source=?, external_id=?,
		source_id=?, source_hash=?, projection_version=?, revision=?, created_at=?, updated_at=?
		WHERE id=?`,
		defaultSchemaVersion(p.SchemaVersion), p.Name, p.Description, p.Status, p.Environment,
		p.DefaultModelID, p.DefaultAgentID, p.DefaultCaseID, p.Source, p.ExternalID,
		p.SourceID, p.SourceHash, p.ProjectionVersion, p.Revision, p.CreatedAt, p.UpdatedAt, p.ID)
	return err
}

// GetProject reads one project by id.
func (b *Blackboard) GetProject(id string) (Project, bool, error) {
	row := b.db.QueryRow(`SELECT `+projectColumns+` FROM projects WHERE id=?`, id)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, false, nil
	}
	if err != nil {
		return Project{}, false, err
	}
	return p, true, nil
}

// GetProjectBySource reads the project that owns one (environment, source, source_id) identity.
func (b *Blackboard) GetProjectBySource(environment, source, sourceID string) (Project, bool, error) {
	row := b.db.QueryRow(`SELECT `+projectColumns+`
		FROM projects WHERE environment=? AND source=? AND source_id=?`, environment, source, sourceID)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, false, nil
	}
	if err != nil {
		return Project{}, false, err
	}
	return p, true, nil
}

// ListProjects lists projects for one environment ordered by most recent update.
func (b *Blackboard) ListProjects(environment string) ([]Project, error) {
	rows, err := b.db.Query(`SELECT `+projectColumns+`
		FROM projects WHERE environment=? ORDER BY updated_at DESC, id`, environment)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Project, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// DeleteProject removes one project row.
func (b *Blackboard) DeleteProject(id string) error {
	_, err := b.db.Exec(`DELETE FROM projects WHERE id=?`, id)
	return err
}

// CountProjects counts projects for one environment.
func (b *Blackboard) CountProjects(environment string) (int64, error) {
	var n int64
	err := b.db.QueryRow(`SELECT count(*) FROM projects WHERE environment=?`, environment).Scan(&n)
	return n, err
}

const workbenchChallengeColumns = `id, schema_version, project_id, environment, source, external_id,
	title, category, description, score, status, flag_format, submission_policy_json,
	source_id, source_hash, projection_version, revision, created_at, updated_at`

func scanWorkbenchChallenge(row interface{ Scan(...any) error }) (WorkbenchChallenge, error) {
	var c WorkbenchChallenge
	err := row.Scan(&c.ID, &c.SchemaVersion, &c.ProjectID, &c.Environment, &c.Source, &c.ExternalID,
		&c.Title, &c.Category, &c.Description, &c.Score, &c.Status, &c.FlagFormat, &c.SubmissionPolicyJSON,
		&c.SourceID, &c.SourceHash, &c.ProjectionVersion, &c.Revision, &c.CreatedAt, &c.UpdatedAt)
	if c.SubmissionPolicyJSON == "" {
		c.SubmissionPolicyJSON = "{}"
	}
	return c, err
}

// InsertWorkbenchChallenge inserts one challenge row.
func (b *Blackboard) InsertWorkbenchChallenge(c WorkbenchChallenge) error {
	_, err := b.db.Exec(`INSERT INTO workbench_challenges (`+workbenchChallengeColumns+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, defaultSchemaVersion(c.SchemaVersion), c.ProjectID, c.Environment, c.Source, c.ExternalID,
		c.Title, c.Category, c.Description, c.Score, c.Status, c.FlagFormat, defaultJSON(c.SubmissionPolicyJSON),
		c.SourceID, c.SourceHash, c.ProjectionVersion, c.Revision, c.CreatedAt, c.UpdatedAt)
	return err
}

// UpdateWorkbenchChallenge updates one challenge row by id.
func (b *Blackboard) UpdateWorkbenchChallenge(c WorkbenchChallenge) error {
	_, err := b.db.Exec(`UPDATE workbench_challenges SET
		schema_version=?, project_id=?, environment=?, source=?, external_id=?,
		title=?, category=?, description=?, score=?, status=?, flag_format=?, submission_policy_json=?,
		source_id=?, source_hash=?, projection_version=?, revision=?, created_at=?, updated_at=?
		WHERE id=?`,
		defaultSchemaVersion(c.SchemaVersion), c.ProjectID, c.Environment, c.Source, c.ExternalID,
		c.Title, c.Category, c.Description, c.Score, c.Status, c.FlagFormat, defaultJSON(c.SubmissionPolicyJSON),
		c.SourceID, c.SourceHash, c.ProjectionVersion, c.Revision, c.CreatedAt, c.UpdatedAt, c.ID)
	return err
}

// GetWorkbenchChallenge reads one challenge by id.
func (b *Blackboard) GetWorkbenchChallenge(id string) (WorkbenchChallenge, bool, error) {
	row := b.db.QueryRow(`SELECT `+workbenchChallengeColumns+` FROM workbench_challenges WHERE id=?`, id)
	c, err := scanWorkbenchChallenge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkbenchChallenge{}, false, nil
	}
	if err != nil {
		return WorkbenchChallenge{}, false, err
	}
	return c, true, nil
}

// GetWorkbenchChallengeBySource reads the challenge for one (environment, source, project, source_id) identity.
func (b *Blackboard) GetWorkbenchChallengeBySource(environment, source, projectID, sourceID string) (WorkbenchChallenge, bool, error) {
	row := b.db.QueryRow(`SELECT `+workbenchChallengeColumns+`
		FROM workbench_challenges WHERE environment=? AND source=? AND project_id=? AND source_id=?`,
		environment, source, projectID, sourceID)
	c, err := scanWorkbenchChallenge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkbenchChallenge{}, false, nil
	}
	if err != nil {
		return WorkbenchChallenge{}, false, err
	}
	return c, true, nil
}

// ListWorkbenchChallenges lists challenges for one environment, optionally filtered by project.
func (b *Blackboard) ListWorkbenchChallenges(environment, projectID string) ([]WorkbenchChallenge, error) {
	query := `SELECT ` + workbenchChallengeColumns + ` FROM workbench_challenges WHERE environment=?`
	args := []any{environment}
	if strings.TrimSpace(projectID) != "" {
		query += ` AND project_id=?`
		args = append(args, projectID)
	}
	query += ` ORDER BY updated_at DESC, id`
	rows, err := b.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkbenchChallenge, 0)
	for rows.Next() {
		c, err := scanWorkbenchChallenge(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

// DeleteWorkbenchChallenge removes one challenge row (attachments and scopes included).
func (b *Blackboard) DeleteWorkbenchChallenge(id string) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM workbench_challenge_attachments WHERE challenge_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM workbench_case_scopes WHERE challenge_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM workbench_challenges WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// CountWorkbenchChallenges counts challenges for one environment.
func (b *Blackboard) CountWorkbenchChallenges(environment string) (int64, error) {
	var n int64
	err := b.db.QueryRow(`SELECT count(*) FROM workbench_challenges WHERE environment=?`, environment).Scan(&n)
	return n, err
}

// InsertWorkbenchChallengeAttachment inserts one attachment row.
func (b *Blackboard) InsertWorkbenchChallengeAttachment(a WorkbenchChallengeAttachment) error {
	_, err := b.db.Exec(`INSERT INTO workbench_challenge_attachments
		(id, schema_version, challenge_id, artifact_id, filename, ordinal, created_at)
		VALUES (?,?,?,?,?,?,?)`,
		a.ID, defaultSchemaVersion(a.SchemaVersion), a.ChallengeID, a.ArtifactID, a.Filename, a.Ordinal, a.CreatedAt)
	return err
}

// ListWorkbenchChallengeAttachments lists attachments of one challenge by ordinal.
func (b *Blackboard) ListWorkbenchChallengeAttachments(challengeID string) ([]WorkbenchChallengeAttachment, error) {
	rows, err := b.db.Query(`SELECT id, schema_version, challenge_id, artifact_id, filename, ordinal, created_at
		FROM workbench_challenge_attachments WHERE challenge_id=? ORDER BY ordinal`, challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkbenchChallengeAttachment, 0)
	for rows.Next() {
		var a WorkbenchChallengeAttachment
		if err := rows.Scan(&a.ID, &a.SchemaVersion, &a.ChallengeID, &a.ArtifactID, &a.Filename, &a.Ordinal, &a.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

// ReplaceWorkbenchChallengeAttachments swaps the full attachment set of one challenge.
func (b *Blackboard) ReplaceWorkbenchChallengeAttachments(challengeID string, items []WorkbenchChallengeAttachment) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM workbench_challenge_attachments WHERE challenge_id=?`, challengeID); err != nil {
		return err
	}
	for _, a := range items {
		if _, err := tx.Exec(`INSERT INTO workbench_challenge_attachments
			(id, schema_version, challenge_id, artifact_id, filename, ordinal, created_at)
			VALUES (?,?,?,?,?,?,?)`,
			a.ID, defaultSchemaVersion(a.SchemaVersion), challengeID, a.ArtifactID, a.Filename, a.Ordinal, a.CreatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertWorkbenchCaseScope inserts or re-points one case scope mapping.
func (b *Blackboard) UpsertWorkbenchCaseScope(s WorkbenchCaseScope) error {
	_, err := b.db.Exec(`INSERT INTO workbench_case_scopes
		(challenge_id, case_id, project_id, environment, created_at, updated_at)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT (challenge_id, case_id) DO UPDATE SET
			project_id=excluded.project_id, environment=excluded.environment, updated_at=excluded.updated_at`,
		s.ChallengeID, s.CaseID, s.ProjectID, s.Environment, s.CreatedAt, s.UpdatedAt)
	return err
}

// ListWorkbenchCaseScopes lists case scope mappings of one challenge.
func (b *Blackboard) ListWorkbenchCaseScopes(challengeID string) ([]WorkbenchCaseScope, error) {
	rows, err := b.db.Query(`SELECT challenge_id, case_id, project_id, environment, created_at, updated_at
		FROM workbench_case_scopes WHERE challenge_id=? ORDER BY case_id`, challengeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkbenchCaseScope, 0)
	for rows.Next() {
		var s WorkbenchCaseScope
		if err := rows.Scan(&s.ChallengeID, &s.CaseID, &s.ProjectID, &s.Environment, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

// DeleteWorkbenchCaseScope removes one case scope mapping.
func (b *Blackboard) DeleteWorkbenchCaseScope(challengeID, caseID string) error {
	_, err := b.db.Exec(`DELETE FROM workbench_case_scopes WHERE challenge_id=? AND case_id=?`, challengeID, caseID)
	return err
}

// AppendDomainEvent appends one core-owned Workbench domain event.
func (b *Blackboard) AppendDomainEvent(e DomainEvent) (DomainEvent, error) {
	result, err := b.db.Exec(`INSERT INTO workbench_domain_events
		(event_id, stream_epoch, type, scope_kind, scope_id, project_id, environment, payload, created_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		e.EventID, e.StreamEpoch, e.Type, e.ScopeKind, e.ScopeID, e.ProjectID, e.Environment,
		defaultJSON(e.Payload), e.CreatedAt)
	if err != nil {
		return DomainEvent{}, err
	}
	seq, err := result.LastInsertId()
	if err != nil {
		return DomainEvent{}, err
	}
	e.Seq = seq
	e.Payload = defaultJSON(e.Payload)
	return e, nil
}

// ListDomainEvents replays core domain events after seq.
func (b *Blackboard) ListDomainEvents(afterSeq int64, limit int) ([]DomainEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := b.db.Query(`SELECT seq, event_id, stream_epoch, type, scope_kind, scope_id,
		project_id, environment, payload, created_at
		FROM workbench_domain_events WHERE seq > ? ORDER BY seq LIMIT ?`, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]DomainEvent, 0)
	for rows.Next() {
		var e DomainEvent
		if err := rows.Scan(&e.Seq, &e.EventID, &e.StreamEpoch, &e.Type, &e.ScopeKind, &e.ScopeID,
			&e.ProjectID, &e.Environment, &e.Payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}

// CountDomainEvents counts persisted core domain events.
func (b *Blackboard) CountDomainEvents() (int64, error) {
	var n int64
	err := b.db.QueryRow(`SELECT count(*) FROM workbench_domain_events`).Scan(&n)
	return n, err
}

// ProjectionCounts reports per-table row counts so a rebuild can be reconciled.
func (b *Blackboard) ProjectionCounts(environment string) (map[string]int64, error) {
	counts := map[string]int64{}
	tables := []struct {
		key   string
		query string
		args  []any
	}{
		{"projects", `SELECT count(*) FROM projects WHERE environment=?`, []any{environment}},
		{"challenges", `SELECT count(*) FROM workbench_challenges WHERE environment=?`, []any{environment}},
		{"attachments", `SELECT count(*) FROM workbench_challenge_attachments a
			JOIN workbench_challenges c ON c.id = a.challenge_id WHERE c.environment=?`, []any{environment}},
		{"case_scopes", `SELECT count(*) FROM workbench_case_scopes WHERE environment=?`, []any{environment}},
	}
	for _, t := range tables {
		var n int64
		if err := b.db.QueryRow(t.query, t.args...).Scan(&n); err != nil {
			return nil, err
		}
		counts[t.key] = n
	}
	return counts, nil
}

// DeleteWorkbenchProjection clears every Workbench domain row for one environment
// so a rebuild-from-core-export can be proven. Domain events are append-only and
// intentionally survive a projection delete.
func (b *Blackboard) DeleteWorkbenchProjection(environment string) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []string{
		`DELETE FROM workbench_case_scopes WHERE environment=?`,
		`DELETE FROM workbench_challenge_attachments WHERE challenge_id IN
			(SELECT id FROM workbench_challenges WHERE environment=?)`,
		`DELETE FROM workbench_challenges WHERE environment=?`,
		`DELETE FROM projects WHERE environment=?`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt, environment); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func defaultSchemaVersion(value string) string {
	if strings.TrimSpace(value) == "" {
		return "1.0"
	}
	return value
}

func defaultJSON(value string) string {
	if strings.TrimSpace(value) == "" {
		return "{}"
	}
	return value
}
