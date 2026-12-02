package api

import (
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ikirifqi/humifocus/internal/store"
)

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type projectRequest struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// valid trims the name and checks contract G: name 1 to 200 characters
// after trimming, color #rrggbb.
func (p *projectRequest) valid() bool {
	p.Name = strings.TrimSpace(p.Name)
	n := utf8.RuneCountInString(p.Name)
	return n >= 1 && n <= 200 && colorPattern.MatchString(p.Color)
}

// decodeProject decodes and validates a project body, answering 400 or 422.
func decodeProject(w http.ResponseWriter, r *http.Request) (projectRequest, bool) {
	var req projectRequest
	if !decode(w, r, &req) {
		return req, false
	}
	if !req.valid() {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
		return req, false
	}
	return req, true
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request, u *store.User) {
	req, ok := decodeProject(w, r)
	if !ok {
		return
	}
	now := s.now().UnixMilli()
	s.writeState(w, r, u, http.StatusCreated, func(tx *store.Store, _ *time.Location) (bool, error) {
		_, err := tx.CreateProject(r.Context(), u.ID, req.Name, req.Color, now)
		return err == nil, err
	})
}

// handleUpdateProject edits the signed-in user's project named by the path;
// another user's project is ErrNotFound because the query is scoped by u.ID.
func (s *Server) handleUpdateProject(w http.ResponseWriter, r *http.Request, u *store.User) {
	req, ok := decodeProject(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, _ *time.Location) (bool, error) {
		err := tx.UpdateProject(r.Context(), u.ID, id, req.Name, req.Color)
		return err == nil, err
	})
}

// handleDeleteProject is contract F DeleteProject: no seen check; delete the
// project and, when the timer runs on it, close the timer into a session.
// The project's sessions stay.
func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	now := s.now().UnixMilli()
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, loc *time.Location) (bool, error) {
		ctx := r.Context()
		if err := tx.DeleteProject(ctx, u.ID, id); err != nil {
			return false, err
		}
		t, err := tx.Timer(ctx, u.ID)
		if err != nil {
			return false, err
		}
		if t != nil && t.ProjectID == id {
			if _, err := tx.CloseTimer(ctx, u.ID, now, loc); err != nil {
				return false, err
			}
		}
		return true, nil
	})
}
