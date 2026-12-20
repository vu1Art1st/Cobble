package agent

// Phase 4 route registration: role editing/versions/visibility, workspace file
// API (session and global roots) and the core-owned challenge library.

import (
	"errors"
	"net/http"
)

// ErrWorkspaceReadOnly is returned when a mutating workspace call targets a
// read-only viewer root (uploads/artifacts).
var ErrWorkspaceReadOnly = errors.New("agent: workspace root is read-only")

func (s *Server) phase4Routes() {
	s.phase4RoleRoutes()
	m := s.mux

	// Challenge materials library.
	m.HandleFunc("GET /api/v1/agent/library", s.handleListLibrary)
	m.HandleFunc("POST /api/v1/agent/library/import", s.handleImportLibrary)
	m.HandleFunc("GET /api/v1/agent/library/{id}", s.handleGetLibrary)
	m.HandleFunc("DELETE /api/v1/agent/library/{id}", s.handleDeleteLibrary)
	m.HandleFunc("GET /api/v1/agent/library/{id}/files/{name}", s.handleLibraryFile)
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/uploads/from-library", s.handleAttachLibraryFiles)

	// Session-scoped workspace roots (workspace rw; uploads/artifacts read-only).
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/workspace", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceList(w, r, r.PathValue("id"))
	})
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/workspace/file", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceReadFile(w, r, r.PathValue("id"))
	})
	m.HandleFunc("PUT /api/v1/agent/sessions/{id}/workspace/file", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceWriteFile(w, r, r.PathValue("id"))
	})
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/workspace/mkdir", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceMkdir(w, r, r.PathValue("id"))
	})
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/workspace/rename", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceRename(w, r, r.PathValue("id"))
	})
	m.HandleFunc("DELETE /api/v1/agent/sessions/{id}/workspace", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceDelete(w, r, r.PathValue("id"))
	})
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/workspace/upload", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceUpload(w, r, r.PathValue("id"))
	})
	m.HandleFunc("GET /api/v1/agent/sessions/{id}/workspace/download", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceDownload(w, r, r.PathValue("id"))
	})

	// Global workspace root var/data/workspace (root=global).
	m.HandleFunc("GET /api/v1/agent/workspace", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceList(w, r, "")
	})
	m.HandleFunc("GET /api/v1/agent/workspace/file", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceReadFile(w, r, "")
	})
	m.HandleFunc("PUT /api/v1/agent/workspace/file", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceWriteFile(w, r, "")
	})
	m.HandleFunc("POST /api/v1/agent/workspace/mkdir", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceMkdir(w, r, "")
	})
	m.HandleFunc("POST /api/v1/agent/workspace/rename", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceRename(w, r, "")
	})
	m.HandleFunc("DELETE /api/v1/agent/workspace", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceDelete(w, r, "")
	})
	m.HandleFunc("POST /api/v1/agent/workspace/upload", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceUpload(w, r, "")
	})
	m.HandleFunc("GET /api/v1/agent/workspace/download", func(w http.ResponseWriter, r *http.Request) {
		s.handleWorkspaceDownload(w, r, "")
	})
}
