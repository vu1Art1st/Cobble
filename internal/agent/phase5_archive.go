package agent

// Phase 5 automatic session archives. A root run that reaches the configured
// duration threshold (default 4h) or ends by timeout is packaged into a safe,
// bounded ZIP under core-owned storage. Only allowlisted session materials are
// included; hidden dirs, .research/.git, node_modules, transcripts, credentials
// and keys are excluded. Archive restoration is deliberately out of scope for
// Tier 1 (recorded as a Tier 2 follow-up).

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cobble/internal/blackboard"
)

const (
	archiveMaxItems     = 2000
	archiveMaxFileBytes = 8 << 20
	archiveMaxTotal     = 64 << 20
)

var archiveAllowedRoots = map[string]bool{
	"workspace": true, "uploads": true, "artifacts": true, "evidence": true,
}

func archiveSkipName(rel string, isDir bool) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return true
		}
		if strings.HasPrefix(part, ".") && part != "." {
			return true
		}
		switch part {
		case "node_modules", "__pycache__", "transcript", "tmp", "home", ".git", ".ssh", ".cobble", ".research":
			return true
		}
	}
	base := parts[len(parts)-1]
	if strings.HasPrefix(base, ".env") || base == "cobble.env" || base == "cookies.json" || base == "master.key" {
		return true
	}
	if strings.HasPrefix(base, "credentials") || strings.HasPrefix(base, "secret") || strings.HasPrefix(base, "id_rsa") || strings.HasPrefix(base, "id_ed25519") {
		return true
	}
	for _, suffix := range []string{".key", ".pem", ".p12", ".pfx", ".log"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

func archiveRootFileAllowed(name string) bool {
	if archiveSkipName(name, false) {
		return false
	}
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "WRITEUP") || strings.HasPrefix(upper, "EXP") || strings.HasPrefix(upper, "REPORT") {
		return true
	}
	return strings.HasSuffix(strings.ToLower(name), ".md")
}

func (e *Engine) archiveDir() string {
	if strings.TrimSpace(e.cfg.ArchiveDir) != "" {
		return e.cfg.ArchiveDir
	}
	if e.cfg.SessionsDir != "" {
		return filepath.Join(filepath.Dir(strings.TrimSuffix(e.cfg.SessionsDir, string(os.PathSeparator))), "archives")
	}
	return filepath.Join("var", "data", "archives")
}

func (e *Engine) autoArchiveThreshold() time.Duration {
	if e.cfg.ArchiveThreshold > 0 {
		return e.cfg.ArchiveThreshold
	}
	return 0
}

func autoArchiveReason(status, terminalReason string) string {
	lower := strings.ToLower(status + " " + terminalReason)
	for _, marker := range []string{"timeout", "deadline", "max_duration", "timed_out"} {
		if strings.Contains(lower, marker) {
			return "timeout"
		}
	}
	return ""
}

// maybeAutoArchive is called when a root run finishes. It creates an archive
// when the run hit a timeout reason or ran for at least the configured
// threshold. The caller passes explicit start/end times so tests can simulate
// a 4h run without waiting.
func (e *Engine) maybeAutoArchive(sessionID, status, terminalReason string, started, ended time.Time) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	threshold := e.autoArchiveThreshold()
	reason := autoArchiveReason(status, terminalReason)
	if reason == "" && threshold > 0 && ended.Sub(started) >= threshold {
		reason = "duration"
	}
	if reason == "" {
		return
	}
	e.archiveMu.Lock()
	if last, ok := e.lastArchive[sessionID]; ok && e.now().Unix()-last < 60 {
		e.archiveMu.Unlock()
		return
	}
	e.archiveMu.Unlock()
	archive, err := e.CreateArchive(sessionID, reason)
	if err != nil {
		e.emitEvent(sessionID, "", "", "archive.failed", map[string]any{"reason": reason, "error": truncateText(RedactResearchText(err.Error()), 300)})
		return
	}
	e.archiveMu.Lock()
	e.lastArchive[sessionID] = e.now().Unix()
	e.archiveMu.Unlock()
	e.emitEvent(sessionID, "", "", "archive.created", map[string]any{
		"archive_id": archive.ID, "reason": archive.Reason, "filename": archive.Filename,
		"size_bytes": archive.SizeBytes, "item_count": archive.ItemCount,
	})
	_ = e.board.AppendAgentAudit(sessionID, "runtime", "archive.created", archive.ID, mustJSON(map[string]any{
		"reason": archive.Reason, "filename": archive.Filename, "size_bytes": archive.SizeBytes,
		"sha256": archive.SHA256, "item_count": archive.ItemCount,
	}))
}

