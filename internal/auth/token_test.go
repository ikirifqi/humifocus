package auth

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestNewTokenShape(t *testing.T) {
	plain, hash := NewToken()
	if len(hash) != 32 {
		t.Fatalf("NewToken hash has %d bytes, want 32", len(hash))
	}
	raw, err := base64.RawURLEncoding.DecodeString(plain)
	if err != nil {
		t.Fatalf("NewToken plain %q is not base64url without padding: %v", plain, err)
	}
	if len(raw) != 32 {
		t.Fatalf("NewToken plain decodes to %d bytes, want 32", len(raw))
	}
	if got := base64.RawURLEncoding.EncodeToString(raw); got != plain {
		t.Fatalf("NewToken plain %q is not the raw unpadded base64url of its own bytes (%q)", plain, got)
	}
}

func TestNewTokenUniqueness(t *testing.T) {
	first, _ := NewToken()
	second, _ := NewToken()
	if first == second {
		t.Fatal("two tokens have the same plain value")
	}
}

func TestHashTokenRoundTrip(t *testing.T) {
	plain, expected := NewToken()
	got, err := HashToken(plain)
	if err != nil {
		t.Fatalf("HashToken: %v", err)
	}
	if !bytes.Equal(got, expected) {
		t.Fatalf("HashToken(%q) = %x, want the hash NewToken produced (%x)", plain, got, expected)
	}
	if len(got) != 32 {
		t.Fatalf("HashToken returned %d bytes, want 32", len(got))
	}
}

func TestHashTokenMalformed(t *testing.T) {
	if _, err := HashToken("not valid base64url"); err == nil {
		t.Fatal("HashToken accepted a plain value that is not base64url")
	}
	if _, err := HashToken(""); err == nil {
		t.Fatal("HashToken accepted an empty plain value")
	}
}

func TestAccessKeyRoundTrip(t *testing.T) {
	plain, hash := NewAccessKey()
	if len(plain) != len("hfk_")+43 || plain[:4] != "hfk_" {
		t.Fatalf("access key %q is not hfk_ and 43 base64url characters", plain)
	}
	got, err := HashAccessKey(plain)
	if err != nil || !bytes.Equal(got, hash) {
		t.Fatalf("HashAccessKey = %x, %v; want %x", got, err, hash)
	}
	token := plain[4:]
	if _, err := HashAccessKey(token); err == nil {
		t.Error("a login token was accepted as an access key")
	}
	if _, err := HashAccessKey("hfk_"); err == nil {
		t.Error("an empty access key was accepted")
	}
}
