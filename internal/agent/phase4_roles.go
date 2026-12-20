package agent

// Phase 4 role editing API: validated role updates, append-only prompt
// versions, restore/diff support, effective prompt preview and role visibility.
// Built-in role keys and the fixed host-appended prompt sections cannot be
// changed. Role edits take effect on the next run; a running run keeps the
// prompt it started with.

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

var builtinRoleKeys = []string{"triage", "command", "solver", "writeup"}

const (
	maxRoleNameRunes        = 80
	maxRoleDescriptionRunes = 600
	maxRolePromptBytes      = 64 * 1024
	maxRoleNoteRunes        = 500
	minRoleRunSeconds       = 60
	maxRoleRunSeconds       = 24 * 3600
	maxRoleTurns            = 2000
)

func (s *Server) phase4RoleRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/agent/roles/{key}/versions", s.handleListRoleVersions)
	m.HandleFunc("GET /api/v1/agent/roles/{key}/versions/{version}", s.handleGetRoleVersion)
	m.HandleFunc("POST /api/v1/agent/roles/{key}/versions/{version}/restore", s.handleRestoreRoleVersion)
	m.HandleFunc("POST /api/v1/agent/roles/{key}/restore-default", s.handleRestoreRoleDefault)
	m.HandleFunc("POST /api/v1/agent/roles/{key}/prompt/preview", s.handlePreviewRolePrompt)
	m.HandleFunc("PUT /api/v1/agent/roles/{key}", s.handlePutRole)
	m.HandleFunc("PATCH /api/v1/agent/roles/{key}", s.handlePutRole)
	m.HandleFunc("GET /api/v1/agent/roles/{key}/visibility", s.handleGetRoleVisibility)
	m.HandleFunc("POST /api/v1/agent/roles/{key}/visibility", s.handleSetRoleVisibility)
}

func isBuiltinRoleKey(key string) bool {
	for _, item := range builtinRoleKeys {
		if item == key {
			return true
		}
	}
	return false
}

func builtinRoleDefault(key string) (blackboard.BuiltinAgentRole, bool) {
	for _, role := range blackboard.BuiltinAgentRoles() {
		if role.Key == key {
			return role, true
		}
	}
	return blackboard.BuiltinAgentRole{}, false
}

type roleUpdatePayload struct {
	Key                 *string `json:"key"`
	Name                *string `json:"name"`
	Description         *string `json:"description"`
	SystemPrompt        *string `json:"system_prompt"`
	RunSeconds          *int    `json:"run_seconds"`
	MaxTurns            *int    `json:"max_turns"`
	DefaultModelProfile *string `json:"default_model_profile_id"`
	Enabled             *bool   `json:"enabled"`
	Note                string  `json:"note"`
}

func validateRoleFields(role blackboard.AgentRole) error {
	role.Name = strings.TrimSpace(role.Name)
	if role.Name == "" || utf8.RuneCountInString(role.Name) > maxRoleNameRunes {
		return fmt.Errorf("%w: role name must be 1-%d characters", ErrInvalidInput, maxRoleNameRunes)
	}
	if strings.ContainsAny(role.Name, "\x00\r\n\t") {
		return fmt.Errorf("%w: role name must be a single line", ErrInvalidInput)
	}
	if utf8.RuneCountInString(role.Description) > maxRoleDescriptionRunes {
		return fmt.Errorf("%w: role description must be at most %d characters", ErrInvalidInput, maxRoleDescriptionRunes)
	}
	if len(role.SystemPrompt) > maxRolePromptBytes {
		return fmt.Errorf("%w: system prompt must be at most %d bytes", ErrInvalidInput, maxRolePromptBytes)
	}
	if utf8.ValidString(role.SystemPrompt) == false {
		return fmt.Errorf("%w: system prompt must be valid UTF-8", ErrInvalidInput)
	}
	if err := validateRolePromptTemplate(role.SystemPrompt); err != nil {
		return err
	}
	if role.RunSeconds < minRoleRunSeconds || role.RunSeconds > maxRoleRunSeconds {
		return fmt.Errorf("%w: run_seconds must be between %d and %d", ErrInvalidInput, minRoleRunSeconds, maxRoleRunSeconds)
	}
	if role.MaxTurns < 1 || role.MaxTurns > maxRoleTurns {
		return fmt.Errorf("%w: max_turns must be between 1 and %d", ErrInvalidInput, maxRoleTurns)
	}
	return nil
}

