// Package auth implements password hashing, login tokens and login
// throttling for humifocus.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime    = 2
	argonMemory  = 19456 // KiB
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16

	phcPrefix = "$argon2id$v=19$m=19456,t=2,p=1$"
)

var (
	errPasswordTooShort = errors.New("password must be at least 8 characters")
	errPasswordTooLong  = errors.New("password must be at most 200 characters")
)

// dummySalt and dummyHash are fixed argon2id values so DummyVerify can do
// the same amount of work as VerifyPassword. They are not derived from any
// real user password.
var dummySalt, dummyHash = func() ([]byte, []byte) {
	salt := make([]byte, argonSaltLen)
	for i := range salt {
		salt[i] = byte(i + 1)
	}
	return salt, argon2.IDKey([]byte("dummy password"), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
}()

// ValidatePassword reports whether password satisfies the length rule.
// It returns a descriptive error for anything outside 8 to 200 characters
// (byte length).
func ValidatePassword(password string) error {
	if len(password) < 8 {
		return errPasswordTooShort
	}
	if len(password) > 200 {
		return errPasswordTooLong
	}
	return nil
}

// HashPassword hashes password with argon2id and returns it as a PHC string.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return phcPrefix +
		base64.RawStdEncoding.EncodeToString(salt) +
		"$" +
		base64.RawStdEncoding.EncodeToString(hash), nil
}

// VerifyPassword reports whether password matches the argon2id hash in
// encodedHash. It returns false, without panicking, for any malformed hash.
func VerifyPassword(password, encodedHash string) bool {
	salt, hash, params, ok := parsePHC(encodedHash)
	if !ok {
		return false
	}
	timeCost, ok := uintParam(params, "t")
	if !ok || timeCost == 0 {
		return false
	}
	memory, ok := uintParam(params, "m")
	if !ok || memory == 0 || memory > 2*1024*1024 {
		return false
	}
	threads, ok := uintParam(params, "p")
	if !ok || threads == 0 {
		return false
	}
	computed := argon2.IDKey([]byte(password), salt, timeCost, memory, uint8(threads), uint32(len(hash)))
	return subtle.ConstantTimeCompare(computed, hash) == 1
}

// DummyVerify always returns false but does the same argon2id work as
// VerifyPassword, so timing leaks nothing about whether an account exists.
func DummyVerify(password string) bool {
	computed := argon2.IDKey([]byte(password), dummySalt, argonTime, argonMemory, argonThreads, argonKeyLen)
	// The constant-time comparison runs before the return so the call costs
	// the same as VerifyPassword; it is always false because the dummy
	// password is never correct.
	return subtle.ConstantTimeCompare(computed, dummyHash) == 1
}

// parsePHC splits an encoded hash into its salt, hash and parameter parts.
// ok is false for any format violation.
func parsePHC(encoded string) (salt, hash []byte, params map[string]string, ok bool) {
	if !strings.HasPrefix(encoded, "$argon2id$") {
		return nil, nil, nil, false
	}
	parts := strings.Split(encoded, "$")
	// parts[0] is empty (leading $), then algorithm, version, params, salt, hash.
	if len(parts) != 6 {
		return nil, nil, nil, false
	}
	if parts[2] != "v=19" {
		return nil, nil, nil, false
	}
	params, ok = parseParams(parts[3])
	if !ok {
		return nil, nil, nil, false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return nil, nil, nil, false
	}
	hash, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return nil, nil, nil, false
	}
	if len(salt) == 0 || len(hash) == 0 {
		return nil, nil, nil, false
	}
	return salt, hash, params, true
}

// parseParams parses a `m=19456,t=2,p=1` parameter part. Unknown or malformed
// entries make it fail, since HashPassword always writes exactly these three.
func parseParams(s string) (map[string]string, bool) {
	params := make(map[string]string)
	for _, field := range strings.Split(s, ",") {
		key, value, found := strings.Cut(field, "=")
		if !found || key == "" || value == "" {
			return nil, false
		}
		params[key] = value
	}
	return params, true
}

func uintParam(params map[string]string, key string) (uint32, bool) {
	value, err := strconv.ParseUint(params[key], 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(value), true
}
