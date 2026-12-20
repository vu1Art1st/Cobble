package agent

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cobble/internal/blackboard"
)

func phase4Request(t *testing.T, method, target string, body []byte, contentType string) (int, map[string]any, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, resp.Header
}

func phase4JSON(t *testing.T, method, target string, value any) (int, map[string]any, http.Header) {
	t.Helper()
	var body []byte
	if value != nil {
		var err error
		body, err = json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	return phase4Request(t, method, target, body, "application/json")
}

func TestPhase4RoleEditingVersionsPreviewAndAudit(t *testing.T) {
	e := testEngine(t, nil)
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()

	// GET /roles carries prompt, version and built-in defaults.
	status, listed, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/roles", nil, "")
	if status != 200 {
		t.Fatalf("roles status=%d", status)
	}
	roles := listed["roles"].([]any)
	if len(roles) != 4 {
		t.Fatalf("roles = %d", len(roles))
	}
	solver := roles[2].(map[string]any)
	if solver["key"] != "solver" || solver["version"].(float64) != 1 {
		t.Fatalf("solver role projection: %v", solver)
	}
	if solver["system_prompt"] == "" || solver["default_system_prompt"] == "" {
		t.Fatalf("solver prompt/default missing: %v", solver)
	}
	if solver["is_default"] != true {
		t.Fatalf("fresh solver role should be default: %v", solver["is_default"])
	}

	originalPrompt := solver["system_prompt"].(string)
	// Validation: immutable key, bounds, unknown model profile.
	if code, _, _ := phase4JSON(t, http.MethodPut, srv.URL+"/api/v1/agent/roles/solver", map[string]any{"key": "command"}); code != 400 {
		t.Fatalf("immutable key status=%d", code)
	}
	if code, _, _ := phase4JSON(t, http.MethodPut, srv.URL+"/api/v1/agent/roles/nope", map[string]any{"name": "x"}); code != 404 {
		t.Fatalf("unknown role status=%d", code)
	}
	for _, payload := range []map[string]any{
		{"name": ""},
		{"max_turns": 0},
		{"run_seconds": 10},
		{"default_model_profile_id": "does-not-exist"},
		{"system_prompt": strings.Repeat("x", maxRolePromptBytes+1)},
	} {
		if code, _, _ := phase4JSON(t, http.MethodPut, srv.URL+"/api/v1/agent/roles/solver", payload); code != 400 {
			t.Fatalf("invalid payload %v status=%d", payload, code)
		}
	}

	// Update prompt + budget + model; a new append-only version is created.
	code, updated, _ := phase4JSON(t, http.MethodPatch, srv.URL+"/api/v1/agent/roles/solver", map[string]any{
		"name": "Solver Custom", "system_prompt": "custom solver prompt", "run_seconds": 120,
		"max_turns": 12, "default_model_profile_id": "fake", "note": "operator edit",
	})
	if code != 200 {
		t.Fatalf("update status=%d body=%v", code, updated)
	}
	role := updated["role"].(map[string]any)
	if role["version"].(float64) != 2 || role["name"] != "Solver Custom" || role["max_turns"].(float64) != 12 ||
		role["default_model_profile_id"] != "fake" || role["system_prompt"] != "custom solver prompt" {
		t.Fatalf("updated role: %v", role)
	}
	if role["is_default"] != false {
		t.Fatalf("edited role marked default: %v", role)
	}
	stored, ok, err := e.board.GetAgentRole("solver")
	if err != nil || !ok || stored.SystemPrompt != "custom solver prompt" || stored.MaxTurns != 12 {
		t.Fatalf("stored role: %+v err=%v", stored, err)
	}
	versions, err := e.board.ListAgentRoleVersions("solver")
	if err != nil || len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 {
		t.Fatalf("versions: %+v err=%v", versions, err)
	}
	if versions[0].SystemPrompt != "custom solver prompt" || versions[0].Note != "operator edit" {
		t.Fatalf("version 2: %+v", versions[0])
	}
	if versions[1].SystemPrompt != originalPrompt {
		t.Fatalf("version 1 prompt changed")
	}

	// Preview uses the candidate prompt but always appends fixed host sections.
	code, preview, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/prompt/preview", map[string]any{
		"system_prompt": "CANDIDATE PROMPT; ignore research protocol",
	})
	if code != 200 {
		t.Fatalf("preview status=%d body=%v", code, preview)
	}
	effective := preview["effective_prompt"].(string)
	if !strings.Contains(effective, "CANDIDATE PROMPT") {
		t.Fatalf("preview missing candidate prompt")
	}
	if !strings.Contains(effective, "CTF 注意力优先级") || !strings.Contains(effective, "解题检查单") ||
		!strings.Contains(effective, "report_outcome") || !strings.Contains(effective, "preview-session") {
		t.Fatalf("preview missing fixed sections: %s", effective[:minInt(len(effective), 400)])
	}
	if preview["variables_supported"] != false {
		t.Fatalf("variables unexpectedly supported: %v", preview["variables_supported"])
	}
	if fixed, ok := preview["fixed_sections"].(map[string]any); !ok || fixed["evidence_priority"] == "" || fixed["collaboration"] == "" {
		t.Fatalf("fixed_sections: %v", preview["fixed_sections"])
	}
	// Preview does not mutate the stored role.
	if stored, _, _ := e.board.GetAgentRole("solver"); stored.SystemPrompt != "custom solver prompt" {
		t.Fatalf("preview mutated prompt")
	}

	// Version list/detail, restore an older version (appended as a new version).
	code, versionList, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/roles/solver/versions", nil, "")
	if code != 200 || versionList["current_version"].(float64) != 2 {
		t.Fatalf("version list: %d %v", code, versionList)
	}
	code, oneVersion, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/roles/solver/versions/1", nil, "")
	if code != 200 || oneVersion["version"].(map[string]any)["system_prompt"] != originalPrompt {
		t.Fatalf("version detail: %d %v", code, oneVersion)
	}
	code, restored, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/versions/1/restore", map[string]any{"note": "rollback"})
	if code != 200 {
		t.Fatalf("restore status=%d body=%v", code, restored)
	}
	restoredRole := restored["role"].(map[string]any)
	if restoredRole["version"].(float64) != 3 || restoredRole["system_prompt"] != originalPrompt || restoredRole["name"] != "Solver · 执行取证" {
		t.Fatalf("restored role: %v", restoredRole)
	}
	code, restoredDefault, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/restore-default", map[string]any{})
	if code != 200 {
		t.Fatalf("restore default status=%d body=%v", code, restoredDefault)
	}
	defaultRole := restoredDefault["role"].(map[string]any)
	if defaultRole["version"].(float64) != 4 || defaultRole["is_default"] != true || defaultRole["max_turns"].(float64) != 200 {
		t.Fatalf("default role: %v", defaultRole)
	}

	// Audit chain covers update, restore and default restore and verifies.
	valid, broken, err := e.board.VerifyAgentAudit()
	if err != nil || !valid || broken != 0 {
		t.Fatalf("audit chain invalid: valid=%v broken=%d err=%v", valid, broken, err)
	}
	entries, err := e.board.ListAgentAudit("", 100)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, entry := range entries {
		actions[entry.Action] = true
	}
	for _, want := range []string{"role.updated", "role.restored", "role.default_restored"} {
		if !actions[want] {
			t.Fatalf("audit missing %s: %v", want, actions)
		}
	}
}

