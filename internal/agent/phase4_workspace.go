package agent

// Phase 4 core-owned workspace file API. Roots are strictly confined:
//   - session workspace (read/write)
//   - session uploads / artifacts (read-only viewer)
//   - global workspace var/data/workspace (read/write)
//
// Database files, traffic capture, secrets, other sessions, .research,
// transcript and internal state live outside those roots and are unreachable.
// Symbolic links are never followed, writes are bounded and every mutation is
// recorded on the hash-chained agent audit log.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	workspaceReadLimitBytes   = 1 << 20
	workspaceWriteLimitBytes  = 1 << 20
	workspaceUploadFileLimit  = 16 << 20
	workspaceUploadTotalLimit = 32 << 20
	workspaceUploadMaxFiles   = 20
	workspaceListLimit        = 2000
)

var workspaceReservedComponents = map[string]bool{
	".research": true,
	".git":      true,
	".ssh":      true,
	".cobble":   true,
}

type workspaceResolve struct {
	Root      string
	SessionID string
	Base      string
	Rel       string
	Abs       string
	ReadOnly  bool
	Global    bool
}

func (s *Server) globalWorkspaceDir() string {
	dir := s.engine.cfg.WorkspaceDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(s.engine.cfg.SessionsDir), "workspace")
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func (s *Server) libraryDir() string {
	dir := s.engine.cfg.LibraryDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(s.engine.cfg.SessionsDir), "library")
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func cleanWorkspaceRel(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if strings.ContainsRune(raw, 0) || strings.ContainsRune(raw, '\\') {
		return "", fmt.Errorf("invalid path")
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("absolute paths are not allowed")
	}
	cleaned := path.Clean(raw)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("path escapes the workspace root")
	}
	for _, part := range strings.Split(cleaned, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("invalid path component")
		}
		if workspaceReservedComponents[strings.ToLower(part)] {
			return "", fmt.Errorf("reserved path component %q", part)
		}
		if len(part) > 255 {
			return "", fmt.Errorf("path component is too long")
		}
	}
	return cleaned, nil
}

func resolveWorkspaceAbs(base, rel string) (string, error) {
	baseAbs, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	baseReal, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		// The base itself does not exist yet; reject if an existing ancestor of
		// the base is a symlink only when it is inside the session tree. The
		// configured root is trusted (it may legitimately live under /tmp links).
		baseReal = baseAbs
	}
	abs := filepath.Join(baseReal, filepath.FromSlash(rel))
	if abs != baseReal && !strings.HasPrefix(abs, baseReal+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes the workspace root")
	}
	// Reject symbolic links at any existing component below the root.
	current := baseReal
	for _, part := range strings.Split(rel, "/") {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symbolic links are not allowed")
		}
	}
	return abs, nil
}

