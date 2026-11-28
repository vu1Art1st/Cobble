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
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != workbenchSchemaVersion {
		t.Fatalf("schema version=%q err=%v", version, err)
	}
	var cacheColumns int
	if err := b.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('model_calls') WHERE name='cache_observed'`).Scan(&cacheColumns); err != nil || cacheColumns != 1 {
		t.Fatalf("cache_observed column count=%d err=%v", cacheColumns, err)
	}
	var generationColumns int
	if err := b.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('intents') WHERE name='generation'`).Scan(&generationColumns); err != nil || generationColumns != 1 {
		t.Fatalf("intents.generation column count=%d err=%v", generationColumns, err)
	}
	// New tables are usable.
	if err := b.UpsertChallenge(Challenge{PID: "65711f4e2b1c3d4e5f607182", Title: "t"}); err != nil {
		t.Fatalf("challenges table: %v", err)
	}
}

func TestMigrateV3ToV5AddsHarnessTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	base := `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO meta(key, value) VALUES('schema_version', '3');
CREATE TABLE intents (id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0, result TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, challenge_id TEXT NOT NULL DEFAULT '', direction TEXT NOT NULL DEFAULT '', lease_until INTEGER NOT NULL DEFAULT 0);
CREATE TABLE submissions (id INTEGER PRIMARY KEY AUTOINCREMENT, challenge_id TEXT NOT NULL, flag TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'submitted', score INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
`
	if _, err := db.Exec(base); err != nil {
		t.Fatal(err)
	}
	db.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatalf("migrate v3: %v", err)
	}
	defer b.Close()
	var version string
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != workbenchSchemaVersion {
		t.Fatalf("schema version=%q err=%v", version, err)
	}
	if _, err := b.AddArtifact(Artifact{ArtifactID: "a", ChallengeID: "p", Path: "/tmp/a"}); err != nil {
		t.Fatal(err)
	}
}
