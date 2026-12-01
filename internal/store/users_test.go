package store

import (
	"errors"
	"regexp"
	"testing"
)

func mustUser(t *testing.T, s *Store, email string) *User {
	t.Helper()
	u, err := s.CreateUser(t.Context(), email, "hash", 1000)
	if err != nil {
		t.Fatalf("CreateUser(%q): %v", email, err)
	}
	return u
}

func TestIDShape(t *testing.T) {
	shape := regexp.MustCompile(`^[A-Za-z0-9]{20}$`)
	seen := map[string]bool{}
	for range 1000 {
		id := newID()
		if !shape.MatchString(id) {
			t.Fatalf("id %q is not 20 characters of A-Za-z0-9", id)
		}
		if seen[id] {
			t.Fatalf("id %q repeated", id)
		}
		seen[id] = true
	}
}

func TestEmailsUniqueIgnoringCaseAndSpaces(t *testing.T) {
	s, _ := openTemp(t)
	u := mustUser(t, s, "  You@Example.com ")
	if u.Email != "you@example.com" {
		t.Fatalf("stored email = %q, want you@example.com", u.Email)
	}
	for _, dup := range []string{"you@example.com", "YOU@EXAMPLE.COM", "\tyou@example.com  "} {
		if _, err := s.CreateUser(t.Context(), dup, "hash", 1000); !errors.Is(err, ErrEmailTaken) {
			t.Fatalf("CreateUser(%q) err = %v, want ErrEmailTaken", dup, err)
		}
	}
	got, err := s.UserByEmail(t.Context(), " YOU@example.COM")
	if err != nil || got.ID != u.ID {
		t.Fatalf("UserByEmail = %+v, %v; want id %s", got, err, u.ID)
	}
	if _, err := s.UserByEmail(t.Context(), "other@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UserByEmail(missing) err = %v, want ErrNotFound", err)
	}
}

func TestUserFieldsRoundTrip(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	b := mustUser(t, s, "b@example.com")
	mustUser(t, s, "a@example.com")
	city := "Jakarta"
	if err := s.SetTimezone(ctx, b.ID, "Asia/Jakarta"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCity(ctx, b.ID, &city); err != nil {
		t.Fatal(err)
	}
	got, err := s.UserByID(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Timezone != "Asia/Jakarta" || got.City == nil || *got.City != city || got.CreatedAt != 1000 {
		t.Fatalf("user = %+v", got)
	}
	if err := s.SetCity(ctx, b.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UserByID(ctx, b.ID); got.City != nil {
		t.Fatalf("city = %q, want nil", *got.City)
	}
	users, err := s.ListUsers(ctx)
	if err != nil || len(users) != 2 || users[0].Email != "a@example.com" {
		t.Fatalf("ListUsers = %v, %v", users, err)
	}
	if err := s.SetTimezone(ctx, "missing", "UTC"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetTimezone(missing) err = %v, want ErrNotFound", err)
	}
}

func TestSetPasswordDeletesOnlyThatUsersLogins(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	a, b := mustUser(t, s, "a@example.com"), mustUser(t, s, "b@example.com")
	for _, l := range []struct {
		user string
		hash string
	}{{a.ID, "a1"}, {a.ID, "a2"}, {b.ID, "b1"}} {
		if err := s.CreateLogin(ctx, l.user, []byte(l.hash), 0, 100); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetPassword(ctx, a.ID, "new"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UserByID(ctx, a.ID); got.PasswordHash != "new" {
		t.Fatalf("password hash = %q, want new", got.PasswordHash)
	}
	if _, err := s.LoginUser(ctx, []byte("a1"), 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a's login survived SetPassword: %v", err)
	}
	if u, err := s.LoginUser(ctx, []byte("b1"), 0); err != nil || u.ID != b.ID {
		t.Fatalf("b's login = %v, %v", u, err)
	}
}

func TestLoginExpiry(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	if err := s.CreateLogin(ctx, u.ID, []byte("tok"), 0, 100); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoginUser(ctx, []byte("tok"), 99); err != nil || got.ID != u.ID {
		t.Fatalf("live login = %v, %v", got, err)
	}
	if _, err := s.LoginUser(ctx, []byte("tok"), 100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired login err = %v, want ErrNotFound", err)
	}
	if err := s.ExtendLogin(ctx, []byte("tok"), 200); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoginUser(ctx, []byte("tok"), 150); err != nil {
		t.Fatalf("extended login err = %v", err)
	}
	if err := s.DeleteLogin(ctx, []byte("tok")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoginUser(ctx, []byte("tok"), 150); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted login err = %v, want ErrNotFound", err)
	}
}

func TestPurgeLoginsRemovesOnlyExpired(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	for hash, exp := range map[string]int64{"old": 50, "edge": 100, "live": 101} {
		if err := s.CreateLogin(ctx, u.ID, []byte(hash), 0, exp); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.PurgeLogins(ctx, 100)
	if err != nil || n != 2 {
		t.Fatalf("PurgeLogins = %d, %v; want 2", n, err)
	}
	if _, err := s.LoginUser(ctx, []byte("live"), 100); err != nil {
		t.Fatalf("live login purged: %v", err)
	}
}
