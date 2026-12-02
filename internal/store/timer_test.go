package store

import (
	"errors"
	"reflect"
	"testing"

	"github.com/ikirifqi/humifocus/internal/timer"
)

func revision(t *testing.T, s *Store, userID string) int64 {
	t.Helper()
	revs, err := s.Revisions(t.Context(), []string{userID})
	if err != nil {
		t.Fatal(err)
	}
	return revs[userID]
}

func TestTimerRoundTrip(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	if got, err := s.Timer(ctx, u.ID); got != nil || err != nil {
		t.Fatalf("Timer with none running = %+v, %v; want nil, nil", got, err)
	}
	want := timer.Timer{ProjectID: "p", StartedAt: 10, ResumedAt: 20, Acc: 5, Paused: true,
		Notes: []timer.Note{{At: 15, Text: "n"}}}
	if err := s.PutTimer(ctx, u.ID, &timer.Timer{ProjectID: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutTimer(ctx, u.ID, &want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Timer(ctx, u.ID)
	if err != nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("Timer = %+v, %v; want %+v", got, err, want)
	}
	if err := s.DeleteTimer(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Timer(ctx, u.ID); got != nil {
		t.Fatalf("Timer after delete = %+v", got)
	}
}

func TestMutateRaisesRevisionByExactlyOneOnChange(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u, other := mustUser(t, s, "a@example.com"), mustUser(t, s, "b@example.com")

	err := s.Mutate(ctx, u.ID, func(tx *Store) (bool, error) {
		if _, err := tx.CreateProject(ctx, u.ID, "one", "#000000", 1); err != nil {
			return false, err
		}
		_, err := tx.CreateProject(ctx, u.ID, "two", "#000000", 2)
		return true, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := revision(t, s, u.ID); got != 1 {
		t.Fatalf("revision after change = %d, want 1", got)
	}
	if got := revision(t, s, other.ID); got != 0 {
		t.Fatalf("other user's revision = %d, want 0", got)
	}

	if err := s.Mutate(ctx, u.ID, func(*Store) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	if got := revision(t, s, u.ID); got != 1 {
		t.Fatalf("revision after no change = %d, want 1", got)
	}
}

func TestMutateErrorRollsBack(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	boom := errors.New("boom")
	err := s.Mutate(ctx, u.ID, func(tx *Store) (bool, error) {
		if _, err := tx.CreateProject(ctx, u.ID, "lost", "#000000", 1); err != nil {
			return false, err
		}
		return true, boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Mutate err = %v, want boom", err)
	}
	if got, _ := s.ListProjects(ctx, u.ID); len(got) != 0 {
		t.Fatalf("projects after rollback = %+v", got)
	}
	if got := revision(t, s, u.ID); got != 0 {
		t.Fatalf("revision after rollback = %d, want 0", got)
	}
}

func TestRevisionsSkipsMissingUsers(t *testing.T) {
	s, _ := openTemp(t)
	a, b := mustUser(t, s, "a@example.com"), mustUser(t, s, "b@example.com")
	err := s.Mutate(t.Context(), b.ID, func(*Store) (bool, error) { return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Revisions(t.Context(), []string{a.ID, b.ID, "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int64{a.ID: 0, b.ID: 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Revisions = %v, want %v", got, want)
	}
}

func TestDeleteUserCascadesOnlyThatUser(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	gone, kept := mustUser(t, s, "gone@example.com"), mustUser(t, s, "kept@example.com")
	for _, u := range []*User{gone, kept} {
		p := mustProject(t, s, u.ID, "p", 1)
		mustSession(t, s, u.ID, timer.Session{Start: 1, End: 2, TotalMs: 1, ProjectID: p.ID})
		if err := s.PutTimer(ctx, u.ID, &timer.Timer{ProjectID: p.ID, StartedAt: 5, ResumedAt: 5}); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateLogin(ctx, u.ID, []byte(u.ID), 0, 100); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteUser(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}

	count := func(table, userID string) int {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE user_id = ?", userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, table := range []string{"logins", "projects", "sessions", "timers"} {
		if n := count(table, gone.ID); n != 0 {
			t.Fatalf("%s rows of deleted user = %d, want 0", table, n)
		}
		if n := count(table, kept.ID); n != 1 {
			t.Fatalf("%s rows of other user = %d, want 1", table, n)
		}
	}
	if _, err := s.UserByID(ctx, gone.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted user lookup err = %v, want ErrNotFound", err)
	}
	if err := s.DeleteUser(ctx, gone.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeleteUser err = %v, want ErrNotFound", err)
	}
}

func TestTimerUsersListsOnlyUsersWithATimer(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	a, _ := mustUser(t, s, "a@example.com"), mustUser(t, s, "b@example.com")
	if ids, err := s.TimerUsers(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("TimerUsers with none = %v, %v", ids, err)
	}
	for range 2 {
		if err := s.PutTimer(ctx, a.ID, &timer.Timer{ProjectID: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	if ids, err := s.TimerUsers(ctx); err != nil || !reflect.DeepEqual(ids, []string{a.ID}) {
		t.Fatalf("TimerUsers = %v, %v; want [%s]", ids, err, a.ID)
	}
}
