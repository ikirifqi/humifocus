package api

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

type checklistRequest struct {
	Name string `json:"name"`
}

// checklistName trims a checklist name: 1 to 200 characters on one line.
func checklistName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(name)
	return name, n >= 1 && n <= 200 && !strings.ContainsAny(name, "\r\n")
}

// itemText trims an item's text. It follows the note rules, so ticking any
// item can make a valid note, and stays on one line.
func itemText(raw string) (string, bool) {
	text, err := noteText(raw)
	return text, err == nil && !strings.ContainsAny(text, "\r\n")
}

// handleCreateChecklist adds a checklist to the user's plan for today, the
// server's date in the user's zone.
func (s *Server) handleCreateChecklist(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req checklistRequest
	if !decode(w, r, &req) {
		return
	}
	name, ok := checklistName(req.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
		return
	}
	now := s.now().UnixMilli()
	s.writeState(w, r, u, http.StatusCreated, func(tx *store.Store, loc *time.Location) (bool, error) {
		_, err := tx.CreateChecklist(r.Context(), u.ID, store.PlanDay(now, loc), name, now)
		return err == nil, err
	})
}

func (s *Server) handleRenameChecklist(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req checklistRequest
	if !decode(w, r, &req) {
		return
	}
	name, ok := checklistName(req.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
		return
	}
	id := r.PathValue("id")
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, _ *time.Location) (bool, error) {
		err := tx.RenameChecklist(r.Context(), u.ID, id, name)
		return err == nil, err
	})
}

// handleDeleteChecklist deletes a checklist and its items; notes its items
// made are not touched.
func (s *Server) handleDeleteChecklist(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, _ *time.Location) (bool, error) {
		err := tx.DeleteChecklist(r.Context(), u.ID, id)
		return err == nil, err
	})
}

type itemRequest struct {
	Text string `json:"text"`
}

func decodeItem(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req itemRequest
	if !decode(w, r, &req) {
		return "", false
	}
	text, ok := itemText(req.Text)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "invalid_request")
	}
	return text, ok
}

func (s *Server) handleAddItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	text, ok := decodeItem(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	now := s.now().UnixMilli()
	s.writeState(w, r, u, http.StatusCreated, func(tx *store.Store, _ *time.Location) (bool, error) {
		_, err := tx.AddChecklistItem(r.Context(), u.ID, id, text, now)
		return err == nil, err
	})
}

// handleEditItem rewords an item. A note it already made keeps its text.
func (s *Server) handleEditItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	text, ok := decodeItem(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, _ *time.Location) (bool, error) {
		it, err := tx.ChecklistItem(r.Context(), u.ID, id)
		if err != nil || it.Text == text {
			return false, err
		}
		it.Text = text
		return true, tx.UpdateChecklistItem(r.Context(), u.ID, it)
	})
}

// handleDeleteItem removes an item. A note it already made stays.
func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	s.writeState(w, r, u, http.StatusOK, func(tx *store.Store, _ *time.Location) (bool, error) {
		err := tx.DeleteChecklistItem(r.Context(), u.ID, id)
		return err == nil, err
	})
}

type tickRequest struct {
	Done bool      `json:"done"`
	Seen timerSeen `json:"seen"`
}

// handleTickItem ticks or unticks an item. The first tick while a timer runs
// adds a note with the item's text to it, in the same transaction; after
// that the item is marked noted and never makes another. With no timer it
// only ticks, and it never starts or resumes one. Unticking leaves the note.
// It is seen-checked like every timer change, so the note lands on the timer
// the device shows or nowhere.
func (s *Server) handleTickItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req tickRequest
	if !decode(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	s.writeTimerState(w, r, u, req.Seen, func(tx *store.Store, current *timer.Timer, now int64, _ *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		it, err := tx.ChecklistItem(r.Context(), u.ID, id)
		if err != nil {
			return nil, nil, false, err
		}
		next := current
		if req.Done && !it.Noted && current != nil {
			next, err = timer.AddNote(current, it.Text, now)
			if errors.Is(err, timer.ErrTooManyNotes) {
				return nil, nil, false, errInvalid
			}
			if err != nil {
				return nil, nil, false, err
			}
			it.Noted = true
		}
		if it.Done == req.Done && next == current {
			return current, nil, false, nil
		}
		it.Done = req.Done
		if err := tx.UpdateChecklistItem(r.Context(), u.ID, it); err != nil {
			return nil, nil, false, err
		}
		return next, nil, true, nil
	})
}
