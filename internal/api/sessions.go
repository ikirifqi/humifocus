package api

import (
	"net/http"
	"strconv"

	"github.com/ikirifqi/humifocus/internal/store"
)

// handleSessions answers {"sessions":[...]} with the user's finished
// sessions with from <= start < to, then the running one marked live.
// A missing or non-numeric from or to is 400.
func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	from, errFrom := strconv.ParseInt(q.Get("from"), 10, 64)
	to, errTo := strconv.ParseInt(q.Get("to"), 10, 64)
	if errFrom != nil || errTo != nil {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	sessions, err := s.deps.Store.SessionsInRange(r.Context(), u.ID, from, to, s.now().UnixMilli(), s.defaultLoc())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]*store.StateSession{"sessions": sessions})
}