// roleResponse extends the phase-2 role projection with version and default
// metadata so the editor can render current/default/dirty state after reload.
func roleResponse(role blackboard.AgentRole, version int, includePrompt bool) map[string]any {
	out := map[string]any{
		"key": role.Key, "name": role.Name, "description": role.Description,
		"run_seconds": role.RunSeconds, "max_turns": role.MaxTurns,
		"default_model_profile_id": role.DefaultModelProfileID,
		"enabled":                  role.Enabled, "builtin": role.Builtin,
		"version": version, "created_at": role.CreatedAt, "updated_at": role.UpdatedAt,
	}
	if includePrompt {
		out["system_prompt"] = role.SystemPrompt
	}
	if def, ok := builtinRoleDefault(role.Key); ok {
		out["default_name"] = def.Name
		out["default_description"] = def.Description
		out["default_run_seconds"] = def.RunSeconds
		out["default_max_turns"] = def.MaxTurns
		out["default_system_prompt"] = def.SystemPrompt
		out["is_default"] = role.Name == def.Name && role.Description == def.Description &&
			role.SystemPrompt == def.SystemPrompt && role.RunSeconds == def.RunSeconds &&
			role.MaxTurns == def.MaxTurns
	}
	return out
}

func (s *Server) handleListRolesExtended(w http.ResponseWriter, r *http.Request, roles []blackboard.AgentRole) {
	out := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		versions, err := s.engine.board.ListAgentRoleVersions(role.Key)
		if err != nil {
			apiError(w, err)
			return
		}
		version := 1
		if len(versions) > 0 {
			version = versions[0].Version
		}
		out = append(out, roleResponse(role, version, true))
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": out})
}

func (s *Server) handlePutRole(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !isBuiltinRoleKey(key) {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	current, ok, err := s.engine.board.GetAgentRole(key)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	var p roleUpdatePayload
	if !decodeJSON(w, r, &p, 1<<20) {
		return
	}
	if p.Key != nil && strings.TrimSpace(*p.Key) != key {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "role key is immutable")
		return
	}
	next := current
	changed := []string{}
	if p.Name != nil {
		next.Name = strings.TrimSpace(*p.Name)
		changed = append(changed, "name")
	}
	if p.Description != nil {
		next.Description = *p.Description
		changed = append(changed, "description")
	}
	if p.SystemPrompt != nil {
		next.SystemPrompt = *p.SystemPrompt
		changed = append(changed, "system_prompt")
	}
	if p.RunSeconds != nil {
		next.RunSeconds = *p.RunSeconds
		changed = append(changed, "run_seconds")
	}
	if p.MaxTurns != nil {
		next.MaxTurns = *p.MaxTurns
		changed = append(changed, "max_turns")
	}
	if p.DefaultModelProfile != nil {
		modelID := strings.TrimSpace(*p.DefaultModelProfile)
		if modelID == "" {
			modelID = "default"
		}
		if err := s.engine.validateModelProfile(modelID); err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		next.DefaultModelProfileID = modelID
		changed = append(changed, "default_model_profile_id")
	}
	if p.Enabled != nil {
		next.Enabled = *p.Enabled
		changed = append(changed, "enabled")
	}
	if err := validateRoleFields(next); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	note := strings.TrimSpace(p.Note)
	if utf8.RuneCountInString(note) > maxRoleNoteRunes {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "version note is too long")
		return
	}
	saved, version, err := s.engine.board.SaveAgentRoleVersioned(next, note, "update")
	if err != nil {
		apiError(w, err)
		return
	}
	detail := map[string]any{
		"role": key, "version": version.Version, "changed_fields": changed,
		"prompt_sha256": sha256HexString(saved.SystemPrompt), "note": note,
		"enabled": saved.Enabled, "run_seconds": saved.RunSeconds, "max_turns": saved.MaxTurns,
	}
	if err := s.engine.board.AppendAgentAudit("", "operator", "role.updated", key, mustJSON(detail)); err != nil {
		apiError(w, err)
		return
	}
	// Re-read the persisted role so the response is the database row.
	persisted, ok, err := s.engine.board.GetAgentRole(key)
	if err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("role disappeared after update")
		}
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"role":    roleResponse(persisted, version.Version, true),
		"version": version,
	})
}