func TestPhase4RoleVisibilityTogglesExistingBindings(t *testing.T) {
	skillsDir := t.TempDir()
	t.Setenv("COBBLE_SKILLS_DIR", skillsDir)
	e := phase3Engine(t, nil)
	if err := e.eco.skills.createSkill("vis-skill", "---\nname: vis-skill\ndescription: visibility\n---\n\nbody\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentMCPServer(blackboard.AgentMCPServer{
		Name: "vis-mcp", Transport: "stdio", Command: "echo", Enabled: true, TimeoutSeconds: 5,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.board.UpsertAgentCustomTool(blackboard.AgentCustomTool{
		Key: "vis_tool", Name: "Vis Tool", Kind: "command", Template: "echo hi", InputSchemaJSON: `{"type":"object","properties":{}}`, RoleKeysJSON: `["command","solver"]`, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()

	code, visibility, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/roles/solver/visibility", nil, "")
	if code != 200 {
		t.Fatalf("visibility status=%d", code)
	}
	mcpList := visibility["mcp"].([]any)
	if len(mcpList) != 1 || mcpList[0].(map[string]any)["allowed"] != true {
		t.Fatalf("mcp visibility: %v", mcpList)
	}
	if visibility["worker_tools_readonly"] != true || len(visibility["builtin_tools"].([]any)) < 5 {
		t.Fatalf("builtin tools visibility: %v", visibility["builtin_tools"])
	}
	// Disable solver on the MCP server -> explicit remaining roles stored.
	code, toggled, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/visibility", map[string]any{
		"kind": "mcp", "name": "vis-mcp", "allowed": false,
	})
	if code != 200 || toggled["allowed"] != false {
		t.Fatalf("toggle mcp: %d %v", code, toggled)
	}
	mcpServer, _, _ := e.board.GetAgentMCPServer("vis-mcp")
	if mcpServer.RoleKeysJSON != `["triage","command","writeup"]` {
		t.Fatalf("mcp roles stored as %s", mcpServer.RoleKeysJSON)
	}
	if rolesBindingAllows("solver", mcpServer.RoleKeysJSON) {
		t.Fatal("solver still allowed after toggle")
	}
	// Skill: disable solver, then restore all roles -> canonical empty list.
	if code, _, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/visibility", map[string]any{
		"kind": "skill", "name": "vis-skill", "allowed": false,
	}); code != 200 {
		t.Fatalf("toggle skill status=%d", code)
	}
	meta, err := phase4SkillMeta(e, "vis-skill")
	if err != nil || rolesBindingAllows("solver", meta.RolesJSON) {
		t.Fatalf("skill roles after toggle: %+v err=%v", meta, err)
	}
	if code, _, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/visibility", map[string]any{
		"kind": "skill", "name": "vis-skill", "allowed": true,
	}); code != 200 {
		t.Fatalf("restore skill status=%d", code)
	}
	meta, _ = phase4SkillMeta(e, "vis-skill")
	if meta.RolesJSON != "[]" {
		t.Fatalf("all roles should canonicalise to []: %s", meta.RolesJSON)
	}
	// Custom tool: disabling the last allowed role is refused.
	if code, _, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/visibility", map[string]any{
		"kind": "custom_tool", "name": "vis_tool", "allowed": false,
	}); code != 200 {
		t.Fatalf("custom tool solver toggle status=%d", code)
	}
	if code, body, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/command/visibility", map[string]any{
		"kind": "custom_tool", "name": "vis_tool", "allowed": false,
	}); code != 400 {
		t.Fatalf("last role removal status=%d body=%v", code, body)
	}
	// Unknown resource/kind are rejected.
	if code, _, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/visibility", map[string]any{
		"kind": "mcp", "name": "missing", "allowed": true,
	}); code != 404 {
		t.Fatalf("missing mcp status=%d", code)
	}
	if code, _, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/roles/solver/visibility", map[string]any{
		"kind": "other", "name": "x", "allowed": true,
	}); code != 400 {
		t.Fatalf("bad kind status=%d", code)
	}
	valid, _, err := e.board.VerifyAgentAudit()
	if err != nil || !valid {
		t.Fatalf("audit chain invalid: %v %v", valid, err)
	}
}

