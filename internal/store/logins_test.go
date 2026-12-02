package store

import "testing"

func TestLoginCount(t *testing.T) {
	s, _ := openTemp(t)
	u, err := s.CreateUser(t.Context(), "qa@example.com", "hash", 1)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.LoginCount(t.Context()); err != nil || n != 0 {
		t.Fatalf("LoginCount = %d, %v; want 0", n, err)
	}
	if err := s.CreateLogin(t.Context(), u.ID, []byte("a"), 2, 3); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateLogin(t.Context(), u.ID, []byte("b"), 4, 5); err != nil {
		t.Fatal(err)
	}
	if n, err := s.LoginCount(t.Context()); err != nil || n != 2 {
		t.Fatalf("LoginCount = %d, %v; want 2", n, err)
	}
	if _, err := s.PurgeLogins(t.Context(), 4); err != nil {
		t.Fatal(err)
	}
	if n, err := s.LoginCount(t.Context()); err != nil || n != 1 {
		t.Fatalf("LoginCount = %d, %v; want 1 after the purge", n, err)
	}
}
