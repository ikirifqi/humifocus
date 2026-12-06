package timer

import (
	"reflect"
	"testing"
	"time"
)

func TestSeen(t *testing.T) {
	started, stale := int64(2000), int64(1000)
	running := &Timer{StartedAt: started}
	for _, tc := range []struct {
		name  string
		timer *Timer
		seen  *int64
		want  bool
	}{
		{"both nil", nil, nil, true},
		{"nil seen with timer", running, nil, false},
		{"nil timer with seen", nil, &started, false},
		{"equal StartedAt", running, &started, true},
		{"stale StartedAt", running, &stale, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Seen(tc.timer, tc.seen); got != tc.want {
				t.Errorf("Seen = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestStart(t *testing.T) {
	loc := loadZone(t, "Asia/Jakarta")
	start := time.Date(2026, time.June, 1, 23, 50, 0, 0, loc).UnixMilli()
	midnight := time.Date(2026, time.June, 2, 0, 0, 0, 0, loc).UnixMilli()
	nextMorning := time.Date(2026, time.June, 2, 8, 0, 0, 0, loc).UnixMilli()
	running := &Timer{ProjectID: "old", StartedAt: start, ResumedAt: start, Notes: []Note{{At: start + 1, Text: "Keep"}}}
	for _, tc := range []struct {
		name    string
		timer   *Timer
		project string
		now     int64
		closed  *Session
		changed bool
	}{
		{"first start", nil, "new", start, nil, true},
		{"already running project", running, "old", start + 1000, nil, false},
		{"switch discards subsecond timer", running, "new", start + 999, nil, true},
		{"switch closes at user midnight", running, "new", nextMorning, &Session{Start: start, End: midnight, TotalMs: 600000, ProjectID: "old", Notes: []Note{{At: start + 1, Text: "Keep", DurationMs: 600000}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, closed, changed := Start(tc.timer, tc.project, tc.now, loc)
			want := tc.timer
			if tc.changed {
				want = &Timer{ProjectID: tc.project, StartedAt: tc.now, ResumedAt: tc.now}
			}
			if changed != tc.changed || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(closed, tc.closed) || (!tc.changed && got != tc.timer) {
				t.Errorf("Start = (%+v, %+v, %t), want (%+v, %+v, %t)", got, closed, changed, want, tc.closed, tc.changed)
			}
		})
	}
}

func TestPause(t *testing.T) {
	for _, tc := range []struct {
		name   string
		paused bool
		timer  *Timer
		now    int64
		want   *Timer
	}{
		{"no timer", true, nil, 6000, nil},
		{"already paused", true, &Timer{Paused: true, Acc: 500}, 6000, nil},
		{"already running", false, &Timer{ResumedAt: 2000}, 6000, nil},
		{"pause banks elapsed time", true, &Timer{ResumedAt: 2000, Acc: 500}, 6000, &Timer{ResumedAt: 2000, Acc: 4500, Paused: true}},
		{"pause before resume banks nothing", true, &Timer{ResumedAt: 7000, Acc: 500}, 6000, &Timer{ResumedAt: 7000, Acc: 500, Paused: true}},
		{"resume sets ResumedAt without adding time", false, &Timer{Paused: true, ResumedAt: 2000, Acc: 500}, 6000, &Timer{ResumedAt: 6000, Acc: 500}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before Timer
			if tc.timer != nil {
				before = *tc.timer
			}
			got, changed := Pause(tc.timer, tc.paused, tc.now)
			want := tc.want
			if want == nil {
				want = tc.timer
			}
			if changed != (tc.want != nil) || !reflect.DeepEqual(got, want) || (!changed && got != tc.timer) {
				t.Errorf("Pause = (%+v, %t), want (%+v, %t)", got, changed, want, tc.want != nil)
			}
			if tc.timer != nil && !reflect.DeepEqual(*tc.timer, before) {
				t.Errorf("Pause mutated input: %+v, was %+v", tc.timer, before)
			}
		})
	}
}
