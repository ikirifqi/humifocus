package timer

// Durations sets each note's DurationMs for a session that has counted total
// so far: the counted time from the note to the next one, and from the last
// note to total. The first note's window opens at the session's start, not
// when it was written: until then it was the session's only context. Every
// window is counted time, so a pause before the first note adds nothing, and
// the durations add up to total. Elapsed times are clamped to [0, total] and
// kept in order first, so no duration is negative or longer than the session.
func Durations(notes []Note, total int64) {
	total = max(total, 0)
	var floor int64
	for i := range notes {
		notes[i].ElapsedMs = min(max(notes[i].ElapsedMs, floor), total)
		floor = notes[i].ElapsedMs
	}
	for i := range notes {
		from := notes[i].ElapsedMs
		if i == 0 {
			from = 0
		}
		next := total
		if i+1 < len(notes) {
			next = notes[i+1].ElapsedMs
		}
		notes[i].DurationMs = next - from
	}
}

// EstimateElapsed is the counted time at a note written at `at`, for notes
// stored before HumiFocus recorded it: the wall time since start, which is
// exact unless the session was paused before the note.
func EstimateElapsed(at, start int64) int64 {
	return max(at-start, 0)
}