func (s *Server) resolveWorkspaceTarget(r *http.Request, sessionID string, write bool) (workspaceResolve, error) {
	root := strings.TrimSpace(r.URL.Query().Get("root"))
	if root == "" {
		root = "workspace"
	}
	rel, err := cleanWorkspaceRel(strings.TrimSpace(r.URL.Query().Get("path")))
	if err != nil {
		return workspaceResolve{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	target := workspaceResolve{Root: root, SessionID: sessionID, Rel: rel}
	if sessionID == "" {
		if root != "global" {
			return workspaceResolve{}, fmt.Errorf("%w: global workspace requires root=global", ErrInvalidInput)
		}
		target.Global = true
		target.Base = s.globalWorkspaceDir()
	} else {
		if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
			return workspaceResolve{}, err
		} else if !ok {
			return workspaceResolve{}, ErrUnknownSession
		}
		switch root {
		case "workspace":
		case "uploads", "artifacts":
			target.ReadOnly = true
		default:
			return workspaceResolve{}, fmt.Errorf("%w: unknown workspace root", ErrInvalidInput)
		}
		target.Base = filepath.Join(s.engine.sessionDir(sessionID), root)
	}
	if write && target.ReadOnly {
		return workspaceResolve{}, fmt.Errorf("%w: this root is read-only", ErrWorkspaceReadOnly)
	}
	if write || target.Global {
		if err := os.MkdirAll(target.Base, 0o755); err != nil {
			return workspaceResolve{}, err
		}
	}
	abs, err := resolveWorkspaceAbs(target.Base, rel)
	if err != nil {
		return workspaceResolve{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	target.Abs = abs
	return target, nil
}

type workspaceEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Blocked  bool   `json:"blocked,omitempty"`
}

func listWorkspaceDir(abs, rel string) ([]workspaceEntry, error) {
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	out := make([]workspaceEntry, 0, len(entries))
	for _, entry := range entries {
		if len(out) >= workspaceListLimit {
			break
		}
		entryPath := path.Join(rel, entry.Name())
		info, err := entry.Info()
		kind := "file"
		blocked := false
		var size int64
		var modified int64
		if err == nil {
			modified = info.ModTime().Unix()
			size = info.Size()
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				kind = "symlink"
				blocked = true
				size = 0
			case info.IsDir():
				kind = "dir"
				size = 0
			case !info.Mode().IsRegular():
				kind = "other"
				blocked = true
			}
		} else if entry.Type()&os.ModeSymlink != 0 {
			kind = "symlink"
			blocked = true
		}
		out = append(out, workspaceEntry{Name: entry.Name(), Path: entryPath, Type: kind, Size: size, Modified: modified, Blocked: blocked})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type == "dir" && out[j].Type != "dir" {
			return true
		}
		if out[i].Type != "dir" && out[j].Type == "dir" {
			return false
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (s *Server) workspaceRoots(sessionID string) []map[string]any {
	if sessionID == "" {
		return []map[string]any{{"root": "global", "readonly": false}}
	}
	return []map[string]any{
		{"root": "workspace", "readonly": false},
		{"root": "uploads", "readonly": true},
		{"root": "artifacts", "readonly": true},
	}
}

func (s *Server) handleWorkspaceList(w http.ResponseWriter, r *http.Request, sessionID string) {
	target, err := s.resolveWorkspaceTarget(r, sessionID, false)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if target.Global {
		_ = os.MkdirAll(target.Base, 0o755)
	}
	info, err := os.Lstat(target.Abs)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "agent.workspace_not_found", "workspace path not found")
		return
	}
	if err != nil {
		apiError(w, err)
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		writeError(w, http.StatusBadRequest, "agent.workspace_symlink", "symbolic links are not allowed")
		return
	}
	if !info.IsDir() {
		writeError(w, http.StatusBadRequest, "agent.workspace_not_directory", "path is not a directory")
		return
	}
	entries, err := listWorkspaceDir(target.Abs, target.Rel)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"root": target.Root, "session_id": sessionID, "path": target.Rel,
		"readonly": target.ReadOnly, "entries": entries,
		"roots": s.workspaceRoots(sessionID), "read_limit_bytes": workspaceReadLimitBytes,
		"write_limit_bytes": workspaceWriteLimitBytes,
	})
}

func readWorkspaceFile(abs string) (content string, size int64, truncated, binary bool, sha string, err error) {
	info, err := os.Lstat(abs)
	if err != nil {
		return "", 0, false, false, "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", 0, false, false, "", fmt.Errorf("%w: symbolic links are not allowed", ErrInvalidInput)
	}
	if info.IsDir() {
		return "", 0, false, false, "", fmt.Errorf("%w: path is a directory", ErrInvalidInput)
	}
	if !info.Mode().IsRegular() {
		return "", 0, false, false, "", fmt.Errorf("%w: not a regular file", ErrInvalidInput)
	}
	f, err := os.Open(abs)
	if err != nil {
		return "", 0, false, false, "", err
	}
	defer f.Close()
	limited := io.LimitReader(f, workspaceReadLimitBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return "", 0, false, false, "", err
	}
	truncated = len(raw) > workspaceReadLimitBytes
	if truncated {
		raw = raw[:workspaceReadLimitBytes]
	}
	binary = isBinaryContent(raw)
	if binary {
		return "", info.Size(), truncated, true, "", nil
	}
	sum := sha256.Sum256(raw)
	return string(raw), info.Size(), truncated, false, hex.EncodeToString(sum[:]), nil
}

func isBinaryContent(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	probe := data
	if len(probe) > 8192 {
		probe = probe[:8192]
	}
	for _, b := range probe {
		if b == 0 {
			return true
		}
	}
	if !utf8.Valid(data) {
		// A truncated UTF-8 tail is expected for large text files; only treat as
		// binary when invalid bytes appear well inside the sampled prefix.
		head := data
		if len(head) > 4096 {
			head = head[:4096]
		}
		return !utf8.Valid(head)
	}
	return false
}

func (s *Server) handleWorkspaceReadFile(w http.ResponseWriter, r *http.Request, sessionID string) {
	target, err := s.resolveWorkspaceTarget(r, sessionID, false)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if target.Rel == "" {
		writeError(w, http.StatusBadRequest, "agent.workspace_is_directory", "path is a directory")
		return
	}
	content, size, truncated, binary, sha, err := readWorkspaceFile(target.Abs)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "agent.workspace_not_found", "file not found")
		return
	}
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"root": target.Root, "session_id": sessionID, "path": target.Rel,
		"readonly": target.ReadOnly, "size": size, "truncated": truncated,
		"binary": binary, "read_limit_bytes": workspaceReadLimitBytes,
		"sha256": sha, "content": content,
	})
}

