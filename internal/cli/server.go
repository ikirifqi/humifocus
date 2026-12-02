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

func runServer(args []string, _ io.Reader, _ io.Writer, stderr io.Writer) int {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(stderr)
	set := config.Register(fs, config.GroupDB, config.GroupAddr, config.GroupTimezone,
		config.GroupPrayer, config.GroupSecure, config.GroupProxy, config.GroupLogLevel)
	if err := fs.Parse(args); err != nil {
		return 2 // the flag package already wrote the error and usage to stderr
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "server: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	cfg, err := set.Parse(nil, &config.Options{LogWriter: stderr})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	log := cfg.Logger

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DB)
	if err != nil {
		log.Error("open database", "err", err)
		return 1
	}
	defer func() { _ = st.Close() }()

	srv := api.New(api.Deps{
		Store:                st,
		Logger:               log,
		Now:                  time.Now,
		Location:             cfg.Location,
		EnablePrayerFeatures: cfg.EnablePrayerFeatures,
		SecureCookies:        cfg.SecureCookies,
		TrustProxyHeaders:    cfg.TrustProxyHeaders,
	})
	// The hub polls revisions until the signal context ends; streams
	// themselves end earlier, through the base context in serve.
	go srv.Hub().Run(ctx)
	if err := serve(ctx, cfg, srv.Handler(), log); err != nil {
		log.Error("server", "err", err)
		return 1
	}
	return 0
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
