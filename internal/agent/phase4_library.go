package agent

// Phase 4 core-owned challenge materials library ("contest import").
// The library stores only statement text and material files; flags, grounding
// and submissions stay in the project Challenge ledger. Materials are a single
// source of truth owned by core under var/data/library/<id>/files.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

const (
	libraryMaxFiles         = 32
	libraryMaxFileBytes     = 32 << 20
	libraryMaxTotalBytes    = 64 << 20
	libraryMaxDescription   = 64 * 1024
	libraryMaxTitleRunes    = 200
	libraryMaxFlagFormat    = 1000
	libraryMaxTags          = 20
	libraryMaxTagRunes      = 64
)

var libraryIDPattern = regexp.MustCompile(`^lib-[A-Za-z0-9._-]+$`)

type libraryFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func libraryFileResponse(challenge blackboard.LibraryChallenge) map[string]any {
	tags := []string{}
	_ = json.Unmarshal([]byte(challenge.TagsJSON), &tags)
	files := []libraryFile{}
	_ = json.Unmarshal([]byte(challenge.FilesJSON), &files)
	out := map[string]any{
		"id": challenge.ID, "title": challenge.Title, "description": challenge.Description,
		"source": challenge.Source, "category": challenge.Category,
		"flag_format": challenge.FlagFormat, "tags": tags, "files": files,
		"created_at": challenge.CreatedAt, "updated_at": challenge.UpdatedAt,
	}
	return out
}

func validateLibraryFields(title, description, source, category, flagFormat string, tags []string) error {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > libraryMaxTitleRunes {
		return fmt.Errorf("%w: title must be 1-%d characters", ErrInvalidInput, libraryMaxTitleRunes)
	}
	if strings.ContainsAny(title, "\x00\r\n") {
		return fmt.Errorf("%w: title must be a single line", ErrInvalidInput)
	}
	if len(description) > libraryMaxDescription {
		return fmt.Errorf("%w: description is too long", ErrInvalidInput)
	}
	if utf8.RuneCountInString(source) > 300 || utf8.RuneCountInString(category) > 120 {
		return fmt.Errorf("%w: source/category is too long", ErrInvalidInput)
	}
	if utf8.RuneCountInString(flagFormat) > libraryMaxFlagFormat {
		return fmt.Errorf("%w: flag_format is too long", ErrInvalidInput)
	}
	if len(tags) > libraryMaxTags {
		return fmt.Errorf("%w: too many tags", ErrInvalidInput)
	}
	for _, tag := range tags {
		if utf8.RuneCountInString(tag) > libraryMaxTagRunes {
			return fmt.Errorf("%w: tag is too long", ErrInvalidInput)
		}
	}
	return nil
}

func (s *Server) handleListLibrary(w http.ResponseWriter, r *http.Request) {
	items, err := s.engine.board.ListLibraryChallenges(r.URL.Query().Get("q"), 200)
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, libraryFileResponse(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"challenges": out})
}

func (s *Server) handleGetLibrary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	challenge, ok, err := s.engine.board.GetLibraryChallenge(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.library_not_found", "题库条目不存在")
		return
	}
	response := libraryFileResponse(challenge)
	response["files_base"] = "/api/v1/agent/library/" + id + "/files/"
	writeJSON(w, http.StatusOK, map[string]any{"challenge": response})
}

type libraryImportFile struct {
	name string
	data []byte
}

type libraryImportSpec struct {
	title, description, source, category, flagFormat string
	tags                                             []string
	files                                            []libraryImportFile
}

