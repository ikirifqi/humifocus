// Package worker runs the background jobs: it closes timers left running
// past the midnight of their start day (contract F), with the same store
// code path the API uses.
package worker

import (
	"context"
	"log/slog"
	"time"
)

// DefaultInterval is how often a pass runs when Deps.Interval is zero.
const DefaultInterval = 30 * time.Second

// Store is the part of *store.Store the worker uses.
type Store interface {
	TimerUsers(ctx context.Context) ([]string, error)
	Rollover(ctx context.Context, userID string, now int64, defaultLoc *time.Location) (bool, error)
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
	deps Deps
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

// RunOnce runs one pass at Deps.Now: it rolls over every user with a timer.
// Errors are logged and the pass goes on with the next user.
func (w *Worker) RunOnce(ctx context.Context) {
	now := w.deps.Now()
	w.closeExpired(ctx, now.UnixMilli())
}

func (w *Worker) closeExpired(ctx context.Context, now int64) {
	log := w.deps.Logger
	users, err := w.deps.Store.TimerUsers(ctx)
	if err != nil {
		log.Error("list timer users", "err", err)
		return
	}
	for _, id := range users {
		if ctx.Err() != nil {
			return
		}
		closed, err := w.deps.Store.Rollover(ctx, id, now, w.deps.Location)
		if err != nil {
			log.Error("roll over timer", "user", id, "err", err)
			continue
		}
		if closed {
			log.Info("closed timer at midnight", "user", id)
		}
	}
}
