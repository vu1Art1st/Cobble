package agent

// Phase 3 core management API (ADR-0036): settings, policy rules, custom tools,
// skills, MCP servers, secrets (write-only), tool catalog, traffic inspection and
// read-only audit/usage. Core is the only writer; the BFF proxies these routes
// unchanged.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"cobble/internal/blackboard"
)

var mcpNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
var secretNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func (e *Engine) proxyStatus() map[string]any {
	if e == nil || e.eco == nil {
		return map[string]any{"running": false, "listen": "", "ca_cert": "", "last_error": ""}
	}
	return e.eco.proxyStatus()
}

func (s *Server) phase3Routes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/agent/settings", s.handleGetSettings)
	m.HandleFunc("PUT /api/v1/agent/settings/{key}", s.handlePutSetting)
	m.HandleFunc("GET /api/v1/agent/policy/rules", s.handleListPolicyRules)
	m.HandleFunc("POST /api/v1/agent/policy/rules", s.handleCreatePolicyRule)
	m.HandleFunc("PUT /api/v1/agent/policy/rules/{id}", s.handleUpdatePolicyRule)
	m.HandleFunc("DELETE /api/v1/agent/policy/rules/{id}", s.handleDeletePolicyRule)
	m.HandleFunc("GET /api/v1/agent/tools/catalog", s.handleToolCatalog)
	m.HandleFunc("GET /api/v1/agent/tools/custom", s.handleListCustomTools)
	m.HandleFunc("POST /api/v1/agent/tools/custom", s.handleCreateCustomTool)
	m.HandleFunc("PUT /api/v1/agent/tools/custom/{key}", s.handleUpdateCustomTool)
	m.HandleFunc("DELETE /api/v1/agent/tools/custom/{key}", s.handleDeleteCustomTool)
	m.HandleFunc("POST /api/v1/agent/tools/custom/test", s.handleTestCustomTool)
	m.HandleFunc("GET /api/v1/agent/skills", s.handleListSkills)
	m.HandleFunc("GET /api/v1/agent/skills/usage", s.handleSkillUsage)
	m.HandleFunc("POST /api/v1/agent/skills", s.handleCreateSkill)
	m.HandleFunc("POST /api/v1/agent/skills/upload", s.handleUploadSkill)
	m.HandleFunc("GET /api/v1/agent/skills/{name}", s.handleGetSkill)
	m.HandleFunc("PUT /api/v1/agent/skills/{name}", s.handleUpdateSkillMeta)
	m.HandleFunc("DELETE /api/v1/agent/skills/{name}", s.handleDeleteSkill)
	m.HandleFunc("POST /api/v1/agent/skills/{name}/rename", s.handleRenameSkill)
	m.HandleFunc("GET /api/v1/agent/skills/{name}/file", s.handleGetSkillFile)
	m.HandleFunc("PUT /api/v1/agent/skills/{name}/file", s.handlePutSkillFile)
	m.HandleFunc("GET /api/v1/agent/mcp/servers", s.handleListMCPServers)
	m.HandleFunc("POST /api/v1/agent/mcp/servers", s.handleCreateMCPServer)
	m.HandleFunc("PUT /api/v1/agent/mcp/servers/{name}", s.handleUpdateMCPServer)
	m.HandleFunc("DELETE /api/v1/agent/mcp/servers/{name}", s.handleDeleteMCPServer)
	m.HandleFunc("POST /api/v1/agent/mcp/servers/{name}/test", s.handleTestMCPServer)
	m.HandleFunc("POST /api/v1/agent/mcp/servers/{name}/discover", s.handleDiscoverMCPServer)
	m.HandleFunc("POST /api/v1/agent/mcp/servers/{name}/enabled", s.handleSetMCPServerEnabled)
	m.HandleFunc("GET /api/v1/agent/mcp/tools", s.handleListMCPTools)
	m.HandleFunc("GET /api/v1/agent/secrets", s.handleListSecrets)
	m.HandleFunc("POST /api/v1/agent/secrets", s.handleSetSecret)
	m.HandleFunc("DELETE /api/v1/agent/secrets/{name}", s.handleDeleteSecret)
	m.HandleFunc("GET /api/v1/agent/audit", s.handleGlobalAudit)
	m.HandleFunc("GET /api/v1/agent/usage", s.handleUsage)
	m.HandleFunc("GET /api/v1/agent/traffic", s.handleListTraffic)
	m.HandleFunc("POST /api/v1/agent/traffic/cleanup", s.handleCleanupTraffic)
	m.HandleFunc("DELETE /api/v1/agent/traffic", s.handlePurgeTraffic)
}

// ---- settings ----

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	values := map[string]any{}
	for _, key := range KnownSettingKeys {
		values[key] = s.engine.broker.settingValue(key)
	}
	caps := map[string]any{
		"schema_version": "19", "proxy": s.engine.proxyStatus(),
	}
	if s.engine.eco != nil {
		caps["worker_manifest"] = s.engine.eco.workerManifestPath
		caps["worker_error"] = s.engine.eco.workerErr
		caps["skills_root"] = s.engine.eco.skills.root
		caps["mcp_tools_count"] = 0
		if tools, err := s.engine.board.ListAllAgentMCPTools(); err == nil {
			caps["mcp_tools_count"] = len(tools)
		}
	}
	_, nodeErr := exec.LookPath("node")
	caps["node_available"] = nodeErr == nil
	_, adbErr := exec.LookPath("adb")
	caps["adb_available"] = adbErr == nil
	_, fridaErr := exec.LookPath("frida-ps")
	caps["frida_available"] = fridaErr == nil
	_, jadxErr := exec.LookPath("jadx")
	caps["jadx_available"] = jadxErr == nil
	stats, _ := s.engine.board.AgentTrafficStats()
	caps["traffic_stats"] = stats
	writeJSON(w, http.StatusOK, map[string]any{"settings": values, "capabilities": caps})
}

func (e *Engine) updateSetting(key string, raw json.RawMessage) (any, error) {
	norm, err := normalizeSetting(key, raw)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(norm)
	if err != nil {
		return nil, err
	}
	if err := e.board.SetAgentSetting(key, string(data)); err != nil {
		return nil, err
	}
	_ = e.board.AppendAgentAudit("", "operator", "settings.updated", key, mustJSON(map[string]any{
		"setting": key, "value": redactJSONInput(data),
	}))
	if key == "traffic" || key == "network" {
		// The proxy captures the egress policy and listen address at start; restart
		// it so changes take effect for subsequent requests.
		if e.eco != nil {
			if e.eco.traffic != nil {
				e.eco.traffic.stop()
			}
			_, _ = e.eco.ensureTrafficProxy()
		}
	}
	return norm, nil
}