func (s *Server) handleImportLibrary(w http.ResponseWriter, r *http.Request) {
	contentType := r.Header.Get("Content-Type")
	var spec libraryImportSpec
	var err error
	if strings.HasPrefix(contentType, "multipart/form-data") {
		spec, err = readLibraryMultipart(w, r)
	} else {
		spec, err = readLibraryJSON(r)
	}
	if err != nil {
		if errors.Is(err, errLibraryTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "agent.library_too_large", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if err := validateLibraryFields(spec.title, spec.description, spec.source, spec.category, spec.flagFormat, spec.tags); err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if len(spec.files) > libraryMaxFiles {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", fmt.Sprintf("最多导入 %d 个文件", libraryMaxFiles))
		return
	}
	seen := map[string]bool{}
	var total int64
	for i := range spec.files {
		rawName := strings.TrimSpace(spec.files[i].name)
		if rawName == "" || strings.ContainsAny(rawName, "/\\") || rawName == "." || rawName == ".." {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid filename: path separators are not allowed")
			return
		}
		name, err := sanitizeWorkspaceFilename(rawName)
		if err != nil {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid filename: "+err.Error())
			return
		}
		if seen[strings.ToLower(name)] {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", "duplicate filename: "+name)
			return
		}
		seen[strings.ToLower(name)] = true
		if len(spec.files[i].data) > libraryMaxFileBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "agent.library_too_large", "single file exceeds the limit")
			return
		}
		total += int64(len(spec.files[i].data))
		if total > libraryMaxTotalBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "agent.library_too_large", "total import exceeds the limit")
			return
		}
		spec.files[i].name = name
	}
	id := newID("lib")
	filesDir := filepath.Join(s.libraryDir(), id, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		apiError(w, err)
		return
	}
	cleanup := func() { _ = os.RemoveAll(filepath.Join(s.libraryDir(), id)) }
	fileEntries := make([]libraryFile, 0, len(spec.files))
	for _, file := range spec.files {
		dst := filepath.Join(filesDir, file.name)
		if err := os.WriteFile(dst, file.data, 0o644); err != nil {
			cleanup()
			apiError(w, err)
			return
		}
		fileEntries = append(fileEntries, libraryFile{Name: file.name, Size: int64(len(file.data)), SHA256: sha256HexBytes(file.data)})
	}
	if spec.tags == nil {
		spec.tags = []string{}
	}
	challenge := blackboard.LibraryChallenge{
		ID:          id,
		Title:       strings.TrimSpace(spec.title),
		Description: spec.description,
		Source:      strings.TrimSpace(spec.source),
		Category:    strings.TrimSpace(spec.category),
		FlagFormat:  strings.TrimSpace(spec.flagFormat),
		TagsJSON:    mustJSON(spec.tags),
		FilesJSON:   mustJSON(fileEntries),
		CreatedAt:   time.Now().Unix(),
		UpdatedAt:   time.Now().Unix(),
	}
	if err := s.engine.board.CreateLibraryChallenge(challenge); err != nil {
		cleanup()
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "library.imported", id, mustJSON(map[string]any{
		"title": challenge.Title, "category": challenge.Category,
		"files": len(fileEntries), "total_bytes": total,
	}))
	writeJSON(w, http.StatusCreated, map[string]any{"challenge": libraryFileResponse(challenge)})
}

var errLibraryTooLarge = errors.New("library import too large")

