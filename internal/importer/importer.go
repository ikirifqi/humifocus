// Package importer loads a history exported by scripts/export_firestore.sh
// into the store. It only reads a local file; it never talks to Firebase.
package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

// Version is the only file version this importer reads.
const Version = 1

const maxNotes = 1000

// ErrHasHistory means the user already has projects or sessions and the
// import was not asked to replace them.
var ErrHasHistory = errors.New("the user already has projects or sessions")

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// File is an exported history. It has no timer: a running timer is never
// imported.
type File struct {
	Version  int             `json:"version"`
	City     *string         `json:"city"`
	Projects []Project       `json:"projects"`
	Sessions []timer.Session `json:"sessions"`
}

// Project is an exported project, keeping its id and creation time.
type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	CreatedAt int64  `json:"createdAt"`
}

// Read decodes and validates an exported file. Unknown fields, trailing data
// and any invalid value are errors. Names, notes and the city come back
// trimmed.
func Read(r io.Reader) (*File, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("read import file: %w", err)
	}
	if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
		return nil, errors.New("read import file: trailing data after the json object")
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

// Validate checks the whole file with the API's rules and trims names, note
// texts and the city in place.
func (f *File) Validate() error {
	if f.Version != Version {
		return fmt.Errorf("unsupported version %d, want %d", f.Version, Version)
	}
	if f.City != nil {
		city := strings.TrimSpace(*f.City)
		if n := utf8.RuneCountInString(city); n < 1 || n > 100 {
			return errors.New("city must be 1 to 100 characters")
		}
		f.City = &city
	}
	ids := make(map[string]bool, len(f.Projects))
	for i := range f.Projects {
		p := &f.Projects[i]
		if p.ID == "" {
			return fmt.Errorf("project %d: empty id", i)
		}
		if ids[p.ID] {
			return fmt.Errorf("project %q: duplicate id", p.ID)
		}
		ids[p.ID] = true
		p.Name = strings.TrimSpace(p.Name)
		if n := utf8.RuneCountInString(p.Name); n < 1 || n > 200 {
			return fmt.Errorf("project %q: name must be 1 to 200 characters", p.ID)
		}
		if !colorPattern.MatchString(p.Color) {
			return fmt.Errorf("project %q: color %q is not #rrggbb", p.ID, p.Color)
		}
		if p.CreatedAt < 0 {
			return fmt.Errorf("project %q: negative createdAt", p.ID)
		}
	}
	starts := make(map[int64]bool, len(f.Sessions))
	for i := range f.Sessions {
		s := &f.Sessions[i]
		if err := validateSession(s); err != nil {
			return fmt.Errorf("session %d (start %d): %w", i, s.Start, err)
		}
		if starts[s.Start] {
			return fmt.Errorf("session %d: duplicate start %d", i, s.Start)
		}
		starts[s.Start] = true
	}
	return nil
}

func validateSession(s *timer.Session) error {
	switch {
	case s.Start < 0:
		return errors.New("negative start")
	case s.End < s.Start:
		return errors.New("end is before start")
	case s.TotalMs < 0:
		return errors.New("negative totalMs")
	case s.ProjectID == "":
		return errors.New("empty projectId")
	case len(s.Notes) > maxNotes:
		return fmt.Errorf("more than %d notes", maxNotes)
	}
	if s.Notes == nil {
		s.Notes = []timer.Note{}
	}
	for j := range s.Notes {
		n := &s.Notes[j]
		if n.At < 0 {
			return fmt.Errorf("note %d: negative at", j)
		}
		n.Text = strings.TrimSpace(n.Text)
		// Exported notes carry no elapsed time; estimate it as for old notes.
		n.ElapsedMs = timer.EstimateElapsed(n.At, s.Start)
		if c := utf8.RuneCountInString(n.Text); c < 1 || c > 1000 {
			return fmt.Errorf("note %d: text must be 1 to 1000 characters", j)
		}
	}
	return nil
}

// Import writes a validated file for userID in one transaction: it keeps
// project ids and createdAt, upserts sessions on (user, start) and sets the
// city. A user who already has projects or sessions answers ErrHasHistory
// unless replace is set, which deletes them (and any running timer) first.
// Any error leaves the database unchanged.
func Import(ctx context.Context, st *store.Store, userID string, f *File, replace bool) error {
	return st.Mutate(ctx, userID, func(tx *store.Store) (bool, error) {
		has, err := tx.HasHistory(ctx, userID)
		if err != nil {
			return false, err
		}
		if has {
			if !replace {
				return false, ErrHasHistory
			}
			if err := tx.ClearHistory(ctx, userID); err != nil {
				return false, err
			}
		}
		if err := tx.SetCity(ctx, userID, f.City); err != nil {
			return false, err
		}
		for _, p := range f.Projects {
			if err := tx.InsertProject(ctx, userID, &store.Project{ID: p.ID, Name: p.Name, Color: p.Color, CreatedAt: p.CreatedAt}); err != nil {
				return false, err
			}
		}
		for i := range f.Sessions {
			if err := tx.UpsertSession(ctx, userID, &f.Sessions[i]); err != nil {
				return false, err
			}
		}
		return true, nil
	})
}
