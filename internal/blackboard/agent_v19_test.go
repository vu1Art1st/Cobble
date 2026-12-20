package blackboard

import (
	"path/filepath"
	"testing"
)

// TestMigrateV18ToV19ToolPlatform verifies the additive v19 migration leaves
// existing v18 agent rows usable and makes every new core-owned table writable.
func TestMigrateV18ToV19ToolPlatform(t *testing.T) {
	b, err := Open(filepath.Join(t.TempDir(), "v19.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var version string
	if err := b.db.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != currentSchemaVersion || currentSchemaVersion != "21" {
		t.Fatalf("schema version = %q, want current %s", version, currentSchemaVersion)
	}
	for _, table := range []string{
		"agent_settings", "agent_policy_rules", "agent_custom_tools", "agent_mcp_servers",
		"agent_mcp_tools", "agent_skill_meta", "agent_skill_usage", "agent_traffic_entries", "agent_traffic_blobs",
	} {
		var name string
		if err := b.db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			t.Fatalf("missing table %s: %v", table, err)
		}
	}
	// Approval row gains risk/rule/detail and round-trips them.
	if err := b.CreateAgentApproval(AgentApproval{
		ID: "ap-v19", SessionID: "s", ToolName: "Shell", InputJSON: `{"command":"echo hi"}`,
		InputSHA256: "x", Summary: "s", Risk: "high", Rule: "r1", DetailJSON: `{"script_snapshot":{"incomplete":false}}`,
	}); err != nil {
		t.Fatalf("create approval: %v", err)
	}
	a, ok, err := b.GetAgentApproval("ap-v19")
	if err != nil || !ok || a.Risk != "high" || a.Rule != "r1" || a.DetailJSON == "" {
		t.Fatalf("approval v19 fields: %+v ok=%v err=%v", a, ok, err)
	}
	// Settings round-trip.
	if err := b.SetAgentSetting("network", `{"allow_private":true}`); err != nil {
		t.Fatal(err)
	}
	if raw, ok, err := b.GetAgentSetting("network"); err != nil || !ok || raw != `{"allow_private":true}` {
		t.Fatalf("setting round-trip: %q ok=%v err=%v", raw, ok, err)
	}
	// Policy rule CRUD.
	rule, err := b.UpsertAgentPolicyRule(AgentPolicyRule{ID: "r1", Name: "allow shell", ToolPattern: "Shell", Priority: 10, Action: "allow", Enabled: true, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	rules, err := b.ListAgentPolicyRules()
	if err != nil || len(rules) != 1 || rules[0].ID != rule.ID || !rules[0].Enabled || rules[0].TimeoutSeconds != 5 {
		t.Fatalf("policy rules: %+v err=%v", rules, err)
	}
	if err := b.DeleteAgentPolicyRule("r1"); err != nil {
		t.Fatal(err)
	}
	// Custom tool CRUD.
	tool, err := b.UpsertAgentCustomTool(AgentCustomTool{Key: "echo", Name: "Echo", Kind: "command", Template: "echo {msg}", InputSchemaJSON: `{"type":"object","properties":{"msg":{"type":"string"}},"required":["msg"]}`, Enabled: true, RoleKeysJSON: `["command","solver"]`})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := b.GetAgentCustomTool("echo")
	if err != nil || !ok || got.Template != tool.Template || !got.Enabled || got.TimeoutSeconds != 60 {
		t.Fatalf("custom tool round-trip: %+v ok=%v err=%v", got, ok, err)
	}
	if err := b.DeleteAgentCustomTool("echo"); err != nil {
		t.Fatal(err)
	}
	// MCP server + tool cache.
	if _, err := b.UpsertAgentMCPServer(AgentMCPServer{Name: "srv", Transport: "stdio", Command: "echo", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.ReplaceAgentMCPTools("srv", []AgentMCPTool{{ServerName: "srv", Name: "t1", Description: "first", InputSchemaJSON: "{}", AnnotationsJSON: `{"readOnlyHint":true}`}}); err != nil {
		t.Fatal(err)
	}
	tools, err := b.ListAgentMCPTools("srv")
	if err != nil || len(tools) != 1 || tools[0].Name != "t1" {
		t.Fatalf("mcp tools: %+v err=%v", tools, err)
	}
	srv, ok, err := b.GetAgentMCPServer("srv")
	if err != nil || !ok || srv.LastHealth != "healthy" || srv.LastDiscoveredAt == 0 {
		t.Fatalf("mcp server health: %+v ok=%v err=%v", srv, ok, err)
	}
	if err := b.DeleteAgentMCPServer("srv"); err != nil {
		t.Fatal(err)
	}
	// Skills meta and usage.
	if err := b.UpsertAgentSkillMeta(AgentSkillMeta{Skill: "sk", RolesJSON: `["solver"]`, Hidden: false}); err != nil {
		t.Fatal(err)
	}
	if err := b.RecordAgentSkillUsage("sk", "solver", true); err != nil {
		t.Fatal(err)
	}
	if err := b.RecordAgentSkillUsage("sk", "solver", false); err != nil {
		t.Fatal(err)
	}
	usage, err := b.ListAgentSkillUsage()
	if err != nil || len(usage) != 1 || usage[0].Calls != 1 || usage[0].Misses != 1 {
		t.Fatalf("skill usage: %+v err=%v", usage, err)
	}
	if err := b.RenameAgentSkill("sk", "sk2"); err != nil {
		t.Fatal(err)
	}
	usage, _ = b.ListAgentSkillUsage()
	if len(usage) != 1 || usage[0].Skill != "sk2" {
		t.Fatalf("skill rename usage: %+v", usage)
	}
	// Traffic store: insert, scope-filtered search, blob fetch, cleanup.
	id1, err := b.InsertAgentTraffic(AgentTrafficEntry{
		SessionID: "s1", RootSessionID: "s1", Method: "GET", Scheme: "http", Host: "example.test",
		Path: "/a", URL: "http://example.test/a", Status: 200, ReqBodyText: "alpha",
		RespBodyText: "secret=bravo", ReqHeadersJSON: `{"X":"1"}`, RespHeadersJSON: `{"Y":"2"}`,
	}, []byte("alpha"), []byte("secret=bravo"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.InsertAgentTraffic(AgentTrafficEntry{
		SessionID: "s2", RootSessionID: "s2", Method: "POST", Scheme: "https", Host: "other.test",
		Path: "/b", URL: "https://other.test/b", Status: 404,
	}, nil, []byte("other-body"), 1024); err != nil {
		t.Fatal(err)
	}
	entries, total, err := b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Host: "example.test", Query: "bravo", Limit: 10})
	if err != nil || total != 1 || len(entries) != 1 || entries[0].ID != id1 {
		t.Fatalf("traffic search: total=%d entries=%+v err=%v", total, entries, err)
	}
	entries, total, _ = b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "session", Limit: 10})
	if total != 1 || len(entries) != 1 {
		t.Fatalf("session scope should isolate: total=%d", total)
	}
	_, total, _ = b.SearchAgentTraffic(AgentTrafficFilter{SessionID: "s1", RootSessionID: "s1", Scope: "global", Limit: 10})
	if total != 2 {
		t.Fatalf("global scope total=%d", total)
	}
	full, ok, err := b.GetAgentTraffic(id1)
	if err != nil || !ok || full.RespBodySHA256 == "" {
		t.Fatalf("get traffic: %+v ok=%v err=%v", full, ok, err)
	}
	data, found, truncated, err := b.GetAgentTrafficBlob(full.RespBodySHA256)
	if err != nil || !found || truncated || string(data) != "secret=bravo" {
		t.Fatalf("blob: %q found=%v truncated=%v err=%v", data, found, truncated, err)
	}
	inScope, err := b.TrafficBlobInScope("session", "s2", "s2", full.RespBodySHA256)
	if err != nil || inScope {
		t.Fatalf("blob scope check: %v err=%v", inScope, err)
	}
	stats, _ := b.AgentTrafficStats()
	if stats.Entries != 2 || stats.BlobBytes == 0 {
		t.Fatalf("stats: %+v", stats)
	}
	deleted, _, err := b.CleanupAgentTraffic(0, 1, 0)
	if err != nil || deleted < 1 {
		t.Fatalf("cleanup: deleted=%d err=%v", deleted, err)
	}
	stats, _ = b.AgentTrafficStats()
	if stats.Entries != 1 {
		t.Fatalf("entries after cleanup: %d", stats.Entries)
	}
	if err := b.PurgeAgentTraffic(); err != nil {
		t.Fatal(err)
	}
	stats, _ = b.AgentTrafficStats()
	if stats.Entries != 0 || stats.BlobCount != 0 {
		t.Fatalf("purge left %+v", stats)
	}
}
