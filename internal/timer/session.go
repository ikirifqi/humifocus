// Package timer implements the rules for timing a project and recording its sessions.
package timer

import (
	"slices"
	"time"
)

// Note is a timestamped entry made during a timer.
type Note struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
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

// SessionOf snapshots a timer, excluding anything shorter than one second.
func SessionOf(timer *Timer, now int64, loc *time.Location) (*Session, bool) {
	if timer == nil {
		return nil, false
	}
	start := timer.StartedAt
	end := min(max(now, start), DayEnd(start, loc))
	total := timer.Acc
	if !timer.Paused {
		total += max(0, end-timer.ResumedAt)
	}
	total = min(total, end-start)
	if total < 1000 {
		return nil, false
	}
	return &Session{Start: start, End: end, TotalMs: total, ProjectID: timer.ProjectID, Notes: slices.Clone(timer.Notes)}, true
}

// Expired reports whether the timer has reached midnight of its start day.
func Expired(timer *Timer, now int64, loc *time.Location) bool {
	return timer != nil && now >= DayEnd(timer.StartedAt, loc)
}
