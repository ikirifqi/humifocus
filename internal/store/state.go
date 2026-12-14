package store

import (
	"context"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ikirifqi/humifocus/internal/timer"
	"github.com/ikirifqi/humifocus/internal/version"
)

// stateHistoryDays is how many calendar days before today State lists
// finished sessions for (contract G).
const stateHistoryDays = 91

// State is the signed-in user's whole view of the app (contract G).
type State struct {
	Version  string    `json:"version"`
	Now      int64     `json:"now"`
	Revision int64     `json:"revision"`
	User     StateUser `json:"user"`
	// Features and City are only present when an optional feature is on.
	Features *StateFeatures  `json:"features,omitempty"`
	City     *string         `json:"city,omitempty"`
	Timer    *timer.Timer    `json:"timer"`
	Projects []StateProject  `json:"projects"`
	Sessions []*StateSession `json:"sessions"`
	// Plan is today's plan in the user's zone; a new day starts empty.
	Plan *Plan `json:"plan"`
}

// StateUser is the user part of State; Timezone is the effective zone.
type StateUser struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Timezone string `json:"timezone"`
}

// StateFeatures lists the optional features the server has turned on.
type StateFeatures struct {
	Prayer bool `json:"prayer"`
}

// StateProject is a project with the total of its finished sessions.
type StateProject struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	LoggedMs int64  `json:"loggedMs"`
}

// StateSession is a session as the client sees it: id is String(start), and
// Live marks the running timer's session in a range listing.
type StateSession struct {
	ID string `json:"id"`
	timer.Session
	Live bool `json:"live,omitempty"`
}

// StateOptions carries the server settings that shape a State.
type StateOptions struct {
	// Prayer turns on features.prayer and exposes the user's city.
	Prayer bool
}

// WriteFunc changes a user's data inside Write's transaction, after the
// rollover. loc is the user's effective zone. Report changed when anything
// was written so the revision rises.
type WriteFunc func(tx *Store, loc *time.Location) (changed bool, err error)

// State applies the rollover and answers the user's State, in one write
// transaction. It is Write with nothing to write.
func (s *Store) State(ctx context.Context, userID string, now int64, defaultLoc *time.Location, opts StateOptions) (*State, error) {
	return s.Write(ctx, userID, now, defaultLoc, opts, nil)
}

// Write runs, in one write transaction: the rollover of contract F, then fn
// (when not nil), then builds the fresh State. The revision rises by exactly
// one when the rollover or fn changed anything. An error from fn rolls the
// whole transaction back, the rollover included, and is returned as is.
func (s *Store) Write(ctx context.Context, userID string, now int64, defaultLoc *time.Location, opts StateOptions, fn WriteFunc) (*State, error) {
	var st *State
	changed, err := s.withRollover(ctx, userID, now, defaultLoc, func(tx *Store, loc *time.Location) (bool, error) {
		changed := false
		if fn != nil {
			var err error
			if changed, err = fn(tx, loc); err != nil {
				return false, err
			}
		}
		var err error
		st, err = tx.buildState(ctx, userID, now, defaultLoc, opts)
		return changed, err
	})
	if err != nil {
		return nil, err
	}
	// buildState read the revision before Mutate's bump.
	if changed {
		st.Revision++
	}
	return st, nil
}

