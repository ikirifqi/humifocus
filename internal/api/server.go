// Package api is the humifocus HTTP layer: the JSON API under /api/, its
// middleware, and the fallback to the embedded frontend for everything else.
package api

import (
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/web"
)

// maxBodyBytes caps every request body (contract G).
const maxBodyBytes = 64 << 10

// Deps is everything the server needs from the outside world.
type Deps struct {
	Store  *store.Store
	Logger *slog.Logger
	// Now is the server clock; nil means time.Now.
	Now func() time.Time
	// Location is the server's default timezone for users without one.
	Location             *time.Location
	EnablePrayerFeatures bool
	SecureCookies        bool
	TrustProxyHeaders    bool
	// Updater checks for and installs new releases; nil disables updating.
	Updater Updater
	// Restart asks the process to restart on the installed binary. It is
	// called after an update's answer is flushed and must not block.
	Restart func()
}

// Server serves the API and the frontend.
type Server struct {
	deps     Deps
	now      func() time.Time
	log      *slog.Logger
	throttle *auth.Throttle
	hub      *Hub
	release  releaseState
	mux      *http.ServeMux
	handler  http.Handler
}

// New builds a Server from deps and registers every route.
func New(deps Deps) *Server {
	s := &Server{deps: deps, now: deps.Now, log: deps.Logger, mux: http.NewServeMux()}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.throttle = auth.NewThrottle(s.now)
	s.hub = newHub(deps.Store, s.log)
	s.routes()
	s.handler = s.wrap(s.mux)
	return s
}

// Handler returns the server's root handler with all middleware applied.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) routes() {
	fsys, err := web.FS()
	if err != nil {
		panic("api: embedded frontend: " + err.Error()) // fs.Sub of a constant valid path cannot fail
	}
	s.mux.HandleFunc("POST /api/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/logout", s.handleLogout)
	s.mux.Handle("GET /api/state", s.requireUser(s.handleState))
	s.mux.Handle("GET /api/events", s.requireUser(s.handleEvents))
	s.mux.Handle("POST /api/timer/start", s.requireUser(s.handleTimerStart))
	s.mux.Handle("POST /api/timer/pause", s.requireUser(s.handleTimerPause))
	s.mux.Handle("POST /api/timer/notes/add", s.requireUser(s.handleNoteAdd))
	s.mux.Handle("POST /api/timer/notes/edit", s.requireUser(s.handleNoteEdit))
	s.mux.Handle("POST /api/timer/notes/remove", s.requireUser(s.handleNoteRemove))
	s.mux.Handle("POST /api/projects", s.requireUser(s.handleCreateProject))
	s.mux.Handle("PUT /api/projects/{id}", s.requireUser(s.handleUpdateProject))
	s.mux.Handle("DELETE /api/projects/{id}", s.requireUser(s.handleDeleteProject))
	s.mux.Handle("POST /api/plan/checklists", s.requireUser(s.handleCreateChecklist))
	s.mux.Handle("PUT /api/plan/checklists/{id}", s.requireUser(s.handleRenameChecklist))
	s.mux.Handle("DELETE /api/plan/checklists/{id}", s.requireUser(s.handleDeleteChecklist))
	s.mux.Handle("POST /api/plan/checklists/{id}/items", s.requireUser(s.handleAddItem))
	s.mux.Handle("PUT /api/plan/items/{id}", s.requireUser(s.handleEditItem))
	s.mux.Handle("DELETE /api/plan/items/{id}", s.requireUser(s.handleDeleteItem))
	s.mux.Handle("POST /api/plan/items/{id}/tick", s.requireUser(s.handleTickItem))
	s.mux.Handle("PUT /api/timezone", s.requireUser(s.handleTimezone))
	s.mux.Handle("GET /api/sessions", s.requireUser(s.handleSessions))
	s.mux.Handle("GET /api/release", s.requireUser(s.handleRelease))
	s.mux.Handle("POST /api/release/check", s.requireUser(s.handleReleaseCheck))
	s.mux.Handle("POST /api/release/update", s.requireUser(s.handleReleaseUpdate))
	s.mux.Handle("GET /api/keys", s.requireUser(s.handleListKeys))
	s.mux.Handle("POST /api/keys", s.requireUser(s.handleCreateKey))
	s.mux.Handle("DELETE /api/keys/{id}", s.requireUser(s.handleDeleteKey))
	if s.deps.EnablePrayerFeatures {
		// Without the flag the pattern is absent and /api/ answers 404.
		s.mux.Handle("PUT /api/city", s.requireUser(s.handleCity))
	}
	// The MCP endpoint takes an access key, never the login cookie, and only reads.
	s.mux.Handle("POST /mcp", s.requireKey(s.handleMCP))
	s.mux.HandleFunc("GET /mcp", handleMCPGet)
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	s.mux.Handle("/", web.Handler(fsys))
}

// wrap applies the middleware chain, outermost first: request logging, panic
// recovery, cross-origin protection, then the body rules.
func (s *Server) wrap(h http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "forbidden")
	}))
	return s.logRequests(s.recoverPanics(cop.Handler(limitBody(h))))
}

// recorder captures the status for logging and recovery. Unwrap lets
// http.ResponseController reach the underlying writer (flush, deadlines).
type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests logs method, path, status and duration of every request. It
// never logs bodies, query strings, headers or cookies.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", status, "duration", time.Since(start))
	})
}

// recoverPanics turns a handler panic into a 500 JSON error when nothing has
// been written yet. http.ErrAbortHandler keeps its meaning.
func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v)
			}
			s.log.Error("handler panic", "method", r.Method, "path", r.URL.Path, "panic", v, "stack", string(debug.Stack()))
			if rec, ok := w.(*recorder); ok && rec.status != 0 {
				return
			}
			writeError(w, http.StatusInternalServerError, "internal_error")
		}()
		next.ServeHTTP(w, r)
	})
}

// limitBody caps the body at 64 KiB and requires Content-Type
// application/json on any request that carries a body.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}
