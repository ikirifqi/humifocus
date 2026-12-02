package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

type noteAddRequest struct {
	Text string    `json:"text"`
	Seen timerSeen `json:"seen"`
}

func (s *Server) handleNoteAdd(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req noteAddRequest
	if !decode(w, r, &req) {
		return
	}
	s.writeTimerState(w, r, u, req.Seen, func(_ *store.Store, current *timer.Timer, now int64, _ *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		text, err := noteText(req.Text)
		if err != nil {
			return nil, nil, false, err
		}
		next, err := timer.AddNote(current, text, now)
		if errors.Is(err, timer.ErrTooManyNotes) {
			return nil, nil, false, errInvalid
		}
		return next, nil, next != nil, err
	})
}

type noteEditRequest struct {
	At   int64     `json:"at"`
	Text string    `json:"text"`
	Seen timerSeen `json:"seen"`
}

func (s *Server) handleNoteEdit(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req noteEditRequest
	if !decode(w, r, &req) {
		return
	}
	s.writeTimerState(w, r, u, req.Seen, func(_ *store.Store, current *timer.Timer, _ int64, _ *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		text, err := noteText(req.Text)
		if err != nil {
			return nil, nil, false, err
		}
		next, found := timer.EditNote(current, req.At, text)
		return next, nil, found && !slices.Equal(next.Notes, current.Notes), nil
	})
}

type noteRemoveRequest struct {
	At   int64     `json:"at"`
	Seen timerSeen `json:"seen"`
}

func (s *Server) handleNoteRemove(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req noteRemoveRequest
	if !decode(w, r, &req) {
		return
	}
	s.writeTimerState(w, r, u, req.Seen, func(_ *store.Store, current *timer.Timer, _ int64, _ *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		next, changed := timer.RemoveNote(current, req.At)
		return next, nil, changed, nil
	})
}

func noteText(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(text); n < 1 || n > 1000 {
		return "", errInvalid
	}
	return text, nil
}
