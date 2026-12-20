package agent

// Phase 3 SKILL.md skill library. Adapted (rewritten) from prtseek v2.1.0 server/skill*.go and skills/ (AGPL-3.0); see docs/licensing/provenance.md.

// SKILL.md skill library (phase 3, ADR-0036). Skills live in the configured
// skills root as <name>/SKILL.md with YAML frontmatter (name, description,
// optional allowed-tools, mcps) plus scripts/ and references/. Loading is on
// demand: only the Skill tool brings a body into context; skill bodies never
// execute anything, and scripts returned to the model still need governed
// Shell/PTY approval. Existing Contest Auto cards (skills/manifest.json,
// skills/cards, skills/references) are kept untouched.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"cobble/internal/blackboard"
)

var skillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

type skillDef struct {
	Name         string
	Description  string
	AllowedTools []string
	MCPs         []string
	Dir          string
	Raw          string
	Body         string
	Files        []string
}

type skillManager struct {
	engine *Engine
	root   string
}

func newSkillManager(e *Engine) *skillManager {
	root := strings.TrimSpace(os.Getenv("COBBLE_SKILLS_DIR"))
	if root == "" {
		root = filepath.Join(e.cfg.RepoRoot, "skills")
	} else if !filepath.IsAbs(root) {
		root = filepath.Join(e.cfg.RepoRoot, root)
	}
	return &skillManager{engine: e, root: filepath.Clean(root)}
}

func skillStringList(v any) []string {
	switch t := v.(type) {
	case string:
		var out []string
		for _, p := range strings.FieldsFunc(t, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
			p = strings.TrimSpace(p)
			if p != "" {
				out = append(out, p)
			}
		}
		return out
	case []any:
		var out []string
		for _, item := range t {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

func parseSkillMarkdown(raw string) (fm map[string]any, body string, err error) {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return map[string]any{}, text, nil
	}
	rest := strings.TrimPrefix(text, "---\n")
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return nil, "", fmt.Errorf("unterminated frontmatter")
	}
	fmText := rest[:idx]
	body = rest[idx+4:]
	body = strings.TrimPrefix(body, "\n")
	fm = map[string]any{}
	if err := yaml.Unmarshal([]byte(fmText), &fm); err != nil {
		return nil, "", fmt.Errorf("invalid frontmatter: %w", err)
	}
	return fm, body, nil
}

// list returns every valid SKILL.md directory under the skills root.
func (m *skillManager) list() []skillDef {
	if m == nil {
		return nil
	}
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return nil
	}
	var out []skillDef
	for _, ent := range entries {
		if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		name := ent.Name()
		if !skillNameRe.MatchString(name) {
			continue
		}
		dir := filepath.Join(m.root, name)
		// Do not follow a symlinked skill directory.
		if info, err := os.Lstat(dir); err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			continue
		}
		fm, body, perr := parseSkillMarkdown(string(raw))
		if perr != nil {
			continue
		}
		def := skillDef{Name: name, Dir: dir, Raw: string(raw), Body: body}
		if s, ok := fm["name"].(string); ok && strings.TrimSpace(s) != "" {
			if s != name {
				// The directory is the identity; frontmatter name must match.
				continue
			}
		}
		if s, ok := fm["description"].(string); ok {
			def.Description = strings.TrimSpace(s)
		}
		def.AllowedTools = skillStringList(fm["allowed-tools"])
		if len(def.AllowedTools) == 0 {
			def.AllowedTools = skillStringList(fm["allowed_tools"])
		}
		def.MCPs = skillStringList(fm["mcps"])
		def.Files = listSkillFiles(dir)
		out = append(out, def)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func listSkillFiles(dir string) []string {
	var files []string
	max := 200
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err == nil {
			files = append(files, filepath.ToSlash(rel))
			if len(files) >= max {
				return io.EOF
			}
		}
		return nil
	})
	sort.Strings(files)
	return files
}

func (m *skillManager) get(name string) (skillDef, bool) {
	for _, s := range m.list() {
		if s.Name == name {
			return s, true
		}
	}
	return skillDef{}, false
}

// skillMeta resolves visibility metadata for a skill.
func (m *skillManager) skillMeta(name string) blackboard.AgentSkillMeta {
	metas, _ := m.engine.board.ListAgentSkillMeta()
	for _, meta := range metas {
		if meta.Skill == name {
			return meta
		}
	}
	return blackboard.AgentSkillMeta{Skill: name}
}

func (m *skillManager) visibleTo(roleKey string, s skillDef) bool {
	meta := m.skillMeta(s.Name)
	if meta.Hidden {
		return false
	}
	return rolesBindingAllows(roleKey, meta.RolesJSON)
}

