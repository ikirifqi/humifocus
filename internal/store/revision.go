package store

import (
	"context"
	"fmt"
	"strings"
)

// Mutate runs fn in one write transaction with tx, a Store bound to that
// transaction, so every Store method called on tx joins it. When fn reports
// changed, the user's revision rises by exactly one in the same transaction;
// otherwise it is untouched. An error from fn rolls everything back. Inside
// fn use only tx, never the outer Store: the single connection is held by
// the transaction. Mutate on a transaction-bound Store joins its transaction.
func (s *Store) Mutate(ctx context.Context, userID string, fn func(tx *Store) (changed bool, err error)) error {
	return s.inTxStore(ctx, func(tx *Store) error {
		changed, err := fn(tx)
		if err != nil || !changed {
			return err
		}
		return affectedOne(tx.q.ExecContext(ctx,
			"UPDATE users SET revision = revision + 1 WHERE id = ?", userID))
	})
}

// Revisions returns the current revision of each listed user that exists.
func (s *Store) Revisions(ctx context.Context, userIDs []string) (map[string]int64, error) {
	out := make(map[string]int64, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(userIDs))
	for i, id := range userIDs {
		args[i] = id
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(userIDs)), ",")
	type rev struct {
		id string
		n  int64
	}
	rows, err := queryAll(ctx, s.q, func(row interface{ Scan(...any) error }) (rev, error) {
		var r rev
		if err := row.Scan(&r.id, &r.n); err != nil {
			return r, fmt.Errorf("store: scan revision: %w", err)
		}
		return r, nil
	}, "SELECT id, revision FROM users WHERE id IN ("+placeholders+")", args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.id] = r.n
	}
	return out, nil
}
