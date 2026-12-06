package store

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ikirifqi/humifocus/internal/timer"
)

func mustProject(t *testing.T, s *Store, userID, name string, now int64) *Project {
	t.Helper()
	p, err := s.CreateProject(t.Context(), userID, name, "#4f7fd9", now)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	return p
}

func mustSession(t *testing.T, s *Store, userID string, sess timer.Session) {
	t.Helper()
	if err := s.UpsertSession(t.Context(), userID, &sess); err != nil {
		t.Fatalf("UpsertSession: %v", err)
	}
}

func TestUpsertSessionReplacesSameStart(t *testing.T) {
	s, _ := openTemp(t)
	u := mustUser(t, s, "a@example.com")
	mustSession(t, s, u.ID, timer.Session{Start: 1000, End: 2000, TotalMs: 1000, ProjectID: "p1"})
	want := timer.Session{Start: 1000, End: 5000, TotalMs: 3500, ProjectID: "p2",
		Notes: []timer.Note{{At: 1500, Text: "hello"}}}
	mustSession(t, s, u.ID, want)

	got, err := s.SessionsBetween(t.Context(), u.ID, 0, 10000)
	if err != nil {
		t.Fatal(err)
	}
	want.Notes[0].DurationMs = 3500 // derived on read from the stored elapsed time
	if len(got) != 1 || !reflect.DeepEqual(*got[0], want) {
		t.Fatalf("sessions = %+v, want only %+v", got, want)
	}
}

func TestSessionsBetweenIncludesFromExcludesTo(t *testing.T) {
	s, _ := openTemp(t)
	u := mustUser(t, s, "a@example.com")
	for _, start := range []int64{999, 1000, 1500, 2000} {
		mustSession(t, s, u.ID, timer.Session{Start: start, End: start + 1, TotalMs: 1, ProjectID: "p"})
	}
	got, err := s.SessionsBetween(t.Context(), u.ID, 1000, 2000)
	if err != nil {
		t.Fatal(err)
	}
	var starts []int64
	for _, sess := range got {
		starts = append(starts, sess.Start)
		if sess.Notes == nil {
			t.Fatalf("session %d notes are nil, want []", sess.Start)
		}
	}
	if !reflect.DeepEqual(starts, []int64{1000, 1500}) {
		t.Fatalf("starts = %v, want [1000 1500]", starts)
	}
}

func TestListProjectsLoggedMsAndOrder(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u, other := mustUser(t, s, "a@example.com"), mustUser(t, s, "b@example.com")
	late := mustProject(t, s, u.ID, "late", 2000)
	early := mustProject(t, s, u.ID, "early", 1000)
	mustSession(t, s, u.ID, timer.Session{Start: 1, End: 2, TotalMs: 1500, ProjectID: early.ID})
	mustSession(t, s, u.ID, timer.Session{Start: 3, End: 4, TotalMs: 2500, ProjectID: early.ID})
	mustSession(t, s, u.ID, timer.Session{Start: 5, End: 6, TotalMs: 700, ProjectID: late.ID})
	// Another user's session naming the same project id must not count.
	mustSession(t, s, other.ID, timer.Session{Start: 7, End: 8, TotalMs: 9999, ProjectID: early.ID})

	got, err := s.ListProjects(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != early.ID || got[1].ID != late.ID {
		t.Fatalf("projects = %+v, want early then late", got)
	}
	if got[0].LoggedMs != 4000 || got[1].LoggedMs != 700 {
		t.Fatalf("loggedMs = %d, %d; want 4000, 700", got[0].LoggedMs, got[1].LoggedMs)
	}
}

func TestUpdateProjectOfAnotherUserIsNotFound(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	a, b := mustUser(t, s, "a@example.com"), mustUser(t, s, "b@example.com")
	p := mustProject(t, s, a.ID, "mine", 1)
	if err := s.UpdateProject(ctx, b.ID, p.ID, "x", "#000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateProject by other user err = %v, want ErrNotFound", err)
	}
	if err := s.UpdateProject(ctx, a.ID, p.ID, "renamed", "#000000"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.ListProjects(ctx, a.ID)
	if got[0].Name != "renamed" || got[0].Color != "#000000" {
		t.Fatalf("project = %+v", got[0])
	}
}

func TestDeleteProjectKeepsSessions(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	p := mustProject(t, s, u.ID, "gone", 1)
	mustSession(t, s, u.ID, timer.Session{Start: 10, End: 20, TotalMs: 10, ProjectID: p.ID})
	if err := s.DeleteProject(ctx, u.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.ListProjects(ctx, u.ID); len(got) != 0 {
		t.Fatalf("projects = %+v, want none", got)
	}
	got, err := s.SessionsBetween(ctx, u.ID, 0, 100)
	if err != nil || len(got) != 1 || got[0].ProjectID != p.ID {
		t.Fatalf("sessions after delete = %+v, %v; want the one session on %s", got, err, p.ID)
	}
}
