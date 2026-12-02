package worker

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

const minute = int64(60 * 1000)

type fixture struct {
	t   *testing.T
	st  *store.Store
	now time.Time
	log bytes.Buffer
	w   *Worker
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{t: t, st: st}
	f.w = New(Deps{
		Store:    st,
		Logger:   slog.New(slog.NewTextHandler(&f.log, nil)),
		Now:      func() time.Time { return f.now },
		Location: time.UTC,
	})
	return f
}

func (f *fixture) user(email, tz string) *store.User {
	f.t.Helper()
	u, err := f.st.CreateUser(f.t.Context(), email, "hash", 0)
	if err != nil {
		f.t.Fatal(err)
	}
	if tz != "" {
		if err := f.st.SetTimezone(f.t.Context(), u.ID, tz); err != nil {
			f.t.Fatal(err)
		}
	}
	return u
}

func (f *fixture) put(userID string, t *timer.Timer) {
	f.t.Helper()
	if err := f.st.PutTimer(f.t.Context(), userID, t); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) timer(userID string) *timer.Timer {
	f.t.Helper()
	t, err := f.st.Timer(f.t.Context(), userID)
	if err != nil {
		f.t.Fatal(err)
	}
	return t
}

func (f *fixture) sessions(userID string) []*timer.Session {
	f.t.Helper()
	s, err := f.st.SessionsBetween(f.t.Context(), userID, 0, 1<<62)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fixture) revision(userID string) int64 {
	f.t.Helper()
	revs, err := f.st.Revisions(f.t.Context(), []string{userID})
	if err != nil {
		f.t.Fatal(err)
	}
	return revs[userID]
}

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestRunOnceClosesTimerAtUsersMidnight(t *testing.T) {
	f := newFixture(t)
	jkt := zone(t, "Asia/Jakarta")
	u := f.user("jkt@example.com", "Asia/Jakarta")
	start := time.Date(2026, 12, 1, 23, 50, 0, 0, jkt)
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, jkt)
	f.put(u.ID, &timer.Timer{ProjectID: "p", StartedAt: start.UnixMilli(), ResumedAt: start.UnixMilli()})
	before := f.revision(u.ID)

	f.now = time.Date(2026, 12, 1, 23, 59, 0, 0, jkt)
	f.w.RunOnce(t.Context())
	if f.timer(u.ID) == nil || len(f.sessions(u.ID)) != 0 || f.revision(u.ID) != before {
		t.Fatalf("at 23:59: timer %v sessions %v revision %d", f.timer(u.ID), f.sessions(u.ID), f.revision(u.ID))
	}

	f.now = time.Date(2026, 12, 2, 0, 1, 0, 0, jkt)
	f.w.RunOnce(t.Context())
	if got := f.timer(u.ID); got != nil {
		t.Fatalf("timer after midnight = %+v", got)
	}
	ss := f.sessions(u.ID)
	if len(ss) != 1 || ss[0].Start != start.UnixMilli() || ss[0].End != midnight.UnixMilli() || ss[0].TotalMs != 10*minute {
		t.Fatalf("sessions = %+v", ss)
	}
	if got := f.revision(u.ID); got != before+1 {
		t.Fatalf("revision = %d, want %d", got, before+1)
	}
}

func TestRunOnceLeavesUserWhoseMidnightHasNotCome(t *testing.T) {
	f := newFixture(t)
	ny := zone(t, "America/New_York")
	u := f.user("ny@example.com", "America/New_York")
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, ny).UnixMilli()
	f.put(u.ID, &timer.Timer{ProjectID: "p", StartedAt: start, ResumedAt: start})
	before := f.revision(u.ID)

	// 00:01 in Jakarta is 12:01 the day before in New York.
	f.now = time.Date(2026, 12, 2, 0, 1, 0, 0, zone(t, "Asia/Jakarta"))
	f.w.RunOnce(t.Context())
	if f.timer(u.ID) == nil || len(f.sessions(u.ID)) != 0 || f.revision(u.ID) != before {
		t.Fatalf("timer %v sessions %v revision %d", f.timer(u.ID), f.sessions(u.ID), f.revision(u.ID))
	}
}