func (s *Server) handlePutSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_json", err.Error())
		return
	}
	if !json.Valid(raw) {
		writeError(w, http.StatusBadRequest, "agent.invalid_json", "请求体不是合法 JSON")
		return
	}
	value, err := s.engine.updateSetting(key, raw)
	if err != nil {
		if errors.Is(err, ErrInvalidSettings) {
			writeError(w, http.StatusBadRequest, "agent.invalid_settings", err.Error())
			return
		}
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "value": value, "proxy": s.engine.proxyStatus()})
}

// ---- policy rules ----

func policyRuleResponse(rule blackboard.AgentPolicyRule) map[string]any {
	return map[string]any{
		"id": rule.ID, "name": rule.Name, "tool_pattern": rule.ToolPattern, "input_regex": rule.InputRegex,
		"priority": rule.Priority, "action": rule.Action, "enabled": rule.Enabled,
		"timeout_seconds": rule.TimeoutSeconds, "created_at": rule.CreatedAt, "updated_at": rule.UpdatedAt,
	}
}

func decodePolicyRule(raw []byte, base blackboard.AgentPolicyRule) (blackboard.AgentPolicyRule, error) {
	var in struct {
		Name           *string `json:"name"`
		ToolPattern    *string `json:"tool_pattern"`
		InputRegex     *string `json:"input_regex"`
		Priority       *int    `json:"priority"`
		Action         *string `json:"action"`
		Enabled        *bool   `json:"enabled"`
		TimeoutSeconds *int    `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return base, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	if in.Name != nil {
		base.Name = strings.TrimSpace(*in.Name)
	}
	if in.ToolPattern != nil {
		base.ToolPattern = strings.TrimSpace(*in.ToolPattern)
	}
	if in.InputRegex != nil {
		base.InputRegex = *in.InputRegex
	}
	if in.Priority != nil {
		base.Priority = *in.Priority
	}
	if in.Action != nil {
		base.Action = strings.ToLower(strings.TrimSpace(*in.Action))
	}
	if in.Enabled != nil {
		base.Enabled = *in.Enabled
	}
	if in.TimeoutSeconds != nil {
		base.TimeoutSeconds = *in.TimeoutSeconds
	}
	if base.Name == "" {
		base.Name = base.ToolPattern + " rule"
	}
	if base.ToolPattern == "" {
		base.ToolPattern = "*"
	}
	switch base.Action {
	case "allow", "deny", "ask":
	default:
		return base, fmt.Errorf("%w: action must be allow, deny or ask", ErrInvalidInput)
	}
	if base.InputRegex != "" {
		if _, err := regexp.Compile(base.InputRegex); err != nil {
			return base, fmt.Errorf("%w: invalid input_regex: %v", ErrInvalidInput, err)
		}
	}
	if base.Priority < -10000 || base.Priority > 10000 {
		return base, fmt.Errorf("%w: priority out of range", ErrInvalidInput)
	}
	if base.TimeoutSeconds < 0 || base.TimeoutSeconds > 86400 {
		return base, fmt.Errorf("%w: timeout_seconds out of range", ErrInvalidInput)
	}
	return base, nil
}

func (s *Server) handleListPolicyRules(w http.ResponseWriter, r *http.Request) {
	rules, err := s.engine.board.ListAgentPolicyRules()
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(rules))
	for _, rule := range rules {
		out = append(out, policyRuleResponse(rule))
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": out})
}

func (s *Server) handleCreatePolicyRule(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || !json.Valid(raw) {
		writeError(w, http.StatusBadRequest, "agent.invalid_json", "请求体不是合法 JSON")
		return
	}
	rule, err := decodePolicyRule(raw, blackboard.AgentPolicyRule{Enabled: true, Priority: 100})
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	saved, err := s.engine.board.UpsertAgentPolicyRule(rule)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "policy.rule_created", saved.ID, mustJSON(policyRuleResponse(saved)))
	writeJSON(w, http.StatusCreated, map[string]any{"rule": policyRuleResponse(saved)})
}

func (s *Server) handleUpdatePolicyRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, ok, err := s.engine.board.GetAgentPolicyRule(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.policy_rule_not_found", "policy rule not found")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || !json.Valid(raw) {
		writeError(w, http.StatusBadRequest, "agent.invalid_json", "请求体不是合法 JSON")
		return
	}
	updated, err := decodePolicyRule(raw, existing)
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	saved, err := s.engine.board.UpsertAgentPolicyRule(updated)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "policy.rule_updated", saved.ID, mustJSON(policyRuleResponse(saved)))
	writeJSON(w, http.StatusOK, map[string]any{"rule": policyRuleResponse(saved)})
}

func (s *Server) handleDeletePolicyRule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.engine.board.DeleteAgentPolicyRule(id); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "policy.rule_deleted", id, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// ---- tool catalog ----

func (s *Server) handleToolCatalog(w http.ResponseWriter, r *http.Request) {
	roleKey := strings.TrimSpace(r.URL.Query().Get("role"))
	if roleKey == "" {
		roleKey = "command"
	}
	switch roleKey {
	case "triage", "command", "solver", "writeup":
	default:
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "unknown role")
		return
	}
	tools := BuildTools(s.engine.broker, "", "", "", "", roleKey)
	type entry struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ReadOnly    bool   `json:"read_only"`
		Source      string `json:"source"`
		Risk        string `json:"risk"`
		Action      string `json:"default_action"`
	}
	out := make([]entry, 0, len(tools))
	for _, t := range tools {
		risk := s.engine.broker.classifyTool(ToolCall{ToolName: t.Name()})
		source := "native"
		switch {
		case isWorkerToolName(t.Name()):
			source = "worker"
		case strings.HasPrefix(t.Name(), "custom__"):
			source = "custom"
		case strings.HasPrefix(t.Name(), "mcp__"):
			source = "mcp"
		}
		out = append(out, entry{Name: t.Name(), Description: t.Description(), ReadOnly: t.IsReadOnly(nil), Source: source, Risk: risk.Level, Action: risk.Action})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"role": roleKey, "tools": out})
}

// ---- custom tools ----

type customToolPayload struct {
	Key             string            `json:"key"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Kind            string            `json:"kind"`
	Template        string            `json:"template"`
	InputSchema     json.RawMessage   `json:"input_schema"`
	InputSchemaJSON string            `json:"input_schema_json"`
	TimeoutSeconds  int               `json:"timeout_seconds"`
	HTTPMethod      string            `json:"http_method"`
	HTTPURL         string            `json:"http_url"`
	HTTPHeaders     map[string]string `json:"http_headers"`
	HTTPHeadersJSON string            `json:"http_headers_json"`
	HTTPBody        string            `json:"http_body"`
	UseProxy        bool              `json:"use_proxy"`
	Deferred        bool              `json:"deferred"`
	Enabled         *bool             `json:"enabled"`
	Roles           []string          `json:"roles"`
	RoleKeysJSON    string            `json:"role_keys_json"`
	DefaultArgs     map[string]any    `json:"default_args"`
	DefaultArgsJSON string            `json:"default_args_json"`
}

func customToolPayloadToSpec(p customToolPayload, key string) (blackboard.AgentCustomTool, error) {
	spec := blackboard.AgentCustomTool{
		Key: key, Name: p.Name, Description: p.Description, Kind: p.Kind, Template: p.Template,
		TimeoutSeconds: p.TimeoutSeconds, HTTPMethod: p.HTTPMethod, HTTPURL: p.HTTPURL, HTTPBody: p.HTTPBody,
		UseProxy: p.UseProxy, Deferred: p.Deferred, Enabled: true,
	}
	if spec.Key == "" {
		spec.Key = p.Key
	}
	if p.Enabled != nil {
		spec.Enabled = *p.Enabled
	}
	if len(p.InputSchema) > 0 && string(p.InputSchema) != "null" {
		spec.InputSchemaJSON = string(p.InputSchema)
	} else if strings.TrimSpace(p.InputSchemaJSON) != "" {
		spec.InputSchemaJSON = p.InputSchemaJSON
	} else {
		spec.InputSchemaJSON = "{}"
	}
	if p.HTTPHeaders != nil {
		data, _ := json.Marshal(p.HTTPHeaders)
		spec.HTTPHeadersJSON = string(data)
	} else if strings.TrimSpace(p.HTTPHeadersJSON) != "" {
		spec.HTTPHeadersJSON = p.HTTPHeadersJSON
	} else {
		spec.HTTPHeadersJSON = "{}"
	}
	if p.Roles != nil {
		data, _ := json.Marshal(p.Roles)
		spec.RoleKeysJSON = string(data)
	} else if strings.TrimSpace(p.RoleKeysJSON) != "" {
		spec.RoleKeysJSON = p.RoleKeysJSON
	}
	if p.DefaultArgs != nil {
		data, _ := json.Marshal(p.DefaultArgs)
		spec.DefaultArgsJSON = string(data)
	} else if strings.TrimSpace(p.DefaultArgsJSON) != "" {
		spec.DefaultArgsJSON = p.DefaultArgsJSON
	}
	return validateCustomToolSpec(spec)
}

func customToolResponse(t blackboard.AgentCustomTool) map[string]any {
	var schema any = map[string]any{}
	_ = json.Unmarshal([]byte(t.InputSchemaJSON), &schema)
	var headers any = map[string]any{}
	_ = json.Unmarshal([]byte(t.HTTPHeadersJSON), &headers)
	var defaults any = map[string]any{}
	_ = json.Unmarshal([]byte(t.DefaultArgsJSON), &defaults)
	return map[string]any{
		"key": t.Key, "name": t.Name, "description": t.Description, "kind": t.Kind, "template": t.Template,
		"input_schema": schema, "timeout_seconds": t.TimeoutSeconds, "http_method": t.HTTPMethod,
		"http_url": t.HTTPURL, "http_headers": headers, "http_body": t.HTTPBody, "use_proxy": t.UseProxy,
		"deferred": t.Deferred, "enabled": t.Enabled, "roles": blackboard.DecodeStringList(t.RoleKeysJSON),
		"default_args": defaults, "created_at": t.CreatedAt, "updated_at": t.UpdatedAt,
	}
}

func (s *Server) handleListCustomTools(w http.ResponseWriter, r *http.Request) {
	tools, err := s.engine.board.ListAgentCustomTools()
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		out = append(out, customToolResponse(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": out})
}

func (s *Server) handleCreateCustomTool(w http.ResponseWriter, r *http.Request) {
	var p customToolPayload
	if !decodeJSON(w, r, &p, 1<<20) {
		return
	}
	spec, err := customToolPayloadToSpec(p, strings.TrimSpace(p.Key))
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if _, exists, _ := s.engine.board.GetAgentCustomTool(spec.Key); exists {
		writeError(w, http.StatusConflict, "agent.custom_tool_exists", "custom tool "+spec.Key+" already exists")
		return
	}
	saved, err := s.engine.board.UpsertAgentCustomTool(spec)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "custom_tool.created", saved.Key, mustJSON(customToolResponse(saved)))
	writeJSON(w, http.StatusCreated, map[string]any{"tool": customToolResponse(saved)})
}

func (s *Server) handleUpdateCustomTool(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	existing, ok, err := s.engine.board.GetAgentCustomTool(key)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.custom_tool_not_found", "custom tool not found")
		return
	}
	var p customToolPayload
	if !decodeJSON(w, r, &p, 1<<20) {
		return
	}
	spec, err := customToolPayloadToSpec(p, key)
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	spec.CreatedAt = existing.CreatedAt
	if p.Enabled == nil {
		spec.Enabled = existing.Enabled
	}
	saved, err := s.engine.board.UpsertAgentCustomTool(spec)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "custom_tool.updated", saved.Key, mustJSON(customToolResponse(saved)))
	writeJSON(w, http.StatusOK, map[string]any{"tool": customToolResponse(saved)})
}

