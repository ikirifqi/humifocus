package timer

import (
	"errors"
	"slices"
)

const maxNotes = 1000

// ErrTooManyNotes indicates that adding a note would exceed the timer's limit.
var ErrTooManyNotes = errors.New("timer already has 1000 notes")

// AddNote uses a strictly increasing timestamp even when the clock repeats or
// moves backward, and records the counted time so far, never less than the
// previous note's.
func AddNote(timer *Timer, text string, now int64) (*Timer, error) {
	if timer == nil {
		return nil, nil
	}
	n := len(timer.Notes)
	if n >= maxNotes {
		return timer, ErrTooManyNotes
	}
	at := now
	elapsed := Counted(timer, now)
	if n != 0 {
		at = max(at, timer.Notes[n-1].At+1)
		elapsed = max(elapsed, timer.Notes[n-1].ElapsedMs)
	}
	next := *timer
	next.Notes = make([]Note, n+1)
	copy(next.Notes, timer.Notes)
	next.Notes[n] = Note{At: at, Text: text, ElapsedMs: elapsed}
	return &next, nil
}

// EditNote preserves the matching note's timestamp and position.
func EditNote(timer *Timer, at int64, text string) (*Timer, bool) {
	i := noteIndex(timer, at)
	if i < 0 {
		return timer, false
	}
	next := *timer
	next.Notes = slices.Clone(timer.Notes)
	next.Notes[i].Text = text
	return &next, true
}

// RemoveNote reports no change for an unknown timestamp.
func RemoveNote(timer *Timer, at int64) (*Timer, bool) {
	i := noteIndex(timer, at)
	if i < 0 {
		return timer, false
	}
	next := *timer
	next.Notes = slices.Delete(slices.Clone(timer.Notes), i, i+1)
	return &next, true
}

func noteIndex(timer *Timer, at int64) int {
	if timer == nil {
		return -1
	}
	return slices.IndexFunc(timer.Notes, func(note Note) bool { return note.At == at })
}