func (s *Server) handleWorkspaceWriteFile(w http.ResponseWriter, r *http.Request, sessionID string) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !decodeJSON(w, r, &body, 4<<20) {
		return
	}
	if strings.TrimSpace(body.Path) == "" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "path is required")
		return
	}
	if len(body.Content) > workspaceWriteLimitBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "agent.workspace_too_large", fmt.Sprintf("file content exceeds %d bytes", workspaceWriteLimitBytes))
		return
	}
	q := r.URL.Query()
	q.Set("path", body.Path)
	if q.Get("root") == "" {
		q.Set("root", "workspace")
	}
	r.URL.RawQuery = q.Encode()
	target, err := s.resolveWorkspaceTarget(r, sessionID, true)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if target.Rel == "" {
		writeError(w, http.StatusBadRequest, "agent.workspace_is_directory", "path is a directory")
		return
	}
	parent := filepath.Dir(target.Abs)
	info, err := os.Lstat(parent)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "agent.workspace_parent_missing", "parent directory does not exist")
		return
	}
	if existing, err := os.Lstat(target.Abs); err == nil {
		if existing.IsDir() {
			writeError(w, http.StatusConflict, "agent.workspace_is_directory", "path is a directory")
			return
		}
		if existing.Mode()&os.ModeSymlink != 0 {
			writeError(w, http.StatusBadRequest, "agent.workspace_symlink", "symbolic links are not allowed")
			return
		}
	}
	tmp, err := os.CreateTemp(parent, ".cobble-write-*")
	if err != nil {
		apiError(w, err)
		return
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.WriteString(body.Content); err != nil {
		tmp.Close()
		cleanup()
		apiError(w, err)
		return
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		apiError(w, err)
		return
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		cleanup()
		apiError(w, err)
		return
	}
	if err := os.Rename(tmpName, target.Abs); err != nil {
		cleanup()
		apiError(w, err)
		return
	}
	sum := sha256.Sum256([]byte(body.Content))
	sha := hex.EncodeToString(sum[:])
	_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "workspace.file_written", target.Rel, mustJSON(map[string]any{
		"root": target.Root, "path": target.Rel, "size": len(body.Content), "sha256": sha,
	}))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "root": target.Root, "path": target.Rel, "size": len(body.Content), "sha256": sha,
	})
}

func (s *Server) handleWorkspaceMkdir(w http.ResponseWriter, r *http.Request, sessionID string) {
	var body struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &body, 64*1024) {
		return
	}
	if strings.TrimSpace(body.Path) == "" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "path is required")
		return
	}
	q := r.URL.Query()
	q.Set("path", body.Path)
	if q.Get("root") == "" {
		q.Set("root", "workspace")
	}
	r.URL.RawQuery = q.Encode()
	target, err := s.resolveWorkspaceTarget(r, sessionID, true)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if target.Rel == "" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "path is required")
		return
	}
	if info, err := os.Lstat(target.Abs); err == nil {
		if info.IsDir() {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "root": target.Root, "path": target.Rel, "existing": true})
			return
		}
		writeError(w, http.StatusConflict, "agent.workspace_exists", "a file already exists at that path")
		return
	}
	if err := os.MkdirAll(target.Abs, 0o755); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "workspace.directory_created", target.Rel, mustJSON(map[string]any{
		"root": target.Root, "path": target.Rel,
	}))
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "root": target.Root, "path": target.Rel})
}