func readLibraryJSON(r *http.Request) (libraryImportSpec, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, libraryMaxTotalBytes+8<<20)
	var in struct {
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Source      string   `json:"source"`
		Category    string   `json:"category"`
		FlagFormat  string   `json:"flag_format"`
		Tags        []string `json:"tags"`
		Files       []struct {
			Filename      string `json:"filename"`
			Name          string `json:"name"`
			ContentBase64 string `json:"content_base64"`
			Content       string `json:"content"`
		} `json:"files"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, libraryMaxTotalBytes+8<<20))
	if err := dec.Decode(&in); err != nil {
		if strings.Contains(err.Error(), "too large") {
			return libraryImportSpec{}, errLibraryTooLarge
		}
		return libraryImportSpec{}, fmt.Errorf("请求体不是合法 JSON: %v", err)
	}
	spec := libraryImportSpec{
		title: in.Title, description: in.Description, source: in.Source,
		category: in.Category, flagFormat: in.FlagFormat, tags: in.Tags,
	}
	var total int64
	for _, file := range in.Files {
		name := file.Filename
		if name == "" {
			name = file.Name
		}
		var data []byte
		if file.ContentBase64 != "" {
			decoded, err := base64.StdEncoding.DecodeString(file.ContentBase64)
			if err != nil {
				return libraryImportSpec{}, fmt.Errorf("invalid base64 content for %s", name)
			}
			data = decoded
		} else {
			data = []byte(file.Content)
		}
		total += int64(len(data))
		if total > libraryMaxTotalBytes {
			return libraryImportSpec{}, errLibraryTooLarge
		}
		spec.files = append(spec.files, libraryImportFile{name: name, data: data})
	}
	return spec, nil
}

func readLibraryMultipart(w http.ResponseWriter, r *http.Request) (libraryImportSpec, error) {
	r.Body = http.MaxBytesReader(w, r.Body, libraryMaxTotalBytes+8<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return libraryImportSpec{}, fmt.Errorf("上传失败: %v", err)
	}
	spec := libraryImportSpec{
		title:       r.FormValue("title"),
		description: r.FormValue("description"),
		source:      r.FormValue("source"),
		category:    r.FormValue("category"),
		flagFormat:  r.FormValue("flag_format"),
	}
	if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
		var parsed []string
		if json.Unmarshal([]byte(rawTags), &parsed) == nil {
			spec.tags = parsed
		} else {
			for _, part := range strings.Split(rawTags, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					spec.tags = append(spec.tags, trimmed)
				}
			}
		}
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	var total int64
	for _, header := range files {
		src, err := header.Open()
		if err != nil {
			return libraryImportSpec{}, err
		}
		data, readErr := io.ReadAll(io.LimitReader(src, libraryMaxFileBytes+1))
		src.Close()
		if readErr != nil {
			return libraryImportSpec{}, readErr
		}
		if len(data) > libraryMaxFileBytes {
			return libraryImportSpec{}, errLibraryTooLarge
		}
		total += int64(len(data))
		if total > libraryMaxTotalBytes {
			return libraryImportSpec{}, errLibraryTooLarge
		}
		spec.files = append(spec.files, libraryImportFile{name: header.Filename, data: data})
	}
	return spec, nil
}

func (s *Server) handleDeleteLibrary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !libraryIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid library id")
		return
	}
	challenge, ok, err := s.engine.board.GetLibraryChallenge(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.library_not_found", "题库条目不存在")
		return
	}
	dir := filepath.Join(s.libraryDir(), id)
	// Defence in depth: only remove a directory that stays inside the library root.
	absDir, err := filepath.Abs(dir)
	if err != nil || !strings.HasPrefix(absDir, s.libraryDir()+string(os.PathSeparator)) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid library path")
		return
	}
	if err := s.engine.board.DeleteLibraryChallenge(id); err != nil {
		apiError(w, err)
		return
	}
	_ = os.RemoveAll(absDir)
	_ = s.engine.board.AppendAgentAudit("", "operator", "library.deleted", id, mustJSON(map[string]any{
		"title": challenge.Title, "id": id,
	}))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleLibraryFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	if !libraryIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid library id")
		return
	}
	challenge, ok, err := s.engine.board.GetLibraryChallenge(id)
	if err != nil {
		apiError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "agent.library_not_found", "题库条目不存在")
		return
	}
	var files []libraryFile
	_ = json.Unmarshal([]byte(challenge.FilesJSON), &files)
	safeName, err := sanitizeWorkspaceFilename(name)
	if err != nil || safeName != name {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "invalid filename")
		return
	}
	found := false
	for _, file := range files {
		if file.Name == safeName {
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "agent.library_file_not_found", "题库文件不存在")
		return
	}
	filesDir := filepath.Join(s.libraryDir(), id, "files")
	abs, err := resolveWorkspaceAbs(filesDir, safeName)
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.workspace_invalid_path", err.Error())
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		writeError(w, http.StatusNotFound, "agent.library_file_not_found", "题库文件不存在")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "agent.library_file_not_found", "题库文件不存在")
		return
	}
	contentType := mime.TypeByExtension(filepath.Ext(safeName))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	disposition := "attachment"
	if r.URL.Query().Get("inline") == "1" {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, safeName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, safeName, info.ModTime(), f)
}

func (s *Server) handleAttachLibraryFiles(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if _, ok, err := s.engine.board.GetAgentSession(sessionID); err != nil {
		apiError(w, err)
		return
	} else if !ok {
		apiError(w, ErrUnknownSession)
		return
	}
	var body struct {
		ChallengeID string   `json:"challenge_id"`
		Files       []string `json:"files"`
	}
	if !decodeJSON(w, r, &body, 256*1024) {
		return
	}
	attachments, err := s.attachLibraryFiles(sessionID, body.ChallengeID, body.Files)
	if err != nil {
		if errors.Is(err, ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uploads": attachments})
}

// libraryFileSize is a small helper kept for tests that need deterministic path checks.
func libraryFileSize(filesDir, name string) (int64, error) {
	abs, err := resolveWorkspaceAbs(filesDir, name)
	if err != nil {
		return 0, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
