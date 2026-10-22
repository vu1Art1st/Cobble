// Package blackboard is the SQLite-backed state store: intents with
// claim/requeue/finish semantics, plus later facts and hints (M2+).
package blackboard

import (
	"database/sql"
	"errors"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, no CGO
)

// Intent is a unit of work for the control plane.
type Intent struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Payload   string `json:"payload"`
	Status    string `json:"status"` // pending | running | done | failed
	Attempts  int    `json:"attempts"`
	Result    string `json:"result,omitempty"`
	Error     string `json:"error,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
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

func (b *Blackboard) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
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
INSERT OR IGNORE INTO meta(key, value) VALUES ('schema_version', '1');
`
	_, err := b.db.Exec(schema)
	return err
}

// AddIntent appends a new pending intent.
func (b *Blackboard) AddIntent(kind, payload string) (int64, error) {
	now := time.Now().Unix()
	res, err := b.db.Exec(
		`INSERT INTO intents(kind, payload, status, attempts, created_at, updated_at) VALUES(?, ?, 'pending', 0, ?, ?)`,
		kind, payload, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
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
	row := tx.QueryRow(`SELECT id, kind, payload, status, attempts FROM intents WHERE status='pending' ORDER BY id LIMIT 1`)
	err = row.Scan(&it.ID, &it.Kind, &it.Payload, &it.Status, &it.Attempts)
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

// ListIntents returns all intents, oldest first.
func (b *Blackboard) ListIntents() ([]Intent, error) {
	rows, err := b.db.Query(`
		SELECT id, kind, payload, status, attempts, result, error, created_at, updated_at
		FROM intents ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Intent
	for rows.Next() {
		var it Intent
		if err := rows.Scan(&it.ID, &it.Kind, &it.Payload, &it.Status, &it.Attempts, &it.Result, &it.Error, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
