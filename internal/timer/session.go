// Package timer implements the rules for timing a project and recording its sessions.
package timer

import (
	"slices"
	"time"
)

// Note is a timestamped entry made during a timer. A note is the active
// context from when it was written until the next note, or the end of its
// session for the last one, and the first note also from the session's
// start; all measured in counted time, so a pause never lengthens a note.
type Note struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
	// ElapsedMs is the session's counted time when the note was written.
	ElapsedMs int64 `json:"elapsedMs"`
	// DurationMs is the counted time the note accounts for. It is derived,
	// never stored: see Durations.
	DurationMs int64 `json:"durationMs"`
}

// Timer holds the current project and its accumulated timing state.
type Timer struct {
	ProjectID string `json:"projectId"`
	StartedAt int64  `json:"startedAt"`
	ResumedAt int64  `json:"resumedAt"`
	Acc       int64  `json:"acc"`
	Paused    bool   `json:"paused"`
	Notes     []Note `json:"notes"`
}

// Session records the time counted by a timer within its start day.
type Session struct {
	Start     int64  `json:"start"`
	End       int64  `json:"end"`
	TotalMs   int64  `json:"totalMs"`
	ProjectID string `json:"projectId"`
	Notes     []Note `json:"notes"`
}

// DayStart returns the local midnight that starts the day containing t.
func DayStart(t int64, loc *time.Location) int64 {
	year, month, day := time.UnixMilli(t).In(loc).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, loc).UnixMilli()
}

// DayEnd returns the next local midnight, even on days that are not 24 hours long.
func DayEnd(t int64, loc *time.Location) int64 {
	year, month, day := time.UnixMilli(t).In(loc).Date()
	return time.Date(year, month, day+1, 0, 0, 0, 0, loc).UnixMilli()
}

// Counted is the time a timer has counted by now, pauses left out.
func Counted(timer *Timer, now int64) int64 {
	if timer == nil {
		return 0
	}
	if timer.Paused {
		return timer.Acc
	}
	return timer.Acc + max(0, now-timer.ResumedAt)
}

// SessionOf snapshots a timer, excluding anything shorter than one second.
func SessionOf(timer *Timer, now int64, loc *time.Location) (*Session, bool) {
	if timer == nil {
		return nil, false
	}
	start := timer.StartedAt
	end := min(max(now, start), DayEnd(start, loc))
	total := min(Counted(timer, end), end-start)
	if total < 1000 {
		return nil, false
	}
	notes := slices.Clone(timer.Notes)
	Durations(notes, total)
	return &Session{Start: start, End: end, TotalMs: total, ProjectID: timer.ProjectID, Notes: notes}, true
}

// Expired reports whether the timer has reached midnight of its start day.
func Expired(timer *Timer, now int64, loc *time.Location) bool {
	return timer != nil && now >= DayEnd(timer.StartedAt, loc)
}