func archiveManifest(e *Engine, sess blackboard.AgentSession) map[string]any {
	role := e.roleFor(sess)
	rootID := sess.RootSessionID
	if rootID == "" {
		rootID = sess.ID
	}
	turns, _ := e.board.ListAgentTurns(sess.ID, 1000)
	usage := map[string]int{"input_tokens": 0, "output_tokens": 0, "cache_read_tokens": 0, "cache_write_tokens": 0}
	for _, t := range turns {
		var u map[string]any
		if json.Unmarshal([]byte(t.UsageJSON), &u) == nil {
			usage["input_tokens"] += intFromAny(u["input_tokens"])
			usage["output_tokens"] += intFromAny(u["output_tokens"])
			usage["cache_read_tokens"] += intFromAny(u["cache_read_tokens"])
			usage["cache_write_tokens"] += intFromAny(u["cache_write_tokens"])
		}
	}
	var outcome any = nil
	if o, ok, _ := e.board.GetLatestAgentOutcome(sess.ID); ok {
		outcome = outcomeResponse(o)
	}
	return map[string]any{
		"format": "cobble-agent-archive-v1",
		"session": map[string]any{
			"id": sess.ID, "title": sess.Title, "agent_key": role.Key, "model_profile_id": sess.ModelProfileID,
			"parent_session_id": sess.ParentSessionID, "root_session_id": rootID, "created_at": sess.CreatedAt,
		},
		"archived_at": time.Now().Unix(),
		"usage":       usage,
		"outcome":     outcome,
		"research":    e.ResearchOverview(sess.ID),
		"limits": map[string]any{
			"max_items": archiveMaxItems, "max_file_bytes": archiveMaxFileBytes, "max_total_bytes": archiveMaxTotal,
		},
		"excluded": []string{".research", ".git", ".ssh", "node_modules", "__pycache__", "transcript", "tmp", "home", "credentials", "environment files", "private keys", "symlinks"},
		"restore":  "not implemented in Tier 1; archives are for evidence/export and follow-up recovery",
	}
}

type archiveEntry struct {
	abs string
	rel string
}

func (e *Engine) collectArchiveFiles(sessionID string) []archiveEntry {
	base := e.sessionDir(sessionID)
	var entries []archiveEntry
	add := func(abs, rel string) {
		if archiveSkipName(rel, false) {
			return
		}
		info, err := os.Lstat(abs)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return
		}
		entries = append(entries, archiveEntry{abs: abs, rel: filepath.ToSlash(rel)})
	}
	// Root-level reports/writeups.
	if root, err := os.ReadDir(base); err == nil {
		for _, item := range root {
			if !item.IsDir() && archiveRootFileAllowed(item.Name()) {
				add(filepath.Join(base, item.Name()), item.Name())
			}
		}
	}
	for _, top := range []string{"workspace", "uploads", "artifacts", "evidence"} {
		root := filepath.Join(base, top)
		if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, rerr := filepath.Rel(base, path)
			if rerr != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if archiveSkipName(rel, d.IsDir()) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			add(path, rel)
			return nil
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	return entries
}

