package timer

import (
	"errors"
	"slices"
	"testing"
)

func TestAddNote(t *testing.T) {
	for _, tc := range []struct {
		name string
		now  []int64
		want []Note
	}{
		{"same now gets At and At plus 1", []int64{2000, 2000}, []Note{{At: 2000, Text: "A", ElapsedMs: 1000}, {At: 2001, Text: "B", ElapsedMs: 1000}}},
		{"backward clock keeps increasing", []int64{2000, 1000}, []Note{{At: 2000, Text: "A", ElapsedMs: 1000}, {At: 2001, Text: "B", ElapsedMs: 1000}}},
		{"later now is kept", []int64{2000, 3000}, []Note{{At: 2000, Text: "A", ElapsedMs: 1000}, {At: 3000, Text: "B", ElapsedMs: 2000}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := &Timer{StartedAt: 1000, ResumedAt: 1000, Notes: make([]Note, 0, 2)}
			for i, now := range tc.now {
				before := slices.Clone(current.Notes)
				next, err := AddNote(current, tc.want[i].Text, now)
				if err != nil || next == nil {
					t.Fatalf("AddNote = (%+v, %v), want a timer", next, err)
				}
				if !slices.Equal(current.Notes, before) || !slices.Equal(next.Notes, tc.want[:i+1]) {
					t.Fatalf("AddNote input = %v, output = %v; want %v and %v", current.Notes, next.Notes, before, tc.want[:i+1])
				}
				current = next
			}
		})
	}
}

func TestAddNoteLimit(t *testing.T) {
	input := &Timer{Paused: true, Notes: make([]Note, 999)}
	for i := range input.Notes {
		input.Notes[i] = Note{At: int64(i), Text: "Existing"}
	}
	full, err := AddNote(input, "1000th note", 999)
	if err != nil || full == nil || len(full.Notes) != 1000 || full.Notes[999] != (Note{At: 999, Text: "1000th note"}) {
		t.Fatalf("1000th note was not accepted: %v", err)
	}
	got, err := AddNote(full, "1001st note", 1000)
	if !errors.Is(err, ErrTooManyNotes) || got != full || len(full.Notes) != 1000 {
		t.Errorf("1001st note: error = %v, same timer = %t, count = %d", err, got == full, len(full.Notes))
	}
}

func TestAddNoteWithoutTimer(t *testing.T) {
	got, err := AddNote(nil, "Nothing running", 2000)
	if got != nil || err != nil {
		t.Errorf("AddNote = (%+v, %v), want a no-op", got, err)
	}
}

func TestNoteChanges(t *testing.T) {
	original := []Note{{At: 1000, Text: "First"}, {At: 2000, Text: "Middle"}, {At: 3000, Text: "Last"}}
	for _, tc := range []struct {
		name         string
		apply        func(*Timer) (*Timer, bool)
		missingTimer bool
		want         []Note
	}{
		{"edit keeps position and At", func(timer *Timer) (*Timer, bool) { return EditNote(timer, 2000, "Edited") }, false, []Note{original[0], {At: 2000, Text: "Edited"}, original[2]}},
		{"remove preserves other notes", func(timer *Timer) (*Timer, bool) { return RemoveNote(timer, 2000) }, false, []Note{original[0], original[2]}},
		{"edit unknown At", func(timer *Timer) (*Timer, bool) { return EditNote(timer, 4000, "Edited") }, false, nil},
		{"remove unknown At", func(timer *Timer) (*Timer, bool) { return RemoveNote(timer, 4000) }, false, nil},
		{"edit without timer", func(timer *Timer) (*Timer, bool) { return EditNote(timer, 2000, "Edited") }, true, nil},
		{"remove without timer", func(timer *Timer) (*Timer, bool) { return RemoveNote(timer, 2000) }, true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var input *Timer
			if !tc.missingTimer {
				input = &Timer{Notes: slices.Clone(original)}
			}
			got, changed := tc.apply(input)
			if changed != (tc.want != nil) || (changed && (got == nil || !slices.Equal(got.Notes, tc.want))) || (!changed && got != input) {
				t.Errorf("note operation = (%+v, %t), want changed = %t and notes %v", got, changed, tc.want != nil, tc.want)
			}
			if input != nil && !slices.Equal(input.Notes, original) {
				t.Errorf("note operation mutated input: %v, want %v", input.Notes, original)
			}
		})
	}
}
