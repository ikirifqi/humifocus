package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ikirifqi/humifocus/internal/timer"
)

// storedNote is a note as it is kept in the database. A note's duration is
// derived from the next note, so it is never stored. ElapsedMs is missing
// from notes written before it was recorded.
type storedNote struct {
	At        int64  `json:"at"`
	Text      string `json:"text"`
	ElapsedMs *int64 `json:"elapsedMs,omitempty"`
}

// encodeNotes stores notes as a JSON array, never null.
func encodeNotes(notes []timer.Note) (string, error) {
	stored := make([]storedNote, len(notes))
	for i, n := range notes {
		stored[i] = storedNote{At: n.At, Text: n.Text, ElapsedMs: &n.ElapsedMs}
	}
	b, err := json.Marshal(stored)
	if err != nil {
		return "", fmt.Errorf("store: encode notes: %w", err)
	}
	return string(b), nil
}

// decodeNotes reads a stored JSON array of the notes of a timer or session
// that started at start, always answering a non-nil slice. A note without
// its elapsed time gets the estimate from its timestamp.
func decodeNotes(raw string, start int64) ([]timer.Note, error) {
	var stored []storedNote
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return nil, fmt.Errorf("store: decode notes: %w", err)
	}
	notes := make([]timer.Note, len(stored))
	for i, n := range stored {
		notes[i] = timer.Note{At: n.At, Text: n.Text}
		if n.ElapsedMs != nil {
			notes[i].ElapsedMs = *n.ElapsedMs
		} else {
			notes[i].ElapsedMs = timer.EstimateElapsed(n.At, start)
		}
	}
	return notes, nil
}

// UpsertSession writes a finished session, replacing any session of that
// user with the same start.
func (s *Store) UpsertSession(ctx context.Context, userID string, session *timer.Session) error {
	notes, err := encodeNotes(session.Notes)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx,
		`INSERT INTO sessions (user_id, start, "end", total_ms, project_id, notes)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (user_id, start) DO UPDATE SET
		   "end" = excluded."end", total_ms = excluded.total_ms,
		   project_id = excluded.project_id, notes = excluded.notes`,
		userID, session.Start, session.End, session.TotalMs, session.ProjectID, notes)
	if err != nil {
		return fmt.Errorf("store: upsert session: %w", err)
	}
	return nil
}

// SessionsBetween returns a user's finished sessions with from <= start < to,
// ordered by start.
func (s *Store) SessionsBetween(ctx context.Context, userID string, from, to int64) ([]*timer.Session, error) {
	return queryAll(ctx, s.q, scanSession,
		`SELECT start, "end", total_ms, project_id, notes FROM sessions
		 WHERE user_id = ? AND start >= ? AND start < ? ORDER BY start`, userID, from, to)
}

func scanSession(row interface{ Scan(...any) error }) (*timer.Session, error) {
	var sess timer.Session
	var notes string
	if err := row.Scan(&sess.Start, &sess.End, &sess.TotalMs, &sess.ProjectID, &notes); err != nil {
		return nil, fmt.Errorf("store: scan session: %w", err)
	}
	decoded, err := decodeNotes(notes, sess.Start)
	if err != nil {
		return nil, err
	}
	timer.Durations(decoded, sess.TotalMs)
	sess.Notes = decoded
	return &sess, nil
}