// CreateArchive packages the session into a safe bounded ZIP and stores it under
// the core-owned archive directory. It is the explicit trigger used by the API
// and by automatic threshold/timeout archiving.
func (e *Engine) CreateArchive(sessionID, reason string) (blackboard.AgentArchive, error) {
	sess, ok, err := e.board.GetAgentSession(sessionID)
	if err != nil {
		return blackboard.AgentArchive{}, err
	}
	if !ok {
		return blackboard.AgentArchive{}, ErrUnknownSession
	}
	if strings.TrimSpace(reason) == "" {
		reason = "explicit"
	}
	dir := e.archiveDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return blackboard.AgentArchive{}, err
	}
	id := newID("arc")
	filename := id + ".zip"
	finalPath := filepath.Join(dir, filename)
	tmp, err := os.CreateTemp(dir, ".archive-*.tmp")
	if err != nil {
		return blackboard.AgentArchive{}, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	zw := zip.NewWriter(tmp)
	itemCount := 0
	totalBytes := int64(0)
	skipped := []map[string]any{}
	writeBytes := func(name string, data []byte, method uint16) error {
		if len(data) > archiveMaxFileBytes {
			skipped = append(skipped, map[string]any{"path": name, "reason": "file_too_large"})
			return nil
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	manifest := archiveManifest(e, sess)
	manifest["session_id"] = sess.ID
	manifest["reason"] = reason
	manifest["skipped"] = skipped
	// Re-encode after adding reason/session.
	manifestBytes, _ := json.MarshalIndent(manifest, "", "  ")
	if err := writeBytes("manifest.json", manifestBytes, zip.Deflate); err != nil {
		_ = tmp.Close()
		return blackboard.AgentArchive{}, err
	}
	var summary strings.Builder
	fmt.Fprintf(&summary, "# Cobble 会话归档\n\n- 会话：%s\n- 标题：%s\n- 角色：%s\n- 归档原因：%s\n- 归档时间：%s\n",
		sess.ID, sess.Title, e.roleFor(sess).Key, reason, time.Now().Format(time.RFC3339))
	if o, ok, _ := e.board.GetLatestAgentOutcome(sess.ID); ok {
		fmt.Fprintf(&summary, "\n## Outcome\n\n- 状态：%s\n- 验证等级：%s\n- 摘要：%s\n", o.State, o.VerificationLevel, o.Summary)
	}
	summary.WriteString("\n## 说明\n\n归档包含 manifest、摘要与会话材料；不含 `.research`、`.git`、凭据/密钥、内部 transcript 状态。完整恢复未在 Tier 1 实现。\n")
	if err := writeBytes("SUMMARY.md", []byte(summary.String()), zip.Deflate); err != nil {
		_ = tmp.Close()
		return blackboard.AgentArchive{}, err
	}
	for _, entry := range e.collectArchiveFiles(sessionID) {
		if itemCount >= archiveMaxItems {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "item_limit"})
			break
		}
		info, serr := os.Lstat(entry.abs)
		if serr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if info.Size() > archiveMaxFileBytes {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "file_too_large"})
			continue
		}
		if totalBytes+info.Size() > archiveMaxTotal {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "total_limit"})
			continue
		}
		f, oerr := os.Open(entry.abs)
		if oerr != nil {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "unreadable"})
			continue
		}
		data, rerr := io.ReadAll(io.LimitReader(f, archiveMaxFileBytes+1))
		_ = f.Close()
		if rerr != nil || len(data) > archiveMaxFileBytes {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "file_too_large"})
			continue
		}
		if len(data) > 0 && e.isLikelySecretFile(entry.rel, data) {
			skipped = append(skipped, map[string]any{"path": entry.rel, "reason": "credential_content"})
			continue
		}
		w, cerr := zw.CreateHeader(&zip.FileHeader{Name: entry.rel, Method: zip.Deflate, Modified: info.ModTime()})
		if cerr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, cerr
		}
		if _, werr := w.Write(data); werr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, werr
		}
		itemCount++
		totalBytes += int64(len(data))
	}
	// Rewrite manifest with skipped entries (the first entry is replaced by
	// writing a final manifest at the end; duplicate names are read as last-wins
	// by most tools, so avoid duplicates instead by rewriting the stream is
	// complex. Keep skipped inside SUMMARY note is not enough; include a
	// separate skip report when non-empty).
	if len(skipped) > 0 {
		skipBytes, _ := json.MarshalIndent(map[string]any{"skipped": skipped}, "", "  ")
		w, werr := zw.CreateHeader(&zip.FileHeader{Name: "archive-skipped.json", Method: zip.Deflate, Modified: time.Now()})
		if werr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, werr
		}
		if _, werr := w.Write(skipBytes); werr != nil {
			_ = tmp.Close()
			return blackboard.AgentArchive{}, werr
		}
	}
	if err := zw.Close(); err != nil {
		_ = tmp.Close()
		return blackboard.AgentArchive{}, err
	}
	if err := tmp.Close(); err != nil {
		return blackboard.AgentArchive{}, err
	}
	if err := os.Rename(tmpName, finalPath); err != nil {
		return blackboard.AgentArchive{}, err
	}
	f, err := os.Open(finalPath)
	if err != nil {
		return blackboard.AgentArchive{}, err
	}
	h := sha256.New()
	size, _ := io.Copy(h, f)
	_ = f.Close()
	archive := blackboard.AgentArchive{
		ID: id, SessionID: sess.ID, RootSessionID: func() string {
			if sess.RootSessionID != "" {
				return sess.RootSessionID
			}
			return sess.ID
		}(), Reason: reason, Filename: filename, SizeBytes: size,
		SHA256: hex.EncodeToString(h.Sum(nil)), ItemCount: itemCount, CreatedAt: time.Now().Unix(),
	}
	if err := e.board.InsertAgentArchive(archive); err != nil {
		_ = os.Remove(finalPath)
		return blackboard.AgentArchive{}, err
	}
	return archive, nil
}

