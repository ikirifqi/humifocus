package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

func TestTimerNotesSameMillisecondEditOrderAndRemove(t *testing.T) {
	s, c, cookie, a, _ := timerFixture(t)
	started := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	seen := started.Timer.StartedAt
	add := func(text string) *store.State {
		return decodeState(t, postTimer(t, s, cookie, "notes/add", fmt.Sprintf(`{"text":%q,"seen":%d}`, text, seen)), http.StatusOK)
	}
	first := add("  first  ")
	second := add("second")
	at := c.t.UnixMilli()
	if !slices.Equal(second.Timer.Notes, []timer.Note{{At: at, Text: "first"}, {At: at + 1, Text: "second"}}) || first.Revision != started.Revision+1 || second.Revision != first.Revision+1 {
		t.Fatalf("added notes = %+v, revision %d", second.Timer.Notes, second.Revision)
	}
	edit := fmt.Sprintf(`{"at":%d,"text":"edited","seen":%d}`, at, seen)
	edited := decodeState(t, postTimer(t, s, cookie, "notes/edit", edit), http.StatusOK)
	if !slices.Equal(edited.Timer.Notes, []timer.Note{{At: at, Text: "edited"}, {At: at + 1, Text: "second"}}) || edited.Revision != second.Revision+1 {
		t.Fatalf("edited notes = %+v, revision %d", edited.Timer.Notes, edited.Revision)
	}
	if again := decodeState(t, postTimer(t, s, cookie, "notes/edit", edit), http.StatusOK); again.Revision != edited.Revision {
		t.Fatal("identical edit raised revision")
	}
	remove := fmt.Sprintf(`{"at":%d,"seen":%d}`, at, seen)
	removed := decodeState(t, postTimer(t, s, cookie, "notes/remove", remove), http.StatusOK)
	if !slices.Equal(removed.Timer.Notes, []timer.Note{{At: at + 1, Text: "second"}}) || removed.Revision != edited.Revision+1 {
		t.Fatalf("remaining notes = %+v, revision %d", removed.Timer.Notes, removed.Revision)
	}
	for _, tc := range []struct{ path, body string }{{"notes/remove", remove}, {"notes/edit", edit}} {
		again := decodeState(t, postTimer(t, s, cookie, tc.path, tc.body), http.StatusOK)
		if again.Revision != removed.Revision || !slices.Equal(again.Timer.Notes, removed.Timer.Notes) {
			t.Fatalf("%s on unknown note changed state", tc.path)
		}
	}
}

func TestTimerNotesValidateTextAndCheckSeen(t *testing.T) {
	s, _, cookie, a, _ := timerFixture(t)
	started := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	seen := started.Timer.StartedAt
	for _, tc := range []struct{ path, payload string }{
		{"notes/add", `"text":"draft"`},
		{"notes/edit", `"at":1,"text":"draft"`},
		{"notes/remove", `"at":1`},
	} {
		t.Run(tc.path+"_stale", func(t *testing.T) {
			stale := staleState(t, postTimer(t, s, cookie, tc.path, `{`+tc.payload+`,"seen":null}`))
			if stale.Timer == nil || stale.Timer.StartedAt != seen || stale.Revision != started.Revision {
				t.Fatal("stale notes request changed the timer")
			}
		})
	}
	for _, tc := range []struct{ name, text string }{{"empty_after_trim", "  "}, {"1001_characters", strings.Repeat("é", 1001)}} {
		t.Run(tc.name, func(t *testing.T) {
			wantJSONError(t, postTimer(t, s, cookie, "notes/add", fmt.Sprintf(`{"text":%q,"seen":%d}`, tc.text, seen)), http.StatusUnprocessableEntity, "invalid_request")
			wantJSONError(t, postTimer(t, s, cookie, "notes/edit", fmt.Sprintf(`{"at":1,"text":%q,"seen":%d}`, tc.text, seen)), http.StatusUnprocessableEntity, "invalid_request")
		})
	}
	wantJSONError(t, postTimer(t, s, cookie, "notes/add", fmt.Sprintf(`{"at":1,"text":"forged","seen":%d}`, seen)), http.StatusBadRequest, "invalid_request")
	if got := getState(t, s, cookie); got.Revision != started.Revision || len(got.Timer.Notes) != 0 {
		t.Fatalf("rejected notes changed State: %+v", got)
	}
}

func TestTimerNotesReject1001stNote(t *testing.T) {
	s, c, cookie, a, _ := timerFixture(t)
	started := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	at := c.t.UnixMilli()
	seeded, stale, err := s.deps.Store.TimerOp(t.Context(), started.User.ID, at, time.UTC, store.StateOptions{}, &at, func(_ *store.Store, current *timer.Timer, _ *time.Location) (*timer.Timer, *timer.Session, bool, error) {
		next := *current
		next.Notes = make([]timer.Note, 999)
		for i := range next.Notes {
			next.Notes[i] = timer.Note{At: at + int64(i), Text: "seed note"}
		}
		return &next, nil, true, nil
	})
	if err != nil || stale {
		t.Fatalf("seed notes: stale=%t, err=%v", stale, err)
	}
	text := strings.Repeat("é", 1000)
	last := decodeState(t, postTimer(t, s, cookie, "notes/add", fmt.Sprintf(`{"text":%q,"seen":%d}`, " "+text+" ", at)), http.StatusOK)
	if len(last.Timer.Notes) != 1000 || last.Timer.Notes[999].Text != text || last.Revision != seeded.Revision+1 {
		t.Fatal("1000th note with 1000 characters was not accepted")
	}
	wantJSONError(t, postTimer(t, s, cookie, "notes/add", fmt.Sprintf(`{"text":"extra","seen":%d}`, at)), http.StatusUnprocessableEntity, "invalid_request")
	if got := getState(t, s, cookie); got.Revision != last.Revision || !slices.Equal(got.Timer.Notes, last.Timer.Notes) {
		t.Fatal("rejected 1001st note changed State")
	}
}
