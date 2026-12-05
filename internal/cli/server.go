package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/ikirifqi/humifocus/internal/api"
	"github.com/ikirifqi/humifocus/internal/config"
	"github.com/ikirifqi/humifocus/internal/store"
)

const shutdownTimeout = 10 * time.Second

// serverListening is called with the bound address once the server accepts
// connections; tests use it to know when to signal.
var serverListening = func(string) {}

func init() {
	register("server", "run the http server", runServer)
}

// serverGroups are the settings of every command that serves http.
var serverGroups = []string{config.GroupDB, config.GroupAddr, config.GroupTimezone,
	config.GroupPrayer, config.GroupSecure, config.GroupProxy, config.GroupLogLevel, config.GroupRelease}

func runServer(args []string, _ io.Reader, _ io.Writer, stderr io.Writer) int {
	cfg, ok := parseConfig("server", args, stderr, serverGroups...)
	if !ok {
		return 2
	}
	return withStore(cfg, func(ctx context.Context, st *store.Store) error {
		return runHTTP(ctx, cfg, st)
	})
}

// parseConfig parses a command's flags for the given config groups. When it
// reports false the error and usage are already on stderr: exit with 2.
func parseConfig(name string, args []string, stderr io.Writer, groups ...string) (*config.Config, bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	set := config.Register(fs, groups...)
	if err := fs.Parse(args); err != nil {
		return nil, false // the flag package already wrote the error and usage to stderr
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: unexpected argument %q\n", name, fs.Arg(0))
		return nil, false
	}
	cfg, err := set.Parse(nil, &config.Options{LogWriter: stderr})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return nil, false
	}
	return cfg, true
}

// withStore opens the database and runs fn under a context that SIGINT or
// SIGTERM cancels. It returns the exit code: 1 when the database does not
// open or fn fails, else 0.
func withStore(cfg *config.Config, fn func(ctx context.Context, st *store.Store) error) int {
	log := cfg.Logger
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DB)
	if err != nil {
		log.Error("open database", "err", err)
		return 1
	}
	defer func() { _ = st.Close() }()
	if err := fn(ctx, st); err != nil {
		log.Error("exit", "err", err)
		return 1
	}
	return 0
}

// runHTTP serves the api and its change hub until ctx is done.
func runHTTP(ctx context.Context, cfg *config.Config, st *store.Store) error {
	srv := api.New(api.Deps{
		Store:                st,
		Logger:               cfg.Logger,
		Now:                  time.Now,
		Location:             cfg.Location,
		EnablePrayerFeatures: cfg.EnablePrayerFeatures,
		SecureCookies:        cfg.SecureCookies,
		TrustProxyHeaders:    cfg.TrustProxyHeaders,
	})
	// The hub polls revisions until ctx ends; streams themselves end
	// earlier, through the base context in serve.
	go srv.Hub().Run(ctx)
	return serve(ctx, cfg, srv.Handler(), cfg.Logger)
}

// serve listens on cfg.Addr and serves h until ctx is done, then cancels the
// base context of every request (ending long-lived streams) and shuts down
// within shutdownTimeout. There is deliberately no WriteTimeout: the event
// stream is long-lived.
func serve(ctx context.Context, cfg *config.Config, h http.Handler, log *slog.Logger) error {
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	baseCtx, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()
	httpServer := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	addr := ln.Addr().String()
	log.Info("listening", "addr", addr, "url", "http://"+addr)
	if !cfg.SecureCookies && !isLoopback(cfg.Addr) {
		log.Warn("--secure-cookies is off on a non-loopback address; serve over HTTPS and enable it", "addr", cfg.Addr)
	}

	errc := make(chan error, 1)
	go func() { errc <- httpServer.Serve(ln) }()
	serverListening(addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	cancelBase()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// isLoopback reports whether addr's host is localhost or a loopback IP. An
// empty host listens on every interface, so it is not loopback.
func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
