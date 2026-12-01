package store

import "crypto/rand"

const idAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// newID returns 20 random characters from A-Za-z0-9, the Firestore auto-id
// shape, so imported Firestore ids fit the same columns.
func newID() string {
	const n = 20
	// 62 symbols: reject bytes >= 248 (4*62) so every symbol is equally likely.
	const limit = 256 - 256%len(idAlphabet)
	id := make([]byte, 0, n)
	buf := make([]byte, 32)
	for len(id) < n {
		// crypto/rand.Read never returns an error (Go 1.24+); it panics instead.
		_, _ = rand.Read(buf)
		for _, b := range buf {
			if int(b) < limit && len(id) < n {
				id = append(id, idAlphabet[int(b)%len(idAlphabet)])
			}
		}
	}
	return string(id)
}
