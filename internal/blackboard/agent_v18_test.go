package blackboard

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// TestMigrateV17ToV18PreservesAgentData builds a v17-shaped agent database with
// existing sessions/outcomes, upgrades it, and verifies the additive v18
// migration keeps legacy rows usable with safe defaults.
func TestMigrateV17ToV18PreservesAgentData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v17.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	base := `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO meta(key, value) VALUES('schema_version', '17');
CREATE TABLE intents (id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0, result TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, challenge_id TEXT NOT NULL DEFAULT '', direction TEXT NOT NULL DEFAULT '', lease_until INTEGER NOT NULL DEFAULT 0);
CREATE TABLE agent_sessions (
    id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', model_profile_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'idle', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE TABLE agent_outcomes (
    id TEXT PRIMARY KEY, session_id TEXT NOT NULL, run_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT '', confidence TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '', evidence_json TEXT NOT NULL DEFAULT '[]', created_at INTEGER NOT NULL
);
INSERT INTO agent_sessions(id, title, model_profile_id, status, created_at, updated_at)
VALUES('s-old', 'legacy session', 'fake', 'idle', 100, 100);
INSERT INTO agent_outcomes(id, session_id, run_id, status, confidence, summary, evidence_json, created_at)
VALUES('out-old', 's-old', 'r-old', 'partial', 'observed', 'legacy outcome', '[]', 100);
`
	if _, err := db.Exec(base); err != nil {
		t.Fatal(err)
	}
	db.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatalf("migrate v17->v18: %v", err)
	}
	defer b.Close()
	var version string
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != currentSchemaVersion {
		t.Fatalf("schema version=%q err=%v", version, err)
	}
	s, ok, err := b.GetAgentSession("s-old")
	if err != nil || !ok {
		t.Fatalf("legacy session lost: ok=%v err=%v", ok, err)
	}
	if s.AgentKey != "triage" || s.RootSessionID != "s-old" || s.ParentSessionID != "" || s.Depth != 0 || s.Title != "legacy session" {
		t.Fatalf("legacy session defaults: %+v", s)
	}
	outcomes, err := b.ListAgentOutcomes("s-old")
	if err != nil || len(outcomes) != 1 {
		t.Fatalf("legacy outcomes: %+v err=%v", outcomes, err)
	}
	if outcomes[0].State != "partial" || outcomes[0].VerificationLevel != "observed" || outcomes[0].Summary != "legacy outcome" {
		t.Fatalf("legacy outcome fields: %+v", outcomes[0])
	}
	roles, err := b.ListAgentRoles()
	if err != nil || len(roles) != 4 {
		t.Fatalf("seeded roles after migration: %d err=%v", len(roles), err)
	}
	// New outcome columns are writable on the migrated table.
	if err := b.InsertAgentOutcome(AgentOutcome{
		ID: "out-new", SessionID: "s-old", State: "verified", VerificationLevel: "reproduced",
		Summary: "new", Criterion: "c", Verification: "v", EvidenceJSON: "[]", ArtifactsJSON: "[]",
		ExperimentID: "exp-1", BaselineEvidenceJSON: `{"id":"t000001"}`, ResultEvidenceJSON: `{"id":"t000002"}`,
	}); err != nil {
		t.Fatalf("insert v18 outcome on migrated table: %v", err)
	}
	latest, ok, err := b.GetLatestAgentOutcome("s-old")
	if err != nil || !ok || latest.State != "verified" || latest.ExperimentID != "exp-1" {
		t.Fatalf("latest v18 outcome: %+v ok=%v err=%v", latest, ok, err)
	}
	// New session fields persist with explicit hierarchy values.
	if err := b.CreateAgentSession(AgentSession{
		ID: "s-child", Title: "child", ModelProfileID: "fake", Status: "idle", AgentKey: "solver",
		ParentSessionID: "s-old", RootSessionID: "s-old", Depth: 1, CreatedAt: 200, UpdatedAt: 200,
	}); err != nil {
		t.Fatalf("create child session: %v", err)
	}
	children, err := b.ListAgentChildren("s-old")
	if err != nil || len(children) != 1 || children[0].AgentKey != "solver" || children[0].Depth != 1 {
		t.Fatalf("children after migration: %+v err=%v", children, err)
	}
	tree, err := b.ListAgentSessionSubtree("s-old")
	if err != nil || len(tree) != 2 {
		t.Fatalf("subtree: %+v err=%v", tree, err)
	}
	// A fresh concurrent Open of the upgraded database is idempotent.
	b2, err := Open(path)
	if err != nil {
		t.Fatalf("re-open v18: %v", err)
	}
	_ = b2.Close()
}
