package timer

import (
	"reflect"
	"testing"
	"time"
)

func loadZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestSessionOf(t *testing.T) {
	loc := loadZone(t, "Asia/Jakarta")
	start := time.Date(2026, time.June, 1, 23, 50, 0, 0, loc).UnixMilli()
	midnight := time.Date(2026, time.June, 2, 0, 0, 0, 0, loc).UnixMilli()
	nextMorning := time.Date(2026, time.June, 2, 8, 0, 0, 0, loc).UnixMilli()
	notes := []Note{{At: start + 100, Text: "Checkpoint"}}
	for _, tc := range []struct {
		name                string
		now, resumedAt, acc int64
		paused              bool
		wantEnd, wantTotal  int64
	}{
		{"ten minutes running", start + 600000, start, 0, false, start + 600000, 600000},
		{"paused counts only Acc", start + 60000, start, 20000, true, start + 60000, 20000},
		{"now before start", start - 1, start, 3000, false, 0, 0},
		{"999 ms gives no session", start + 999, start, 0, false, 0, 0},
		{"1000 ms gives a session", start + 1000, start, 0, false, start + 1000, 1000},
		{"Jakarta 23:50 to next day 08:00 caps at midnight", nextMorning, start, 0, false, midnight, 600000},
		{"excess Acc caps at elapsed time", start + 5000, start, 8000, true, start + 5000, 5000},
		{"resume in the future adds nothing", start + 2000, start + 3000, 1500, false, start + 2000, 1500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := &Timer{ProjectID: "work", StartedAt: start, ResumedAt: tc.resumedAt, Acc: tc.acc, Paused: tc.paused, Notes: notes}
			got, ok := SessionOf(input, tc.now, loc)
			var want *Session
			if tc.wantTotal != 0 {
				want = &Session{Start: start, End: tc.wantEnd, TotalMs: tc.wantTotal, ProjectID: "work",
					Notes: []Note{{At: start + 100, Text: "Checkpoint", DurationMs: tc.wantTotal}}}
			}
			if ok != (want != nil) || !reflect.DeepEqual(got, want) {
				t.Errorf("SessionOf = (%+v, %t), want (%+v, %t)", got, ok, want, want != nil)
			}
		})
	}
}

func TestDayBoundaries(t *testing.T) {
	loc := loadZone(t, "America/New_York")
	for _, tc := range []struct {
		name  string
		month time.Month
		day   int
		hours time.Duration
	}{
		{"2026-03-08 is 23 hours", time.March, 8, 23},
		{"2026-11-01 is 25 hours", time.November, 1, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			noon := time.Date(2026, tc.month, tc.day, 12, 0, 0, 0, loc).UnixMilli()
			start, end := DayStart(noon, loc), DayEnd(noon, loc)
			midnight := time.Date(2026, tc.month, tc.day, 0, 0, 0, 0, loc).UnixMilli()
			if start != midnight || end-start != (tc.hours*time.Hour).Milliseconds() {
				t.Errorf("start = %d, day length = %d ms; want start %d and %d hours", start, end-start, midnight, tc.hours)
			}
		})
	}
}

func TestExpired(t *testing.T) {
	loc := loadZone(t, "Asia/Jakarta")
	start := time.Date(2026, time.June, 1, 23, 50, 0, 0, loc).UnixMilli()
	midnight := time.Date(2026, time.June, 2, 0, 0, 0, 0, loc).UnixMilli()
	for _, tc := range []struct {
		name  string
		timer *Timer
		now   int64
		want  bool
	}{
		{"no timer", nil, midnight, false},
		{"just before midnight", &Timer{StartedAt: start}, midnight - 1, false},
		{"exactly midnight", &Timer{StartedAt: start}, midnight, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Expired(tc.timer, tc.now, loc); got != tc.want {
				t.Errorf("Expired = %t, want %t", got, tc.want)
			}
		})
	}
}
