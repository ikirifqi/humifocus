package timer

import (
	"slices"
	"testing"
)

func TestDurations(t *testing.T) {
	for _, tc := range []struct {
		name    string
		elapsed []int64
		total   int64
		want    []int64
	}{
		{"the ticket's example", []int64{5000, 1800000}, 1900000, []int64{1795000, 100000}},
		{"one note runs to the end", []int64{60000}, 600000, []int64{540000}},
		{"no notes", nil, 600000, []int64{}},
		{"two notes at the same moment", []int64{1000, 1000}, 5000, []int64{0, 4000}},
		{"a note at the very end", []int64{1000, 5000}, 5000, []int64{4000, 0}},
		{"out of order elapsed is kept in order", []int64{3000, 1000}, 5000, []int64{0, 2000}},
		{"elapsed past the total is clamped", []int64{1000, 9000}, 5000, []int64{4000, 0}},
		{"negative elapsed is clamped", []int64{-500, 1000}, 5000, []int64{1000, 4000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notes := make([]Note, len(tc.elapsed))
			for i, e := range tc.elapsed {
				notes[i] = Note{At: int64(i), ElapsedMs: e}
			}
			Durations(notes, tc.total)
			got := []int64{}
			var sum int64
			for _, n := range notes {
				got = append(got, n.DurationMs)
				sum += n.DurationMs
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("durations = %v, want %v", got, tc.want)
			}
			if len(notes) > 0 && sum != tc.total-notes[0].ElapsedMs {
				t.Errorf("durations sum to %d, want %d", sum, tc.total-notes[0].ElapsedMs)
			}
		})
	}
}

// A note written before a pause keeps its counted time: the pause adds nothing.
func TestNoteDurationFreezesWhilePaused(t *testing.T) {
	const start = 1_000_000
	running := &Timer{ProjectID: "p", StartedAt: start, ResumedAt: start}
	withNote, err := AddNote(running, "first", start+5000)
	if err != nil {
		t.Fatal(err)
	}
	paused, _ := Pause(withNote, true, start+60000)
	atPause := noteDuration(t, paused, start+60000)
	if later := noteDuration(t, paused, start+3_600_000); later != atPause || atPause != 55000 {
		t.Fatalf("while paused the note went from %d to %d, want 55000 both times", atPause, later)
	}
	resumed, _ := Pause(paused, false, start+3_600_000)
	if got := noteDuration(t, resumed, start+3_610_000); got != 65000 {
		t.Fatalf("10s after resuming the note is %d, want 65000", got)
	}
	second, err := AddNote(resumed, "second", start+3_620_000)
	if err != nil {
		t.Fatal(err)
	}
	if got := second.Notes[1].ElapsedMs; got != 80000 {
		t.Fatalf("second note elapsed = %d, want 80000 (counted time, not wall time)", got)
	}
}

func noteDuration(t *testing.T, timer *Timer, now int64) int64 {
	t.Helper()
	notes := slices.Clone(timer.Notes)
	Durations(notes, Counted(timer, now))
	return notes[0].DurationMs
}

func TestEstimateElapsed(t *testing.T) {
	if got := EstimateElapsed(1500, 1000); got != 500 {
		t.Errorf("EstimateElapsed = %d, want 500", got)
	}
	if got := EstimateElapsed(500, 1000); got != 0 {
		t.Errorf("EstimateElapsed before start = %d, want 0", got)
	}
}
