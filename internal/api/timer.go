package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

type timerSeen struct {
	value   *int64
	present bool
}

func (v *timerSeen) UnmarshalJSON(b []byte) error {
	v.present = true
	return json.Unmarshal(b, &v.value)
}

type timerStartRequest struct {
	ProjectID string    `json:"projectId"`
	Seen      timerSeen `json:"seen"`
}

func (s *Server) handleTimerStart(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req timerStartRequest
	if !decode(w, r, &req) {
		return
	}
	s.writeTimerState(w, r, u, req.Seen, func(tx *store.Store, current *timer.Timer, now int64, loc *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		exists, err := tx.ProjectExists(r.Context(), u.ID, req.ProjectID)
		if err != nil {
			return nil, nil, false, err
		}
		if !exists {
			return nil, nil, false, store.ErrNotFound
		}
		next, closed, changed := timer.Start(current, req.ProjectID, now, loc)
		return next, closed, changed, nil
	})
}

type timerPauseRequest struct {
	Paused bool      `json:"paused"`
	Seen   timerSeen `json:"seen"`
}

func (s *Server) handleTimerPause(w http.ResponseWriter, r *http.Request, u *store.User) {
	var req timerPauseRequest
	if !decode(w, r, &req) {
		return
	}
	s.writeTimerState(w, r, u, req.Seen, func(_ *store.Store, current *timer.Timer, now int64, _ *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		next, changed := timer.Pause(current, req.Paused, now)
		return next, nil, changed, nil
	})
}

type timerTransition func(tx *store.Store, current *timer.Timer, now int64, loc *time.Location) (*timer.Timer, *timer.Session, bool, error)

func (s *Server) writeTimerState(w http.ResponseWriter, r *http.Request, u *store.User, seen timerSeen, op timerTransition) {
	if !seen.present {
		writeError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	now := s.now().UnixMilli()
	st, stale, err := s.deps.Store.TimerOp(r.Context(), u.ID, now, s.defaultLoc(), s.stateOptions(), seen.value, func(tx *store.Store, current *timer.Timer, loc *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		return op(tx, current, now, loc)
	})
	if err == nil {
		// A stale answer may still carry a rollover that moved the revision.
		s.hub.Notify(u.ID)
	}
	if err == nil && stale {
		writeJSON(w, http.StatusConflict, struct {
			Error string       `json:"error"`
			State *store.State `json:"state"`
		}{Error: "stale_timer", State: st})
		return
	}
	s.respondState(w, r, http.StatusOK, st, err)
}
