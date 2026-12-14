package store

import (
	"context"
	"time"

	"github.com/ikirifqi/humifocus/internal/timer"
)

// TimerOpFunc computes a timer transition. tx is for reads and for writes
// that go with the transition in the same transaction; TimerOp persists the
// next timer, unless it is nil (no timer runs), and any closed session.
type TimerOpFunc func(tx *Store, current *timer.Timer, loc *time.Location) (next *timer.Timer, closed *timer.Session, changed bool, err error)

// TimerOp applies rollover, then checks seen before allowing op to change
// the timer. A stale request still returns State and commits any rollover.
func (s *Store) TimerOp(ctx context.Context, userID string, now int64, loc *time.Location, opts StateOptions, seen *int64, op TimerOpFunc) (st *State, stale bool, err error) {
	st, err = s.Write(ctx, userID, now, loc, opts, func(tx *Store, effectiveLoc *time.Location) (bool, error) {
		current, err := tx.Timer(ctx, userID)
		if err != nil {
			return false, err
		}
		if !timer.Seen(current, seen) {
			stale = true
			return false, nil
		}
		next, closed, changed, err := op(tx, current, effectiveLoc)
		if err != nil || !changed {
			return false, err
		}
		if closed != nil {
			if err := tx.UpsertSession(ctx, userID, closed); err != nil {
				return false, err
			}
		}
		if next == nil {
			return true, nil
		}
		return true, tx.PutTimer(ctx, userID, next)
	})
	return st, stale, err
}
