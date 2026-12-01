package auth

import (
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestThrottleAllowsFourFailures(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: start}
	th := NewThrottle(clock.Now)
	for i := 0; i < 4; i++ {
		th.Fail("someone@example.com")
		blocked, remaining := th.Blocked("someone@example.com")
		if blocked {
			t.Fatalf("failure %d of 5: key is blocked for %v, want no block through the 4th failure", i+1, remaining)
		}
	}
}

func TestThrottleBlocksAfterFifthFailure(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: start}
	th := NewThrottle(clock.Now)
	key := "someone@example.com"
	for i := 0; i < 4; i++ {
		th.Fail(key)
	}
	th.Fail(key)
	blocked, remaining := th.Blocked(key)
	if !blocked {
		t.Fatal("5th failure did not block the key")
	}
	if remaining != time.Second {
		t.Fatalf("remaining after 5th failure is %v, want 1s", remaining)
	}

	clock.Advance(time.Second)
	th.Fail(key)
	blocked, remaining = th.Blocked(key)
	if !blocked {
		t.Fatal("6th failure did not keep the key blocked")
	}
	if remaining != 2*time.Second {
		t.Fatalf("remaining after 6th failure is %v, want 2s", remaining)
	}
}

func TestThrottleCapAtFifteenMinutes(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: start}
	th := NewThrottle(clock.Now)
	key := "someone@example.com"
	for i := 0; i < 20; i++ {
		th.Fail(key)
	}
	blocked, remaining := th.Blocked(key)
	if !blocked {
		t.Fatal("20th failure did not block the key")
	}
	if remaining > 15*time.Minute {
		t.Fatalf("20th failure blocked for %v, want at most 15 minutes", remaining)
	}
}

func TestThrottleForgetsAfterWindow(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: start}
	th := NewThrottle(clock.Now)
	key := "someone@example.com"
	for i := 0; i < 5; i++ {
		th.Fail(key)
	}
	if blocked, _ := th.Blocked(key); !blocked {
		t.Fatal("5th failure did not block the key")
	}

	clock.Advance(16 * time.Minute)
	th.Fail(key)
	blocked, remaining := th.Blocked(key)
	if blocked {
		t.Fatalf("a failure 16 minutes after the previous one is still blocked for %v, want counting restarted from 1", remaining)
	}

	for i := 0; i < 3; i++ {
		th.Fail(key)
	}
	if blocked, _ := th.Blocked(key); blocked {
		t.Fatal("4th fresh failure blocked the key, want no block through the 4th")
	}
}

func TestThrottleReset(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: start}
	th := NewThrottle(clock.Now)
	key := "someone@example.com"
	for i := 0; i < 5; i++ {
		th.Fail(key)
	}
	if blocked, _ := th.Blocked(key); !blocked {
		t.Fatal("5th failure did not block the key")
	}
	th.Reset(key)
	if blocked, remaining := th.Blocked(key); blocked {
		t.Fatalf("Reset did not clear the key: still blocked for %v", remaining)
	}
	for i := 0; i < 4; i++ {
		th.Fail(key)
	}
	if blocked, _ := th.Blocked(key); blocked {
		t.Fatal("after Reset, 4 failures blocked the key; want counting to start from zero")
	}
}

func TestThrottleIndependentKeys(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &fakeClock{now: start}
	th := NewThrottle(clock.Now)
	for i := 0; i < 5; i++ {
		th.Fail("a@example.com")
	}
	if blocked, _ := th.Blocked("a@example.com"); !blocked {
		t.Fatal("key a was not blocked after 5 failures")
	}
	if blocked, _ := th.Blocked("b@example.com"); blocked {
		t.Fatal("key b is blocked despite having no failures")
	}
}

func TestThrottleConcurrentAccess(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	th := NewThrottle(clock.Now)
	keys := []string{"a@example.com", "b@example.com", "c@example.com"}
	var wg sync.WaitGroup
	for _, key := range keys {
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func(key string) {
				defer wg.Done()
				for i := 0; i < 50; i++ {
					th.Fail(key)
					th.Blocked(key)
					if i%7 == 0 {
						th.Reset(key)
					}
				}
			}(key)
		}
	}
	wg.Wait()
	if blocked, remaining := th.Blocked("a@example.com"); blocked {
		t.Logf("key a is still blocked for %v after the concurrent run; any block state is acceptable here", remaining)
	}
}
