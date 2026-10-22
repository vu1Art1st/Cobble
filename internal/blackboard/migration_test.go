package blackboard

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// TestMigrateV1PreservesData simulates an M0-era database and verifies the
// v2 migration preserves rows while adding the new columns and tables.
func TestMigrateV1PreservesData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	const v1 = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO meta(key, value) VALUES('schema_version', '1');
CREATE TABLE intents (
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
CREATE INDEX idx_intents_status ON intents(status);
INSERT INTO intents(kind, payload, status, attempts, created_at, updated_at)
VALUES('echo', '{"x":1}', 'done', 1, 111, 111);
`
	if _, err := db.Exec(v1); err != nil {
		t.Fatal(err)
	}
	db.Close()

	b, err := Open(path) // runs the migration
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer b.Close()

	intents, err := b.ListIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) != 1 || intents[0].Kind != "echo" || intents[0].Status != "done" || intents[0].ChallengeID != "" {
		t.Fatalf("legacy row not preserved: %+v", intents)
	}
	var version string
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != "3" {
		t.Fatalf("schema version=%q err=%v", version, err)
	}
	// New tables are usable.
	if err := b.UpsertChallenge(Challenge{PID: "65711f4e2b1c3d4e5f607182", Title: "t"}); err != nil {
		t.Fatalf("challenges table: %v", err)
	}
}