func (s *Server) handleDeleteCustomTool(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if err := s.engine.board.DeleteAgentCustomTool(key); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "custom_tool.deleted", key, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleTestCustomTool(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionID string             `json:"session_id"`
		Key       string             `json:"key"`
		Tool      *customToolPayload `json:"tool"`
		Input     json.RawMessage    `json:"input"`
	}
	if !decodeJSON(w, r, &in, 1<<20) {
		return
	}
	var spec blackboard.AgentCustomTool
	switch {
	case in.Tool != nil:
		key := strings.TrimSpace(in.Tool.Key)
		if key == "" {
			key = strings.TrimSpace(in.Key)
		}
		if key == "" {
			key = "test"
		}
		built, err := customToolPayloadToSpec(*in.Tool, key)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		spec = built
	case strings.TrimSpace(in.Key) != "":
		existing, ok, err := s.engine.board.GetAgentCustomTool(strings.TrimSpace(in.Key))
		if err != nil {
			apiError(w, err)
			return
		}
		if !ok {
			writeError(w, http.StatusNotFound, "agent.custom_tool_not_found", "custom tool not found")
			return
		}
		spec = existing
	default:
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "tool or key is required")
		return
	}
	if spec.Kind == "shell" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "shell declarations are not executable and cannot be tested")
		return
	}
	sessionID := strings.TrimSpace(in.SessionID)
	cleanupSession := false
	if sessionID == "" {
		sess, err := s.engine.CreateSessionWithRole("[custom-tool-test]", "", "command")
		if err != nil {
			apiError(w, err)
			return
		}
		sessionID = sess.ID
		cleanupSession = true
		defer func() { _ = s.engine.DeleteSession(sess.ID) }()
	} else if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil || !ok {
		writeError(w, http.StatusNotFound, "agent.session_not_found", "session not found")
		return
	}
	input := in.Input
	if len(input) == 0 || string(input) == "null" {
		input = json.RawMessage("{}")
	}
	if !json.Valid(input) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "input must be valid JSON")
		return
	}
	outcome, err := s.engine.broker.Execute(r.Context(), ToolCall{
		SessionID: sessionID, RunID: "operator-test", TurnID: "operator-test", ToolUseID: newID("test"),
		ToolName: "custom__" + spec.Key, Input: input, OperatorApproved: true, CustomSpec: &spec, TestRun: true,
	})
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "custom_tool.tested", spec.Key, mustJSON(map[string]any{
		"status": outcome.Status, "is_error": outcome.IsError, "tool_run_id": outcome.ToolRunID,
	}))
	writeJSON(w, http.StatusOK, map[string]any{
		"tool_run": map[string]any{
			"id": outcome.ToolRunID, "status": outcome.Status, "is_error": outcome.IsError,
			"exit_code": outcome.ExitCode, "duration_ms": outcome.DurationMS, "output": truncateText(outcome.Output, 20000),
			"artifact_id": outcome.ArtifactID, "evidence_id": outcome.EvidenceID, "sha256": outcome.SHA256,
		},
		"cleaned_up": cleanupSession,
	})
}

