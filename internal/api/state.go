package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
)

// errInvalid marks a write rejected by validation inside its transaction;
// it answers 422 invalid_request.
var errInvalid = errors.New("api: invalid request")

// defaultLoc is the zone for users without one of their own.
func (s *Server) defaultLoc() *time.Location {
	if s.deps.Location == nil {
		return time.UTC
	}
	return s.deps.Location
}

func (s *Server) stateOptions() store.StateOptions {
	return store.StateOptions{Prayer: s.deps.EnablePrayerFeatures}
}

// writeState runs fn for u through store.Write (rollover, fn, fresh State in
// one transaction) and answers the State with status. A nil fn just reads.
// store.ErrNotFound answers 404 not_found and errInvalid 422 invalid_request.
func (s *Server) writeState(w http.ResponseWriter, r *http.Request, u *store.User, status int, fn store.WriteFunc) {
	st, err := s.deps.Store.Write(r.Context(), u.ID, s.now().UnixMilli(), s.defaultLoc(), s.stateOptions(), fn)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, errInvalid):
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
	case err != nil:
		s.internalError(w, r, err)
	default:
		writeJSON(w, status, st)
	}
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.writeState(w, r, u, http.StatusOK, nil)
}
