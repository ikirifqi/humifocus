package api

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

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
// A successful write wakes the user's event streams; a stream sends a frame
// only when the revision actually moved.
func (s *Server) writeState(w http.ResponseWriter, r *http.Request, u *store.User, status int, fn store.WriteFunc) {
	st, err := s.deps.Store.Write(r.Context(), u.ID, s.now().UnixMilli(), s.defaultLoc(), s.stateOptions(), fn)
	if err == nil && fn != nil {
		s.hub.Notify(u.ID)
	}
	s.respondState(w, r, status, st, err)
}

func (s *Server) respondState(w http.ResponseWriter, r *http.Request, status int, st *store.State, err error) {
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

type timezoneRequest struct {
	Timezone string `json:"timezone"`
}

// handleTimezone stores the user's IANA zone; an unknown name is 422.
func (s *Server) handleTimezone(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req timezoneRequest
	if !decode(w, r, &req) {
		return
	}
	// LoadLocation("") is UTC and "Local" is the host zone; neither is a
	// name a user can pick.
	if req.Timezone == "" || req.Timezone == "Local" {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
		return
	}
	if _, err := time.LoadLocation(req.Timezone); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
		return
	}
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, _ *time.Location) (bool, error) {
		err := tx.SetTimezone(r.Context(), u.ID, req.Timezone)
		return err == nil, err
	})
}

type cityRequest struct {
	City string `json:"city"`
}

// handleCity stores the prayer city, 1 to 100 characters after trimming.
// It is only routed with --enable-prayer-features.
func (s *Server) handleCity(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req cityRequest
	if !decode(w, r, &req) {
		return
	}
	city := strings.TrimSpace(req.City)
	if n := utf8.RuneCountInString(city); n < 1 || n > 100 {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
		return
	}
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, _ *time.Location) (bool, error) {
		err := tx.SetCity(r.Context(), u.ID, &city)
		return err == nil, err
	})
}