// ---- skills ----

func (s *Server) skillsListResponse() ([]map[string]any, error) {
	sm := s.engine.eco.skills
	usage, err := s.engine.board.ListAgentSkillUsage()
	if err != nil {
		return nil, err
	}
	bySkill := map[string][]blackboard.AgentSkillUsage{}
	for _, u := range usage {
		bySkill[u.Skill] = append(bySkill[u.Skill], u)
	}
	metas, _ := s.engine.board.ListAgentSkillMeta()
	metaBySkill := map[string]blackboard.AgentSkillMeta{}
	for _, m := range metas {
		metaBySkill[m.Skill] = m
	}
	gated := s.engine.eco.mcpGatedServers()
	out := []map[string]any{}
	for _, def := range sm.list() {
		meta := metaBySkill[def.Name]
		roles := blackboard.DecodeStringList(meta.RolesJSON)
		if roles == nil {
			roles = []string{}
		}
		calls, misses := 0, 0
		var lastCalled, lastMiss int64
		for _, u := range bySkill[def.Name] {
			calls += u.Calls
			misses += u.Misses
			if u.LastCalledAt > lastCalled {
				lastCalled = u.LastCalledAt
			}
			if u.LastMissAt > lastMiss {
				lastMiss = u.LastMissAt
			}
		}
		allowedTools, mcps := def.AllowedTools, def.MCPs
		if allowedTools == nil {
			allowedTools = []string{}
		}
		if mcps == nil {
			mcps = []string{}
		}
		item := map[string]any{
			"name": def.Name, "description": def.Description, "allowed_tools": allowedTools, "mcps": mcps,
			"files": def.Files, "roles": roles, "hidden": meta.Hidden,
			"usage":             map[string]any{"calls": calls, "misses": misses, "last_called_at": lastCalled, "last_miss_at": lastMiss},
			"mcp_gated_servers": []string{},
		}
		var gatedHere []string
		for _, m := range def.MCPs {
			if gated[m] {
				gatedHere = append(gatedHere, m)
			}
		}
		if len(gatedHere) > 0 {
			item["mcp_gated_servers"] = gatedHere
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Server) handleListSkills(w http.ResponseWriter, r *http.Request) {
	list, err := s.skillsListResponse()
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"skills": list, "root": s.engine.eco.skills.root})
}

func (s *Server) handleSkillUsage(w http.ResponseWriter, r *http.Request) {
	usage, err := s.engine.board.ListAgentSkillUsage()
	if err != nil {
		apiError(w, err)
		return
	}
	if usage == nil {
		usage = []blackboard.AgentSkillUsage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"usage": usage})
}

