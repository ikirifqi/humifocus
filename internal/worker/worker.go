// Package worker runs the background jobs: it closes timers left running
// past the midnight of their start day (contract F), with the same store
// code path the API uses, and purges expired logins.
package worker

import (
	"context"
	"log/slog"
	"time"
)

// DefaultInterval is how often a pass runs when Deps.Interval is zero.
const DefaultInterval = 30 * time.Second

// PurgeInterval is how often a pass also purges expired logins.
const PurgeInterval = time.Hour

// Store is the part of *store.Store the worker uses.
type Store interface {
	TimerUsers(ctx context.Context) ([]string, error)
	Rollover(ctx context.Context, userID string, now int64, defaultLoc *time.Location) (bool, error)
	PurgeLogins(ctx context.Context, now int64) (int, error)
}

// Deps is what the worker needs. Now and Location default to time.Now and
// time.Local; Interval defaults to DefaultInterval.
type Deps struct {
	Store    Store
	Logger   *slog.Logger
	Now      func() time.Time
	Location *time.Location
	Interval time.Duration
}

// Worker holds the state carried between passes.
type Worker struct {
	deps      Deps
	lastPurge time.Time // zero until the first purge succeeds
}

// New fills in the defaults of deps.
func New(deps Deps) *Worker {
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.DiscardHandler)
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Location == nil {
		deps.Location = time.Local
	}
	if deps.Interval <= 0 {
		deps.Interval = DefaultInterval
	}
	return &Worker{deps: deps}
}

// Run runs one pass at once, then one every Interval, until ctx is done.
func Run(ctx context.Context, deps Deps) {
	New(deps).Run(ctx)
}

// Run runs one pass at once, then one every Interval, until ctx is done.
func (w *Worker) Run(ctx context.Context) {
	w.deps.Logger.Info("worker started", "interval", w.deps.Interval)
	ticker := time.NewTicker(w.deps.Interval)
	defer ticker.Stop()
	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			w.deps.Logger.Info("worker stopped")
			return
		case <-ticker.C:
		}
	}
}

// RunOnce runs one pass at Deps.Now: it rolls over every user with a timer,
// and purges expired logins on the first pass and once PurgeInterval has
// passed since the last purge. Errors are logged and the pass goes on.
func (w *Worker) RunOnce(ctx context.Context) {
	now := w.deps.Now()
	w.closeExpired(ctx, now.UnixMilli())
	if w.lastPurge.IsZero() || now.Sub(w.lastPurge) >= PurgeInterval {
		w.purgeLogins(ctx, now)
	}
}

func (w *Worker) purgeLogins(ctx context.Context, now time.Time) {
	n, err := w.deps.Store.PurgeLogins(ctx, now.UnixMilli())
	if err != nil {
		w.logError(ctx, "purge logins", "err", err)
		return
	}
	w.lastPurge = now
	if n > 0 {
		w.deps.Logger.Info("purged expired logins", "count", n)
	}
}

func (w *Worker) closeExpired(ctx context.Context, now int64) {
	log := w.deps.Logger
	users, err := w.deps.Store.TimerUsers(ctx)
	if err != nil {
		w.logError(ctx, "list timer users", "err", err)
		return
	}
	for _, id := range users {
		if ctx.Err() != nil {
			return
		}
		closed, err := w.deps.Store.Rollover(ctx, id, now, w.deps.Location)
		if err != nil {
			w.logError(ctx, "roll over timer", "user", id, "err", err)
			continue
		}
		if closed {
			log.Info("closed timer at midnight", "user", id)
		}
	}
}

// logError logs a failed step unless the failure is the worker stopping.
func (w *Worker) logError(ctx context.Context, msg string, args ...any) {
	if ctx.Err() == nil {
		w.deps.Logger.Error(msg, args...)
	}
}
