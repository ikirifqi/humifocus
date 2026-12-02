package store

import (
	"context"
	"fmt"
)

// InsertProject adds a project keeping its given id and created_at, as an
// import does. An id already taken by any user is an error.
func (s *Store) InsertProject(ctx context.Context, userID string, p *Project) error {
	_, err := s.q.ExecContext(ctx,
		"INSERT INTO projects (id, user_id, name, color, created_at) VALUES (?, ?, ?, ?, ?)",
		p.ID, userID, p.Name, p.Color, p.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: insert project %q: %w", p.ID, err)
	}
	return nil
}

// HasHistory reports whether a user has any project or session.
func (s *Store) HasHistory(ctx context.Context, userID string) (bool, error) {
	var has bool
	err := s.q.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM projects WHERE user_id = ?) OR EXISTS(SELECT 1 FROM sessions WHERE user_id = ?)",
		userID, userID).Scan(&has)
	if err != nil {
		return false, fmt.Errorf("store: check history: %w", err)
	}
	return has, nil
}

// ClearHistory deletes a user's projects, sessions and running timer,
// keeping the account, its settings and its logins.
func (s *Store) ClearHistory(ctx context.Context, userID string) error {
	for _, table := range []string{"timers", "sessions", "projects"} {
		if _, err := s.q.ExecContext(ctx, "DELETE FROM "+table+" WHERE user_id = ?", userID); err != nil {
			return fmt.Errorf("store: clear %s: %w", table, err)
		}
	}
	return nil
}
