package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const tokenLen = 32

// NewToken returns a fresh login token: plain is the base64url-encoded
// (no padding) 32 random bytes to put in the cookie, and hash is the
// SHA-256 of those raw bytes for storing in logins.token_hash.
func NewToken() (plain string, hash []byte) {
	raw := make([]byte, tokenLen)
	if _, err := rand.Read(raw); err != nil {
		panic("auth: reading random bytes: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(raw), hashRawToken(raw)
}

// HashToken returns the SHA-256 of the raw bytes that plain (the base64url
// token value NewToken produced) encodes.
func HashToken(plain string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(plain)
	if err != nil {
		return nil, fmt.Errorf("decode token: %w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("decode token: empty")
	}
	return hashRawToken(raw), nil
}

// hashRawToken is the SHA-256 of a token's raw bytes.
func hashRawToken(raw []byte) []byte {
	sum := sha256.Sum256(raw)
	return sum[:]
}

// accessKeyPrefix marks an access key, so it is recognisable in a config
// file and never mistaken for a login token.
const accessKeyPrefix = "hfk_"

// NewAccessKey returns a fresh access key: plain is shown to its owner once,
// and hash, the SHA-256 of its random bytes, is all that is stored.
func NewAccessKey() (plain string, hash []byte) {
	token, hash := NewToken()
	return accessKeyPrefix + token, hash
}

// HashAccessKey returns the stored hash of a plain access key, or an error
// when plain is not shaped like one.
func HashAccessKey(plain string) ([]byte, error) {
	token, ok := strings.CutPrefix(plain, accessKeyPrefix)
	if !ok {
		return nil, errors.New("decode access key: missing prefix")
	}
	return HashToken(token)
}
