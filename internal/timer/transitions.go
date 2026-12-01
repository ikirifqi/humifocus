package timer

import (
	"slices"
	"time"
)

// Seen reports whether the device and server agree on which timer is running.
func Seen(timer *Timer, seen *int64) bool {
	if timer == nil || seen == nil {
		return timer == nil && seen == nil
	}
	return timer.StartedAt == *seen
}

// Start begins timing projectID and returns any session closed by the switch.
func Start(timer *Timer, projectID string, now int64, loc *time.Location) (*Timer, *Session, bool) {
	if timer != nil && timer.ProjectID == projectID {
		return timer, nil, false
	}
	closed, _ := SessionOf(timer, now, loc)
	return &Timer{ProjectID: projectID, StartedAt: now, ResumedAt: now}, closed, true
}

// Pause changes the paused state, banking elapsed time when pausing.
func Pause(timer *Timer, paused bool, now int64) (*Timer, bool) {
	if timer == nil || timer.Paused == paused {
		return timer, false
	}
	next := *timer
	next.Notes = slices.Clone(timer.Notes)
	next.Paused = paused
	if paused {
		next.Acc += max(0, now-timer.ResumedAt)
	} else {
		next.ResumedAt = now
	}
	return &next, true
}
