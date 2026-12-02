package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
)

const (
	defaultPollInterval = time.Second
	defaultPingInterval = 25 * time.Second
)

// Hub wakes the event streams of a user when that user's revision may have
// moved. A signal carries no data: each stream rereads the revision and the
// client refetches the State.
type Hub struct {
	store *store.Store
	log   *slog.Logger
	// poll is how often Run rereads the subscribers' revisions, so writes
	// from another process (the worker) reach the streams.
	poll time.Duration
	// ping is how often a stream sends a keepalive comment.
	ping time.Duration

	mu   sync.Mutex
	subs map[string]map[*subscriber]struct{}
}

type subscriber struct {
	// ch holds at most one pending signal; a full channel already wakes
	// the stream, so further signals are dropped.
	ch chan struct{}
}

func newHub(st *store.Store, log *slog.Logger) *Hub {
	return &Hub{
		store: st,
		log:   log,
		poll:  defaultPollInterval,
		ping:  defaultPingInterval,
		subs:  make(map[string]map[*subscriber]struct{}),
	}
}

// Subscribe registers a stream for userID. cancel unregisters it and must be
// called once the stream ends.
func (h *Hub) Subscribe(userID string) (ch <-chan struct{}, cancel func()) {
	sub := &subscriber{ch: make(chan struct{}, 1)}
	h.mu.Lock()
	if h.subs[userID] == nil {
		h.subs[userID] = make(map[*subscriber]struct{})
	}
	h.subs[userID][sub] = struct{}{}
	h.mu.Unlock()
	return sub.ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs[userID], sub)
		if len(h.subs[userID]) == 0 {
			delete(h.subs, userID)
		}
	}
}

// Notify wakes every stream of userID without blocking.
func (h *Hub) Notify(userID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.subs[userID] {
		select {
		case sub.ch <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) userIDs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make([]string, 0, len(h.subs))
	for id := range h.subs {
		ids = append(ids, id)
	}
	return ids
}

// Run polls the subscribed users' revisions every poll interval and
// notifies those whose revision differs from the last poll (or who were not
// seen before), until ctx ends. Errors are logged and polling continues.
func (h *Hub) Run(ctx context.Context) {
	ticker := time.NewTicker(h.poll)
	defer ticker.Stop()
	last := make(map[string]int64)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		ids := h.userIDs()
		revs, err := h.store.Revisions(ctx, ids)
		if err != nil {
			if ctx.Err() == nil {
				h.log.Error("poll revisions", "err", err)
			}
			continue
		}
		next := make(map[string]int64, len(revs))
		for id, rev := range revs {
			if prev, ok := last[id]; !ok || prev != rev {
				h.Notify(id)
			}
			next[id] = rev
		}
		last = next
	}
}

// Hub returns the server's change hub; the caller runs Hub().Run.
func (s *Server) Hub() *Hub { return s.hub }

// handleEvents is GET /api/events (contract G): a server-sent event stream
// with `event: change` carrying the revision on connect and whenever it
// moves, and a `: ping` comment every ping interval. It ends with the
// request, whose context derives from the server's base context.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	signals, cancel := s.hub.Subscribe(u.ID)
	defer cancel()

	// Subscribed before the first read, so no change slips between them.
	rev, ok, err := s.revision(ctx, u.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.log.Warn("events: clear write deadline", "err", err)
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func(frame string) bool {
		if _, err := fmt.Fprint(w, frame); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	changeFrame := func(rev int64) string { return fmt.Sprintf("event: change\ndata: %d\n\n", rev) }

	if !send(changeFrame(rev)) {
		return
	}
	ping := time.NewTicker(s.hub.ping)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if !send(": ping\n\n") {
				return
			}
		case <-signals:
			next, ok, err := s.revision(ctx, u.ID)
			if err != nil {
				if ctx.Err() == nil {
					s.log.Error("events: read revision", "err", err)
				}
				return
			}
			if !ok {
				return // the user was removed
			}
			if next == rev {
				continue
			}
			rev = next
			if !send(changeFrame(rev)) {
				return
			}
		}
	}
}

// revision reads userID's revision; ok is false when the user is gone.
func (s *Server) revision(ctx context.Context, userID string) (rev int64, ok bool, err error) {
	revs, err := s.deps.Store.Revisions(ctx, []string{userID})
	if err != nil {
		return 0, false, err
	}
	rev, ok = revs[userID]
	return rev, ok, nil
}
