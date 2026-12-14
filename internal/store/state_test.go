package store

import (
	"errors"
	"fmt"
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
	if st.Now != now || st.User.Timezone != "UTC" || st.Features != nil || st.City != nil || st.Revision != 0 {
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
	if got := ZoneName(time.Local); got != "Asia/Jakarta" {
		t.Fatalf("ZoneName(Local) with TZ = %q", got)
	}
	t.Setenv("TZ", "")
	if got := ZoneName(time.Local); got != "UTC" {
		t.Fatalf("ZoneName(Local) with empty TZ = %q", got)
	}
	if got := ZoneName(time.UTC); got != "UTC" {
		t.Fatalf("ZoneName(UTC) = %q", got)
	}
}

// Notes stored before their elapsed time was recorded get it from their
// timestamp, so existing history shows durations with no data work.
func TestLegacyNotesGetDurations(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	const start = int64(1_780_000_000_000)
	if _, err := s.q.ExecContext(ctx,
		`INSERT INTO sessions (user_id, start, "end", total_ms, project_id, notes) VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, start, start+3_600_000, 3_600_000, "p",
		fmt.Sprintf(`[{"at":%d,"text":"a"},{"at":%d,"text":"b"}]`, start+5000, start+1_800_000)); err != nil {
		t.Fatal(err)
	}
	got, err := s.SessionsBetween(ctx, u.ID, start, start+1)
	if err != nil {
		t.Fatal(err)
	}
	notes := got[0].Notes
	if notes[0].DurationMs != 1_800_000 || notes[1].DurationMs != 1_800_000 {
		t.Fatalf("notes = %+v, want 30m from the session start, then 30m", notes)
	}
}

// The running timer's last note grows with the timer and stops while paused.
func TestStateTimerNoteDurationsFollowTheCountedTime(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	const start = int64(1_780_000_000_000)
	running := &timer.Timer{ProjectID: "p", StartedAt: start, ResumedAt: start}
	running, _ = timer.AddNote(running, "first", start)
	running, _ = timer.AddNote(running, "second", start+5000)
	running, _ = timer.Pause(running, true, start+65000)
	if err := s.PutTimer(ctx, u.ID, running); err != nil {
		t.Fatal(err)
	}
	for _, now := range []int64{start + 65000, start + 600000} {
		st, err := s.State(ctx, u.ID, now, time.UTC, StateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if d := st.Timer.Notes; d[0].DurationMs != 5000 || d[1].DurationMs != 60000 {
			t.Fatalf("at %d notes = %+v, want 5s and 60s", now-start, d)
		}
	}
}