// SessionsInRange applies the rollover, then answers the user's finished
// sessions with from <= start < to, ordered by start, followed by the
// running timer's session marked Live when its start is in the range.
func (s *Store) SessionsInRange(ctx context.Context, userID string, from, to, now int64, defaultLoc *time.Location) ([]*StateSession, error) {
	out := []*StateSession{}
	_, err := s.withRollover(ctx, userID, now, defaultLoc, func(tx *Store, loc *time.Location) (bool, error) {
		finished, err := tx.SessionsBetween(ctx, userID, from, to)
		if err != nil {
			return false, err
		}
		for _, sess := range finished {
			out = append(out, stateSession(sess, false))
		}
		running, err := tx.Timer(ctx, userID)
		if err != nil {
			return false, err
		}
		if running != nil && running.StartedAt >= from && running.StartedAt < to {
			if sess, ok := timer.SessionOf(running, now, loc); ok {
				out = append(out, stateSession(sess, true))
			}
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Rollover applies the rollover of contract F alone, in its own write
// transaction: it closes the user's timer when it reached the midnight of its
// start day and reports whether it did (the revision then rose by one).
func (s *Store) Rollover(ctx context.Context, userID string, now int64, defaultLoc *time.Location) (bool, error) {
	return s.withRollover(ctx, userID, now, defaultLoc, func(*Store, *time.Location) (bool, error) {
		return false, nil
	})
}

// CloseTimer turns the user's running timer into a session through
// timer.SessionOf (none under one second) and deletes it. It reports
// whether a timer was running. Call it on a transaction-bound Store.
func (s *Store) CloseTimer(ctx context.Context, userID string, now int64, loc *time.Location) (bool, error) {
	t, err := s.Timer(ctx, userID)
	if err != nil || t == nil {
		return false, err
	}
	if sess, ok := timer.SessionOf(t, now, loc); ok {
		if err := s.UpsertSession(ctx, userID, sess); err != nil {
			return false, err
		}
	}
	return true, s.DeleteTimer(ctx, userID)
}

// Location is a user's effective zone: their own, or defaultLoc when they
// have none (or an unloadable one).
func Location(u *User, defaultLoc *time.Location) *time.Location {
	if u.Timezone == "" {
		return defaultLoc
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return defaultLoc
	}
	return loc
}

// ZoneName is loc's IANA name. time.Local only knows itself as "Local",
// which a client cannot use, so its name comes from $TZ or the
// /etc/localtime symlink, as Go itself resolves it; "Local" stays only when
// neither names a loadable zone.
func ZoneName(loc *time.Location) string {
	if loc != time.Local {
		return loc.String()
	}
	name, ok := os.LookupEnv("TZ")
	if !ok {
		target, err := os.Readlink("/etc/localtime")
		if _, after, found := strings.Cut(target, "zoneinfo/"); err == nil && found {
			name = after
		}
	}
	name = strings.TrimPrefix(name, ":")
	if name == "" {
		return "UTC" // TZ="" (or no /etc/localtime) means UTC to Go
	}
	if _, err := time.LoadLocation(name); err != nil {
		return loc.String()
	}
	return name
}

// withRollover runs fn in Mutate after closing a timer that reached the
// midnight of its start day in the user's effective zone. It reports whether
// the revision rose (the rollover or fn changed something).
func (s *Store) withRollover(ctx context.Context, userID string, now int64, defaultLoc *time.Location, fn WriteFunc) (bool, error) {
	var changed bool
	err := s.Mutate(ctx, userID, func(tx *Store) (bool, error) {
		u, err := tx.UserByID(ctx, userID)
		if err != nil {
			return false, err
		}
		loc := Location(u, defaultLoc)
		t, err := tx.Timer(ctx, userID)
		if err != nil {
			return false, err
		}
		rolled := false
		if timer.Expired(t, now, loc) {
			if rolled, err = tx.CloseTimer(ctx, userID, now, loc); err != nil {
				return false, err
			}
		}
		wrote, err := fn(tx, loc)
		changed = rolled || wrote
		return changed, err
	})
	return changed && err == nil, err
}

// buildState reads the State; the revision is the one stored before the
// enclosing Mutate's bump.
func (s *Store) buildState(ctx context.Context, userID string, now int64, defaultLoc *time.Location, opts StateOptions) (*State, error) {
	u, err := s.UserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	loc := Location(u, defaultLoc)
	st := &State{
		Version:  version.Version,
		Now:      now,
		Revision: u.Revision,
		User:     StateUser{ID: u.ID, Email: u.Email, Timezone: ZoneName(loc)},
		Projects: []StateProject{},
		Sessions: []*StateSession{},
	}
	if opts.Prayer {
		st.Features = &StateFeatures{Prayer: true}
		st.City = u.City
	}
	if st.Timer, err = s.Timer(ctx, userID); err != nil {
		return nil, err
	}
	if st.Timer != nil {
		timer.Durations(st.Timer.Notes, timer.Counted(st.Timer, now))
	}
	projects, err := s.ListProjects(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		st.Projects = append(st.Projects, StateProject{ID: p.ID, Name: p.Name, Color: p.Color, LoggedMs: p.LoggedMs})
	}
	y, m, d := time.UnixMilli(timer.DayStart(now, loc)).In(loc).Date()
	from := time.Date(y, m, d-stateHistoryDays, 0, 0, 0, 0, loc).UnixMilli()
	sessions, err := s.SessionsBetween(ctx, userID, from, math.MaxInt64)
	if err != nil {
		return nil, err
	}
	for _, sess := range sessions {
		st.Sessions = append(st.Sessions, stateSession(sess, false))
	}
	if st.Plan, err = s.PlanOf(ctx, userID, PlanDay(now, loc)); err != nil {
		return nil, err
	}
	return st, nil
}

func stateSession(sess *timer.Session, live bool) *StateSession {
	return &StateSession{ID: strconv.FormatInt(sess.Start, 10), Session: *sess, Live: live}
}
