package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// User is one account.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	Timezone     string // empty means the server default
	City         *string
	Revision     int64
	CreatedAt    int64
}

const userColumns = "id, email, password_hash, timezone, city, revision, created_at"

// NormalizeEmail is the stored form of an email: trimmed and lowercased.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var city sql.NullString
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Timezone, &city, &u.Revision, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: scan user: %w", err)
	}
	if city.Valid {
		u.City = &city.String
	}
	return &u, nil
}

// CreateUser adds a user with a fresh id; the email is stored normalized and
// a duplicate answers ErrEmailTaken. now is the creation time in epoch ms.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash string, now int64) (*User, error) {
	u := &User{ID: newID(), Email: NormalizeEmail(email), PasswordHash: passwordHash, CreatedAt: now}
	_, err := s.q.ExecContext(ctx,
		"INSERT INTO users (id, email, password_hash, created_at) VALUES (?, ?, ?, ?)",
		u.ID, u.Email, u.PasswordHash, u.CreatedAt)
	if isUnique(err) {
		return nil, ErrEmailTaken
	}
	if err != nil {
		return nil, fmt.Errorf("store: create user: %w", err)
	}
	return u, nil
}

// UserByEmail finds a user by email, ignoring case and surrounding spaces.
func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.q.QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM users WHERE email = ?", NormalizeEmail(email)))
}

// UserByID finds a user by id.
func (s *Store) UserByID(ctx context.Context, id string) (*User, error) {
	return scanUser(s.q.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE id = ?", id))
}

// ListUsers returns every user ordered by email.
func (s *Store) ListUsers(ctx context.Context) ([]*User, error) {
	return queryAll(ctx, s.q, scanUser, "SELECT "+userColumns+" FROM users ORDER BY email")
}

// SetPassword replaces a user's password hash and signs out every device by
// deleting that user's logins, in one transaction.
func (s *Store) SetPassword(ctx context.Context, userID, passwordHash string) error {
	return s.inTxStore(ctx, func(tx *Store) error {
		err := affectedOne(tx.q.ExecContext(ctx,
			"UPDATE users SET password_hash = ? WHERE id = ?", passwordHash, userID))
		if err != nil {
			return err
		}
		if _, err := tx.q.ExecContext(ctx, "DELETE FROM logins WHERE user_id = ?", userID); err != nil {
			return fmt.Errorf("store: delete logins: %w", err)
		}
		return nil
	})
}

// DeleteUser deletes a user; the foreign keys cascade to everything it owns.
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	return affectedOne(s.q.ExecContext(ctx, "DELETE FROM users WHERE id = ?", userID))
}

// SetTimezone sets a user's timezone name; empty means the server default.
func (s *Store) SetTimezone(ctx context.Context, userID, tz string) error {
	return affectedOne(s.q.ExecContext(ctx, "UPDATE users SET timezone = ? WHERE id = ?", tz, userID))
}

// SetCity sets or, with nil, clears a user's city.
func (s *Store) SetCity(ctx context.Context, userID string, city *string) error {
	return affectedOne(s.q.ExecContext(ctx, "UPDATE users SET city = ? WHERE id = ?", city, userID))
}