func skillMetaFromRequest(raw json.RawMessage) (blackboard.AgentSkillMeta, error) {
	var in struct {
		Roles  []string `json:"roles"`
		Hidden *bool    `json:"hidden"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return blackboard.AgentSkillMeta{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	for _, r := range in.Roles {
		switch strings.ToLower(strings.TrimSpace(r)) {
		case "triage", "command", "solver", "writeup", "*", "all":
		default:
			return blackboard.AgentSkillMeta{}, fmt.Errorf("%w: unknown role %q", ErrInvalidInput, r)
		}
	}
	data, _ := json.Marshal(in.Roles)
	meta := blackboard.AgentSkillMeta{RolesJSON: string(data)}
	if in.Hidden != nil {
		meta.Hidden = *in.Hidden
	}
	return meta, nil
}

func (s *Server) handleCreateSkill(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if !decodeJSON(w, r, &in, 1<<20) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if err := s.engine.eco.skills.createSkill(name, in.Content); err != nil {
		status := http.StatusBadRequest
		code := "agent.skill_invalid"
		if errors.Is(err, errSkillExists) {
			status, code = http.StatusConflict, "agent.skill_exists"
		}
		writeError(w, status, code, err.Error())
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "skill.created", name, mustJSON(map[string]any{"name": name}))
	writeJSON(w, http.StatusCreated, map[string]any{"skill": map[string]any{"name": name}})
}

func (s *Server) handleGetSkill(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	def, ok := s.engine.eco.skills.get(name)
	if !ok {
		writeError(w, http.StatusNotFound, "agent.skill_not_found", "skill not found")
		return
	}
	meta := s.engine.eco.skills.skillMeta(name)
	usage, _ := s.engine.board.ListAgentSkillUsage()
	var usageRows []blackboard.AgentSkillUsage
	for _, u := range usage {
		if u.Skill == name {
			usageRows = append(usageRows, u)
		}
	}
	if usageRows == nil {
		usageRows = []blackboard.AgentSkillUsage{}
	}
	allowedTools, mcps := def.AllowedTools, def.MCPs
	if allowedTools == nil {
		allowedTools = []string{}
	}
	if mcps == nil {
		mcps = []string{}
	}
	roles := blackboard.DecodeStringList(meta.RolesJSON)
	if roles == nil {
		roles = []string{}
	}
	files := def.Files
	if files == nil {
		files = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name": def.Name, "description": def.Description, "allowed_tools": allowedTools, "mcps": mcps,
		"files": files, "content": def.Raw, "roles": roles,
		"hidden": meta.Hidden, "usage": usageRows,
	})
}

func (s *Server) handleUpdateSkillMeta(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := s.engine.eco.skills.get(name); !ok {
		writeError(w, http.StatusNotFound, "agent.skill_not_found", "skill not found")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || !json.Valid(raw) {
		writeError(w, http.StatusBadRequest, "agent.invalid_json", "请求体不是合法 JSON")
		return
	}
	meta, err := skillMetaFromRequest(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	meta.Skill = name
	if err := s.engine.board.UpsertAgentSkillMeta(meta); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "skill.meta_updated", name, mustJSON(map[string]any{
		"roles": blackboard.DecodeStringList(meta.RolesJSON), "hidden": meta.Hidden,
	}))
	writeJSON(w, http.StatusOK, map[string]any{"skill": name, "roles": blackboard.DecodeStringList(meta.RolesJSON), "hidden": meta.Hidden})
}

func (s *Server) handleDeleteSkill(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.engine.eco.skills.deleteSkill(name); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errSkillNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, "agent.skill_delete_failed", err.Error())
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "skill.deleted", name, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleRenameSkill(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var in struct {
		NewName string `json:"new_name"`
	}
	if !decodeJSON(w, r, &in, 1<<20) {
		return
	}
	if err := s.engine.eco.skills.renameSkill(name, strings.TrimSpace(in.NewName)); err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, errSkillNotFound):
			status = http.StatusNotFound
		case errors.Is(err, errSkillExists):
			status = http.StatusConflict
		}
		writeError(w, status, "agent.skill_rename_failed", err.Error())
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "skill.renamed", name, mustJSON(map[string]any{"new_name": strings.TrimSpace(in.NewName)}))
	writeJSON(w, http.StatusOK, map[string]any{"name": strings.TrimSpace(in.NewName)})
}

func (s *Server) handleGetSkillFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	def, ok := s.engine.eco.skills.get(name)
	if !ok {
		writeError(w, http.StatusNotFound, "agent.skill_not_found", "skill not found")
		return
	}
	content, err := s.engine.eco.skills.readResource(def, r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.skill_invalid_path", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "path": r.URL.Query().Get("path"), "content": content})
}

func (s *Server) handlePutSkillFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !decodeJSON(w, r, &in, 2<<20) {
		return
	}
	if strings.TrimSpace(in.Path) == "" {
		in.Path = "SKILL.md"
	}
	if err := s.engine.eco.skills.writeSkillFile(name, in.Path, in.Content); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errSkillNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, "agent.skill_write_failed", err.Error())
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "skill.file_updated", name, mustJSON(map[string]any{"path": in.Path, "bytes": len(in.Content)}))
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "path": in.Path})
}

func (s *Server) handleUploadSkill(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_upload", "multipart/form-data with name + file is required")
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	overwrite := strings.EqualFold(r.FormValue("overwrite"), "true") || r.FormValue("overwrite") == "1"
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_upload", "file field is required: "+err.Error())
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 8<<20+1))
	if err != nil || len(data) > 8<<20 {
		writeError(w, http.StatusBadRequest, "agent.invalid_upload", "zip file must be at most 8MiB")
		return
	}
	files, err := s.engine.eco.skills.importZip(name, data, overwrite)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errSkillExists) {
			status = http.StatusConflict
		}
		writeError(w, status, "agent.skill_upload_failed", err.Error())
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "skill.uploaded", name, mustJSON(map[string]any{"files": files, "overwrite": overwrite}))
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "files": files})
}

// ---- MCP ----

type mcpServerPayload struct {
	Name           string            `json:"name"`
	Transport      string            `json:"transport"`
	Command        string            `json:"command"`
	Args           []string          `json:"args"`
	ArgsJSON       string            `json:"args_json"`
	Env            map[string]string `json:"env"`
	EnvJSON        string            `json:"env_json"`
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers"`
	HeadersJSON    string            `json:"headers_json"`
	Enabled        *bool             `json:"enabled"`
	Roles          []string          `json:"roles"`
	RoleKeysJSON   string            `json:"role_keys_json"`
	TimeoutSeconds int               `json:"timeout_seconds"`
	Deferred       bool              `json:"deferred"`
}

var sensitiveKeyRe = regexp.MustCompile(`(?i)(authorization|cookie|token|secret|password|api[-_]?key|auth)`)

func validateRefOrPlainSecret(key, value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("value for %s contains CR/LF", key)
	}
	if sensitiveKeyRe.MatchString(key) {
		if !strings.Contains(value, "secret:") && !strings.Contains(value, "env:") {
			return fmt.Errorf("%s looks sensitive: use a secret:name or env:NAME reference instead of an inline value", key)
		}
	}
	return nil
}

