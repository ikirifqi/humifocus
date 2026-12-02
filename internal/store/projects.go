package store

import (
	"context"
	"fmt"
)

// Project is one of a user's projects. LoggedMs is filled by ListProjects.
type Project struct {
	ID        string
	Name      string
	Color     string
	CreatedAt int64
	LoggedMs  int64
}

// CreateProject adds a project with a fresh id for a user.
func (s *Store) CreateProject(ctx context.Context, userID, name, color string, now int64) (*Project, error) {
	p := &Project{ID: newID(), Name: name, Color: color, CreatedAt: now}
	_, err := s.q.ExecContext(ctx,
		"INSERT INTO projects (id, user_id, name, color, created_at) VALUES (?, ?, ?, ?, ?)",
		p.ID, userID, p.Name, p.Color, p.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("store: create project: %w", err)
	}
	return p, nil
}

// ProjectExists checks whether projectID belongs to userID.
func (s *Store) ProjectExists(ctx context.Context, userID, projectID string) (bool, error) {
	var exists bool
	err := s.q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id = ? AND user_id = ?)", projectID, userID).Scan(&exists)
	return exists, err
}

// UpdateProject renames and recolors a user's project; another user's or a
// missing project answers ErrNotFound.
func (s *Store) UpdateProject(ctx context.Context, userID, projectID, name, color string) error {
	return affectedOne(s.q.ExecContext(ctx,
		"UPDATE projects SET name = ?, color = ? WHERE id = ? AND user_id = ?",
		name, color, projectID, userID))
}

// DeleteProject deletes a user's project row only: its sessions and a timer
// on it keep their project_id, so history survives. Another user's or a
// missing project answers ErrNotFound.
func (s *Store) DeleteProject(ctx context.Context, userID, projectID string) error {
	return affectedOne(s.q.ExecContext(ctx,
		"DELETE FROM projects WHERE id = ? AND user_id = ?", projectID, userID))
}

// ListProjects returns a user's projects ordered by created_at then id, each
// with LoggedMs summing every finished session of that project.
func (s *Store) ListProjects(ctx context.Context, userID string) ([]*Project, error) {
	return queryAll(ctx, s.q, scanProject,
		"SELECT p.id, p.name, p.color, p.created_at,"+
			" (SELECT coalesce(sum(total_ms), 0) FROM sessions"+
			"  WHERE sessions.user_id = p.user_id AND sessions.project_id = p.id)"+
			" FROM projects p WHERE p.user_id = ? ORDER BY p.created_at, p.id", userID)
}

func scanProject(row interface{ Scan(...any) error }) (*Project, error) {
	var p Project
	if err := row.Scan(&p.ID, &p.Name, &p.Color, &p.CreatedAt, &p.LoggedMs); err != nil {
		return nil, fmt.Errorf("store: scan project: %w", err)
	}
	return &p, nil
}