func (s *Server) handleWorkspaceRename(w http.ResponseWriter, r *http.Request, sessionID string) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !decodeJSON(w, r, &body, 64*1024) {
		return
	}
	q := r.URL.Query()
	if q.Get("root") == "" {
		q.Set("root", "workspace")
	}
	q.Set("path", body.From)
	r.URL.RawQuery = q.Encode()
	fromTarget, err := s.resolveWorkspaceTarget(r, sessionID, true)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if fromTarget.Rel == "" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "from is required")
		return
	}
	toRel, err := cleanWorkspaceRel(strings.TrimSpace(body.To))
	if err != nil || toRel == "" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid destination path")
		return
	}
	toAbs, err := resolveWorkspaceAbs(fromTarget.Base, toRel)
	if err != nil {
		writeWorkspaceError(w, fmt.Errorf("%w: %v", ErrInvalidInput, err))
		return
	}
	if _, err := os.Lstat(fromTarget.Abs); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, "agent.workspace_not_found", "source not found")
			return
		}
		apiError(w, err)
		return
	}
	if _, err := os.Lstat(toAbs); err == nil {
		writeError(w, http.StatusConflict, "agent.workspace_exists", "destination already exists")
		return
	}
	if strings.HasPrefix(toAbs+string(os.PathSeparator), fromTarget.Abs+string(os.PathSeparator)) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "cannot move a directory into itself")
		return
	}
	if info, err := os.Lstat(filepath.Dir(toAbs)); err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "agent.workspace_parent_missing", "destination parent does not exist")
		return
	}
	if err := os.Rename(fromTarget.Abs, toAbs); err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "workspace.renamed", fromTarget.Rel, mustJSON(map[string]any{
		"root": fromTarget.Root, "from": fromTarget.Rel, "to": toRel,
	}))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "root": fromTarget.Root, "from": fromTarget.Rel, "to": toRel})
}

func (s *Server) handleWorkspaceDelete(w http.ResponseWriter, r *http.Request, sessionID string) {
	target, err := s.resolveWorkspaceTarget(r, sessionID, true)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if target.Rel == "" {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "refusing to delete the root directory")
		return
	}
	info, err := os.Lstat(target.Abs)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "agent.workspace_not_found", "path not found")
		return
	}
	if err != nil {
		apiError(w, err)
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		writeError(w, http.StatusBadRequest, "agent.workspace_symlink", "symbolic links are not allowed")
		return
	}
	recursive := r.URL.Query().Get("recursive") == "1" || r.URL.Query().Get("recursive") == "true"
	kind := "file"
	if info.IsDir() {
		kind = "directory"
		entries, err := os.ReadDir(target.Abs)
		if err != nil {
			apiError(w, err)
			return
		}
		if len(entries) > 0 && !recursive {
			writeError(w, http.StatusConflict, "agent.workspace_not_empty", "directory is not empty; retry with recursive=1")
			return
		}
		if recursive {
			err = os.RemoveAll(target.Abs)
		} else {
			err = os.Remove(target.Abs)
		}
	} else {
		err = os.Remove(target.Abs)
	}
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "workspace.deleted", target.Rel, mustJSON(map[string]any{
		"root": target.Root, "path": target.Rel, "kind": kind, "recursive": recursive,
	}))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "root": target.Root, "path": target.Rel})
}

func sanitizeWorkspaceFilename(raw string) (string, error) {
	name := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	name = path.Base(name)
	if name == "" || name == "." || name == ".." || name == "/" {
		return "", fmt.Errorf("empty or invalid filename")
	}
	if strings.ContainsRune(name, 0) || len(name) > 160 {
		return "", fmt.Errorf("invalid filename")
	}
	if workspaceReservedComponents[strings.ToLower(name)] {
		return "", fmt.Errorf("reserved filename")
	}
	return name, nil
}

func (s *Server) handleWorkspaceUpload(w http.ResponseWriter, r *http.Request, sessionID string) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "Content-Type must be multipart/form-data")
		return
	}
	target, err := s.resolveWorkspaceTarget(r, sessionID, true)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if info, err := os.Lstat(target.Abs); err == nil && !info.IsDir() {
		writeError(w, http.StatusBadRequest, "agent.workspace_not_directory", "upload target is not a directory")
		return
	}
	if err := os.MkdirAll(target.Abs, 0o755); err != nil {
		apiError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, workspaceUploadTotalLimit+4<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "agent.upload_too_large", "上传失败: "+err.Error())
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "没有收到文件（字段名 files）")
		return
	}
	if len(files) > workspaceUploadMaxFiles {
		writeError(w, http.StatusRequestEntityTooLarge, "agent.upload_too_large", fmt.Sprintf("最多一次上传 %d 个文件", workspaceUploadMaxFiles))
		return
	}
	type uploaded struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
	out := make([]uploaded, 0, len(files))
	var total int64
	for _, header := range files {
		name, err := sanitizeWorkspaceFilename(header.Filename)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid filename: "+err.Error())
			return
		}
		if header.Size > workspaceUploadFileLimit {
			writeError(w, http.StatusRequestEntityTooLarge, "agent.upload_too_large", fmt.Sprintf("%s 超过单文件上限", name))
			return
		}
		stored := uniqueUploadName(target.Abs, name)
		src, err := header.Open()
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.upload_failed", "无法读取上传文件: "+err.Error())
			return
		}
		dstPath := filepath.Join(target.Abs, stored)
		dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if err != nil {
			src.Close()
			apiError(w, err)
			return
		}
		limited := io.LimitReader(src, workspaceUploadFileLimit+1)
		hasher := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(dst, hasher), limited)
		closeErr := dst.Close()
		src.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(dstPath)
			writeError(w, http.StatusInternalServerError, "agent.upload_failed", "写入上传文件失败")
			return
		}
		if written > workspaceUploadFileLimit {
			_ = os.Remove(dstPath)
			writeError(w, http.StatusRequestEntityTooLarge, "agent.upload_too_large", fmt.Sprintf("%s 超过单文件上限", name))
			return
		}
		total += written
		if total > workspaceUploadTotalLimit {
			_ = os.Remove(dstPath)
			writeError(w, http.StatusRequestEntityTooLarge, "agent.upload_too_large", "上传总量超过上限")
			return
		}
		sha := hex.EncodeToString(hasher.Sum(nil))
		relPath := path.Join(target.Rel, stored)
		_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "workspace.file_uploaded", relPath, mustJSON(map[string]any{
			"root": target.Root, "path": relPath, "size": written, "sha256": sha,
		}))
		out = append(out, uploaded{Name: stored, Path: relPath, Size: written, SHA256: sha})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"root": target.Root, "path": target.Rel, "uploads": out})
}