func sanitizeSkillResource(resource string) (string, error) {
	resource = strings.TrimSpace(strings.ReplaceAll(resource, "\\", "/"))
	if resource == "" {
		return "", nil
	}
	if strings.HasPrefix(resource, "/") || strings.Contains(resource, ":") {
		return "", fmt.Errorf("resource must be a relative path inside the skill")
	}
	clean := filepath.ToSlash(filepath.Clean(resource))
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", fmt.Errorf("resource escapes the skill directory")
	}
	return clean, nil
}

// readResource reads one file inside a skill, bounded.
func (m *skillManager) readResource(s skillDef, resource string) (string, error) {
	rel, err := sanitizeSkillResource(resource)
	if err != nil {
		return "", err
	}
	if rel == "" || rel == "." {
		rel = "SKILL.md"
	}
	target := filepath.Join(s.Dir, filepath.FromSlash(rel))
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s: %w", resource, err)
	}
	realRoot, err := filepath.EvalSymlinks(s.Dir)
	if err != nil || !withinRoot(realRoot, real) {
		return "", fmt.Errorf("resource escapes the skill directory")
	}
	info, err := os.Stat(real)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("resource %s not found", resource)
	}
	if info.Size() > 512*1024 {
		return "", fmt.Errorf("resource %s is too large (%d bytes)", resource, info.Size())
	}
	data, err := os.ReadFile(real)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// materialize copies a skill's files into the session so the model can read or
// run them through governed file/Shell tools. Existing copies are refreshed.
func (m *skillManager) materialize(s skillDef, sessionDir string) (string, error) {
	dst := filepath.Join(sessionDir, "skills", s.Name)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	var total int64
	for _, rel := range s.Files {
		src := filepath.Join(s.Dir, filepath.FromSlash(rel))
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		if total+int64(len(data)) > 2<<20 {
			break
		}
		total += int64(len(data))
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if !withinRoot(dst, target) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			continue
		}
		_ = os.WriteFile(target, data, 0o644)
	}
	return dst, nil
}

// ---- Skill / tool_search executors ----