func mcpPayloadToSpec(p mcpServerPayload, name string) (blackboard.AgentMCPServer, error) {
	s := blackboard.AgentMCPServer{
		Name: name, Transport: strings.ToLower(strings.TrimSpace(p.Transport)), Command: strings.TrimSpace(p.Command),
		URL: strings.TrimSpace(p.URL), Enabled: true, Deferred: p.Deferred, TimeoutSeconds: p.TimeoutSeconds,
	}
	if s.Name == "" {
		s.Name = strings.TrimSpace(p.Name)
	}
	if !mcpNameRe.MatchString(s.Name) {
		return s, fmt.Errorf("%w: server name must match %s", ErrInvalidInput, mcpNameRe.String())
	}
	if s.Transport == "" {
		s.Transport = "stdio"
	}
	switch s.Transport {
	case "stdio", "http", "sse":
	default:
		return s, fmt.Errorf("%w: transport must be stdio, http or sse", ErrInvalidInput)
	}
	if s.TimeoutSeconds <= 0 {
		s.TimeoutSeconds = 30
	}
	if s.TimeoutSeconds > 600 {
		return s, fmt.Errorf("%w: timeout_seconds must be <= 600", ErrInvalidInput)
	}
	if p.Enabled != nil {
		s.Enabled = *p.Enabled
	}
	args := p.Args
	if args == nil && strings.TrimSpace(p.ArgsJSON) != "" {
		if err := json.Unmarshal([]byte(p.ArgsJSON), &args); err != nil {
			return s, fmt.Errorf("%w: args must be an array of strings", ErrInvalidInput)
		}
	}
	if args == nil {
		args = []string{}
	}
	env := p.Env
	if env == nil && strings.TrimSpace(p.EnvJSON) != "" {
		if err := json.Unmarshal([]byte(p.EnvJSON), &env); err != nil {
			return s, fmt.Errorf("%w: env must be an object of strings", ErrInvalidInput)
		}
	}
	if env == nil {
		env = map[string]string{}
	}
	headers := p.Headers
	if headers == nil && strings.TrimSpace(p.HeadersJSON) != "" {
		if err := json.Unmarshal([]byte(p.HeadersJSON), &headers); err != nil {
			return s, fmt.Errorf("%w: headers must be an object of strings", ErrInvalidInput)
		}
	}
	if headers == nil {
		headers = map[string]string{}
	}
	switch s.Transport {
	case "stdio":
		if s.Command == "" {
			return s, fmt.Errorf("%w: stdio server requires command", ErrInvalidInput)
		}
		s.URL = ""
		headers = map[string]string{}
	case "http", "sse":
		if s.URL == "" {
			return s, fmt.Errorf("%w: %s server requires url", ErrInvalidInput, s.Transport)
		}
		u, err := parseHTTPURL(s.URL)
		if err != nil {
			return s, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		_ = u
		s.Command = ""
		args = []string{}
	}
	for k, v := range env {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "=\x00") {
			return s, fmt.Errorf("%w: invalid env key %q", ErrInvalidInput, k)
		}
		if err := validateRefOrPlainSecret(k, v); err != nil {
			return s, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	}
	for k, v := range headers {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "\r\n:") {
			return s, fmt.Errorf("%w: invalid header name %q", ErrInvalidInput, k)
		}
		if err := validateRefOrPlainSecret(k, v); err != nil {
			return s, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	}
	roles := p.Roles
	if roles == nil && strings.TrimSpace(p.RoleKeysJSON) != "" {
		roles = blackboard.DecodeStringList(p.RoleKeysJSON)
	}
	for _, r := range roles {
		switch strings.ToLower(strings.TrimSpace(r)) {
		case "triage", "command", "solver", "writeup", "*", "all":
		default:
			return s, fmt.Errorf("%w: unknown role %q", ErrInvalidInput, r)
		}
	}
	if roles == nil {
		roles = []string{}
	}
	argsJSON, _ := json.Marshal(args)
	envJSON, _ := json.Marshal(env)
	headersJSON, _ := json.Marshal(headers)
	rolesJSON, _ := json.Marshal(roles)
	s.ArgsJSON, s.EnvJSON, s.HeadersJSON, s.RoleKeysJSON = string(argsJSON), string(envJSON), string(headersJSON), string(rolesJSON)
	return s, nil
}

func mcpServerResponse(srv blackboard.AgentMCPServer, tools []blackboard.AgentMCPTool) map[string]any {
	var args any = []string{}
	_ = json.Unmarshal([]byte(srv.ArgsJSON), &args)
	var env any = map[string]string{}
	_ = json.Unmarshal([]byte(srv.EnvJSON), &env)
	var headers any = map[string]string{}
	_ = json.Unmarshal([]byte(srv.HeadersJSON), &headers)
	toolList := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		var schema any = map[string]any{}
		_ = json.Unmarshal([]byte(t.InputSchemaJSON), &schema)
		var ann any = map[string]any{}
		_ = json.Unmarshal([]byte(t.AnnotationsJSON), &ann)
		toolList = append(toolList, map[string]any{
			"name": t.Name, "description": t.Description, "input_schema": schema, "annotations": ann,
			"discovered_at": t.DiscoveredAt,
		})
	}
	return map[string]any{
		"name": srv.Name, "transport": srv.Transport, "command": srv.Command, "args": args, "env": env,
		"url": srv.URL, "headers": headers, "enabled": srv.Enabled,
		"roles": blackboard.DecodeStringList(srv.RoleKeysJSON), "timeout_seconds": srv.TimeoutSeconds,
		"deferred": srv.Deferred, "last_health": srv.LastHealth, "last_error": srv.LastError,
		"last_discovered_at": srv.LastDiscoveredAt, "created_at": srv.CreatedAt, "updated_at": srv.UpdatedAt,
		"tools": toolList,
	}
}

func (s *Server) mcpServersResponse() []map[string]any {
	servers, err := s.engine.board.ListAgentMCPServers()
	if err != nil {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(servers))
	for _, srv := range servers {
		tools, _ := s.engine.board.ListAgentMCPTools(srv.Name)
		item := mcpServerResponse(srv, tools)
		item["gated_by_skill"] = s.engine.eco.mcpGatedServers()[srv.Name]
		out = append(out, item)
	}
	return out
}

func (s *Server) handleListMCPServers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"servers": s.mcpServersResponse()})
}

func (s *Server) handleCreateMCPServer(w http.ResponseWriter, r *http.Request) {
	var p mcpServerPayload
	if !decodeJSON(w, r, &p, 1<<20) {
		return
	}
	spec, err := mcpPayloadToSpec(p, strings.TrimSpace(p.Name))
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if _, exists, _ := s.engine.board.GetAgentMCPServer(spec.Name); exists {
		writeError(w, http.StatusConflict, "agent.mcp_server_exists", "MCP server "+spec.Name+" already exists")
		return
	}
	saved, err := s.engine.board.UpsertAgentMCPServer(spec)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "mcp.server_created", saved.Name, mustJSON(mcpServerResponse(saved, nil)))
	writeJSON(w, http.StatusCreated, map[string]any{"server": mcpServerResponse(saved, nil)})
}

