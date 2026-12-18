package blackboard

import (
	"database/sql"
	"fmt"
	"time"
)

// FlagCandidate is the durable lifecycle record for one proposed flag literal.
type FlagCandidate struct {
	ID             int64  `json:"id"`
	ChallengeID    string `json:"challenge_id"`
	SourceFactID   int64  `json:"source_fact_id"`
	Flag           string `json:"flag"`
	Body           string `json:"body"`
	Status         string `json:"status"`
	DirectVerified bool   `json:"direct_verified"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

// FlagDerivation links a candidate to a reproducible evidence path.
type FlagDerivation struct {
	ID           int64  `json:"id"`
	ChallengeID  string `json:"challenge_id"`
	CandidateID  int64  `json:"candidate_id"`
	FactID       int64  `json:"fact_id"`
	IntentID     int64  `json:"intent_id"`
	ArtifactID   string `json:"artifact_id"`
	Mode         string `json:"mode"`
	ScriptSHA256 string `json:"script_sha256"`
	InputSHA256  string `json:"input_sha256"`
	OutputSHA256 string `json:"output_sha256"`
	Status       string `json:"status"`
	Detail       string `json:"detail"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

func (b *Blackboard) migrateV13() error {
	for _, column := range []struct {
		name       string
		definition string
	}{
		{"start_offset", `INTEGER NOT NULL DEFAULT 0`},
		{"end_offset", `INTEGER NOT NULL DEFAULT 0`},
	} {
		if err := b.ensureColumn("evidence_edges", column.name, column.definition); err != nil {
			return fmt.Errorf("migrate evidence_edges.%s: %w", column.name, err)
		}
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS flag_candidates (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id    TEXT NOT NULL,
			source_fact_id  INTEGER NOT NULL DEFAULT 0,
			flag            TEXT NOT NULL,
			body            TEXT NOT NULL DEFAULT '',
			status          TEXT NOT NULL DEFAULT 'persisted',
			direct_verified INTEGER NOT NULL DEFAULT 0,
			created_at      INTEGER NOT NULL,
			updated_at      INTEGER NOT NULL,
			UNIQUE(challenge_id, flag)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_flag_candidates_challenge ON flag_candidates(challenge_id, id)`,
		`CREATE TABLE IF NOT EXISTS flag_derivations (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			challenge_id  TEXT NOT NULL,
			candidate_id  INTEGER NOT NULL,
			fact_id       INTEGER NOT NULL DEFAULT 0,
			intent_id     INTEGER NOT NULL DEFAULT 0,
			artifact_id   TEXT NOT NULL DEFAULT '',
			mode          TEXT NOT NULL DEFAULT 'direct_literal',
			script_sha256 TEXT NOT NULL DEFAULT '',
			input_sha256  TEXT NOT NULL DEFAULT '',
			output_sha256 TEXT NOT NULL DEFAULT '',
			status        TEXT NOT NULL DEFAULT 'recorded',
			detail        TEXT NOT NULL DEFAULT '',
			created_at    INTEGER NOT NULL,
			updated_at    INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_flag_derivations_candidate ON flag_derivations(candidate_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_flag_derivations_lookup ON flag_derivations(challenge_id, script_sha256, input_sha256, output_sha256, status)`,
		`UPDATE meta SET value='13' WHERE key='schema_version'`,
	}
	for _, stmt := range stmts {
		if _, err := b.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate to v13: %w", err)
		}
	}
	return nil
}

func (b *Blackboard) AddFlagCandidate(c FlagCandidate) (int64, error) {
	now := time.Now().Unix()
	if c.Status == "" {
		c.Status = "persisted"
	}
	_, err := b.db.Exec(`INSERT INTO flag_candidates(
		challenge_id, source_fact_id, flag, body, status, direct_verified, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(challenge_id, flag) DO UPDATE SET
			source_fact_id=CASE WHEN excluded.source_fact_id>0 THEN excluded.source_fact_id ELSE flag_candidates.source_fact_id END,
			body=CASE WHEN excluded.body<>'' THEN excluded.body ELSE flag_candidates.body END,
			status=CASE WHEN excluded.status='persisted' THEN flag_candidates.status ELSE excluded.status END,
			direct_verified=MAX(flag_candidates.direct_verified, excluded.direct_verified),
			updated_at=excluded.updated_at`,
		c.ChallengeID, c.SourceFactID, c.Flag, c.Body, c.Status, boolInt(c.DirectVerified), now, now)
	if err != nil {
		return 0, err
	}
	var id int64
	err = b.db.QueryRow(`SELECT id FROM flag_candidates WHERE challenge_id=? AND flag=?`, c.ChallengeID, c.Flag).Scan(&id)
	if err != nil {
		return id, err
	}
	if err := b.autoGraphFinding(c.ChallengeID, id, c.SourceFactID); err != nil {
		return id, err
	}
	return id, nil
}

func (b *Blackboard) SetFlagCandidateStatus(id int64, status string, direct bool) error {
	_, err := b.db.Exec(`UPDATE flag_candidates SET status=?, direct_verified=MAX(direct_verified, ?), updated_at=? WHERE id=?`,
		status, boolInt(direct), time.Now().Unix(), id)
	return err
}

func (b *Blackboard) GetFlagCandidate(challengeID, flag string) (FlagCandidate, bool, error) {
	var c FlagCandidate
	var direct int
	err := b.db.QueryRow(`SELECT id, challenge_id, source_fact_id, flag, body, status, direct_verified, created_at, updated_at
		FROM flag_candidates WHERE challenge_id=? AND flag=?`, challengeID, flag).Scan(
		&c.ID, &c.ChallengeID, &c.SourceFactID, &c.Flag, &c.Body, &c.Status, &direct, &c.CreatedAt, &c.UpdatedAt)
	if err == sql.ErrNoRows {
		return c, false, nil
	}
	c.DirectVerified = direct != 0
	return c, err == nil, err
}

// GetFlagCandidateByID loads one candidate by its durable row id. The Workbench
// write path addresses candidates by id, while the round machine addresses them
// by (challenge, literal); both read the same row.
func (b *Blackboard) GetFlagCandidateByID(id int64) (FlagCandidate, bool, error) {
	var c FlagCandidate
	var direct int
	err := b.db.QueryRow(`SELECT id, challenge_id, source_fact_id, flag, body, status, direct_verified, created_at, updated_at
		FROM flag_candidates WHERE id=?`, id).Scan(
		&c.ID, &c.ChallengeID, &c.SourceFactID, &c.Flag, &c.Body, &c.Status, &direct, &c.CreatedAt, &c.UpdatedAt)
	if err == sql.ErrNoRows {
		return c, false, nil
	}
	c.DirectVerified = direct != 0
	return c, err == nil, err
}

func (b *Blackboard) ListFlagCandidates(challengeID string, limit int) ([]FlagCandidate, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, source_fact_id, flag, body, status, direct_verified, created_at, updated_at
		FROM flag_candidates WHERE challenge_id=? ORDER BY id DESC LIMIT ?`, challengeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlagCandidate
	for rows.Next() {
		var c FlagCandidate
		var direct int
		if err := rows.Scan(&c.ID, &c.ChallengeID, &c.SourceFactID, &c.Flag, &c.Body, &c.Status, &direct, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		c.DirectVerified = direct != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

func (b *Blackboard) AddFlagDerivation(d FlagDerivation) (int64, error) {
	now := time.Now().Unix()
	if d.Mode == "" {
		d.Mode = "direct_literal"
	}
	if d.Status == "" {
		d.Status = "recorded"
	}
	res, err := b.db.Exec(`INSERT INTO flag_derivations(
		challenge_id, candidate_id, fact_id, intent_id, artifact_id, mode,
		script_sha256, input_sha256, output_sha256, status, detail, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ChallengeID, d.CandidateID, d.FactID, d.IntentID, d.ArtifactID, d.Mode,
		d.ScriptSHA256, d.InputSHA256, d.OutputSHA256, d.Status, d.Detail, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (b *Blackboard) FindVerifiedDerivation(challengeID, scriptSHA256, inputSHA256, outputSHA256 string) (bool, error) {
	var n int
	err := b.db.QueryRow(`SELECT COUNT(*) FROM flag_derivations
		WHERE challenge_id=? AND script_sha256=? AND input_sha256=? AND output_sha256=? AND status='verified'`,
		challengeID, scriptSHA256, inputSHA256, outputSHA256).Scan(&n)
	return n > 0, err
}

func (b *Blackboard) ListFlagDerivationsByCandidate(candidateID int64, limit int) ([]FlagDerivation, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, candidate_id, fact_id, intent_id, artifact_id, mode,
		script_sha256, input_sha256, output_sha256, status, detail, created_at, updated_at
		FROM flag_derivations WHERE candidate_id=? ORDER BY id DESC LIMIT ?`, candidateID, limit)
	if err != nil {
		return nil, err
	}
	return scanFlagDerivations(rows)
}

func (b *Blackboard) ListFlagDerivationsByChallenge(challengeID string, limit int) ([]FlagDerivation, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := b.db.Query(`SELECT id, challenge_id, candidate_id, fact_id, intent_id, artifact_id, mode,
		script_sha256, input_sha256, output_sha256, status, detail, created_at, updated_at
		FROM flag_derivations WHERE challenge_id=? ORDER BY id DESC LIMIT ?`, challengeID, limit)
	if err != nil {
		return nil, err
	}
	return scanFlagDerivations(rows)
}

func scanFlagDerivations(rows *sql.Rows) ([]FlagDerivation, error) {
	defer rows.Close()
	var out []FlagDerivation
	for rows.Next() {
		var d FlagDerivation
		if err := rows.Scan(&d.ID, &d.ChallengeID, &d.CandidateID, &d.FactID, &d.IntentID, &d.ArtifactID, &d.Mode,
			&d.ScriptSHA256, &d.InputSHA256, &d.OutputSHA256, &d.Status, &d.Detail, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