func TestRunOnceClosesPausedTimerWithCountedTimeOnly(t *testing.T) {
	f := newFixture(t)
	u := f.user("p@example.com", "")
	start := time.Date(2026, 12, 1, 22, 0, 0, 0, time.UTC).UnixMilli()
	f.put(u.ID, &timer.Timer{ProjectID: "p", StartedAt: start, ResumedAt: start + 20*minute, Acc: 15 * minute, Paused: true})

	f.now = time.Date(2026, 12, 2, 0, 1, 0, 0, time.UTC)
	f.w.RunOnce(t.Context())
	ss := f.sessions(u.ID)
	if f.timer(u.ID) != nil || len(ss) != 1 || ss[0].TotalMs != 15*minute {
		t.Fatalf("timer %v sessions %+v", f.timer(u.ID), ss)
	}
}

func TestRunOnceDeletesSubSecondTimerWithoutSession(t *testing.T) {
	f := newFixture(t)
	u := f.user("s@example.com", "")
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).UnixMilli()
	f.put(u.ID, &timer.Timer{ProjectID: "p", StartedAt: midnight - 500, ResumedAt: midnight - 500})
	before := f.revision(u.ID)

	f.now = time.Date(2026, 12, 2, 0, 1, 0, 0, time.UTC)
	f.w.RunOnce(t.Context())
	if f.timer(u.ID) != nil || len(f.sessions(u.ID)) != 0 || f.revision(u.ID) != before+1 {
		t.Fatalf("timer %v sessions %v revision %d", f.timer(u.ID), f.sessions(u.ID), f.revision(u.ID))
	}
}

// failingStore fails the rollover of one user.
type failingStore struct {
	Store
	bad string
}

func (s failingStore) Rollover(ctx context.Context, userID string, now int64, loc *time.Location) (bool, error) {
	if userID == s.bad {
		return false, errors.New("boom")
	}
	return s.Store.Rollover(ctx, userID, now, loc)
}

func TestRunOnceGoesOnAfterAStoreError(t *testing.T) {
	f := newFixture(t)
	start := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC).UnixMilli()
	var users []*store.User
	for _, email := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		u := f.user(email, "")
		f.put(u.ID, &timer.Timer{ProjectID: "p", StartedAt: start, ResumedAt: start})
		users = append(users, u)
	}
	ids, err := f.st.TimerUsers(t.Context())
	if err != nil || len(ids) != 3 {
		t.Fatalf("TimerUsers = %v, %v", ids, err)
	}
	bad := ids[0] // the first one in the pass
	f.w.deps.Store = failingStore{Store: f.st, bad: bad}

	f.now = time.Date(2026, 12, 2, 0, 1, 0, 0, time.UTC)
	f.w.RunOnce(t.Context())
	for _, u := range users {
		if running := f.timer(u.ID) != nil; running != (u.ID == bad) {
			t.Errorf("user %s: running = %v", u.Email, running)
		}
	}
	if !strings.Contains(f.log.String(), "boom") {
		t.Errorf("log %q does not report the error", f.log.String())
	}
}

func TestRunOncePurgesExpiredLoginsHourly(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	u := f.user("l@example.com", "")
	base := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	at := func(d time.Duration) int64 { return base.Add(d).UnixMilli() }
	login := func(hash string, expires int64) {
		if err := f.st.CreateLogin(ctx, u.ID, []byte(hash), 0, expires); err != nil {
			t.Fatal(err)
		}
	}
	// LoginUser at 0 sees every login still stored, purged or not by expiry.
	live := func(hash string) bool {
		_, err := f.st.LoginUser(ctx, []byte(hash), 0)
		return err == nil
	}
	login("expired", at(-time.Minute))
	login("live", at(2*time.Hour))
	login("soon", at(10*time.Minute))

	f.now = base
	f.w.RunOnce(ctx)
	if live("expired") || !live("live") || !live("soon") {
		t.Fatal("first pass: want only the expired login purged")
	}

	// Half an hour on, "soon" has expired but the hourly purge is not due.
	f.now = base.Add(30 * time.Minute)
	f.w.RunOnce(ctx)
	if !live("soon") {
		t.Fatal("purged before the hour")
	}

	f.now = base.Add(time.Hour)
	f.w.RunOnce(ctx)
	if live("soon") || !live("live") {
		t.Fatal("hourly pass: want soon purged and live kept")
	}
}
