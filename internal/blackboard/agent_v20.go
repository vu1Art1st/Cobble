package blackboard

// Schema v20 (phase 4): append-only role prompt versions and the core-owned
// challenge materials library. Additive migration only; v17-v19 data stays
// readable. Adapted from/inspired by prtseek v2.1.0 (AGPL-3.0) agent prompt
// versioning and contest library concepts; see docs/licensing/provenance.md.

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const agentV20Schema = `
CREATE TABLE IF NOT EXISTS agent_role_versions (
    id                        INTEGER PRIMARY KEY AUTOINCREMENT,
    role_key                  TEXT NOT NULL,
    version                   INTEGER NOT NULL,
    name                      TEXT NOT NULL DEFAULT '',
    description               TEXT NOT NULL DEFAULT '',
    system_prompt             TEXT NOT NULL DEFAULT '',
    run_seconds               INTEGER NOT NULL DEFAULT 14400,
    max_turns                 INTEGER NOT NULL DEFAULT 200,
    default_model_profile_id  TEXT NOT NULL DEFAULT '',
    enabled                   INTEGER NOT NULL DEFAULT 1,
    note                      TEXT NOT NULL DEFAULT '',
    source                    TEXT NOT NULL DEFAULT 'update',
    created_at                INTEGER NOT NULL,
    UNIQUE(role_key, version)
);
CREATE INDEX IF NOT EXISTS idx_agent_role_versions_key ON agent_role_versions(role_key, version DESC);
CREATE TABLE IF NOT EXISTS agent_library_challenges (
    id           TEXT PRIMARY KEY,
    title        TEXT NOT NULL DEFAULT '',
    description  TEXT NOT NULL DEFAULT '',
    source       TEXT NOT NULL DEFAULT '',
    category     TEXT NOT NULL DEFAULT '',
    flag_format  TEXT NOT NULL DEFAULT '',
    tags_json    TEXT NOT NULL DEFAULT '[]',
    files_json   TEXT NOT NULL DEFAULT '[]',
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_agent_library_updated ON agent_library_challenges(updated_at DESC);
`

