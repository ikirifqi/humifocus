package auth

import (
	"strings"
	"testing"
)

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name     string
		password string
		valid    bool
	}{
		{name: "empty", password: "", valid: false},
		{name: "one char", password: "a", valid: false},
		{name: "seven chars", password: "1234567", valid: false},
		{name: "eight chars", password: "12345678", valid: true},
		{name: "two hundred chars", password: strings.Repeat("x", 200), valid: true},
		{name: "two hundred one chars", password: strings.Repeat("x", 201), valid: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePassword(tc.password)
			if tc.valid && err != nil {
				t.Fatalf("ValidatePassword(%q) returned unexpected error: %v", tc.password, err)
			}
			if !tc.valid && err == nil {
				t.Fatalf("ValidatePassword(%q) returned nil error, want a descriptive one", tc.password)
			}
		})
	}
}

func TestHashPasswordValidates(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("HashPassword accepted a password shorter than 8 characters")
	}
}

func TestHashThenVerify(t *testing.T) {
	password := "correct horse battery staple"
	encoded, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(password, encoded) {
		t.Fatal("VerifyPassword returned false for the correct password")
	}
}

func TestVerifyWrongPassword(t *testing.T) {
	encoded, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if VerifyPassword("wrong password", encoded) {
		t.Fatal("VerifyPassword returned true for a wrong password")
	}
	if VerifyPassword("", encoded) {
		t.Fatal("VerifyPassword returned true for an empty password")
	}
}

func TestHashPasswordUsesFreshSalt(t *testing.T) {
	password := "correct horse battery staple"
	first, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	second, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if first == second {
		t.Fatal("two hashes of the same password are identical; each must use a fresh random salt")
	}
}

func TestHashPasswordPHCPrefix(t *testing.T) {
	encoded, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	const prefix = "$argon2id$v=19$m=19456,t=2,p=1$"
	if !strings.HasPrefix(encoded, prefix) {
		t.Fatalf("stored string %q does not start with %q", encoded, prefix)
	}
}

func TestVerifyMalformedHash(t *testing.T) {
	cases := []struct {
		name string
		hash string
	}{
		{name: "empty", hash: ""},
		{name: "not phc", hash: "plaintext"},
		{name: "bcrypt", hash: "$2a$10$abcdefghijklmnopqrstuv"},
		{name: "missing params", hash: "$argon2id$v=19$"},
		{name: "missing salt", hash: "$argon2id$v=19$m=19456,t=2,p=1$"},
		{name: "missing hash", hash: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA"},
		{name: "bad salt base64", hash: "$argon2id$v=19$m=19456,t=2,p=1$!!!!$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "bad hash base64", hash: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$!!!!"},
		{name: "wrong version", hash: "$argon2id$v=18$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "missing memory", hash: "$argon2id$v=19$t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "zero time", hash: "$argon2id$v=19$m=19456,t=0,p=1$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "hash too short", hash: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$c2hvcnQ"},
		{name: "wrong salt length", hash: "$argon2id$v=19$m=19456,t=2,p=1$c2hvcnQ$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "wrong alg", hash: "$argon2i$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0c2FsdA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		{name: "empty fields", hash: "$argon2id$v=19$m=19456,t=2,p=1$$"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := VerifyPassword("correct horse battery staple", tc.hash)
			if got {
				t.Fatalf("VerifyPassword returned true for malformed hash %q", tc.hash)
			}
		})
	}
}

func TestDummyVerify(t *testing.T) {
	for _, password := range []string{"", "some password", "whatever"} {
		if DummyVerify(password) {
			t.Fatalf("DummyVerify(%q) returned true, want false", password)
		}
	}
}