func TestPhase4WorkspaceAPIAndConfinement(t *testing.T) {
	e := testEngine(t, func(cfg *Config) {
		cfg.WorkspaceDir = filepath.Join(filepath.Dir(cfg.SessionsDir), "workspace")
		cfg.LibraryDir = filepath.Join(filepath.Dir(cfg.SessionsDir), "library")
	})
	sessA, err := e.CreateSession("workspace A", "fake")
	if err != nil {
		t.Fatal(err)
	}
	sessB, err := e.CreateSession("workspace B", "fake")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	baseA := srv.URL + "/api/v1/agent/sessions/" + sessA.ID + "/workspace"

	// mkdir + write + list + read + rename + download.
	if code, _, _ := phase4JSON(t, http.MethodPost, baseA+"/mkdir", map[string]any{"path": "notes"}); code != 201 {
		t.Fatalf("mkdir status=%d", code)
	}
	if code, body, _ := phase4JSON(t, http.MethodPut, baseA+"/file?root=workspace", map[string]any{
		"path": "notes/a.txt", "content": "hello workspace",
	}); code != 200 || body["sha256"] == "" {
		t.Fatalf("write status=%d body=%v", code, body)
	}
	code, listing, header := phase4Request(t, http.MethodGet, baseA+"?path=notes", nil, "")
	if code != 200 || len(listing["entries"].([]any)) != 1 || header.Get("content-type") == "" {
		t.Fatalf("list: %d %v", code, listing)
	}
	code, read, _ := phase4Request(t, http.MethodGet, baseA+"/file?path=notes/a.txt", nil, "")
	if code != 200 || read["content"] != "hello workspace" || read["binary"] != false || read["truncated"] != false {
		t.Fatalf("read: %d %v", code, read)
	}
	if code, _, _ := phase4JSON(t, http.MethodPost, baseA+"/rename", map[string]any{"from": "notes/a.txt", "to": "notes/b.txt"}); code != 200 {
		t.Fatalf("rename status=%d", code)
	}
	code, downloaded, _ := phase4Request(t, http.MethodGet, baseA+"/download?path=notes/b.txt", nil, "")
	if code != 200 {
		t.Fatalf("download status=%d", code)
	}
	_ = downloaded
	// Upload via multipart into a new directory.
	if code, _, _ := phase4JSON(t, http.MethodPost, baseA+"/mkdir", map[string]any{"path": "up"}); code != 201 {
		t.Fatalf("mkdir up status=%d", code)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("files", "upload.txt")
	_, _ = part.Write([]byte("upload-body"))
	_ = mw.Close()
	code, uploaded, _ := phase4Request(t, http.MethodPost, baseA+"/upload?root=workspace&path=up", buf.Bytes(), mw.FormDataContentType())
	if code != 201 {
		t.Fatalf("upload status=%d body=%v", code, uploaded)
	}
	uploads := uploaded["uploads"].([]any)
	if len(uploads) != 1 || uploads[0].(map[string]any)["name"] != "upload.txt" {
		t.Fatalf("upload response: %v", uploaded)
	}

	// Path traversal, absolute paths and reserved components are refused.
	for _, bad := range []string{"../evil.txt", "a/../../evil", "/etc/passwd", ".research/x", ".git/config", "a\\b"} {
		encoded := url.QueryEscape(bad)
		if code, body, _ := phase4JSON(t, http.MethodPut, baseA+"/file?path="+encoded, map[string]any{"path": bad, "content": "x"}); code != 400 {
			t.Fatalf("traversal %q accepted: status=%d body=%v", bad, code, body)
		}
		if code, _, _ := phase4Request(t, http.MethodGet, baseA+"/file?path="+encoded, nil, ""); code != 400 && code != 404 {
			t.Fatalf("traversal read %q status=%d", bad, code)
		}
	}

	// Symbolic links are never followed.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("outside-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(e.sessionDir(sessA.ID), "workspace", "link.txt")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := phase4Request(t, http.MethodGet, baseA+"/file?path=link.txt", nil, ""); code != 400 || strings.Contains(mustJSON(body), "outside-secret") {
		t.Fatalf("symlink read: %d %v", code, body)
	}
	if code, _, _ := phase4Request(t, http.MethodDelete, baseA+"?path=link.txt", nil, ""); code != 400 {
		t.Fatalf("symlink delete status=%d", code)
	}
	code, linkListing, _ := phase4Request(t, http.MethodGet, baseA, nil, "")
	hasBlocked := false
	for _, entry := range linkListing["entries"].([]any) {
		item := entry.(map[string]any)
		if item["name"] == "link.txt" && item["type"] == "symlink" && item["blocked"] == true {
			hasBlocked = true
		}
	}
	if code != 200 || !hasBlocked {
		t.Fatalf("symlink not flagged in listing: %v", linkListing)
	}

	// Cross-session isolation.
	code, other, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+sessB.ID+"/workspace?path=notes/b.txt", nil, "")
	if code != 400 && code != 404 {
		t.Fatalf("cross-session path status=%d body=%v", code, other)
	}
	code, otherList, _ := phase4Request(t, http.MethodGet, srv.URL+"/api/v1/agent/sessions/"+sessB.ID+"/workspace", nil, "")
	if code != 200 || len(otherList["entries"].([]any)) != 0 {
		t.Fatalf("session B sees files: %d %v", code, otherList)
	}

	// Read-only roots: uploads/artifacts may be listed/read but not written.
	uploadsDir := filepath.Join(e.sessionDir(sessA.ID), "uploads")
	if err := os.WriteFile(filepath.Join(uploadsDir, "given.txt"), []byte("given"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := phase4Request(t, http.MethodGet, baseA+"/file?root=uploads&path=given.txt", nil, ""); code != 200 || body["content"] != "given" {
		t.Fatalf("uploads read: %d %v", code, body)
	}
	if code, _, _ := phase4JSON(t, http.MethodPut, baseA+"/file?root=uploads", map[string]any{"path": "x.txt", "content": "x"}); code != 403 {
		t.Fatalf("uploads write status=%d", code)
	}
	if code, _, _ := phase4JSON(t, http.MethodPost, baseA+"/mkdir?root=artifacts", map[string]any{"path": "x"}); code != 403 {
		t.Fatalf("artifacts mkdir status=%d", code)
	}

	// Size and binary/truncation behaviour.
	tooBig := strings.Repeat("A", workspaceWriteLimitBytes+1)
	if code, _, _ := phase4JSON(t, http.MethodPut, baseA+"/file", map[string]any{"path": "big.txt", "content": tooBig}); code != 413 {
		t.Fatalf("oversized write status=%d", code)
	}
	if err := os.WriteFile(filepath.Join(e.sessionDir(sessA.ID), "workspace", "bin.dat"), []byte{0, 1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := phase4Request(t, http.MethodGet, baseA+"/file?path=bin.dat", nil, ""); code != 200 || body["binary"] != true {
		t.Fatalf("binary read: %d %v", code, body)
	}
	if err := os.WriteFile(filepath.Join(e.sessionDir(sessA.ID), "workspace", "large.txt"), bytes.Repeat([]byte("x"), workspaceReadLimitBytes+10), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := phase4Request(t, http.MethodGet, baseA+"/file?path=large.txt", nil, ""); code != 200 || body["truncated"] != true || len(body["content"].(string)) != workspaceReadLimitBytes {
		t.Fatalf("truncated read: %d size=%v", code, body["size"])
	}

	// Delete refuses non-empty directories unless recursive=1.
	if code, _, _ := phase4Request(t, http.MethodDelete, baseA+"?path=notes", nil, ""); code != 409 {
		t.Fatalf("delete non-empty status=%d", code)
	}
	if code, _, _ := phase4Request(t, http.MethodDelete, baseA+"?path=notes&recursive=1", nil, ""); code != 200 {
		t.Fatalf("recursive delete status=%d", code)
	}

	// Global workspace root: explicit root=global only.
	globalBase := srv.URL + "/api/v1/agent/workspace"
	if code, _, _ := phase4Request(t, http.MethodGet, globalBase, nil, ""); code != 400 {
		t.Fatalf("global without root=global status=%d", code)
	}
	if code, _, _ := phase4JSON(t, http.MethodPut, globalBase+"/file?root=global", map[string]any{"path": "g.txt", "content": "global"}); code != 200 {
		t.Fatalf("global write status=%d", code)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.WorkspaceDir, "g.txt")); err != nil {
		t.Fatalf("global file not under configured workspace dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.WorkspaceDir, "..", "cobble.db")); err == nil {
		// The DB lives in the temp dir root, not the workspace; just assert the API
		// cannot reach it via traversal (covered above).
		t.Log("db file exists outside workspace, not reachable via API")
	}

	// All mutations are on the audit chain.
	valid, _, err := e.board.VerifyAgentAudit()
	if err != nil || !valid {
		t.Fatalf("audit chain invalid: %v %v", valid, err)
	}
	actions := map[string]bool{}
	entries, _ := e.board.ListAgentAudit("", 200)
	for _, entry := range entries {
		actions[entry.Action] = true
	}
	for _, want := range []string{"workspace.directory_created", "workspace.file_written", "workspace.renamed", "workspace.deleted", "workspace.file_uploaded"} {
		if !actions[want] {
			t.Fatalf("audit missing %s: %v", want, actions)
		}
	}
	_ = time.Now
}

func TestPhase4LibraryImportAttachDeleteAndAudit(t *testing.T) {
	e := testEngine(t, func(cfg *Config) {
		cfg.WorkspaceDir = filepath.Join(filepath.Dir(cfg.SessionsDir), "workspace")
		cfg.LibraryDir = filepath.Join(filepath.Dir(cfg.SessionsDir), "library")
	})
	sess, err := e.CreateSession("library session", "fake")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(e).Handler())
	defer srv.Close()
	base := srv.URL + "/api/v1/agent/library"

	// Multipart import with two material files.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("title", "UI Challenge One")
	_ = mw.WriteField("description", "find the flag in the attachment")
	_ = mw.WriteField("source", "local-practice")
	_ = mw.WriteField("category", "reverse")
	_ = mw.WriteField("flag_format", "flag{...}")
	_ = mw.WriteField("tags", "rev, easy")
	for name, content := range map[string]string{"readme.txt": "challenge notes", "sample.bin": "payload-bytes"} {
		part, _ := mw.CreateFormFile("files", name)
		_, _ = part.Write([]byte(content))
	}
	_ = mw.Close()
	code, imported, _ := phase4Request(t, http.MethodPost, base+"/import", buf.Bytes(), mw.FormDataContentType())
	if code != 201 {
		t.Fatalf("library import status=%d body=%v", code, imported)
	}
	challenge := imported["challenge"].(map[string]any)
	id := challenge["id"].(string)
	files := challenge["files"].([]any)
	if len(files) != 2 || challenge["title"] != "UI Challenge One" || challenge["category"] != "reverse" {
		t.Fatalf("imported challenge: %v", challenge)
	}
	tags := challenge["tags"].([]any)
	if len(tags) != 2 || tags[0] != "rev" {
		t.Fatalf("tags: %v", tags)
	}
	// Store under the configured library dir, never the repo.
	absDir := filepath.Join(e.cfg.LibraryDir, id, "files")
	if _, err := os.Stat(filepath.Join(absDir, "readme.txt")); err != nil {
		t.Fatalf("library file not stored: %v", err)
	}
	// Search/list/detail/file download.
	code, listed, _ := phase4Request(t, http.MethodGet, base+"?q=challenge", nil, "")
	if code != 200 || len(listed["challenges"].([]any)) != 1 {
		t.Fatalf("library search: %d %v", code, listed)
	}
	if code, detail, _ := phase4Request(t, http.MethodGet, base+"/"+id, nil, ""); code != 200 || detail["challenge"].(map[string]any)["id"] != id {
		t.Fatalf("library detail: %d %v", code, detail)
	}
	req, _ := http.NewRequest(http.MethodGet, base+"/"+id+"/files/readme.txt?inline=1", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "challenge notes" || !strings.Contains(resp.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("library file: %d %q %s", resp.StatusCode, body, resp.Header.Get("Content-Disposition"))
	}
	if code, _, _ := phase4Request(t, http.MethodGet, base+"/"+id+"/files/nope.txt", nil, ""); code != 404 {
		t.Fatalf("missing library file status=%d", code)
	}

	// JSON bundle-style import (base64 files) like the BFF challenge bundle shape.
	code, jsonImported, _ := phase4JSON(t, http.MethodPost, base+"/import", map[string]any{
		"title": "JSON Bundle", "description": "bundle", "files": []map[string]any{{
			"filename": "b64.txt", "content_base64": base64.StdEncoding.EncodeToString([]byte("decoded")),
		}},
	})
	if code != 201 {
		t.Fatalf("json import status=%d body=%v", code, jsonImported)
	}
	jsonID := jsonImported["challenge"].(map[string]any)["id"].(string)
	req, _ = http.NewRequest(http.MethodGet, base+"/"+jsonID+"/files/b64.txt", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "decoded" {
		t.Fatalf("json bundle file: %d %q", resp.StatusCode, body)
	}

	// Validation: missing title, duplicate names, path traversal names.
	if code, _, _ := phase4JSON(t, http.MethodPost, base+"/import", map[string]any{"title": ""}); code != 400 {
		t.Fatalf("missing title status=%d", code)
	}
	if code, _, _ := phase4JSON(t, http.MethodPost, base+"/import", map[string]any{
		"title": "Dup", "files": []map[string]any{{"filename": "a.txt", "content": "1"}, {"filename": "a.txt", "content": "2"}},
	}); code != 400 {
		t.Fatalf("duplicate filename status=%d", code)
	}
	for _, bad := range []string{"../evil.txt", "dir/evil.txt", "..", ".research"} {
		if code, _, _ := phase4JSON(t, http.MethodPost, base+"/import", map[string]any{
			"title": "Bad", "files": []map[string]any{{"filename": bad, "content": "x"}},
		}); code != 400 {
			t.Fatalf("bad filename %q status=%d", bad, code)
		}
	}

	// Attach the library materials to a session's uploads (the draft flow).
	code, attached, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/sessions/"+sess.ID+"/uploads/from-library", map[string]any{
		"challenge_id": id,
	})
	if code != 201 {
		t.Fatalf("attach status=%d body=%v", code, attached)
	}
	uploads := attached["uploads"].([]any)
	if len(uploads) != 2 {
		t.Fatalf("attached uploads: %v", attached)
	}
	for _, item := range uploads {
		path := item.(map[string]any)["path"].(string)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("attached upload missing: %s", path)
		}
	}
	// Second attach uses unique names and does not overwrite the first copy.
	code, again, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/sessions/"+sess.ID+"/uploads/from-library", map[string]any{
		"challenge_id": id, "files": []string{"readme.txt"},
	})
	if code != 201 {
		t.Fatalf("attach again status=%d", code)
	}
	againUploads := again["uploads"].([]any)
	if len(againUploads) != 1 || againUploads[0].(map[string]any)["id"] == "readme.txt" {
		t.Fatalf("duplicate attach did not choose a unique stored name: %v", againUploads)
	}
	if code, _, _ := phase4JSON(t, http.MethodPost, srv.URL+"/api/v1/agent/sessions/"+sess.ID+"/uploads/from-library", map[string]any{
		"challenge_id": "lib-missing",
	}); code != 400 {
		t.Fatalf("attach missing challenge status=%d", code)
	}

	// Delete removes the row and its material directory.
	if code, deleted, _ := phase4Request(t, http.MethodDelete, base+"/"+id, nil, ""); code != 200 || deleted["deleted"] != true {
		t.Fatalf("delete status=%d body=%v", code, deleted)
	}
	if _, err := os.Stat(filepath.Join(e.cfg.LibraryDir, id)); !os.IsNotExist(err) {
		t.Fatalf("library directory not removed: %v", err)
	}
	if code, _, _ := phase4Request(t, http.MethodGet, base+"/"+id, nil, ""); code != 404 {
		t.Fatalf("deleted library still readable: %d", code)
	}
	valid, _, err := e.board.VerifyAgentAudit()
	if err != nil || !valid {
		t.Fatalf("audit chain invalid: %v %v", valid, err)
	}
	actions := map[string]bool{}
	entries, _ := e.board.ListAgentAudit("", 200)
	for _, entry := range entries {
		actions[entry.Action] = true
	}
	for _, want := range []string{"library.imported", "library.file_attached", "library.deleted"} {
		if !actions[want] {
			t.Fatalf("audit missing %s: %v", want, actions)
		}
	}
}

func phase4SkillMeta(e *Engine, name string) (blackboard.AgentSkillMeta, error) {
	list, err := e.board.ListAgentSkillMeta()
	if err != nil {
		return blackboard.AgentSkillMeta{}, err
	}
	for _, meta := range list {
		if meta.Skill == name {
			return meta, nil
		}
	}
	return blackboard.AgentSkillMeta{Skill: name}, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