func (b *Blackboard) migrateV20() error {
	if _, err := b.db.Exec(agentV20Schema); err != nil {
		return fmt.Errorf("migrate v20 agent role versions/library: %w", err)
	}
	// Seed version 1 for every existing role that has no version history yet.
	rows, err := b.db.Query(`SELECT key, name, description, system_prompt, run_seconds, max_turns, default_model_profile_id, enabled, created_at, updated_at FROM agent_roles`)
	if err != nil {
		return err
	}
	type seedRole struct {
		key, name, description, prompt, model string
		runSeconds, maxTurns                 int
		enabled                              int
		createdAt, updatedAt                 int64
	}
	var seeds []seedRole
	for rows.Next() {
		var r seedRole
		if err := rows.Scan(&r.key, &r.name, &r.description, &r.prompt, &r.runSeconds, &r.maxTurns, &r.model, &r.enabled, &r.createdAt, &r.updatedAt); err != nil {
			rows.Close()
			return err
		}
		seeds = append(seeds, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	now := time.Now().Unix()
	for _, r := range seeds {
		var count int
		if err := b.db.QueryRow(`SELECT COUNT(*) FROM agent_role_versions WHERE role_key=?`, r.key).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		created := r.updatedAt
		if created == 0 {
			created = now
		}
		if _, err := b.db.Exec(`INSERT INTO agent_role_versions(role_key, version, name, description, system_prompt, run_seconds, max_turns, default_model_profile_id, enabled, note, source, created_at)
			VALUES(?,1,?,?,?,?,?,?,?,'migrated from role row','migration',?)`,
			r.key, r.name, r.description, r.prompt, r.runSeconds, r.maxTurns, r.model, r.enabled, created); err != nil {
			return fmt.Errorf("seed role version %s: %w", r.key, err)
		}
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, currentSchemaVersion); err != nil {
		return err
	}
	return nil
}

// ---- role prompt versions ----

// AgentRoleVersion is one append-only snapshot of a role's editable fields.
type AgentRoleVersion struct {
	ID                    int64  `json:"id"`
	RoleKey               string `json:"role_key"`
	Version               int    `json:"version"`
	Name                  string `json:"name"`
	Description           string `json:"description"`
	SystemPrompt          string `json:"system_prompt"`
	RunSeconds            int    `json:"run_seconds"`
	MaxTurns              int    `json:"max_turns"`
	DefaultModelProfileID string `json:"default_model_profile_id"`
	Enabled               bool   `json:"enabled"`
	Note                  string `json:"note"`
	Source                string `json:"source"`
	CreatedAt             int64  `json:"created_at"`
}

const agentRoleVersionCols = `id, role_key, version, name, description, system_prompt, run_seconds,
	max_turns, default_model_profile_id, enabled, note, source, created_at`

func scanAgentRoleVersion(scan interface{ Scan(...any) error }) (AgentRoleVersion, error) {
	var v AgentRoleVersion
	var enabled int
	err := scan.Scan(&v.ID, &v.RoleKey, &v.Version, &v.Name, &v.Description, &v.SystemPrompt,
		&v.RunSeconds, &v.MaxTurns, &v.DefaultModelProfileID, &enabled, &v.Note, &v.Source, &v.CreatedAt)
	v.Enabled = enabled == 1
	return v, err
}

// ListAgentRoleVersions returns newest-first snapshots for one role.
func (b *Blackboard) ListAgentRoleVersions(roleKey string) ([]AgentRoleVersion, error) {
	rows, err := b.db.Query(`SELECT `+agentRoleVersionCols+` FROM agent_role_versions WHERE role_key=? ORDER BY version DESC`, roleKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentRoleVersion
	for rows.Next() {
		v, err := scanAgentRoleVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetAgentRoleVersion loads one snapshot.
func (b *Blackboard) GetAgentRoleVersion(roleKey string, version int) (AgentRoleVersion, bool, error) {
	v, err := scanAgentRoleVersion(b.db.QueryRow(`SELECT `+agentRoleVersionCols+` FROM agent_role_versions WHERE role_key=? AND version=?`, roleKey, version))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentRoleVersion{}, false, nil
	}
	if err != nil {
		return AgentRoleVersion{}, false, err
	}
	return v, true, nil
}

// SaveAgentRoleVersioned writes the role row and appends the next immutable
// version snapshot in one transaction. It is the only write path used by the
// phase-4 role editing API; callers validate the payload before calling.
func (b *Blackboard) SaveAgentRoleVersioned(role AgentRole, note, source string) (AgentRole, AgentRoleVersion, error) {
	if strings.TrimSpace(role.Key) == "" {
		return AgentRole{}, AgentRoleVersion{}, fmt.Errorf("role key is required")
	}
	now := time.Now().Unix()
	if role.CreatedAt == 0 {
		role.CreatedAt = now
	}
	tx, err := b.db.Begin()
	if err != nil {
		return AgentRole{}, AgentRoleVersion{}, err
	}
	defer tx.Rollback()
	var maxVersion int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM agent_role_versions WHERE role_key=?`, role.Key).Scan(&maxVersion); err != nil {
		return AgentRole{}, AgentRoleVersion{}, err
	}
	next := maxVersion + 1
	enabled, builtin := 0, 0
	if role.Enabled {
		enabled = 1
	}
	if role.Builtin {
		builtin = 1
	}
	if _, err := tx.Exec(`UPDATE agent_roles SET name=?, description=?, system_prompt=?, run_seconds=?, max_turns=?, default_model_profile_id=?, enabled=?, updated_at=? WHERE key=?`,
		role.Name, role.Description, role.SystemPrompt, role.RunSeconds, role.MaxTurns, role.DefaultModelProfileID, enabled, now, role.Key); err != nil {
		return AgentRole{}, AgentRoleVersion{}, err
	}
	if _, err := tx.Exec(`UPDATE agent_roles SET builtin=? WHERE key=?`, builtin, role.Key); err != nil {
		return AgentRole{}, AgentRoleVersion{}, err
	}
	res, err := tx.Exec(`INSERT INTO agent_role_versions(role_key, version, name, description, system_prompt, run_seconds, max_turns, default_model_profile_id, enabled, note, source, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		role.Key, next, role.Name, role.Description, role.SystemPrompt, role.RunSeconds, role.MaxTurns, role.DefaultModelProfileID, enabled, note, source, now)
	if err != nil {
		return AgentRole{}, AgentRoleVersion{}, err
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return AgentRole{}, AgentRoleVersion{}, err
	}
	role.UpdatedAt = now
	version := AgentRoleVersion{
		ID: id, RoleKey: role.Key, Version: next, Name: role.Name, Description: role.Description,
		SystemPrompt: role.SystemPrompt, RunSeconds: role.RunSeconds, MaxTurns: role.MaxTurns,
		DefaultModelProfileID: role.DefaultModelProfileID, Enabled: role.Enabled,
		Note: note, Source: source, CreatedAt: now,
	}
	return role, version, nil
}

// ---- challenge materials library ----

// LibraryChallenge is a core-owned challenge material pack (statement + files).
// It is deliberately separate from the BFF/Core project Challenge flag ledger.
type LibraryChallenge struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Category    string `json:"category"`
	FlagFormat  string `json:"flag_format"`
	TagsJSON    string `json:"tags_json"`
	FilesJSON   string `json:"files_json"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

const libraryCols = `id, title, description, source, category, flag_format, tags_json, files_json, created_at, updated_at`

func scanLibraryChallenge(scan interface{ Scan(...any) error }) (LibraryChallenge, error) {
	var c LibraryChallenge
	err := scan.Scan(&c.ID, &c.Title, &c.Description, &c.Source, &c.Category, &c.FlagFormat, &c.TagsJSON, &c.FilesJSON, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func (b *Blackboard) ListLibraryChallenges(query string, limit int) ([]LibraryChallenge, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	query = strings.TrimSpace(query)
	sqlText := `SELECT ` + libraryCols + ` FROM agent_library_challenges`
	args := []any{}
	if query != "" {
		like := "%" + strings.ToLower(query) + "%"
		sqlText += ` WHERE lower(title) LIKE ? OR lower(description) LIKE ? OR lower(source) LIKE ? OR lower(category) LIKE ? OR lower(tags_json) LIKE ?`
		args = append(args, like, like, like, like, like)
	}
	sqlText += ` ORDER BY updated_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := b.db.Query(sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LibraryChallenge{}
	for rows.Next() {
		c, err := scanLibraryChallenge(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (b *Blackboard) GetLibraryChallenge(id string) (LibraryChallenge, bool, error) {
	c, err := scanLibraryChallenge(b.db.QueryRow(`SELECT `+libraryCols+` FROM agent_library_challenges WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return LibraryChallenge{}, false, nil
	}
	if err != nil {
		return LibraryChallenge{}, false, err
	}
	return c, true, nil
}

func (b *Blackboard) CreateLibraryChallenge(c LibraryChallenge) error {
	now := time.Now().Unix()
	if c.CreatedAt == 0 {
		c.CreatedAt = now
	}
	if c.UpdatedAt == 0 {
		c.UpdatedAt = now
	}
	if c.TagsJSON == "" {
		c.TagsJSON = "[]"
	}
	if c.FilesJSON == "" {
		c.FilesJSON = "[]"
	}
	_, err := b.db.Exec(`INSERT INTO agent_library_challenges(id, title, description, source, category, flag_format, tags_json, files_json, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.Title, c.Description, c.Source, c.Category, c.FlagFormat, c.TagsJSON, c.FilesJSON, c.CreatedAt, c.UpdatedAt)
	return err
}

func (b *Blackboard) UpdateLibraryChallenge(c LibraryChallenge) error {
	c.UpdatedAt = time.Now().Unix()
	_, err := b.db.Exec(`UPDATE agent_library_challenges SET title=?, description=?, source=?, category=?, flag_format=?, tags_json=?, files_json=?, updated_at=? WHERE id=?`,
		c.Title, c.Description, c.Source, c.Category, c.FlagFormat, c.TagsJSON, c.FilesJSON, c.UpdatedAt, c.ID)
	return err
}

func (b *Blackboard) DeleteLibraryChallenge(id string) error {
	_, err := b.db.Exec(`DELETE FROM agent_library_challenges WHERE id=?`, id)
	return err
}
