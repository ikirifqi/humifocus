package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ikirifqi/humifocus/internal/timer"
)

// encodeNotes stores notes as a JSON array, never null.
func encodeNotes(notes []timer.Note) (string, error) {
	if notes == nil {
		notes = []timer.Note{}
	}
	b, err := json.Marshal(notes)
	if err != nil {
		return "", fmt.Errorf("store: encode notes: %w", err)
	}
	return string(b), nil
}

// decodeNotes reads a stored JSON array, always answering a non-nil slice.
func decodeNotes(raw string) ([]timer.Note, error) {
	notes := []timer.Note{}
	if err := json.Unmarshal([]byte(raw), &notes); err != nil {
		return nil, fmt.Errorf("store: decode notes: %w", err)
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
	decoded, err := decodeNotes(notes)
	if err != nil {
		return nil, err
	}
	sess.Notes = decoded
	return &sess, nil
}
