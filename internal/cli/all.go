package cli

import (
	"context"
	"io"
	"sync"

	"github.com/ikirifqi/humifocus/internal/store"
)

func init() {
	register("all", "run the http server and the background jobs in one process", runAll)
}

// runAll runs the server and the worker under one context: a signal or the
// server failing stops both, and so does a restart after an update. The
// worker only ends with its context.
func runAll(args []string, _ io.Reader, _ io.Writer, stderr io.Writer) int {
	cfg, ok := parseConfig("all", args, stderr, serverGroups...)
	if !ok {
		return 2
	}
	return withRestart(cfg, func(ctx context.Context, st *store.Store, restart func()) error {
		ctx, cancel := context.WithCancel(ctx)
		var wg sync.WaitGroup
		wg.Go(func() { runJobs(ctx, cfg, st) })
		defer wg.Wait()
		defer cancel()
		return runHTTP(ctx, cfg, st, restart)
	})
}
