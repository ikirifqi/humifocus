package api

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"sync"

	"github.com/ikirifqi/humifocus/internal/release"
	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/version"
)

// Updater checks the registry for a newer binary and installs it.
// *release.Updater implements it.
type Updater interface {
	Enabled() bool
	Check(ctx context.Context) (release.Check, error)
	Update(ctx context.Context) (string, error)
}

// releaseCheck is the last check since the process started.
type releaseCheck struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	CheckedAt       int64  `json:"checked_at"`
}

// releaseState guards the last check and the one update allowed at a time.
type releaseState struct {
	update   sync.Mutex // held for the whole update
	mu       sync.Mutex // guards the fields below
	updating bool
	last     *releaseCheck
}

func (s *Server) updatesEnabled() bool {
	return s.deps.Updater != nil && s.deps.Updater.Enabled()
}

// handleRelease answers the running version, the platform, whether updating
// is enabled and in progress, and the last check, or null.
func (s *Server) handleRelease(w http.ResponseWriter, _ *http.Request, _ *store.User) {
	s.release.mu.Lock()
	updating, last := s.release.updating, s.release.last
	s.release.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    version.Version,
		"os":         runtime.GOOS,
		"arch":       runtime.GOARCH,
		"enabled":    s.updatesEnabled(),
		"updating":   updating,
		"last_check": last,
	})
}

// handleReleaseCheck asks the registry for its latest version and answers
// the check: 409 updates_disabled without a read key, 502
// release_unavailable when the registry fails or refuses.
func (s *Server) handleReleaseCheck(w http.ResponseWriter, r *http.Request, _ *store.User) {
	if !s.updatesEnabled() {
		writeError(w, http.StatusConflict, "updates_disabled")
		return
	}
	check, err := s.deps.Updater.Check(r.Context())
	if err != nil {
		s.log.Warn("release check", "err", err)
		writeError(w, http.StatusBadGateway, "release_unavailable")
		return
	}
	last := &releaseCheck{
		CurrentVersion:  check.Current,
		LatestVersion:   check.Latest,
		UpdateAvailable: check.Available,
		CheckedAt:       s.now().UnixMilli(),
	}
	s.release.mu.Lock()
	s.release.last = last
	s.release.mu.Unlock()
	writeJSON(w, http.StatusOK, last)
}

// handleReleaseUpdate installs the latest version over the running binary,
// answers {version, restarting:true} once it is in place, and only then asks
// the process to restart on it. One update runs at a time.
func (s *Server) handleReleaseUpdate(w http.ResponseWriter, r *http.Request, _ *store.User) {
	if !s.updatesEnabled() {
		writeError(w, http.StatusConflict, "updates_disabled")
		return
	}
	if !s.release.update.TryLock() {
		writeError(w, http.StatusConflict, "update_in_progress")
		return
	}
	defer s.release.update.Unlock()
	s.setUpdating(true)
	defer s.setUpdating(false)

	installed, err := s.deps.Updater.Update(r.Context())
	switch {
	case errors.Is(err, release.ErrUpToDate):
		writeError(w, http.StatusConflict, "up_to_date")
		return
	case err != nil:
		s.log.Error("release update", "err", err)
		writeError(w, http.StatusBadGateway, "update_failed")
		return
	}
	s.log.Info("release installed", "from", version.Version, "to", installed)
	writeJSON(w, http.StatusOK, map[string]any{"version": installed, "restarting": true})
	_ = http.NewResponseController(w).Flush()
	if s.deps.Restart != nil {
		s.deps.Restart()
	}
}

func (s *Server) setUpdating(updating bool) {
	s.release.mu.Lock()
	s.release.updating = updating
	s.release.mu.Unlock()
}
