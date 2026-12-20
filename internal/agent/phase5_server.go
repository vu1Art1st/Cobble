package agent

// Phase 5 core routes: unified model profiles/health/usage, session pinning,
// approval side questions (/btw), archives, library export/import helpers and
// lifecycle hooks. Core owns every write.

import (
	"net/http"
)

func (s *Server) phase5Routes() {
	s.phase5ModelRoutes()
	s.phase5ArchiveRoutes()
	s.phase5BtwRoutes()
	s.phase5LibraryRoutes()
	m := s.mux
	m.HandleFunc("POST /api/v1/agent/sessions/{id}/pin", s.handlePinSession)
}

func (s *Server) handlePinSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Pinned bool `json:"pinned"`
	}
	if !decodeJSON(w, r, &in, 32*1024) {
		return
	}
	found, err := s.engine.board.SetAgentSessionPinned(id, in.Pinned)
	if err != nil {
		apiError(w, err)
		return
	}
	if !found {
		apiError(w, ErrUnknownSession)
		return
	}
	action := "session.unpinned"
	if in.Pinned {
		action = "session.pinned"
	}
	_ = s.engine.board.AppendAgentAudit(id, "operator", action, id, mustJSON(map[string]any{"pinned": in.Pinned}))
	s.engine.emitEvent(id, "", "", "session.updated", map[string]any{"session_id": id, "pinned": in.Pinned})
	sess, _, _ := s.engine.board.GetAgentSession(id)
	writeJSON(w, http.StatusOK, map[string]any{"session": sessionResponse(sess)})
}
