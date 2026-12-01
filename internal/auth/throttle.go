package auth

import (
	"sync"
	"time"
)

const (
	throttleWindow     = 15 * time.Minute
	throttleMaxBlock   = 15 * time.Minute
	throttleBlockStart = 5 // failures that start a block
	throttleFirstBlock = 1 * time.Second
)

// Throttle blocks keys after repeated failures in a sliding window. It is
// safe for concurrent use.
type Throttle struct {
	mu   sync.Mutex
	now  func() time.Time
	keys map[string]throttleEntry
}

type throttleEntry struct {
	failures  int
	lastFail  time.Time
	blockedAt time.Time
}

// NewThrottle returns a Throttle that reads the current time from now.
func NewThrottle(now func() time.Time) *Throttle {
	return &Throttle{now: now, keys: make(map[string]throttleEntry)}
}

// Fail records a failure for key. From the 5th failure within a 15-minute
// window, key is blocked for min(2^(n-5) seconds, 15 minutes), where n is
// the number of failures; a failure more than 15 minutes after the previous
// one restarts the count.
func (t *Throttle) Fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	entry, ok := t.keys[key]
	if !ok || now.Sub(entry.lastFail) > throttleWindow {
		t.keys[key] = throttleEntry{failures: 1, lastFail: now}
		return
	}
	entry.failures++
	entry.lastFail = now
	if entry.failures >= throttleBlockStart {
		block := throttleFirstBlock << (entry.failures - throttleBlockStart)
		if block > throttleMaxBlock || block <= 0 {
			block = throttleMaxBlock
		}
		entry.blockedAt = now.Add(block)
	}
	t.keys[key] = entry
}

// Blocked reports whether key is blocked and for how much longer. A key is
// forgotten once its block has expired and its last failure is older than
// the window.
func (t *Throttle) Blocked(key string) (bool, time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	entry, ok := t.keys[key]
	if !ok {
		return false, 0
	}
	if now.Sub(entry.lastFail) > throttleWindow {
		delete(t.keys, key)
		return false, 0
	}
	if entry.blockedAt.After(now) {
		return true, entry.blockedAt.Sub(now)
	}
	return false, 0
}

// Reset clears key entirely, as after a successful login.
func (t *Throttle) Reset(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.keys, key)
}
