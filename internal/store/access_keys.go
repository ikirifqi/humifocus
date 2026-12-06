package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// AccessKey is a user's named credential for read-only access from outside
// the app. Only the hash of its secret is stored.
type AccessKey struct {
	ID         string
	Name       string
	CreatedAt  int64
	LastUsedAt *int64
}

// CreateAccessKey stores a new key for a user under name.
func (s *Store) CreateAccessKey(ctx context.Context, userID, name string, tokenHash []byte, now int64) (*AccessKey, error) {
	k := &AccessKey{ID: newID(), Name: name, CreatedAt: now}
	_, err := s.q.ExecContext(ctx,
		"INSERT INTO access_keys (id, user_id, name, token_hash, created_at) VALUES (?, ?, ?, ?, ?)",
		k.ID, userID, k.Name, tokenHash, k.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("store: create access key: %w", err)
	}
	return k, nil
}

// ListAccessKeys returns a user's keys, oldest first.
func (s *Store) ListAccessKeys(ctx context.Context, userID string) ([]*AccessKey, error) {
	keys, err := queryAll(ctx, s.q, func(row interface{ Scan(...any) error }) (*AccessKey, error) {
		var k AccessKey
		var used sql.NullInt64
		if err := row.Scan(&k.ID, &k.Name, &k.CreatedAt, &used); err != nil {
			return nil, fmt.Errorf("store: scan access key: %w", err)
		}
		if used.Valid {
			k.LastUsedAt = &used.Int64
		}
		return &k, nil
	}, "SELECT id, name, created_at, last_used_at FROM access_keys WHERE user_id = ? ORDER BY created_at, id", userID)
	if keys == nil && err == nil {
		keys = []*AccessKey{}
	}
	return keys, err
}

// DeleteAccessKey revokes a user's key; another user's or a missing key
// answers ErrNotFound.
func (s *Store) DeleteAccessKey(ctx context.Context, userID, keyID string) error {
	return affectedOne(s.q.ExecContext(ctx,
		"DELETE FROM access_keys WHERE id = ? AND user_id = ?", keyID, userID))
}

// UseAccessKey records that the key with tokenHash was used at now and
// returns its owner. An unknown or revoked key answers ErrNotFound.
func (s *Store) UseAccessKey(ctx context.Context, tokenHash []byte, now int64) (*User, error) {
	var userID string
	err := s.q.QueryRowContext(ctx,
		"UPDATE access_keys SET last_used_at = ? WHERE token_hash = ? RETURNING user_id",
		now, tokenHash).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: use access key: %w", err)
	}
	return s.UserByID(ctx, userID)
}
