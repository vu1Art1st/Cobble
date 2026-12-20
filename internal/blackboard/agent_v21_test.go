package blackboard

import (
	"path/filepath"
	"testing"
)

func TestPhase5MigrateV21TablesAndIdempotence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cobble.db")
	b, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	version := ""
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != "21" || currentSchemaVersion != "21" {
		t.Fatalf("schema version=%q current=%q err=%v", version, currentSchemaVersion, err)
	}
	for _, table := range []string{"agent_model_health", "agent_model_usage", "agent_model_effort_probes", "agent_model_records", "agent_side_questions", "agent_archives", "agent_traffic_fts"} {
		var name string
		if err := b.db.QueryRow(`SELECT name FROM sqlite_master WHERE name=?`, table).Scan(&name); err != nil {
			t.Fatalf("missing table %s: %v", table, err)
		}
	}
	for _, col := range []string{"context_window", "reasoning_effort", "pool_enabled", "session_header_key", "cache_enabled"} {
		ok, err := b.columnExists("agent_model_profiles", col)
		if err != nil || !ok {
			t.Fatalf("missing agent_model_profiles.%s ok=%v err=%v", col, ok, err)
		}
	}
	ok, err := b.columnExists("agent_sessions", "pinned_at")
	if err != nil || !ok {
		t.Fatalf("missing agent_sessions.pinned_at ok=%v err=%v", ok, err)
	}
	// Re-running the migration is safe and leaves the FTS index consistent.
	if err := b.migrateV21(); err != nil {
		t.Fatalf("repeat migrateV21: %v", err)
	}
	if err := b.migrateV21(); err != nil {
		t.Fatalf("second repeat migrateV21: %v", err)
	}
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil || version != "21" {
		t.Fatalf("version after repeat=%q err=%v", version, err)
	}
}

func TestPhase5TrafficFTS5SearchUpdateDeleteAndFallback(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "cobble.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	first, err := b.InsertAgentTraffic(AgentTrafficEntry{
		SessionID: "s1", RootSessionID: "s1", Method: "GET", Scheme: "http", Host: "example.test", Port: "80",
		Path: "/alpha?token=redacted", URL: "http://example.test/alpha?token=redacted", Status: 200,
		ReqBodyText: "request needslemon marker", RespBodyText: "response uniqueflag{fts}",
	}, []byte("request needslemon marker"), []byte("response uniqueflag{fts}"), 4096)
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.InsertAgentTraffic(AgentTrafficEntry{
		SessionID: "s2", RootSessionID: "s2", Method: "POST", Scheme: "http", Host: "other.test", Port: "80",
		Path: "/beta", URL: "http://other.test/beta", Status: 404,
		ReqBodyText: "hello zebra", RespBodyText: "second body",
	}, []byte("hello zebra"), []byte("second body"), 4096)
	if err != nil {
		t.Fatal(err)
	}
	// Body-token search through FTS5.
	entries, total, err := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Query: "uniqueflag", Limit: 10})
	if err != nil || total != 1 || len(entries) != 1 || entries[0].ID != first {
		t.Fatalf("body FTS search total=%d entries=%+v err=%v", total, entries, err)
	}
	// URL token, host filter and pagination.
	entries, total, err = b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Query: "alpha", Host: "example.test", Limit: 1, Offset: 0})
	if err != nil || total != 1 || len(entries) != 1 {
		t.Fatalf("url FTS search total=%d entries=%+v err=%v", total, entries, err)
	}
	if _, total, _ := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s2", RootSessionID: "s2", Scope: "session", Query: "alpha"}); total != 0 {
		t.Fatalf("session scope isolation failed total=%d", total)
	}
	entries, total, err = b.SearchAgentTraffic(AgentTrafficFilter{Scope: "global", Query: "zebra", Limit: 10})
	if err != nil || total != 1 || entries[0].ID != second {
		t.Fatalf("global search total=%d entries=%+v err=%v", total, entries, err)
	}
	// FTS index is updated via triggers.
	if _, err := b.db.Exec(`UPDATE agent_traffic_entries SET resp_body_text='changed mongoose', url='http://example.test/gamma' WHERE id=?`, first); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Query: "uniqueflag"}); total != 0 {
		t.Fatalf("old token still matched after update: %d", total)
	}
	if _, total, _ := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Query: "mongoose"}); total != 1 {
		t.Fatalf("new token not indexed after update: %d", total)
	}
	// Substring query that is not a whole FTS token falls back to LIKE.
	if _, total, _ := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Query: "mongoos"}); total != 1 {
		t.Fatalf("LIKE fallback failed: %d", total)
	}
	// FTS operators/punctuation are sanitized instead of producing SQL errors.
	if _, _, err := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Query: `flag{fts} OR "unterminated`}); err != nil {
		t.Fatalf("punctuation query errored: %v", err)
	}
	if _, err := b.db.Exec(`DELETE FROM agent_traffic_entries WHERE id=?`, first); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Query: "mongoose"}); total != 0 {
		t.Fatalf("deleted row still matched: %d", total)
	}
	// Purging entries keeps the FTS index aligned via delete triggers.
	if err := b.PurgeAgentTraffic(); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := b.SearchAgentTraffic(AgentTrafficFilter{Scope: "global", Query: "zebra"}); total != 0 {
		t.Fatalf("purge left stale FTS match: %d", total)
	}
}

func TestPhase5ModelProfileExtendedFieldsAndDefault(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "cobble.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	row := AgentModelProfile{
		ID: "p1", Name: "P1", Format: "openai", BaseURL: "https://x.test/v1", Model: "m1",
		SecretName: "secret:s1", ContextWindow: 64000, MaxTokens: 2048, ReasoningEffort: "high",
		ThinkingType: "enabled", RequestTimeoutMS: 45000, MaxRetries: 2, RetryIntervalMS: 10,
		Proxy: "http://127.0.0.1:8080", Priority: 42, PoolEnabled: true, Enabled: true,
		RateLimitPerSec: 2, RateLimitPerMin: 60, SessionHeaderKey: "X-Session", CacheEnabled: true,
	}
	if err := b.UpsertAgentModelProfile(row); err != nil {
		t.Fatal(err)
	}
	got, ok, err := b.GetAgentModelProfile("p1")
	if err != nil || !ok || got.ContextWindow != 64000 || got.ReasoningEffort != "high" || got.Priority != 42 || got.SessionHeaderKey != "X-Session" || !got.PoolEnabled || !got.CacheEnabled {
		t.Fatalf("roundtrip profile: %+v ok=%v err=%v", got, ok, err)
	}
	second := row
	second.ID = "p2"
	second.Name = "P2"
	if err := b.UpsertAgentModelProfile(second); err != nil {
		t.Fatal(err)
	}
	if err := b.SetDefaultAgentModelProfile("p1"); err != nil {
		t.Fatal(err)
	}
	if err := b.SetDefaultAgentModelProfile("p2"); err != nil {
		t.Fatal(err)
	}
	rows, err := b.ListAgentModelProfiles()
	if err != nil {
		t.Fatal(err)
	}
	defaults := 0
	for _, item := range rows {
		if item.IsDefault {
			defaults++
			if item.ID != "p2" {
				t.Fatalf("wrong default: %+v", item)
			}
		}
	}
	if defaults != 1 {
		t.Fatalf("default count=%d", defaults)
	}
	if err := b.SetDefaultAgentModelProfile(""); err != nil {
		t.Fatal(err)
	}
	rows, _ = b.ListAgentModelProfiles()
	for _, item := range rows {
		if item.IsDefault {
			t.Fatalf("default not cleared: %+v", item)
		}
	}
}