func (s *Server) handleListRoleVersions(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !isBuiltinRoleKey(key) {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	versions, err := s.engine.board.ListAgentRoleVersions(key)
	if err != nil {
		apiError(w, err)
		return
	}
	if versions == nil {
		versions = []blackboard.AgentRoleVersion{}
	}
	current, ok, err := s.engine.board.GetAgentRole(key)
	if err != nil {
		apiError(w, err)
		return
	}
	currentVersion := 0
	for _, v := range versions {
		if v.Version > currentVersion {
			currentVersion = v.Version
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"role_key": key, "versions": versions, "current_version": currentVersion,
		"current_prompt_sha256": sha256HexString(current.SystemPrompt), "role_found": ok,
	})
}

func (s *Server) handleGetRoleVersion(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	versionNo := 0
	if _, err := fmt.Sscanf(r.PathValue("version"), "%d", &versionNo); err != nil || versionNo < 1 {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid version number")
		return
	}
	v, ok, err := s.engine.board.GetAgentRoleVersion(key, versionNo)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.role_version_not_found", "role version not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": v})
}

func (s *Server) handleRestoreRoleVersion(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !isBuiltinRoleKey(key) {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	versionNo := 0
	if _, err := fmt.Sscanf(r.PathValue("version"), "%d", &versionNo); err != nil || versionNo < 1 {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid version number")
		return
	}
	target, ok, err := s.engine.board.GetAgentRoleVersion(key, versionNo)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.role_version_not_found", "role version not found")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &body, 64*1024) {
			return
		}
	}
	current, ok, err := s.engine.board.GetAgentRole(key)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	next := blackboard.AgentRole{
		Key: key, Name: target.Name, Description: target.Description, SystemPrompt: target.SystemPrompt,
		RunSeconds: target.RunSeconds, MaxTurns: target.MaxTurns,
		DefaultModelProfileID: target.DefaultModelProfileID, Enabled: target.Enabled,
		Builtin: current.Builtin, CreatedAt: current.CreatedAt,
	}
	if strings.TrimSpace(next.DefaultModelProfileID) == "" {
		next.DefaultModelProfileID = "default"
	}
	if err := s.engine.validateModelProfile(next.DefaultModelProfileID); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "the version references an unavailable model profile: "+err.Error())
		return
	}
	if err := validateRoleFields(next); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = fmt.Sprintf("restored from version %d", versionNo)
	}
	if utf8.RuneCountInString(note) > maxRoleNoteRunes {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "version note is too long")
		return
	}
	saved, version, err := s.engine.board.SaveAgentRoleVersioned(next, note, "restore")
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "role.restored", key, mustJSON(map[string]any{
		"role": key, "restored_from": versionNo, "version": version.Version,
		"prompt_sha256": sha256HexString(saved.SystemPrompt), "note": note,
	}))
	persisted, _, _ := s.engine.board.GetAgentRole(key)
	writeJSON(w, http.StatusOK, map[string]any{"role": roleResponse(persisted, version.Version, true), "version": version})
}