func (s *Server) handleUpdateMCPServer(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	existing, ok, err := s.engine.board.GetAgentMCPServer(name)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.mcp_server_not_found", "MCP server not found")
		return
	}
	var p mcpServerPayload
	if !decodeJSON(w, r, &p, 1<<20) {
		return
	}
	spec, err := mcpPayloadToSpec(p, name)
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	spec.CreatedAt = existing.CreatedAt
	if p.Enabled == nil {
		spec.Enabled = existing.Enabled
	}
	// Keep the previously discovered tool cache; refreshed only by discover.
	spec.LastHealth, spec.LastError, spec.LastDiscoveredAt = existing.LastHealth, existing.LastError, existing.LastDiscoveredAt
	saved, err := s.engine.board.UpsertAgentMCPServer(spec)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "mcp.server_updated", saved.Name, mustJSON(mcpServerResponse(saved, nil)))
	writeJSON(w, http.StatusOK, map[string]any{"server": mcpServerResponse(saved, nil)})
}

func (s *Server) handleDeleteMCPServer(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.engine.board.DeleteAgentMCPServer(name); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "mcp.server_deleted", name, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleSetMCPServerEnabled(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	srv, ok, err := s.engine.board.GetAgentMCPServer(name)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.mcp_server_not_found", "MCP server not found")
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &in, 1<<20) {
		return
	}
	srv.Enabled = in.Enabled
	saved, err := s.engine.board.UpsertAgentMCPServer(srv)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "mcp.server_enabled", name, mustJSON(map[string]any{"enabled": saved.Enabled}))
	writeJSON(w, http.StatusOK, map[string]any{"server": mcpServerResponse(saved, nil)})
}

func (s *Server) handleTestMCPServer(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	srv, ok, err := s.engine.board.GetAgentMCPServer(name)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.mcp_server_not_found", "MCP server not found")
		return
	}
	var in struct {
		SessionID string `json:"session_id"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	sessionID := strings.TrimSpace(in.SessionID)
	if sessionID == "" {
		sessionID = "control"
	}
	count, err := s.engine.eco.mcp.TestConnection(r.Context(), sessionID, srv)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": RedactResearchText(err.Error()), "tools": 0})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tools": count})
}

func (s *Server) handleDiscoverMCPServer(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	srv, ok, err := s.engine.board.GetAgentMCPServer(name)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.mcp_server_not_found", "MCP server not found")
		return
	}
	var in struct {
		SessionID string `json:"session_id"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	sessionID := strings.TrimSpace(in.SessionID)
	if sessionID == "" {
		sessionID = "control"
	}
	tools, err := s.engine.eco.mcp.discover(r.Context(), sessionID, srv)
	if err != nil {
		_ = s.engine.board.UpdateAgentMCPHealth(name, "unhealthy", truncateText(RedactResearchText(err.Error()), 500))
		_ = s.engine.board.AppendAgentAudit("", "operator", "mcp.discover_failed", name, mustJSON(map[string]any{"error": truncateText(RedactResearchText(err.Error()), 300)}))
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": RedactResearchText(err.Error())})
		return
	}
	if err := s.engine.board.ReplaceAgentMCPTools(name, tools); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "mcp.discovered", name, mustJSON(map[string]any{"tools": len(tools)}))
	updated, _, _ := s.engine.board.GetAgentMCPServer(name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tools": len(tools), "server": mcpServerResponse(updated, tools)})
}

func (s *Server) handleListMCPTools(w http.ResponseWriter, r *http.Request) {
	server := r.URL.Query().Get("server")
	var tools []blackboard.AgentMCPTool
	var err error
	if server != "" {
		tools, err = s.engine.board.ListAgentMCPTools(server)
	} else {
		tools, err = s.engine.board.ListAllAgentMCPTools()
	}
	if err != nil {
		apiError(w, err)
		return
	}
	if tools == nil {
		tools = []blackboard.AgentMCPTool{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": tools})
}

// ---- secrets (write-only) ----

func (s *Server) handleListSecrets(w http.ResponseWriter, r *http.Request) {
	if s.engine.secrets == nil {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "secrets": []any{}})
		return
	}
	records, err := s.engine.secrets.List()
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		out = append(out, map[string]any{
			"name": rec.Name, "hint": rec.Hint, "scope": rec.Scope, "status": rec.Status,
			"current_version": rec.CurrentVersion, "key_fingerprint": rec.KeyFingerprint,
			"created_at": rec.CreatedAt, "updated_at": rec.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "secrets": out})
}

func (s *Server) handleSetSecret(w http.ResponseWriter, r *http.Request) {
	if s.engine.secrets == nil {
		writeError(w, http.StatusBadRequest, "agent.secrets_unavailable", "secret store is not configured (set the core master key)")
		return
	}
	var in struct {
		Name  string `json:"name"`
		Value string `json:"value"`
		Hint  string `json:"hint"`
	}
	if !decodeJSON(w, r, &in, 1<<20) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if !secretNameRe.MatchString(name) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "secret name must match "+secretNameRe.String())
		return
	}
	if strings.TrimSpace(in.Value) == "" || len(in.Value) > 16*1024 {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "secret value must be 1..16KiB")
		return
	}
	rec, err := s.engine.secrets.Set(name, in.Value, in.Hint, "other")
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.secret_failed", err.Error())
		return
	}
	// Audit only metadata, never the value.
	_ = s.engine.board.AppendAgentAudit("", "operator", "secret.set", name, mustJSON(map[string]any{
		"name": name, "hint": rec.Hint, "version": rec.CurrentVersion, "fingerprint": rec.KeyFingerprint,
	}))
	writeJSON(w, http.StatusCreated, map[string]any{"secret": map[string]any{
		"name": rec.Name, "hint": rec.Hint, "current_version": rec.CurrentVersion, "key_fingerprint": rec.KeyFingerprint,
	}})
}

