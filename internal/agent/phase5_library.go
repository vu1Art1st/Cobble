package agent

// Phase 5 library long tail: a real CTFd API import path and JSON export for
// cross-instance backup/import. Fetches use the unified core egress policy
// (SSRF/private/metadata/redirect checks), bounded sizes and write-only
// credentials (never persisted/logged). The CTFd JSON title/description/tags are
// stored as challenge materials, not platform/brand assets.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"cobble/internal/blackboard"
)

const (
	ctfdMaxResponseBytes = 8 << 20
	ctfdMaxFileBytes     = 32 << 20
	ctfdMaxTotalBytes    = 64 << 20
	ctfdMaxFiles         = 32
)

var ctfdChallengeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (s *Server) phase5LibraryRoutes() {
	m := s.mux
	m.HandleFunc("POST /api/v1/agent/library/import/ctfd", s.handleImportLibraryCTFd)
	m.HandleFunc("GET /api/v1/agent/library/{id}/export", s.handleExportLibrary)
}

// createLibraryFromSpec validates files/fields and persists the core-owned
// library row plus material files. It is shared by local and CTFd imports.
func (s *Server) createLibraryFromSpec(spec libraryImportSpec) (blackboard.LibraryChallenge, error) {
	if err := validateLibraryFields(spec.title, spec.description, spec.source, spec.category, spec.flagFormat, spec.tags); err != nil {
		return blackboard.LibraryChallenge{}, err
	}
	if len(spec.files) > libraryMaxFiles {
		return blackboard.LibraryChallenge{}, fmt.Errorf("%w: at most %d files can be imported", ErrInvalidInput, libraryMaxFiles)
	}
	seen := map[string]bool{}
	var total int64
	for i := range spec.files {
		rawName := strings.TrimSpace(spec.files[i].name)
		if rawName == "" || strings.ContainsAny(rawName, "/\\") || rawName == "." || rawName == ".." {
			return blackboard.LibraryChallenge{}, fmt.Errorf("%w: invalid filename: path separators are not allowed", ErrInvalidInput)
		}
		name, err := sanitizeWorkspaceFilename(rawName)
		if err != nil {
			return blackboard.LibraryChallenge{}, fmt.Errorf("%w: invalid filename: %v", ErrInvalidInput, err)
		}
		if seen[strings.ToLower(name)] {
			return blackboard.LibraryChallenge{}, fmt.Errorf("%w: duplicate filename: %s", ErrInvalidInput, name)
		}
		seen[strings.ToLower(name)] = true
		if len(spec.files[i].data) > libraryMaxFileBytes {
			return blackboard.LibraryChallenge{}, fmt.Errorf("%w: single file exceeds limit", ErrInvalidInput)
		}
		total += int64(len(spec.files[i].data))
		if total > libraryMaxTotalBytes {
			return blackboard.LibraryChallenge{}, fmt.Errorf("%w: total import exceeds limit", ErrInvalidInput)
		}
		spec.files[i].name = name
	}
	id := newID("lib")
	filesDir := filepath.Join(s.libraryDir(), id, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return blackboard.LibraryChallenge{}, err
	}
	cleanup := func() { _ = os.RemoveAll(filepath.Join(s.libraryDir(), id)) }
	fileEntries := make([]libraryFile, 0, len(spec.files))
	for _, file := range spec.files {
		dst := filepath.Join(filesDir, file.name)
		if err := os.WriteFile(dst, file.data, 0o644); err != nil {
			cleanup()
			return blackboard.LibraryChallenge{}, err
		}
		fileEntries = append(fileEntries, libraryFile{Name: file.name, Size: int64(len(file.data)), SHA256: sha256HexBytes(file.data)})
	}
	if spec.tags == nil {
		spec.tags = []string{}
	}
	now := time.Now().Unix()
	challenge := blackboard.LibraryChallenge{
		ID: id, Title: strings.TrimSpace(spec.title), Description: spec.description,
		Source: strings.TrimSpace(spec.source), Category: strings.TrimSpace(spec.category),
		FlagFormat: strings.TrimSpace(spec.flagFormat), TagsJSON: mustJSON(spec.tags),
		FilesJSON: mustJSON(fileEntries), CreatedAt: now, UpdatedAt: now,
	}
	if err := s.engine.board.CreateLibraryChallenge(challenge); err != nil {
		cleanup()
		return blackboard.LibraryChallenge{}, err
	}
	return challenge, nil
}