func (s *Server) handleRestoreRoleDefault(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	def, ok := builtinRoleDefault(key)
	if !ok {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	current, found, err := s.engine.board.GetAgentRole(key)
	if err != nil {
		apiError(w, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	next := blackboard.AgentRole{
		Key: key, Name: def.Name, Description: def.Description, SystemPrompt: def.SystemPrompt,
		RunSeconds: def.RunSeconds, MaxTurns: def.MaxTurns, DefaultModelProfileID: "default",
		Enabled: true, Builtin: current.Builtin, CreatedAt: current.CreatedAt,
	}
	saved, version, err := s.engine.board.SaveAgentRoleVersioned(next, "restored built-in default", "restore_default")
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "role.default_restored", key, mustJSON(map[string]any{
		"role": key, "version": version.Version, "prompt_sha256": sha256HexString(saved.SystemPrompt),
	}))
	writeJSON(w, http.StatusOK, map[string]any{"role": roleResponse(saved, version.Version, true), "version": version})
}

func (s *Server) handlePreviewRolePrompt(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !isBuiltinRoleKey(key) {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	current, ok, err := s.engine.board.GetAgentRole(key)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	var body struct {
		SystemPrompt *string `json:"system_prompt"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &body, 1<<20) {
			return
		}
	}
	prompt := current.SystemPrompt
	if body.SystemPrompt != nil {
		prompt = *body.SystemPrompt
	}
	if len(prompt) > maxRolePromptBytes {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "system prompt is too long")
		return
	}
	const previewSession = "preview-session"
	const previewWorkspace = "/preview/sessions/preview-session/workspace"
	const previewUploads = "/preview/sessions/preview-session/uploads"
	const previewResearch = "/preview/sessions/preview-session/.research"
	if err := validateRolePromptTemplate(prompt); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_prompt_template", err.Error())
		return
	}
	vars := sampleRolePromptVars(key, previewWorkspace)
	effective, _ := buildRoleSystemPromptWithVars(prompt, key, previewSession, previewWorkspace, previewUploads, previewResearch, nil, vars)
	var methodCard string
	if method := ctfRoleMethod(key); method != "" {
		methodCard = method
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"role_key":         key,
		"effective_prompt": effective,
		"editable_prompt":  prompt,
		"fixed_sections": map[string]any{
			"method_card":        methodCard,
			"evidence_priority":  ctfEvidencePriority,
			"collaboration":      ctfCollaborationProtocol,
			"research_protocol":  requiresResearchGate(key),
			"research_gate_text": ctfResearchPrompt,
			"runtime_prompt":     researchRuntimePrompt,
		},
		"variables_supported": true,
		"variables":           rolePromptVariableDocs,
		"sample_values": map[string]string{
			"Now": vars.Now, "NowTurn": vars.NowTurn, "AgentKey": vars.AgentKey, "Workspace": vars.Workspace,
		},
		"variables_context": map[string]any{
			"session_id": previewSession, "workspace_dir": previewWorkspace,
			"uploads_dir": previewUploads, "research_root": previewResearch,
		},
		"note": "固定方法卡、证据优先级、协作协议与研究协议由 runtime 在每次 run 时追加，数据库提示词不能覆盖；角色修改从下一次 run 开始生效。",
	})
}

type roleVisibilityPayload struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Allowed bool   `json:"allowed"`
}

func canonicalRoleSet(roles []string) []string {
	want := map[string]bool{}
	for _, r := range roles {
		want[strings.ToLower(strings.TrimSpace(r))] = true
	}
	out := []string{}
	for _, key := range builtinRoleKeys {
		if want[key] {
			out = append(out, key)
		}
	}
	return out
}

func effectiveAllowedRoles(rolesJSON string) []string {
	roles := blackboard.DecodeStringList(rolesJSON)
	if len(roles) == 0 {
		return append([]string{}, builtinRoleKeys...)
	}
	allowed := canonicalRoleSet(roles)
	// "*"/"all" are expanded by the runtime; normalise them for the editor.
	for _, r := range roles {
		if strings.EqualFold(strings.TrimSpace(r), "*") || strings.EqualFold(strings.TrimSpace(r), "all") {
			return append([]string{}, builtinRoleKeys...)
		}
	}
	if len(allowed) == 0 {
		return append([]string{}, roles...)
	}
	return allowed
}

func (s *Server) handleGetRoleVisibility(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !isBuiltinRoleKey(key) {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	mcp := []map[string]any{}
	servers, err := s.engine.board.ListAgentMCPServers()
	if err != nil {
		apiError(w, err)
		return
	}
	for _, server := range servers {
		mcp = append(mcp, map[string]any{
			"name": server.Name, "transport": server.Transport, "enabled": server.Enabled,
			"allowed": rolesBindingAllows(key, server.RoleKeysJSON),
			"roles":   effectiveAllowedRoles(server.RoleKeysJSON),
		})
	}
	skills := []map[string]any{}
	if list, err := s.skillsListResponse(); err == nil {
		for _, item := range list {
			name, _ := item["name"].(string)
			allowed := false
			if meta, ok := item["roles"]; ok {
				if roles, ok := meta.([]string); ok {
					allowed = rolesBindingAllows(key, mustJSON(roles))
				} else if roles, ok := meta.([]any); ok {
					allowed = rolesBindingAllows(key, mustJSON(roles))
				}
			}
			if hidden, _ := item["hidden"].(bool); hidden {
				allowed = false
			}
			skills = append(skills, map[string]any{
				"name": name, "allowed": allowed, "hidden": item["hidden"],
				"roles": item["roles"],
			})
		}
	}
	customTools := []map[string]any{}
	tools, err := s.engine.board.ListAgentCustomTools()
	if err != nil {
		apiError(w, err)
		return
	}
	for _, tool := range tools {
		customTools = append(customTools, map[string]any{
			"key": tool.Key, "name": tool.Name, "kind": tool.Kind, "enabled": tool.Enabled,
			"allowed": rolesBindingAllows(key, tool.RoleKeysJSON),
			"roles":   effectiveAllowedRoles(tool.RoleKeysJSON),
		})
	}
	// Built-in tool visibility is a derived, read-only matrix: the authoritative
	// rule lives in roleCanUseTool and BuildTools.
	builtin := []map[string]any{}
	for _, tool := range BuildTools(s.engine.broker, "", "", "", "", key) {
		name := tool.Name()
		source := "native"
		switch {
		case isWorkerToolName(name):
			source = "worker"
		case strings.HasPrefix(name, "custom__"):
			source = "custom"
		case strings.HasPrefix(name, "mcp__"):
			source = "mcp"
		}
		builtin = append(builtin, map[string]any{"name": name, "source": source})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"role_key": key, "mcp": mcp, "skills": skills,
		"custom_tools": customTools, "builtin_tools": builtin,
		"worker_tools_readonly": true,
	})
}

func (s *Server) handleSetRoleVisibility(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !isBuiltinRoleKey(key) {
		writeError(w, http.StatusNotFound, "agent.role_not_found", "unknown role key")
		return
	}
	var p roleVisibilityPayload
	if !decodeJSON(w, r, &p, 64*1024) {
		return
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "name is required")
		return
	}
	updateRoles := func(existingJSON string, emptyMeansAll bool) ([]string, error) {
		raw := blackboard.DecodeStringList(existingJSON)
		set := map[string]bool{}
		for _, item := range raw {
			item = strings.ToLower(strings.TrimSpace(item))
			if item == "*" || item == "all" {
				for _, roleKey := range builtinRoleKeys {
					set[roleKey] = true
				}
				continue
			}
			if isBuiltinRoleKey(item) {
				set[item] = true
			}
		}
		if len(raw) == 0 && emptyMeansAll {
			for _, roleKey := range builtinRoleKeys {
				set[roleKey] = true
			}
		}
		set[key] = p.Allowed
		out := []string{}
		for _, roleKey := range builtinRoleKeys {
			if set[roleKey] {
				out = append(out, roleKey)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("%w: at least one role must remain allowed", ErrInvalidInput)
		}
		if emptyMeansAll && len(out) == len(builtinRoleKeys) {
			return []string{}, nil
		}
		return out, nil
	}
	var newRoles []string
	switch strings.ToLower(strings.TrimSpace(p.Kind)) {
	case "mcp":
		server, ok, err := s.engine.board.GetAgentMCPServer(name)
		if err != nil {
			apiError(w, err)
			return
		}
		if !ok {
			writeError(w, http.StatusNotFound, "agent.mcp_server_not_found", "MCP server not found")
			return
		}
		roles, err := updateRoles(server.RoleKeysJSON, true)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		server.RoleKeysJSON = mustJSON(roles)
		if _, err := s.engine.board.UpsertAgentMCPServer(server); err != nil {
			apiError(w, err)
			return
		}
		newRoles = roles
	case "skill":
		meta := blackboard.AgentSkillMeta{Skill: name}
		for _, existing := range mustSkillMetaList(s.engine) {
			if existing.Skill == name {
				meta = existing
				break
			}
		}
		roles, err := updateRoles(meta.RolesJSON, true)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		meta.RolesJSON = mustJSON(roles)
		if err := s.engine.board.UpsertAgentSkillMeta(meta); err != nil {
			apiError(w, err)
			return
		}
		newRoles = roles
	case "custom_tool":
		tool, ok, err := s.engine.board.GetAgentCustomTool(name)
		if err != nil {
			apiError(w, err)
			return
		}
		if !ok {
			writeError(w, http.StatusNotFound, "agent.custom_tool_not_found", "custom tool not found")
			return
		}
		baseJSON := tool.RoleKeysJSON
		if len(blackboard.DecodeStringList(baseJSON)) == 0 {
			baseJSON = `["command","solver"]`
		}
		roles, err := updateRoles(baseJSON, false)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		tool.RoleKeysJSON = mustJSON(roles)
		if _, err := s.engine.board.UpsertAgentCustomTool(tool); err != nil {
			apiError(w, err)
			return
		}
		newRoles = roles
	default:
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "kind must be mcp, skill or custom_tool")
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "role.visibility_changed", key, mustJSON(map[string]any{
		"role": key, "kind": strings.ToLower(p.Kind), "name": name, "allowed": p.Allowed, "roles": newRoles,
	}))
	writeJSON(w, http.StatusOK, map[string]any{
		"role_key": key, "kind": strings.ToLower(p.Kind), "name": name, "allowed": p.Allowed, "roles": newRoles,
	})
}

func mustSkillMetaList(e *Engine) []blackboard.AgentSkillMeta {
	if e == nil || e.board == nil {
		return nil
	}
	list, err := e.board.ListAgentSkillMeta()
	if err != nil {
		return nil
	}
	return list
}