func (b *ToolBroker) executeSkillTool(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	fail := func(msg string) (ToolOutcome, error) {
		return ToolOutcome{Output: msg, IsError: true, ExitCode: -1}, nil
	}
	if b.engine == nil || b.engine.eco == nil || b.engine.eco.skills == nil {
		return fail("skill library is not configured")
	}
	roleKey := "triage"
	if sess, ok, err := b.board.GetAgentSession(call.SessionID); err == nil && ok {
		roleKey = roleOrDefault(sess.AgentKey)
	}
	var in struct {
		Name     string `json:"name"`
		Resource string `json:"resource"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return fail("invalid Skill input: " + err.Error())
	}
	sm := b.engine.eco.skills
	name := strings.TrimSpace(in.Name)
	if name == "" {
		var sb strings.Builder
		sb.WriteString("available skills for role " + roleKey + ":\n")
		count := 0
		for _, s := range sm.list() {
			if !sm.visibleTo(roleKey, s) {
				continue
			}
			count++
			fmt.Fprintf(&sb, "- %s — %s", s.Name, s.Description)
			if len(s.MCPs) > 0 {
				fmt.Fprintf(&sb, " (mcps: %s)", strings.Join(s.MCPs, ", "))
			}
			if len(s.AllowedTools) > 0 {
				fmt.Fprintf(&sb, " (allowed-tools: %s)", strings.Join(s.AllowedTools, ", "))
			}
			sb.WriteString("\n")
		}
		if count == 0 {
			sb.WriteString("(no skills installed)\n")
		}
		sb.WriteString("call Skill with name=<skill> to load one. Skill bodies/references enter context only after loading.")
		return ToolOutcome{Output: sb.String(), Status: "completed"}, nil
	}
	if !skillNameRe.MatchString(name) {
		return fail("invalid skill name")
	}
	def, ok := sm.get(name)
	if !ok || !sm.visibleTo(roleKey, def) {
		_ = b.board.RecordAgentSkillUsage(name, roleKey, false)
		_ = b.board.AppendAgentAudit(call.SessionID, "skill", "skill.miss", name, mustJSON(map[string]any{"role": roleKey}))
		available := []string{}
		for _, s := range sm.list() {
			if sm.visibleTo(roleKey, s) {
				available = append(available, s.Name)
			}
		}
		return fail(fmt.Sprintf("skill %q is not available for role %s (available: %s)", name, roleKey, strings.Join(available, ", ")))
	}
	if strings.TrimSpace(in.Resource) != "" {
		content, err := sm.readResource(def, in.Resource)
		if err != nil {
			return fail("skill resource error: " + err.Error())
		}
		return ToolOutcome{Output: truncateText(content, 120000), Status: "completed"}, nil
	}
	sessionDir := b.sessionDir(call.SessionID)
	localDir, _ := sm.materialize(def, sessionDir)
	_ = b.board.RecordAgentSkillUsage(name, roleKey, true)
	b.engine.eco.unlockMCP(call.SessionID, def.MCPs)
	_ = b.board.AppendAgentAudit(call.SessionID, "skill", "skill.loaded", name, mustJSON(map[string]any{
		"role": roleKey, "mcps": def.MCPs, "allowed_tools": def.AllowedTools, "files": len(def.Files),
	}))
	b.event(call, "skill.loaded", map[string]any{
		"skill": name, "mcps": def.MCPs, "allowed_tools": def.AllowedTools, "files": def.Files,
		"local_dir": localDir, "materialized": true,
	})
	var sb strings.Builder
	fmt.Fprintf(&sb, "skill: %s\ndescription: %s\n", def.Name, def.Description)
	if len(def.MCPs) > 0 {
		fmt.Fprintf(&sb, "unlocked_mcps: %s (visible for this session after this load)\n", strings.Join(def.MCPs, ", "))
	}
	if len(def.AllowedTools) > 0 {
		fmt.Fprintf(&sb, "allowed_tools (guidance only; ToolBroker policy still applies): %s\n", strings.Join(def.AllowedTools, ", "))
	}
	fmt.Fprintf(&sb, "files: %s\nlocal_copy: %s (relative to the session directory: %s)\n", strings.Join(def.Files, ", "), localDir, relToSession(sessionDir, localDir))
	sb.WriteString("--- SKILL.md body ---\n")
	sb.WriteString(def.Body)
	if len(def.Files) > 1 {
		sb.WriteString("\n--- files (use Skill name + resource= to read, or the local copy with Read/Shell) ---\n")
		for _, f := range def.Files {
			if f != "SKILL.md" {
				sb.WriteString("- " + f + "\n")
			}
		}
	}
	return ToolOutcome{Output: truncateText(sb.String(), 120000), Status: "completed"}, nil
}

func (b *ToolBroker) executeToolSearch(ctx context.Context, call ToolCall, run blackboard.AgentToolRun) (ToolOutcome, error) {
	var in struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return ToolOutcome{Output: "invalid tool_search input: " + err.Error(), IsError: true, ExitCode: -1}, nil
	}
	q := strings.ToLower(strings.TrimSpace(in.Query))
	if q == "" {
		return ToolOutcome{Output: "query is required", IsError: true, ExitCode: -1}, nil
	}
	roleKey := "triage"
	if sess, ok, err := b.board.GetAgentSession(call.SessionID); err == nil && ok {
		roleKey = roleOrDefault(sess.AgentKey)
	}
	var sb strings.Builder
	matches := 0
	customTools, _ := b.board.ListAgentCustomTools()
	for _, ct := range customTools {
		if !ct.Enabled || ct.Kind == "shell" || !ct.Deferred {
			continue
		}
		name := "custom__" + ct.Key
		if !b.engine.roleCanUseTool(call.SessionID, roleKey, name, nil) {
			continue
		}
		hay := strings.ToLower(ct.Key + " " + ct.Name + " " + ct.Description + " " + ct.Kind)
		if strings.Contains(hay, q) {
			b.engine.eco.unlockTool(call.SessionID, name)
			fmt.Fprintf(&sb, "- %s: %s (custom %s, unlocked for this session)\n", name, ct.Description, ct.Kind)
			matches++
		}
	}
	servers, _ := b.board.ListAgentMCPServers()
	for _, srv := range servers {
		if !srv.Enabled || !rolesBindingAllows(roleKey, srv.RoleKeysJSON) {
			continue
		}
		if !b.engine.eco.mcpAllowedForSessionID(call.SessionID, srv.Name) {
			continue
		}
		tools, _ := b.board.ListAgentMCPTools(srv.Name)
		for _, mt := range tools {
			name := "mcp__" + srv.Name + "__" + mt.Name
			hay := strings.ToLower(srv.Name + " " + mt.Name + " " + mt.Description)
			if !strings.Contains(hay, q) {
				continue
			}
			if srv.Deferred {
				b.engine.eco.unlockTool(call.SessionID, name)
			}
			fmt.Fprintf(&sb, "- %s: %s (MCP server %s%s)\n", name, truncateText(mt.Description, 160), srv.Name, map[bool]string{true: ", unlocked for this session", false: ""}[srv.Deferred])
			matches++
		}
	}
	if matches == 0 {
		return ToolOutcome{Output: "no deferred/custom/MCP tools match " + truncateText(in.Query, 80), Status: "completed"}, nil
	}
	_ = b.board.AppendAgentAudit(call.SessionID, "agent", "tool.search", call.ToolName, mustJSON(map[string]any{"query": q, "matches": matches}))
	return ToolOutcome{Output: fmt.Sprintf("found %d tool(s); unlocked ones are visible on the next model request:\n%s", matches, sb.String()), Status: "completed"}, nil
}

// ---- core-owned skill file CRUD ----

var (
	errSkillExists   = errors.New("skill already exists")
	errSkillNotFound = errors.New("skill not found")
	errSkillInvalid  = errors.New("invalid skill")
)

func (m *skillManager) createSkill(name, content string) error {
	if !skillNameRe.MatchString(name) {
		return fmt.Errorf("%w: name must match %s", errSkillInvalid, skillNameRe.String())
	}
	dir := filepath.Join(m.root, name)
	if _, err := os.Lstat(dir); err == nil {
		return errSkillExists
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if strings.TrimSpace(content) == "" {
		content = fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n\nDescribe the CTF procedure here.\n", name, name, name)
	}
	return os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644)
}

func (m *skillManager) writeSkillFile(name, rel, content string) error {
	if !skillNameRe.MatchString(name) {
		return errSkillInvalid
	}
	rel, err := sanitizeSkillResource(rel)
	if err != nil {
		return fmt.Errorf("%w: %v", errSkillInvalid, err)
	}
	if rel == "" || rel == "." {
		rel = "SKILL.md"
	}
	if len(content) > 1<<20 {
		return fmt.Errorf("%w: file content is larger than 1MiB", errSkillInvalid)
	}
	dir := filepath.Join(m.root, name)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errSkillNotFound
	}
	target := filepath.Join(dir, filepath.FromSlash(rel))
	if !withinRoot(dir, target) {
		return fmt.Errorf("%w: path escapes skill directory", errSkillInvalid)
	}
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: refusing to overwrite a symlink", errSkillInvalid)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if rel == "SKILL.md" {
		if _, _, perr := parseSkillMarkdown(content); perr != nil {
			return fmt.Errorf("%w: %v", errSkillInvalid, perr)
		}
	}
	return os.WriteFile(target, []byte(content), 0o644)
}

func (m *skillManager) deleteSkill(name string) error {
	if !skillNameRe.MatchString(name) {
		return errSkillInvalid
	}
	dir := filepath.Join(m.root, name)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errSkillNotFound
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	_ = m.engine.board.DeleteAgentSkillMeta(name)
	return nil
}

func (m *skillManager) renameSkill(oldName, newName string) error {
	if !skillNameRe.MatchString(oldName) || !skillNameRe.MatchString(newName) {
		return errSkillInvalid
	}
	if oldName == newName {
		return nil
	}
	oldDir, newDir := filepath.Join(m.root, oldName), filepath.Join(m.root, newName)
	if _, err := os.Lstat(oldDir); err != nil {
		return errSkillNotFound
	}
	if _, err := os.Lstat(newDir); err == nil {
		return errSkillExists
	}
	if err := os.Rename(oldDir, newDir); err != nil {
		return err
	}
	// Keep the SKILL.md frontmatter name consistent with the directory.
	if raw, err := os.ReadFile(filepath.Join(newDir, "SKILL.md")); err == nil {
		if fm, body, perr := parseSkillMarkdown(string(raw)); perr == nil {
			if _, ok := fm["name"]; ok {
				fm["name"] = newName
				if data, err := yaml.Marshal(fm); err == nil {
					updated := "---\n" + string(data) + "---\n\n" + body
					_ = os.WriteFile(filepath.Join(newDir, "SKILL.md"), []byte(updated), 0o644)
				}
			}
		}
	}
	_ = m.engine.board.RenameAgentSkill(oldName, newName)
	return nil
}

// importZip safely imports an uploaded skill archive. It rejects zip-slip
// entries, symlinks, oversized files/totals and requires SKILL.md.
func (m *skillManager) importZip(name string, data []byte, overwrite bool) (int, error) {
	if !skillNameRe.MatchString(name) {
		return 0, fmt.Errorf("%w: invalid skill name", errSkillInvalid)
	}
	if len(data) == 0 || len(data) > 8<<20 {
		return 0, fmt.Errorf("%w: zip must be 1..8MiB", errSkillInvalid)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, fmt.Errorf("%w: not a valid zip: %v", errSkillInvalid, err)
	}
	if len(zr.File) == 0 || len(zr.File) > 200 {
		return 0, fmt.Errorf("%w: zip must contain 1..200 files", errSkillInvalid)
	}
	// Determine an optional common top-level directory.
	prefix := ""
	allPrefixed := true
	first := ""
	for i, f := range zr.File {
		n := strings.TrimSuffix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if i == 0 {
			if idx := strings.Index(n, "/"); idx > 0 {
				first = n[:idx]
			} else {
				allPrefixed = false
				break
			}
		}
		if first == "" || !strings.HasPrefix(n, first+"/") {
			allPrefixed = false
			break
		}
	}
	if allPrefixed && first != "" {
		prefix = first + "/"
	}
	dir := filepath.Join(m.root, name)
	if info, err := os.Lstat(dir); err == nil {
		if !overwrite {
			return 0, errSkillExists
		}
		_ = info
	}
	tmp := filepath.Join(m.root, ".upload-"+newID("sk"))
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	var total int64
	files := 0
	hasSkillMD := false
	for _, f := range zr.File {
		rawName := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(rawName, "/") || strings.Contains(rawName, ":") {
			return 0, fmt.Errorf("%w: absolute/path entry %q", errSkillInvalid, f.Name)
		}
		clean := filepath.ToSlash(filepath.Clean(rawName))
		if clean == "." || clean == "" {
			continue
		}
		if strings.HasPrefix(clean, "../") || clean == ".." || strings.Contains(clean, "/../") {
			return 0, fmt.Errorf("%w: zip-slip entry %q", errSkillInvalid, f.Name)
		}
		clean = strings.TrimPrefix(clean, prefix)
		if clean == "" {
			continue
		}
		if clean != "SKILL.md" && strings.Contains(clean, "/") {
			// Only SKILL.md, scripts/*, references/* and similar safe dirs.
			top := strings.SplitN(clean, "/", 2)[0]
			switch top {
			case "scripts", "references", "assets":
			default:
				// allow nested files generally, but never hidden/control dirs
				if strings.HasPrefix(top, ".") {
					return 0, fmt.Errorf("%w: hidden path entry %q", errSkillInvalid, f.Name)
				}
			}
		}
		if strings.HasPrefix(filepath.Base(clean), ".") {
			return 0, fmt.Errorf("%w: hidden file entry %q", errSkillInvalid, f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 || f.FileInfo().Mode()&os.ModeSymlink != 0 {
			return 0, fmt.Errorf("%w: symlink entry %q is not allowed", errSkillInvalid, f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(filepath.Join(tmp, filepath.FromSlash(clean)), 0o755); err != nil {
				return 0, err
			}
			continue
		}
		if f.UncompressedSize64 > 1<<20 {
			return 0, fmt.Errorf("%w: entry %q exceeds 1MiB", errSkillInvalid, f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return 0, err
		}
		content, err := io.ReadAll(io.LimitReader(rc, 1<<20+1))
		_ = rc.Close()
		if err != nil {
			return 0, err
		}
		if len(content) > 1<<20 {
			return 0, fmt.Errorf("%w: entry %q exceeds 1MiB", errSkillInvalid, f.Name)
		}
		total += int64(len(content))
		if total > 8<<20 {
			return 0, fmt.Errorf("%w: total uncompressed size exceeds 8MiB", errSkillInvalid)
		}
		target := filepath.Join(tmp, filepath.FromSlash(clean))
		if !withinRoot(tmp, target) {
			return 0, fmt.Errorf("%w: entry escapes target directory", errSkillInvalid)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return 0, err
		}
		if err := os.WriteFile(target, content, 0o644); err != nil {
			return 0, err
		}
		files++
		if clean == "SKILL.md" {
			hasSkillMD = true
		}
	}
	if !hasSkillMD {
		return 0, fmt.Errorf("%w: zip must contain SKILL.md at its root", errSkillInvalid)
	}
	raw, _ := os.ReadFile(filepath.Join(tmp, "SKILL.md"))
	if _, _, err := parseSkillMarkdown(string(raw)); err != nil {
		return 0, fmt.Errorf("%w: %v", errSkillInvalid, err)
	}
	backup := ""
	if _, err := os.Lstat(dir); err == nil {
		backup = dir + ".replaced-" + newID("old")
		if err := os.Rename(dir, backup); err != nil {
			return 0, err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, dir)
		}
		return 0, err
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return files, nil
}

var _ = time.Now
