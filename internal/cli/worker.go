package cli

import (
	"context"
	"io"

	"github.com/ikirifqi/humifocus/internal/config"
	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/worker"
)

// workerStarted is called once the worker's signal handling is in place;
// tests use it to know when to signal.
var workerStarted = func() {}

func init() {
	register("worker", "run the background jobs without http", runWorker)
}

func runWorker(args []string, _ io.Reader, _ io.Writer, stderr io.Writer) int {
	cfg, ok := parseConfig("worker", args, stderr, config.GroupDB, config.GroupTimezone, config.GroupLogLevel)
	if !ok {
		return 2
	}
	return withStore(cfg, func(ctx context.Context, st *store.Store) error {
		workerStarted()
		runJobs(ctx, cfg, st)
		return nil
	})
}

// runJobs runs the worker until ctx is done.
func runJobs(ctx context.Context, cfg *config.Config, st *store.Store) {
	worker.Run(ctx, worker.Deps{Store: st, Logger: cfg.Logger, Location: cfg.Location})
}
