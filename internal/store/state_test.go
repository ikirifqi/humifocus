package store

import (
	"errors"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/timer"
)

func TestStateOfNewUser(t *testing.T) {
	s, _ := openTemp(t)
	u := mustUser(t, s, "a@example.com")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixMilli()
	st, err := s.State(t.Context(), u.ID, now, time.UTC, StateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Timer != nil || len(st.Projects) != 0 || len(st.Sessions) != 0 || st.Projects == nil || st.Sessions == nil {
		t.Fatalf("state = %+v", st)
	}
	if st.Now != now || st.User.Timezone != "UTC" || st.Features.Prayer || st.City != nil || st.Revision != 0 {
		t.Fatalf("state = %+v", st)
	}
}

func TestStateRollsOverAtUserMidnight(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	jkt, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetTimezone(ctx, u.ID, "Asia/Jakarta"); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 23, 50, 0, 0, jkt).UnixMilli()
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, jkt).UnixMilli()
	if err := s.PutTimer(ctx, u.ID, &timer.Timer{ProjectID: "p", StartedAt: start, ResumedAt: start}); err != nil {
		t.Fatal(err)
	}
	before := revision(t, s, u.ID)
	// The server zone is UTC, where 00:05 Jakarta is still the same day:
	// only the user's zone makes this a rollover.
	st, err := s.State(ctx, u.ID, midnight+5*60*1000, time.UTC, StateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Timer != nil || len(st.Sessions) != 1 || st.Sessions[0].End != midnight || st.Sessions[0].TotalMs != 10*60*1000 {
		t.Fatalf("state = %+v sessions %+v", st, st.Sessions)
	}
	if st.Revision != before+1 || revision(t, s, u.ID) != before+1 {
		t.Fatalf("revision = %d (stored %d), want %d", st.Revision, revision(t, s, u.ID), before+1)
	}
	// A plain re-read writes nothing.
	if st, err = s.State(ctx, u.ID, midnight+6*60*1000, time.UTC, StateOptions{}); err != nil || st.Revision != before+1 {
		t.Fatalf("re-read revision = %v, %v", st, err)
	}
}

func TestStateHistoryWindow(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	p, err := s.CreateProject(ctx, u.ID, "p", "#000000", 0)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	day := func(back int) int64 { return time.Date(2026, 12, 1-back, 9, 0, 0, 0, time.UTC).UnixMilli() }
	for _, back := range []int{92, 91} {
		if err := s.UpsertSession(ctx, u.ID, &timer.Session{Start: day(back), End: day(back) + 1000, TotalMs: 1000, ProjectID: p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.State(ctx, u.ID, now.UnixMilli(), time.UTC, StateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Sessions) != 1 || st.Sessions[0].Start != day(91) || st.Projects[0].LoggedMs != 2000 {
		t.Fatalf("sessions = %+v projects = %+v", st.Sessions, st.Projects)
	}
}

func TestWriteErrorRollsBack(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	boom := errors.New("boom")
	_, err := s.Write(ctx, u.ID, 0, time.UTC, StateOptions{}, func(tx *Store, _ *time.Location) (bool, error) {
		if _, err := tx.CreateProject(ctx, u.ID, "p", "#000000", 0); err != nil {
			return false, err
		}
		return true, boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if ps, _ := s.ListProjects(ctx, u.ID); len(ps) != 0 || revision(t, s, u.ID) != 0 {
		t.Fatalf("projects = %v, revision %d", ps, revision(t, s, u.ID))
	}
}

func TestZoneNameOfLocal(t *testing.T) {
	t.Setenv("TZ", "Asia/Jakarta")
	if got := zoneName(time.Local); got != "Asia/Jakarta" {
		t.Fatalf("zoneName(Local) with TZ = %q", got)
	}
	t.Setenv("TZ", "")
	if got := zoneName(time.Local); got != "UTC" {
		t.Fatalf("zoneName(Local) with empty TZ = %q", got)
	}
	if got := zoneName(time.UTC); got != "UTC" {
		t.Fatalf("zoneName(UTC) = %q", got)
	}
}