func (s *Server) handleDeleteSecret(w http.ResponseWriter, r *http.Request) {
	if s.engine.secrets == nil {
		writeError(w, http.StatusBadRequest, "agent.secrets_unavailable", "secret store is not configured")
		return
	}
	name := r.PathValue("name")
	if err := s.engine.secrets.Delete(name, false); err != nil {
		writeError(w, http.StatusBadRequest, "agent.secret_delete_failed", err.Error())
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "secret.deleted", name, "{}")
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// ---- read-only audit / usage ----

func (s *Server) handleGlobalAudit(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session_id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	entries, err := s.engine.board.ListAgentAudit(sessionID, limit)
	if err != nil {
		apiError(w, err)
		return
	}
	if entries == nil {
		entries = []blackboard.AgentAuditEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "session_id": sessionID})
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	type toolAgg struct {
		Name      string `json:"name"`
		Count     int    `json:"count"`
		Completed int    `json:"completed"`
		Failed    int    `json:"failed"`
		Denied    int    `json:"denied"`
		Errors    int    `json:"errors"`
	}
	aggregate := map[string]*toolAgg{}
	approvalCounts := map[string]int{}
	totals := map[string]any{
		"turns": 0, "input_tokens": 0, "output_tokens": 0, "tool_runs": 0, "approvals": 0,
	}
	addRun := func(t blackboard.AgentToolRun) {
		agg := aggregate[t.ToolName]
		if agg == nil {
			agg = &toolAgg{Name: t.ToolName}
			aggregate[t.ToolName] = agg
		}
		agg.Count++
		switch t.Status {
		case "completed":
			agg.Completed++
		case "failed":
			agg.Failed++
		case "denied", "rejected", "expired":
			agg.Denied++
		}
		if t.Error != "" && t.Status != "completed" {
			agg.Errors++
		}
		totals["tool_runs"] = totals["tool_runs"].(int) + 1
	}
	addApprovals := func(list []blackboard.AgentApproval) {
		for _, a := range list {
			approvalCounts[a.Status]++
			totals["approvals"] = totals["approvals"].(int) + 1
		}
	}
	addTurns := func(list []blackboard.AgentTurn, sessionKeys map[string]bool) {
		for _, t := range list {
			if sessionKeys != nil && !sessionKeys[t.SessionID] {
				continue
			}
			totals["turns"] = totals["turns"].(int) + 1
			var u map[string]any
			if json.Unmarshal([]byte(t.UsageJSON), &u) == nil {
				totals["input_tokens"] = totals["input_tokens"].(int) + intFromAny(u["input_tokens"])
				totals["output_tokens"] = totals["output_tokens"].(int) + intFromAny(u["output_tokens"])
			}
		}
	}
	if sessionID != "" {
		if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
			apiError(w, err)
			return
		} else if !ok {
			apiError(w, ErrUnknownSession)
			return
		}
		runs, _ := s.engine.board.ListAgentToolRuns(sessionID, 1000)
		for _, t := range runs {
			addRun(t)
		}
		approvals, _ := s.engine.board.ListAgentApprovals(sessionID, 1000)
		addApprovals(approvals)
		turns, _ := s.engine.board.ListAgentTurns(sessionID, 1000)
		addTurns(turns, nil)
	} else {
		sessions, _ := s.engine.board.ListAgentSessions(200)
		keys := map[string]bool{}
		for _, sess := range sessions {
			keys[sess.ID] = true
			runs, _ := s.engine.board.ListAgentToolRuns(sess.ID, 500)
			for _, t := range runs {
				addRun(t)
			}
			approvals, _ := s.engine.board.ListAgentApprovals(sess.ID, 200)
			addApprovals(approvals)
		}
		for _, sess := range sessions {
			turns, _ := s.engine.board.ListAgentTurns(sess.ID, 1000)
			addTurns(turns, keys)
		}
	}
	tools := make([]toolAgg, 0, len(aggregate))
	for _, agg := range aggregate {
		tools = append(tools, *agg)
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Count > tools[j].Count })
	skills, _ := s.engine.board.ListAgentSkillUsage()
	if skills == nil {
		skills = []blackboard.AgentSkillUsage{}
	}
	trafficStats, _ := s.engine.board.AgentTrafficStats()
	writeJSON(w, http.StatusOK, map[string]any{
		"session_id": sessionID, "totals": totals, "tools": tools,
		"approvals_by_status": approvalCounts, "skills": skills, "traffic": trafficStats,
		"generated_at": time.Now().Unix(),
	})
}

// ---- traffic ----

func (s *Server) handleListTraffic(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sessionID := strings.TrimSpace(q.Get("session_id"))
	scope := strings.TrimSpace(q.Get("scope"))
	if scope == "" {
		if sessionID == "" {
			scope = "global"
		} else {
			scope = "session"
		}
	}
	rootID := sessionID
	if sessionID != "" {
		if sess, ok, err := s.engine.board.GetAgentSession(sessionID); err == nil && ok {
			rootID = sess.RootSessionID
			if rootID == "" {
				rootID = sess.ID
			}
		}
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	status, _ := strconv.Atoi(q.Get("status"))
	entries, total, err := s.engine.board.SearchAgentTraffic(blackboard.AgentTrafficFilter{
		SessionID: sessionID, RootSessionID: rootID, Scope: scope, Host: q.Get("host"), Query: q.Get("query"),
		Method: q.Get("method"), Status: status, Limit: limit, Offset: offset,
	})
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		out = append(out, map[string]any{
			"id": e.ID, "session_id": e.SessionID, "root_session_id": e.RootSessionID, "method": e.Method,
			"scheme": e.Scheme, "host": e.Host, "port": e.Port, "path": e.Path, "url": e.URL, "status": e.Status,
			"req_bytes": e.ReqBytes, "resp_bytes": e.RespBytes, "content_type": e.ContentType,
			"duration_ms": e.DurationMS, "redacted": e.Redacted, "error": e.Error, "created_at": e.CreatedAt,
			"req_preview": e.ReqPreview, "resp_preview": e.RespPreview,
		})
	}
	stats, _ := s.engine.board.AgentTrafficStats()
	writeJSON(w, http.StatusOK, map[string]any{"entries": out, "total": total, "stats": stats, "scope": scope})
}

func (s *Server) handleCleanupTraffic(w http.ResponseWriter, r *http.Request) {
	settings := s.engine.broker.trafficSettings()
	deletedEntries, deletedBlobs, err := s.engine.board.CleanupAgentTraffic(settings.RetainSeconds, settings.MaxEntries, settings.QuotaBytes)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "traffic.cleanup", "traffic", mustJSON(map[string]any{
		"deleted_entries": deletedEntries, "deleted_blobs": deletedBlobs,
	}))
	stats, _ := s.engine.board.AgentTrafficStats()
	writeJSON(w, http.StatusOK, map[string]any{"deleted_entries": deletedEntries, "deleted_blobs": deletedBlobs, "stats": stats})
}

func (s *Server) handlePurgeTraffic(w http.ResponseWriter, r *http.Request) {
	if err := s.engine.board.PurgeAgentTraffic(); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "traffic.purged", "traffic", "{}")
	writeJSON(w, http.StatusOK, map[string]any{"purged": true})
}

var _ = filepath.Clean