func (s *Server) handleWorkspaceDownload(w http.ResponseWriter, r *http.Request, sessionID string) {
	target, err := s.resolveWorkspaceTarget(r, sessionID, false)
	if err != nil {
		writeWorkspaceError(w, err)
		return
	}
	if target.Rel == "" {
		writeError(w, http.StatusBadRequest, "agent.workspace_is_directory", "path is a directory")
		return
	}
	info, err := os.Lstat(target.Abs)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "agent.workspace_not_found", "file not found")
		return
	}
	if err != nil {
		apiError(w, err)
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		writeError(w, http.StatusBadRequest, "agent.workspace_symlink", "symbolic links are not allowed")
		return
	}
	if info.IsDir() {
		writeError(w, http.StatusBadRequest, "agent.workspace_is_directory", "path is a directory")
		return
	}
	f, err := os.Open(target.Abs)
	if err != nil {
		apiError(w, err)
		return
	}
	defer f.Close()
	name := filepath.Base(target.Abs)
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(name, "\"", "")+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func writeWorkspaceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "agent.workspace_invalid_path", err.Error())
	case errors.Is(err, ErrWorkspaceReadOnly):
		writeError(w, http.StatusForbidden, "agent.workspace_readonly", "该目录为只读")
	case errors.Is(err, ErrUnknownSession):
		writeError(w, http.StatusNotFound, "agent.session_not_found", "会话不存在")
	default:
		apiError(w, err)
	}
}

// attachLibraryFiles copies library files into a session's uploads directory.
func (s *Server) attachLibraryFiles(sessionID, challengeID string, only []string) ([]AttachmentRef, error) {
	challenge, ok, err := s.engine.board.GetLibraryChallenge(challengeID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: library challenge not found", ErrInvalidInput)
	}
	var files []libraryFile
	if err := json.Unmarshal([]byte(challenge.FilesJSON), &files); err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, name := range only {
		want[name] = true
	}
	uploadsDir := filepath.Join(s.engine.sessionDir(sessionID), "uploads")
	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		return nil, err
	}
	libraryFilesDir := filepath.Join(s.libraryDir(), challenge.ID, "files")
	out := []AttachmentRef{}
	for _, file := range files {
		if len(want) > 0 && !want[file.Name] {
			continue
		}
		srcPath := filepath.Join(libraryFilesDir, file.Name)
		info, err := os.Lstat(srcPath)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: library file %s is missing", ErrInvalidInput, file.Name)
		}
		stored := uniqueUploadName(uploadsDir, file.Name)
		dstPath := filepath.Join(uploadsDir, stored)
		src, err := os.Open(srcPath)
		if err != nil {
			return nil, err
		}
		dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if err != nil {
			src.Close()
			return nil, err
		}
		written, copyErr := io.Copy(dst, src)
		closeErr := dst.Close()
		src.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(dstPath)
			return nil, fmt.Errorf("copy failed")
		}
		out = append(out, AttachmentRef{
			ID: stored, Name: file.Name, OriginalName: file.Name, Size: written,
			Path: dstPath, SHA256: file.SHA256,
		})
		_ = s.engine.board.AppendAgentAudit(sessionID, "operator", "library.file_attached", stored, mustJSON(map[string]any{
			"challenge_id": challenge.ID, "name": stored, "original_name": file.Name,
			"size": written, "sha256": file.SHA256,
		}))
	}
	return out, nil
}
