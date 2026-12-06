package store

import (
	"errors"
	"testing"
)

func TestAccessKeys(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	owner := mustUser(t, s, "a@example.com")
	other := mustUser(t, s, "b@example.com")

	if keys, err := s.ListAccessKeys(ctx, owner.ID); err != nil || keys == nil || len(keys) != 0 {
		t.Fatalf("no keys = %v, %v; want an empty list", keys, err)
	}
	k, err := s.CreateAccessKey(ctx, owner.ID, "Claude", []byte("hash-1"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.UseAccessKey(ctx, []byte("hash-1"), 2000)
	if err != nil || u.ID != owner.ID {
		t.Fatalf("UseAccessKey = %v, %v; want the owner", u, err)
	}
	keys, err := s.ListAccessKeys(ctx, owner.ID)
	if err != nil || len(keys) != 1 || keys[0].Name != "Claude" || keys[0].LastUsedAt == nil || *keys[0].LastUsedAt != 2000 {
		t.Fatalf("keys = %+v, %v", keys, err)
	}
	if keys, _ := s.ListAccessKeys(ctx, other.ID); len(keys) != 0 {
		t.Fatalf("another user sees %d keys", len(keys))
	}
	if err := s.DeleteAccessKey(ctx, other.ID, k.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user revoked the key: %v", err)
	}
	if err := s.DeleteAccessKey(ctx, owner.ID, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UseAccessKey(ctx, []byte("hash-1"), 3000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked key: %v, want ErrNotFound", err)
	}
}

func TestAccessKeysGoWithTheirUser(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	u := mustUser(t, s, "a@example.com")
	if _, err := s.CreateAccessKey(ctx, u.ID, "k", []byte("hash"), 1000); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UseAccessKey(ctx, []byte("hash"), 2000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("key of a deleted user: %v", err)
	}
}