func (e *Engine) isLikelySecretFile(name string, data []byte) bool {
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".env") || lower == ".env" || lower == "cobble.env" || lower == "cookies.json" {
		return true
	}
	if strings.Contains(lower, "id_rsa") || strings.Contains(lower, "private key") || strings.HasPrefix(strings.ToLower(filepath.Base(name)), "secret") {
		return true
	}
	text := string(data)
	if len(data) < 4<<20 && researchContainsSecret(text) {
		// Content-level credential detection catches copied API keys even in
		// innocuous filenames (e.g. notes.md).
		return true
	}
	return false
}

func (e *Engine) removeArchiveFile(a blackboard.AgentArchive) {
	dir := e.archiveDir()
	target := filepath.Join(dir, a.Filename)
	if withinRoot(dir, target) {
		_ = os.Remove(target)
	}
}

func (e *Engine) DeleteArchive(id string) (bool, error) {
	a, ok, err := e.board.GetAgentArchive(id)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	e.removeArchiveFile(a)
	if err := e.board.DeleteAgentArchive(id); err != nil {
		return false, err
	}
	_ = e.board.AppendAgentAudit(a.SessionID, "operator", "archive.deleted", id, mustJSON(map[string]any{"id": id}))
	return true, nil
}

func (e *Engine) CleanupArchives(retain time.Duration) (int, error) {
	if retain <= 0 {
		retain = 30 * 24 * time.Hour
	}
	cutoff := time.Now().Add(-retain).Unix()
	archives, err := e.board.ListAgentArchives("")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range archives {
		if a.CreatedAt < cutoff {
			e.removeArchiveFile(a)
			if err := e.board.DeleteAgentArchive(a.ID); err == nil {
				n++
			}
		}
	}
	return n, nil
}

func (s *Server) phase5ArchiveRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/v1/agent/archives", s.handleListArchives)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/archive", s.handleCreateArchive)
	m.HandleFunc("GET /api/v1/agent/archives/{id}/download", s.handleDownloadArchive)
	m.HandleFunc("DELETE /api/v1/agent/archives/{id}", s.handleDeleteArchive)
	m.HandleFunc("POST /api/v1/agent/archives/cleanup", s.handleCleanupArchives)
}

func (s *Server) handleListArchives(w http.ResponseWriter, r *http.Request) {
	archives, err := s.engine.board.ListAgentArchives(r.URL.Query().Get("session_id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if archives == nil {
		archives = []blackboard.AgentArchive{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"archives": archives})
}

func (s *Server) handleCreateArchive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in, 32*1024) {
			return
		}
	}
	archive, err := s.engine.CreateArchive(r.PathValue("id"), in.Reason)
	if err != nil {
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit(archive.SessionID, "operator", "archive.created", archive.ID, mustJSON(map[string]any{
		"reason": archive.Reason, "filename": archive.Filename, "size_bytes": archive.SizeBytes,
		"sha256": archive.SHA256, "item_count": archive.ItemCount,
	}))
	s.engine.emitEvent(archive.SessionID, "", "", "archive.created", map[string]any{
		"archive_id": archive.ID, "reason": archive.Reason, "filename": archive.Filename,
		"size_bytes": archive.SizeBytes, "item_count": archive.ItemCount,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"archive": archive})
}

func (s *Server) handleDownloadArchive(w http.ResponseWriter, r *http.Request) {
	archive, ok, err := s.engine.board.GetAgentArchive(r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.archive_not_found", "archive not found")
		return
	}
	dir := s.engine.archiveDir()
	target := filepath.Join(dir, archive.Filename)
	if !withinRoot(dir, target) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid archive path")
		return
	}
	f, err := os.Open(target)
	if err != nil {
		writeError(w, http.StatusNotFound, "agent.archive_missing", "archive file is missing")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "agent.archive_missing", "archive file is missing")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", archive.Filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, archive.Filename, info.ModTime(), f)
}

func (s *Server) handleDeleteArchive(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.engine.DeleteArchive(r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "agent.archive_not_found", "archive not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleCleanupArchives(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RetainSeconds int64 `json:"retain_seconds"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &in, 32*1024) {
			return
		}
	}
	retain := time.Duration(in.RetainSeconds) * time.Second
	if retain <= 0 {
		retain = 30 * 24 * time.Hour
	}
	n, err := s.engine.CleanupArchives(retain)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}
