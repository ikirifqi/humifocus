package api

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
)

// liveServer serves s over a real listener with a cancellable base context,
// like internal/cli serve, and runs the hub until the test ends.
type liveServer struct {
	url        string
	httpServer *http.Server
	cancelBase context.CancelFunc
	done       chan error
}

func startLive(t *testing.T, s *Server) *liveServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	baseCtx, cancelBase := context.WithCancel(context.Background())
	hs := &http.Server{Handler: s.Handler(), BaseContext: func(net.Listener) context.Context { return baseCtx }}
	l := &liveServer{url: "http://" + ln.Addr().String(), httpServer: hs, cancelBase: cancelBase, done: make(chan error, 1)}
	go func() { l.done <- hs.Serve(ln) }()
	runCtx, stopRun := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() { s.Hub().Run(runCtx); close(runDone) }()
	t.Cleanup(func() {
		cancelBase()
		_ = hs.Close()
		stopRun()
		<-runDone
	})
	return l
}

type stream struct {
	resp   *http.Response
	frames chan string
}

// openStream connects to /api/events and delivers each frame (the text up to
// a blank line) on frames.
func openStream(t *testing.T, l *liveServer, cookie func(*http.Request)) *stream {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, l.url+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != nil {
		cookie(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	st := &stream{resp: resp, frames: make(chan string, 16)}
	go func() {
		defer close(st.frames)
		sc := bufio.NewScanner(resp.Body)
		var frame []string
		for sc.Scan() {
			if sc.Text() == "" {
				st.frames <- strings.Join(frame, "\n")
				frame = nil
				continue
			}
			frame = append(frame, sc.Text())
		}
	}()
	return st
}

func (st *stream) next(t *testing.T) string {
	t.Helper()
	select {
	case f, ok := <-st.frames:
		if !ok {
			t.Fatal("stream closed")
		}
		return f
	case <-time.After(5 * time.Second):
		t.Fatal("no frame within 5s")
	}
	return ""
}

func (st *stream) none(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case f := <-st.frames:
		t.Fatalf("unexpected frame %q", f)
	case <-time.After(d):
	}
}

func revisionOf(t *testing.T, st *store.Store, id string) int64 {
	t.Helper()
	revs, err := st.Revisions(context.Background(), []string{id})
	if err != nil {
		t.Fatal(err)
	}
	return revs[id]
}

func changeFrame(rev int64) string {
	return "event: change\ndata: " + strconv.FormatInt(rev, 10)
}

// eventsServer has a long ping and poll by default so they stay out of the
// way; tests that want them shorten the hub's fields.
func eventsServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	s, st, _ := newTestServer(t, nil)
	s.hub.ping = time.Hour
	s.hub.poll = time.Hour
	return s, st
}

func TestEventsHeadersFirstFrameAndProjectCreate(t *testing.T) {
	s, st := eventsServer(t)
	u, cookie := signedIn(t, s, st)
	l := startLive(t, s)
	es := openStream(t, l, cookie)
	if es.resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", es.resp.StatusCode)
	}
	for k, want := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-cache", "X-Accel-Buffering": "no"} {
		if got := es.resp.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	rev := revisionOf(t, st, u.ID)
	if got := es.next(t); got != changeFrame(rev) {
		t.Fatalf("first frame = %q, want %q", got, changeFrame(rev))
	}
	do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"One","color":"#112233"}`, cookie)
	if got := es.next(t); got != changeFrame(rev+1) {
		t.Fatalf("second frame = %q, want %q", got, changeFrame(rev+1))
	}
}

func TestEventsIgnoreOtherUsersWrites(t *testing.T) {
	s, st := eventsServer(t)
	_, cookie := signedIn(t, s, st)
	hash, err := auth.HashPassword("other password!")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(context.Background(), "other@example.com", hash, 0); err != nil {
		t.Fatal(err)
	}
	other := withCookie(sessionCookie(t, login(t, s.Handler(), "other@example.com", "other password!")))
	l := startLive(t, s)
	es := openStream(t, l, cookie)
	es.next(t)
	do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", `{"name":"One","color":"#112233"}`, other)
	es.none(t, 200*time.Millisecond)
}

func TestEventsPickUpRevisionRaisedOutsideTheAPI(t *testing.T) {
	s, st := eventsServer(t)
	s.hub.poll = 20 * time.Millisecond
	u, cookie := signedIn(t, s, st)
	l := startLive(t, s)
	es := openStream(t, l, cookie)
	rev := revisionOf(t, st, u.ID)
	es.next(t)
	// What a separate worker process does: a write that never calls Notify.
	if err := st.Mutate(context.Background(), u.ID, func(*store.Store) (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	if got := es.next(t); got != changeFrame(rev+1) {
		t.Fatalf("frame = %q, want %q", got, changeFrame(rev+1))
	}
}

func TestEventsPing(t *testing.T) {
	s, st := eventsServer(t)
	s.hub.ping = 20 * time.Millisecond
	_, cookie := signedIn(t, s, st)
	l := startLive(t, s)
	es := openStream(t, l, cookie)
	es.next(t)
	if got := es.next(t); got != ": ping" {
		t.Fatalf("frame = %q, want ping", got)
	}
}

func TestEventsEndWhenBaseContextIsCancelled(t *testing.T) {
	s, st := eventsServer(t)
	_, cookie := signedIn(t, s, st)
	l := startLive(t, s)
	es := openStream(t, l, cookie)
	es.next(t)
	l.cancelBase()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.httpServer.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown = %v", err)
	}
	if err := <-l.done; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("Serve = %v", err)
	}
	for range es.frames {
	}
}

func TestEventsNeedCookie(t *testing.T) {
	s, _ := eventsServer(t)
	wantJSONError(t, do(t, s.Handler(), http.MethodGet, "/api/events", "", ""), http.StatusUnauthorized, "unauthorized")
}

func TestHubKeepsOnePendingSignal(t *testing.T) {
	s, _ := eventsServer(t)
	ch, cancel := s.hub.Subscribe("u")
	defer cancel()
	for range 5 {
		s.hub.Notify("u")
	}
	if len(ch) != 1 || cap(ch) != 1 {
		t.Fatalf("len %d cap %d, want 1 and 1", len(ch), cap(ch))
	}
}