func (s *Server) handleImportLibraryCTFd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL      string          `json:"base_url"`
		ChallengeID  json.RawMessage `json:"challenge_id"`
		URL          string          `json:"url"`
		Token        string          `json:"token"`
		Cookie       string          `json:"cookie"`
		IncludeFiles *bool           `json:"include_files"`
	}
	if !decodeJSON(w, r, &in, 256*1024) {
		return
	}
	target, err := ctfdChallengeURL(in.BaseURL, in.URL, in.ChallengeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
		return
	}
	if strings.ContainsAny(in.Token, "\r\n") || strings.ContainsAny(in.Cookie, "\r\n") {
		writeError(w, http.StatusBadRequest, "agent.invalid_input", "credential header must not contain CR/LF")
		return
	}
	includeFiles := true
	if in.IncludeFiles != nil {
		includeFiles = *in.IncludeFiles
	}
	client, err := s.engine.broker.governedDirectHTTPClient(20 * time.Second)
	if err != nil {
		apiError(w, err)
		return
	}
	fetch := func(rawURL string, limit int64) ([]byte, string, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return nil, "", err
		}
		if err := s.engine.broker.egressPolicy().CheckURL(u); err != nil {
			return nil, "", fmt.Errorf("blocked by network policy: %w", err)
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Accept", "application/json, */*")
		if strings.TrimSpace(in.Token) != "" {
			req.Header.Set("Authorization", "Token "+strings.TrimSpace(in.Token))
		}
		if strings.TrimSpace(in.Cookie) != "" {
			req.Header.Set("Cookie", strings.TrimSpace(in.Cookie))
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
			return nil, "", fmt.Errorf("CTFd responded with HTTP %d", resp.StatusCode)
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if rerr != nil {
			return nil, "", rerr
		}
		if int64(len(data)) > limit {
			return nil, "", fmt.Errorf("CTFd response exceeds %d bytes limit", limit)
		}
		return data, resp.Header.Get("Content-Disposition"), nil
	}
	body, _, err := fetch(target, ctfdMaxResponseBytes)
	if err != nil {
		writeError(w, http.StatusBadGateway, "agent.library_ctfd_fetch_failed", truncateText(RedactResearchText(err.Error()), 300))
		return
	}
	var envelope struct {
		Success bool `json:"success"`
		Data    struct {
			ID             any      `json:"id"`
			Name           string   `json:"name"`
			Description    string   `json:"description"`
			Category       string   `json:"category"`
			Type           string   `json:"type"`
			ConnectionInfo string   `json:"connection_info"`
			Files          []string `json:"files"`
			Tags           []string `json:"tags"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		writeError(w, http.StatusBadGateway, "agent.library_ctfd_invalid", "CTFd API returned invalid JSON")
		return
	}
	if !envelope.Success || strings.TrimSpace(envelope.Data.Name) == "" {
		writeError(w, http.StatusBadGateway, "agent.library_ctfd_invalid", "CTFd API response is not a challenge object")
		return
	}
	targetURL, _ := url.Parse(target)
	baseOrigin := targetURL.Scheme + "://" + targetURL.Host
	spec := libraryImportSpec{
		title: envelope.Data.Name, description: envelope.Data.Description,
		source: baseOrigin + "/challenges", category: envelope.Data.Category,
		tags: append([]string{"ctfd"}, envelope.Data.Tags...),
	}
	if strings.TrimSpace(envelope.Data.Type) != "" {
		spec.tags = append(spec.tags, strings.TrimSpace(envelope.Data.Type))
	}
	if strings.TrimSpace(envelope.Data.ConnectionInfo) != "" {
		spec.description = strings.TrimRight(spec.description, "\n") + "\n\n连接信息：\n" + envelope.Data.ConnectionInfo
	}
	if utf8.RuneCountInString(spec.description) > libraryMaxDescription {
		spec.description = truncateText(spec.description, libraryMaxDescription)
	}
	var total int64
	if includeFiles {
		if len(envelope.Data.Files) > ctfdMaxFiles {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", fmt.Sprintf("CTFd challenge has more than %d files", ctfdMaxFiles))
			return
		}
		seenNames := map[string]int{}
		for idx, rawFileURL := range envelope.Data.Files {
			ref, perr := url.Parse(strings.TrimSpace(rawFileURL))
			if perr != nil {
				writeError(w, http.StatusBadGateway, "agent.library_ctfd_invalid", "CTFd returned an invalid file URL")
				return
			}
			resolved := targetURL.ResolveReference(ref)
			// Credentials are only sent to the same origin as the challenge;
			// cross-origin attachments are fetched without the token/cookie.
			sameOrigin := resolved.Scheme == targetURL.Scheme && resolved.Host == targetURL.Host
			fileToken, fileCookie := in.Token, in.Cookie
			if !sameOrigin {
				fileToken, fileCookie = "", ""
			}
			fileURL := resolved.String()
			fileData, disposition, ferr := func() ([]byte, string, error) {
				u, err := url.Parse(fileURL)
				if err != nil {
					return nil, "", err
				}
				if err := s.engine.broker.egressPolicy().CheckURL(u); err != nil {
					return nil, "", fmt.Errorf("blocked by network policy: %w", err)
				}
				req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, fileURL, nil)
				if err != nil {
					return nil, "", err
				}
				if strings.TrimSpace(fileToken) != "" {
					req.Header.Set("Authorization", "Token "+strings.TrimSpace(fileToken))
				}
				if strings.TrimSpace(fileCookie) != "" {
					req.Header.Set("Cookie", strings.TrimSpace(fileCookie))
				}
				resp, err := client.Do(req)
				if err != nil {
					return nil, "", err
				}
				defer resp.Body.Close()
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					return nil, "", fmt.Errorf("file download HTTP %d", resp.StatusCode)
				}
				data, rerr := io.ReadAll(io.LimitReader(resp.Body, ctfdMaxFileBytes+1))
				if rerr != nil {
					return nil, "", rerr
				}
				if len(data) > ctfdMaxFileBytes {
					return nil, "", fmt.Errorf("file exceeds per-file limit")
				}
				return data, resp.Header.Get("Content-Disposition"), nil
			}()
			if ferr != nil {
				writeError(w, http.StatusBadGateway, "agent.library_ctfd_fetch_failed", fmt.Sprintf("file %d: %s", idx+1, truncateText(RedactResearchText(ferr.Error()), 200)))
				return
			}
			name := ""
			if disposition != "" {
				if _, params, err := mime.ParseMediaType(disposition); err == nil {
					name = strings.TrimSpace(params["filename"])
				}
			}
			if name == "" {
				name = path.Base(resolved.Path)
				if decoded, err := url.PathUnescape(name); err == nil {
					name = decoded
				}
			}
			name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
			if name == "" || name == "." || name == "/" {
				name = fmt.Sprintf("file-%d.bin", idx+1)
			}
			lower := strings.ToLower(name)
			if count := seenNames[lower]; count > 0 {
				ext := filepath.Ext(name)
				name = strings.TrimSuffix(name, ext) + fmt.Sprintf("-%d", count+1) + ext
			}
			seenNames[lower]++
			total += int64(len(fileData))
			if total > ctfdMaxTotalBytes {
				writeError(w, http.StatusRequestEntityTooLarge, "agent.library_too_large", "downloaded files exceed the total limit")
				return
			}
			spec.files = append(spec.files, libraryImportFile{name: name, data: fileData})
		}
	}
	challenge, err := s.createLibraryFromSpec(spec)
	if err != nil {
		if errors.Is(err, ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, "agent.invalid_input", err.Error())
			return
		}
		apiError(w, err)
		return
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "library.imported", challenge.ID, mustJSON(map[string]any{
		"via": "ctfd", "title": challenge.Title, "category": challenge.Category,
		"files": len(spec.files), "total_bytes": total, "source_origin": baseOrigin,
	}))
	writeJSON(w, http.StatusCreated, map[string]any{"challenge": libraryFileResponse(challenge)})
}

func ctfdChallengeURL(baseURL, rawURL string, challengeID json.RawMessage) (string, error) {
	if strings.TrimSpace(rawURL) != "" {
		u, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return "", fmt.Errorf("url must be a credential-free http(s) URL")
		}
		return u.String(), nil
	}
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", fmt.Errorf("base_url or url is required")
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("base_url must be a credential-free http(s) URL")
	}
	id := strings.TrimSpace(string(challengeID))
	id = strings.Trim(id, `"`)
	if id == "" || !ctfdChallengeIDPattern.MatchString(id) {
		return "", fmt.Errorf("challenge_id is required and must be alphanumeric")
	}
	base := strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(base, "/api/v1") {
		return base + "/challenges/" + url.PathEscape(id), nil
	}
	return base + "/api/v1/challenges/" + url.PathEscape(id), nil
}

func (s *Server) handleExportLibrary(w http.ResponseWriter, r *http.Request) {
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
	var tags []string
	_ = json.Unmarshal([]byte(challenge.TagsJSON), &tags)
	var files []libraryFile
	_ = json.Unmarshal([]byte(challenge.FilesJSON), &files)
	type exportFile struct {
		Filename      string `json:"filename"`
		ContentBase64 string `json:"content_base64"`
	}
	outFiles := make([]exportFile, 0, len(files))
	var total int64
	for _, f := range files {
		safeName, nerr := sanitizeWorkspaceFilename(f.Name)
		if nerr != nil || safeName != f.Name {
			writeError(w, http.StatusInternalServerError, "agent.library_export_failed", "library contains an invalid filename")
			return
		}
		filesDir := filepath.Join(s.libraryDir(), id, "files")
		abs, aerr := resolveWorkspaceAbs(filesDir, f.Name)
		if aerr != nil {
			writeError(w, http.StatusInternalServerError, "agent.library_export_failed", "invalid library file path")
			return
		}
		data, rerr := os.ReadFile(abs)
		if rerr != nil {
			writeError(w, http.StatusNotFound, "agent.library_file_not_found", "题库文件不存在")
			return
		}
		if len(data) > libraryMaxFileBytes || total+int64(len(data)) > libraryMaxTotalBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "agent.library_too_large", "library export exceeds size limits")
			return
		}
		total += int64(len(data))
		outFiles = append(outFiles, exportFile{Filename: f.Name, ContentBase64: base64.StdEncoding.EncodeToString(data)})
	}
	bundle := map[string]any{
		"format": "cobble-library-v1", "exported_at": time.Now().Unix(),
		"title": challenge.Title, "description": challenge.Description, "source": challenge.Source,
		"category": challenge.Category, "flag_format": challenge.FlagFormat, "tags": tags,
		"files": outFiles,
	}
	_ = s.engine.board.AppendAgentAudit("", "operator", "library.exported", id, mustJSON(map[string]any{"id": id, "files": len(outFiles), "bytes": total}))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", id+".json"))
	writeJSON(w, http.StatusOK, bundle)
}
