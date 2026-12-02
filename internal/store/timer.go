package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ikirifqi/humifocus/internal/timer"
)

// Timer returns a user's running timer, or nil when none runs.
func (s *Store) Timer(ctx context.Context, userID string) (*timer.Timer, error) {
	var t timer.Timer
	var notes string
	err := s.q.QueryRowContext(ctx,
		"SELECT project_id, started_at, resumed_at, acc, paused, notes FROM timers WHERE user_id = ?",
		userID).Scan(&t.ProjectID, &t.StartedAt, &t.ResumedAt, &t.Acc, &t.Paused, &notes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no running timer is a normal answer, not an error
	}
	if err != nil {
		return nil, fmt.Errorf("store: read timer: %w", err)
	}
	if t.Notes, err = decodeNotes(notes); err != nil {
		return nil, err
	}
	return &t, nil
}

// TimerUsers returns the id of every user who has a running timer.
func (s *Store) TimerUsers(ctx context.Context) ([]string, error) {
	return queryAll(ctx, s.q, func(row interface{ Scan(...any) error }) (string, error) {
		var id string
		if err := row.Scan(&id); err != nil {
			return "", fmt.Errorf("store: scan timer user: %w", err)
		}
		return id, nil
	}, "SELECT user_id FROM timers ORDER BY user_id")
}

// PutTimer writes a user's running timer, replacing any previous one.
func (s *Store) PutTimer(ctx context.Context, userID string, t *timer.Timer) error {
	notes, err := encodeNotes(t.Notes)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx,
		`INSERT INTO timers (user_id, project_id, started_at, resumed_at, acc, paused, notes)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (user_id) DO UPDATE SET
		   project_id = excluded.project_id, started_at = excluded.started_at,
		   resumed_at = excluded.resumed_at, acc = excluded.acc,
		   paused = excluded.paused, notes = excluded.notes`,
		userID, t.ProjectID, t.StartedAt, t.ResumedAt, t.Acc, t.Paused, notes)
	if err != nil {
		return fmt.Errorf("store: put timer: %w", err)
	}
	return nil
}

// DeleteTimer removes a user's running timer; none running is not an error.
func (s *Store) DeleteTimer(ctx context.Context, userID string) error {
	if _, err := s.q.ExecContext(ctx, "DELETE FROM timers WHERE user_id = ?", userID); err != nil {
		return fmt.Errorf("store: delete timer: %w", err)
	}
	return nil
}
