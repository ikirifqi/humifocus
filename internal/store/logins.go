package store

import (
	"context"
	"fmt"
)

// CreateLogin stores a login token hash for a user.
func (s *Store) CreateLogin(ctx context.Context, userID string, tokenHash []byte, now, expiresAt int64) error {
	_, err := s.q.ExecContext(ctx,
		"INSERT INTO logins (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)",
		tokenHash, userID, now, expiresAt)
	if err != nil {
		return fmt.Errorf("store: create login: %w", err)
	}
	return nil
}

// LoginUser returns the user owning a login that is still live at now
// (expires_at > now); a missing or expired login answers ErrNotFound.
func (s *Store) LoginUser(ctx context.Context, tokenHash []byte, now int64) (*User, error) {
	return scanUser(s.q.QueryRowContext(ctx,
		"SELECT u.id, u.email, u.password_hash, u.timezone, u.city, u.revision, u.created_at"+
			" FROM logins l JOIN users u ON u.id = l.user_id"+
			" WHERE l.token_hash = ? AND l.expires_at > ?", tokenHash, now))
}

// ExtendLogin moves a login's expiry.
func (s *Store) ExtendLogin(ctx context.Context, tokenHash []byte, newExpiresAt int64) error {
	return affectedOne(s.q.ExecContext(ctx,
		"UPDATE logins SET expires_at = ? WHERE token_hash = ?", newExpiresAt, tokenHash))
}

// DeleteLogin removes a login; a missing one is not an error.
func (s *Store) DeleteLogin(ctx context.Context, tokenHash []byte) error {
	if _, err := s.q.ExecContext(ctx, "DELETE FROM logins WHERE token_hash = ?", tokenHash); err != nil {
		return fmt.Errorf("store: delete login: %w", err)
	}
	return nil
}

// PurgeLogins deletes every login expired at now and reports how many.
func (s *Store) PurgeLogins(ctx context.Context, now int64) (int, error) {
	res, err := s.q.ExecContext(ctx, "DELETE FROM logins WHERE expires_at <= ?", now)
	if err != nil {
		return 0, fmt.Errorf("store: purge logins: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: purge logins: %w", err)
	}
	return int(n), nil
}

// LoginCount reports how many login rows exist.
func (s *Store) LoginCount(ctx context.Context) (int, error) {
	var n int
	if err := s.q.QueryRowContext(ctx, "SELECT count(*) FROM logins").Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count logins: %w", err)
	}
	return n, nil
}
