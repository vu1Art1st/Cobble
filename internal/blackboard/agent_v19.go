package blackboard

// Schema v19 (phase 3): CTF tool platform and security governance. Adds
// core-owned configuration tables for custom tools, MCP servers/tools, skill
// metadata/usage, system settings, policy rules, and the traffic index/blob
// store. All rows are written by Cobble core only; the BFF only proxies the
// core API (ADR-0036). Incremental, additive migration only.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const agentV19Schema = `
CREATE TABLE IF NOT EXISTS agent_settings (
    key        TEXT PRIMARY KEY,
    value_json TEXT NOT NULL DEFAULT '{}',
    updated_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agent_policy_rules (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL DEFAULT '',
    tool_pattern    TEXT NOT NULL DEFAULT '*',
    input_regex     TEXT NOT NULL DEFAULT '',
    priority        INTEGER NOT NULL DEFAULT 100,
    action          TEXT NOT NULL DEFAULT 'ask',
    enabled         INTEGER NOT NULL DEFAULT 1,
    timeout_seconds INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL DEFAULT 0,
    updated_at      INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agent_custom_tools (
    key               TEXT PRIMARY KEY,
    name              TEXT NOT NULL DEFAULT '',
    description       TEXT NOT NULL DEFAULT '',
    kind              TEXT NOT NULL DEFAULT 'command',
    template          TEXT NOT NULL DEFAULT '',
    input_schema_json TEXT NOT NULL DEFAULT '{}',
    timeout_seconds   INTEGER NOT NULL DEFAULT 60,
    http_method       TEXT NOT NULL DEFAULT 'GET',
    http_url          TEXT NOT NULL DEFAULT '',
    http_headers_json TEXT NOT NULL DEFAULT '{}',
    http_body         TEXT NOT NULL DEFAULT '',
    use_proxy         INTEGER NOT NULL DEFAULT 0,
    deferred          INTEGER NOT NULL DEFAULT 0,
    enabled           INTEGER NOT NULL DEFAULT 1,
    role_keys_json    TEXT NOT NULL DEFAULT '[]',
    default_args_json TEXT NOT NULL DEFAULT '{}',
    created_at        INTEGER NOT NULL DEFAULT 0,
    updated_at        INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agent_mcp_servers (
    name               TEXT PRIMARY KEY,
    transport          TEXT NOT NULL DEFAULT 'stdio',
    command            TEXT NOT NULL DEFAULT '',
    args_json          TEXT NOT NULL DEFAULT '[]',
    env_json           TEXT NOT NULL DEFAULT '{}',
    url                TEXT NOT NULL DEFAULT '',
    headers_json       TEXT NOT NULL DEFAULT '{}',
    enabled            INTEGER NOT NULL DEFAULT 1,
    role_keys_json     TEXT NOT NULL DEFAULT '[]',
    timeout_seconds    INTEGER NOT NULL DEFAULT 30,
    deferred           INTEGER NOT NULL DEFAULT 0,
    last_health        TEXT NOT NULL DEFAULT 'unknown',
    last_error         TEXT NOT NULL DEFAULT '',
    last_discovered_at INTEGER NOT NULL DEFAULT 0,
    created_at         INTEGER NOT NULL DEFAULT 0,
    updated_at         INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agent_mcp_tools (
    server_name       TEXT NOT NULL,
    name              TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    input_schema_json TEXT NOT NULL DEFAULT '{}',
    annotations_json  TEXT NOT NULL DEFAULT '{}',
    discovered_at     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(server_name, name)
);
CREATE TABLE IF NOT EXISTS agent_skill_meta (
    skill       TEXT PRIMARY KEY,
    roles_json  TEXT NOT NULL DEFAULT '[]',
    hidden      INTEGER NOT NULL DEFAULT 0,
    updated_at  INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS agent_skill_usage (
    skill          TEXT NOT NULL,
    role_key       TEXT NOT NULL DEFAULT '',
    calls          INTEGER NOT NULL DEFAULT 0,
    misses         INTEGER NOT NULL DEFAULT 0,
    last_called_at INTEGER NOT NULL DEFAULT 0,
    last_miss_at   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(skill, role_key)
);
CREATE TABLE IF NOT EXISTS agent_traffic_entries (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id         TEXT NOT NULL DEFAULT '',
    root_session_id    TEXT NOT NULL DEFAULT '',
    method             TEXT NOT NULL DEFAULT '',
    scheme             TEXT NOT NULL DEFAULT '',
    host               TEXT NOT NULL DEFAULT '',
    port               TEXT NOT NULL DEFAULT '',
    path               TEXT NOT NULL DEFAULT '',
    url                TEXT NOT NULL DEFAULT '',
    status             INTEGER NOT NULL DEFAULT 0,
    req_headers_json   TEXT NOT NULL DEFAULT '{}',
    resp_headers_json  TEXT NOT NULL DEFAULT '{}',
    req_body_sha256    TEXT NOT NULL DEFAULT '',
    resp_body_sha256   TEXT NOT NULL DEFAULT '',
    req_body_text      TEXT NOT NULL DEFAULT '',
    resp_body_text     TEXT NOT NULL DEFAULT '',
    req_bytes          INTEGER NOT NULL DEFAULT 0,
    resp_bytes         INTEGER NOT NULL DEFAULT 0,
    req_preview        TEXT NOT NULL DEFAULT '',
    resp_preview       TEXT NOT NULL DEFAULT '',
    content_type       TEXT NOT NULL DEFAULT '',
    duration_ms        INTEGER NOT NULL DEFAULT 0,
    redacted           INTEGER NOT NULL DEFAULT 0,
    error              TEXT NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_agent_traffic_created ON agent_traffic_entries(created_at);
CREATE INDEX IF NOT EXISTS idx_agent_traffic_session ON agent_traffic_entries(session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_agent_traffic_root ON agent_traffic_entries(root_session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_agent_traffic_host ON agent_traffic_entries(host);
CREATE TABLE IF NOT EXISTS agent_traffic_blobs (
    sha256    TEXT PRIMARY KEY,
    data      BLOB NOT NULL,
    bytes     INTEGER NOT NULL DEFAULT 0,
    truncated INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL DEFAULT 0
);
`

func (b *Blackboard) migrateV19() error {
	if _, err := b.db.Exec(agentV19Schema); err != nil {
		return fmt.Errorf("migrate v19 tool platform: %w", err)
	}
	for _, c := range []struct{ table, column, ddl string }{
		{"agent_approvals", "risk", "TEXT NOT NULL DEFAULT ''"},
		{"agent_approvals", "rule", "TEXT NOT NULL DEFAULT ''"},
		{"agent_approvals", "detail_json", "TEXT NOT NULL DEFAULT '{}'"},
	} {
		if err := b.ensureColumn(c.table, c.column, c.ddl); err != nil {
			return fmt.Errorf("migrate v19 %s.%s: %w", c.table, c.column, err)
		}
	}
	if _, err := b.db.Exec(`UPDATE meta SET value=? WHERE key='schema_version'`, currentSchemaVersion); err != nil {
		return err
	}
	return nil
}

// ---- settings ----

type AgentSetting struct {
	Key       string `json:"key"`
	ValueJSON string `json:"value_json"`
	UpdatedAt int64  `json:"updated_at"`
}

func (b *Blackboard) GetAgentSetting(key string) (string, bool, error) {
	var raw string
	err := b.db.QueryRow(`SELECT value_json FROM agent_settings WHERE key=?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return raw, true, nil
}

func (b *Blackboard) SetAgentSetting(key, valueJSON string) error {
	now := time.Now().Unix()
	_, err := b.db.Exec(`INSERT INTO agent_settings(key, value_json, updated_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json, updated_at=excluded.updated_at`, key, valueJSON, now)
	return err
}

func (b *Blackboard) DeleteAgentSetting(key string) error {
	_, err := b.db.Exec(`DELETE FROM agent_settings WHERE key=?`, key)
	return err
}

func (b *Blackboard) ListAgentSettings() (map[string]string, error) {
	rows, err := b.db.Query(`SELECT key, value_json FROM agent_settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// ---- policy rules ----

type AgentPolicyRule struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	ToolPattern    string `json:"tool_pattern"`
	InputRegex     string `json:"input_regex"`
	Priority       int    `json:"priority"`
	Action         string `json:"action"`
	Enabled        bool   `json:"enabled"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (b *Blackboard) ListAgentPolicyRules() ([]AgentPolicyRule, error) {
	rows, err := b.db.Query(`SELECT id, name, tool_pattern, input_regex, priority, action, enabled, timeout_seconds, created_at, updated_at
		FROM agent_policy_rules ORDER BY priority DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentPolicyRule
	for rows.Next() {
		var r AgentPolicyRule
		var enabled int
		if err := rows.Scan(&r.ID, &r.Name, &r.ToolPattern, &r.InputRegex, &r.Priority, &r.Action, &enabled, &r.TimeoutSeconds, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Enabled = enabled != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (b *Blackboard) GetAgentPolicyRule(id string) (AgentPolicyRule, bool, error) {
	var r AgentPolicyRule
	var enabled int
	err := b.db.QueryRow(`SELECT id, name, tool_pattern, input_regex, priority, action, enabled, timeout_seconds, created_at, updated_at
		FROM agent_policy_rules WHERE id=?`, id).
		Scan(&r.ID, &r.Name, &r.ToolPattern, &r.InputRegex, &r.Priority, &r.Action, &enabled, &r.TimeoutSeconds, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentPolicyRule{}, false, nil
	}
	if err != nil {
		return AgentPolicyRule{}, false, err
	}
	r.Enabled = enabled != 0
	return r, true, nil
}

func (b *Blackboard) UpsertAgentPolicyRule(r AgentPolicyRule) (AgentPolicyRule, error) {
	now := time.Now().Unix()
	if r.ID == "" {
		r.ID = fmt.Sprintf("rule-%d", now)
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	enabled := 0
	if r.Enabled {
		enabled = 1
	}
	_, err := b.db.Exec(`INSERT INTO agent_policy_rules(id, name, tool_pattern, input_regex, priority, action, enabled, timeout_seconds, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, tool_pattern=excluded.tool_pattern, input_regex=excluded.input_regex,
			priority=excluded.priority, action=excluded.action, enabled=excluded.enabled, timeout_seconds=excluded.timeout_seconds, updated_at=excluded.updated_at`,
		r.ID, r.Name, r.ToolPattern, r.InputRegex, r.Priority, r.Action, enabled, r.TimeoutSeconds, r.CreatedAt, r.UpdatedAt)
	return r, err
}

func (b *Blackboard) DeleteAgentPolicyRule(id string) error {
	_, err := b.db.Exec(`DELETE FROM agent_policy_rules WHERE id=?`, id)
	return err
}

// ---- custom tools ----

type AgentCustomTool struct {
	Key             string `json:"key"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	Kind            string `json:"kind"`
	Template        string `json:"template"`
	InputSchemaJSON string `json:"input_schema_json"`
	TimeoutSeconds  int    `json:"timeout_seconds"`
	HTTPMethod      string `json:"http_method"`
	HTTPURL         string `json:"http_url"`
	HTTPHeadersJSON string `json:"http_headers_json"`
	HTTPBody        string `json:"http_body"`
	UseProxy        bool   `json:"use_proxy"`
	Deferred        bool   `json:"deferred"`
	Enabled         bool   `json:"enabled"`
	RoleKeysJSON    string `json:"role_keys_json"`
	DefaultArgsJSON string `json:"default_args_json"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

func scanAgentCustomTool(sc interface{ Scan(...any) error }) (AgentCustomTool, error) {
	var t AgentCustomTool
	var useProxy, deferred, enabled int
	err := sc.Scan(&t.Key, &t.Name, &t.Description, &t.Kind, &t.Template, &t.InputSchemaJSON, &t.TimeoutSeconds,
		&t.HTTPMethod, &t.HTTPURL, &t.HTTPHeadersJSON, &t.HTTPBody, &useProxy, &deferred, &enabled,
		&t.RoleKeysJSON, &t.DefaultArgsJSON, &t.CreatedAt, &t.UpdatedAt)
	t.UseProxy, t.Deferred, t.Enabled = useProxy != 0, deferred != 0, enabled != 0
	return t, err
}

const agentCustomToolCols = `key, name, description, kind, template, input_schema_json, timeout_seconds,
	http_method, http_url, http_headers_json, http_body, use_proxy, deferred, enabled, role_keys_json, default_args_json, created_at, updated_at`

func (b *Blackboard) ListAgentCustomTools() ([]AgentCustomTool, error) {
	rows, err := b.db.Query(`SELECT ` + agentCustomToolCols + ` FROM agent_custom_tools ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentCustomTool
	for rows.Next() {
		t, err := scanAgentCustomTool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (b *Blackboard) GetAgentCustomTool(key string) (AgentCustomTool, bool, error) {
	t, err := scanAgentCustomTool(b.db.QueryRow(`SELECT `+agentCustomToolCols+` FROM agent_custom_tools WHERE key=?`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentCustomTool{}, false, nil
	}
	if err != nil {
		return AgentCustomTool{}, false, err
	}
	return t, true, nil
}

func (b *Blackboard) UpsertAgentCustomTool(t AgentCustomTool) (AgentCustomTool, error) {
	now := time.Now().Unix()
	if t.CreatedAt == 0 {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	if t.InputSchemaJSON == "" {
		t.InputSchemaJSON = "{}"
	}
	if t.HTTPHeadersJSON == "" {
		t.HTTPHeadersJSON = "{}"
	}
	if t.HTTPMethod == "" {
		t.HTTPMethod = "GET"
	}
	if t.RoleKeysJSON == "" {
		t.RoleKeysJSON = "[]"
	}
	if t.DefaultArgsJSON == "" {
		t.DefaultArgsJSON = "{}"
	}
	if t.TimeoutSeconds <= 0 {
		t.TimeoutSeconds = 60
	}
	boolInt := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	_, err := b.db.Exec(`INSERT INTO agent_custom_tools(`+agentCustomToolCols+`)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET name=excluded.name, description=excluded.description, kind=excluded.kind,
			template=excluded.template, input_schema_json=excluded.input_schema_json, timeout_seconds=excluded.timeout_seconds,
			http_method=excluded.http_method, http_url=excluded.http_url, http_headers_json=excluded.http_headers_json,
			http_body=excluded.http_body, use_proxy=excluded.use_proxy, deferred=excluded.deferred, enabled=excluded.enabled,
			role_keys_json=excluded.role_keys_json, default_args_json=excluded.default_args_json, updated_at=excluded.updated_at`,
		t.Key, t.Name, t.Description, t.Kind, t.Template, t.InputSchemaJSON, t.TimeoutSeconds, t.HTTPMethod, t.HTTPURL,
		t.HTTPHeadersJSON, t.HTTPBody, boolInt(t.UseProxy), boolInt(t.Deferred), boolInt(t.Enabled), t.RoleKeysJSON,
		t.DefaultArgsJSON, t.CreatedAt, t.UpdatedAt)
	return t, err
}

func (b *Blackboard) DeleteAgentCustomTool(key string) error {
	_, err := b.db.Exec(`DELETE FROM agent_custom_tools WHERE key=?`, key)
	return err
}

// ---- MCP servers and tool cache ----

type AgentMCPServer struct {
	Name             string `json:"name"`
	Transport        string `json:"transport"`
	Command          string `json:"command"`
	ArgsJSON         string `json:"args_json"`
	EnvJSON          string `json:"env_json"`
	URL              string `json:"url"`
	HeadersJSON      string `json:"headers_json"`
	Enabled          bool   `json:"enabled"`
	RoleKeysJSON     string `json:"role_keys_json"`
	TimeoutSeconds   int    `json:"timeout_seconds"`
	Deferred         bool   `json:"deferred"`
	LastHealth       string `json:"last_health"`
	LastError        string `json:"last_error"`
	LastDiscoveredAt int64  `json:"last_discovered_at"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
}

type AgentMCPTool struct {
	ServerName      string `json:"server_name"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	InputSchemaJSON string `json:"input_schema_json"`
	AnnotationsJSON string `json:"annotations_json"`
	DiscoveredAt    int64  `json:"discovered_at"`
}

const agentMCPServerCols = `name, transport, command, args_json, env_json, url, headers_json, enabled, role_keys_json,
	timeout_seconds, deferred, last_health, last_error, last_discovered_at, created_at, updated_at`

func scanAgentMCPServer(sc interface{ Scan(...any) error }) (AgentMCPServer, error) {
	var s AgentMCPServer
	var enabled, deferred int
	err := sc.Scan(&s.Name, &s.Transport, &s.Command, &s.ArgsJSON, &s.EnvJSON, &s.URL, &s.HeadersJSON, &enabled,
		&s.RoleKeysJSON, &s.TimeoutSeconds, &deferred, &s.LastHealth, &s.LastError, &s.LastDiscoveredAt, &s.CreatedAt, &s.UpdatedAt)
	s.Enabled, s.Deferred = enabled != 0, deferred != 0
	return s, err
}

func (b *Blackboard) ListAgentMCPServers() ([]AgentMCPServer, error) {
	rows, err := b.db.Query(`SELECT ` + agentMCPServerCols + ` FROM agent_mcp_servers ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentMCPServer
	for rows.Next() {
		s, err := scanAgentMCPServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (b *Blackboard) GetAgentMCPServer(name string) (AgentMCPServer, bool, error) {
	s, err := scanAgentMCPServer(b.db.QueryRow(`SELECT `+agentMCPServerCols+` FROM agent_mcp_servers WHERE name=?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return AgentMCPServer{}, false, nil
	}
	if err != nil {
		return AgentMCPServer{}, false, err
	}
	return s, true, nil
}

func (b *Blackboard) UpsertAgentMCPServer(s AgentMCPServer) (AgentMCPServer, error) {
	now := time.Now().Unix()
	if s.CreatedAt == 0 {
		s.CreatedAt = now
	}
	s.UpdatedAt = now
	if s.Transport == "" {
		s.Transport = "stdio"
	}
	if s.ArgsJSON == "" {
		s.ArgsJSON = "[]"
	}
	if s.EnvJSON == "" {
		s.EnvJSON = "{}"
	}
	if s.HeadersJSON == "" {
		s.HeadersJSON = "{}"
	}
	if s.RoleKeysJSON == "" {
		s.RoleKeysJSON = "[]"
	}
	if s.TimeoutSeconds <= 0 {
		s.TimeoutSeconds = 30
	}
	if s.LastHealth == "" {
		s.LastHealth = "unknown"
	}
	boolInt := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	_, err := b.db.Exec(`INSERT INTO agent_mcp_servers(`+agentMCPServerCols+`)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET transport=excluded.transport, command=excluded.command, args_json=excluded.args_json,
			env_json=excluded.env_json, url=excluded.url, headers_json=excluded.headers_json, enabled=excluded.enabled,
			role_keys_json=excluded.role_keys_json, timeout_seconds=excluded.timeout_seconds, deferred=excluded.deferred,
			updated_at=excluded.updated_at`,
		s.Name, s.Transport, s.Command, s.ArgsJSON, s.EnvJSON, s.URL, s.HeadersJSON, boolInt(s.Enabled), s.RoleKeysJSON,
		s.TimeoutSeconds, boolInt(s.Deferred), s.LastHealth, s.LastError, s.LastDiscoveredAt, s.CreatedAt, s.UpdatedAt)
	if err != nil {
		return s, err
	}
	saved, ok, err := b.GetAgentMCPServer(s.Name)
	if err != nil {
		return s, err
	}
	if !ok {
		return s, fmt.Errorf("mcp server %s missing after upsert", s.Name)
	}
	return saved, nil
}

func (b *Blackboard) DeleteAgentMCPServer(name string) error {
	if _, err := b.db.Exec(`DELETE FROM agent_mcp_tools WHERE server_name=?`, name); err != nil {
		return err
	}
	_, err := b.db.Exec(`DELETE FROM agent_mcp_servers WHERE name=?`, name)
	return err
}

func (b *Blackboard) UpdateAgentMCPHealth(name, health, lastError string) error {
	now := time.Now().Unix()
	_, err := b.db.Exec(`UPDATE agent_mcp_servers SET last_health=?, last_error=?, updated_at=? WHERE name=?`, health, lastError, now, name)
	return err
}

func (b *Blackboard) ReplaceAgentMCPTools(serverName string, tools []AgentMCPTool) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM agent_mcp_tools WHERE server_name=?`, serverName); err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, t := range tools {
		if _, err := tx.Exec(`INSERT INTO agent_mcp_tools(server_name, name, description, input_schema_json, annotations_json, discovered_at)
			VALUES(?,?,?,?,?,?)`, serverName, t.Name, t.Description, t.InputSchemaJSON, t.AnnotationsJSON, now); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE agent_mcp_servers SET last_discovered_at=?, last_health='healthy', last_error='', updated_at=? WHERE name=?`, now, now, serverName); err != nil {
		return err
	}
	return tx.Commit()
}

func (b *Blackboard) ListAgentMCPTools(serverName string) ([]AgentMCPTool, error) {
	rows, err := b.db.Query(`SELECT server_name, name, description, input_schema_json, annotations_json, discovered_at
		FROM agent_mcp_tools WHERE server_name=? ORDER BY name`, serverName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentMCPTool
	for rows.Next() {
		var t AgentMCPTool
		if err := rows.Scan(&t.ServerName, &t.Name, &t.Description, &t.InputSchemaJSON, &t.AnnotationsJSON, &t.DiscoveredAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (b *Blackboard) ListAllAgentMCPTools() ([]AgentMCPTool, error) {
	rows, err := b.db.Query(`SELECT server_name, name, description, input_schema_json, annotations_json, discovered_at
		FROM agent_mcp_tools ORDER BY server_name, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentMCPTool
	for rows.Next() {
		var t AgentMCPTool
		if err := rows.Scan(&t.ServerName, &t.Name, &t.Description, &t.InputSchemaJSON, &t.AnnotationsJSON, &t.DiscoveredAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- skill metadata and usage ----

type AgentSkillMeta struct {
	Skill     string `json:"skill"`
	RolesJSON string `json:"roles_json"`
	Hidden    bool   `json:"hidden"`
	UpdatedAt int64  `json:"updated_at"`
}

func (b *Blackboard) ListAgentSkillMeta() ([]AgentSkillMeta, error) {
	rows, err := b.db.Query(`SELECT skill, roles_json, hidden, updated_at FROM agent_skill_meta ORDER BY skill`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentSkillMeta
	for rows.Next() {
		var m AgentSkillMeta
		var hidden int
		if err := rows.Scan(&m.Skill, &m.RolesJSON, &hidden, &m.UpdatedAt); err != nil {
			return nil, err
		}
		m.Hidden = hidden != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

func (b *Blackboard) UpsertAgentSkillMeta(m AgentSkillMeta) error {
	hidden := 0
	if m.Hidden {
		hidden = 1
	}
	if m.RolesJSON == "" {
		m.RolesJSON = "[]"
	}
	_, err := b.db.Exec(`INSERT INTO agent_skill_meta(skill, roles_json, hidden, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(skill) DO UPDATE SET roles_json=excluded.roles_json, hidden=excluded.hidden, updated_at=excluded.updated_at`,
		m.Skill, m.RolesJSON, hidden, time.Now().Unix())
	return err
}

func (b *Blackboard) DeleteAgentSkillMeta(skill string) error {
	_, err := b.db.Exec(`DELETE FROM agent_skill_meta WHERE skill=?`, skill)
	return err
}

type AgentSkillUsage struct {
	Skill        string `json:"skill"`
	RoleKey      string `json:"role_key"`
	Calls        int    `json:"calls"`
	Misses       int    `json:"misses"`
	LastCalledAt int64  `json:"last_called_at"`
	LastMissAt   int64  `json:"last_miss_at"`
}

func (b *Blackboard) RecordAgentSkillUsage(skill, roleKey string, hit bool) error {
	now := time.Now().Unix()
	if hit {
		_, err := b.db.Exec(`INSERT INTO agent_skill_usage(skill, role_key, calls, misses, last_called_at, last_miss_at) VALUES(?,?,1,0,?,0)
			ON CONFLICT(skill, role_key) DO UPDATE SET calls=calls+1, last_called_at=excluded.last_called_at`, skill, roleKey, now)
		return err
	}
	_, err := b.db.Exec(`INSERT INTO agent_skill_usage(skill, role_key, calls, misses, last_called_at, last_miss_at) VALUES(?,?,0,1,0,?)
		ON CONFLICT(skill, role_key) DO UPDATE SET misses=misses+1, last_miss_at=excluded.last_miss_at`, skill, roleKey, now)
	return err
}

func (b *Blackboard) ListAgentSkillUsage() ([]AgentSkillUsage, error) {
	rows, err := b.db.Query(`SELECT skill, role_key, calls, misses, last_called_at, last_miss_at FROM agent_skill_usage ORDER BY skill, role_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentSkillUsage
	for rows.Next() {
		var u AgentSkillUsage
		if err := rows.Scan(&u.Skill, &u.RoleKey, &u.Calls, &u.Misses, &u.LastCalledAt, &u.LastMissAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ---- helpers for JSON list fields ----

// DecodeStringList decodes a JSON array of strings, returning nil on failure.
func DecodeStringList(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

// RenameAgentSkill moves skill metadata/usage rows to a new directory name.
func (b *Blackboard) RenameAgentSkill(oldName, newName string) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE agent_skill_meta SET skill=? WHERE skill=?`, newName, oldName); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE agent_skill_usage SET skill=? WHERE skill=?`, newName, oldName); err != nil {
		return err
	}
	return tx.Commit()
}
