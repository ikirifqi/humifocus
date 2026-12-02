package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
)

func timerFixture(t *testing.T) (*Server, *clock, func(*http.Request), string, string) {
	t.Helper()
	s, st, c := newTestServer(t, nil)
	u, cookie := signedIn(t, s, st)
	a, err := st.CreateProject(t.Context(), u.ID, "A", "#112233", c.t.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateProject(t.Context(), u.ID, "B", "#334455", c.t.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return s, c, cookie, a.ID, b.ID
}

func postTimer(t *testing.T, s *Server, cookie func(*http.Request), path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, s.Handler(), http.MethodPost, "/api/timer/"+path, "application/json", body, cookie)
}

func startBody(project, seen string) string {
	return fmt.Sprintf(`{"projectId":%q,"seen":%s}`, project, seen)
}

func staleState(t *testing.T, rec *httptest.ResponseRecorder) *store.State {
	t.Helper()
	var payload struct {
		Error string       `json:"error"`
		State *store.State `json:"state"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict || payload.Error != "stale_timer" || payload.State == nil {
		t.Fatalf("want 409 stale_timer with State; got %d %s", rec.Code, rec.Body.String())
	}
	return payload.State
}

func TestTimerStartNullSeenAndStaleReplay(t *testing.T) {
	s, c, cookie, a, b := timerFixture(t)
	before := getState(t, s, cookie)
	wantJSONError(t, postTimer(t, s, cookie, "start", fmt.Sprintf(`{"projectId":%q}`, a)), http.StatusBadRequest, "invalid_request")
	started := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	if started.Timer == nil || started.Timer.ProjectID != a || started.Timer.StartedAt != c.t.UnixMilli() || started.Timer.ResumedAt != c.t.UnixMilli() || started.Timer.Paused || started.Timer.Acc != 0 || started.Timer.Notes == nil || len(started.Timer.Notes) != 0 || started.Revision != before.Revision+1 {
		t.Fatalf("start returned %+v, timer %+v", started, started.Timer)
	}
	stale := staleState(t, postTimer(t, s, cookie, "start", startBody(b, "null")))
	if !reflect.DeepEqual(stale, started) || !reflect.DeepEqual(getState(t, s, cookie), started) {
		t.Fatalf("stale replay changed state: %+v", stale)
	}
	seen := fmt.Sprint(started.Timer.StartedAt)
	same := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, seen)), http.StatusOK)
	if !reflect.DeepEqual(same, started) {
		t.Fatalf("same project changed state: %+v", same)
	}
	wantJSONError(t, postTimer(t, s, cookie, "start", startBody("missing", seen)), http.StatusNotFound, "not_found")
}

func TestTimerSwitchSessionLength(t *testing.T) {
	for _, tc := range []struct {
		name  string
		took  time.Duration
		total int64
	}{
		{"ten_minutes", 10 * time.Minute, 600000},
		{"under_one_second", 999 * time.Millisecond, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c, cookie, a, b := timerFixture(t)
			first := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
			c.t = c.t.Add(tc.took)
			next := decodeState(t, postTimer(t, s, cookie, "start", startBody(b, fmt.Sprint(first.Timer.StartedAt))), http.StatusOK)
			if next.Timer == nil || next.Timer.ProjectID != b || next.Timer.StartedAt != c.t.UnixMilli() || next.Revision != first.Revision+1 {
				t.Fatalf("switch state = %+v, timer %+v", next, next.Timer)
			}
			if tc.total == 0 {
				if len(next.Sessions) != 0 {
					t.Fatalf("short switch wrote sessions: %+v", next.Sessions)
				}
			} else if len(next.Sessions) != 1 || next.Sessions[0].ProjectID != a || next.Sessions[0].TotalMs != tc.total {
				t.Fatalf("switch sessions = %+v, want one of %dms", next.Sessions, tc.total)
			}
		})
	}
}

func TestTimerPauseResumeExcludesPausedTime(t *testing.T) {
	s, c, cookie, a, b := timerFixture(t)
	first := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	seen := fmt.Sprint(first.Timer.StartedAt)
	c.t = c.t.Add(5 * time.Minute)
	pause := fmt.Sprintf(`{"paused":true,"seen":%s}`, seen)
	paused := decodeState(t, postTimer(t, s, cookie, "pause", pause), http.StatusOK)
	if !paused.Timer.Paused || paused.Timer.Acc != 300000 || paused.Revision != first.Revision+1 {
		t.Fatalf("paused = %+v, revision %d", paused.Timer, paused.Revision)
	}
	c.t = c.t.Add(5 * time.Minute)
	stillPaused := decodeState(t, postTimer(t, s, cookie, "pause", pause), http.StatusOK)
	if !reflect.DeepEqual(stillPaused.Timer, paused.Timer) || stillPaused.Revision != paused.Revision {
		t.Fatalf("pause while paused changed State: %+v", stillPaused)
	}
	resumed := decodeState(t, postTimer(t, s, cookie, "pause", fmt.Sprintf(`{"paused":false,"seen":%s}`, seen)), http.StatusOK)
	if resumed.Timer.Paused || resumed.Timer.ResumedAt != c.t.UnixMilli() || resumed.Revision != paused.Revision+1 {
		t.Fatalf("resumed = %+v, revision %d", resumed.Timer, resumed.Revision)
	}
	c.t = c.t.Add(5 * time.Minute)
	next := decodeState(t, postTimer(t, s, cookie, "start", startBody(b, seen)), http.StatusOK)
	if len(next.Sessions) != 1 || next.Sessions[0].TotalMs != 600000 {
		t.Fatalf("switch after resume = %+v, want one 600000ms session", next.Sessions)
	}
}

func TestTimerPauseStaleSeenAfterMidnightRollover(t *testing.T) {
	s, c, cookie, a, _ := timerFixture(t)
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	c.t = midnight.Add(-time.Minute)
	first := decodeState(t, postTimer(t, s, cookie, "start", startBody(a, "null")), http.StatusOK)
	c.t = midnight.Add(time.Minute)
	stale := staleState(t, postTimer(t, s, cookie, "pause", fmt.Sprintf(`{"paused":true,"seen":%d}`, first.Timer.StartedAt)))
	if stale.Timer != nil || stale.Revision != first.Revision+1 || len(stale.Sessions) != 1 || stale.Sessions[0].End != midnight.UnixMilli() || stale.Sessions[0].TotalMs != 60000 {
		t.Fatalf("rollover conflict = %+v, want timer cleared and session closed at midnight", stale)
	}
	if !reflect.DeepEqual(getState(t, s, cookie), stale) {
		t.Fatal("rollover from stale request was not committed")
	}
}

func TestTimerTwoStartsRacingWithSameSeen(t *testing.T) {
	s, _, cookie, a, b := timerFixture(t)
	before := getState(t, s, cookie)
	gate := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, project := range []string{a, b} {
		go func() {
			<-gate
			results <- postTimer(t, s, cookie, "start", startBody(project, "null"))
		}()
	}
	close(gate)
	x, y := <-results, <-results
	if x.Code == http.StatusConflict {
		x, y = y, x
	}
	winner := decodeState(t, x, http.StatusOK)
	loser := staleState(t, y)
	if winner.Timer == nil || winner.Revision != before.Revision+1 || len(winner.Sessions) != 0 || !reflect.DeepEqual(winner, loser) || !reflect.DeepEqual(winner, getState(t, s, cookie)) {
		t.Fatalf("racing responses: winner %+v, loser %+v", winner, loser)
	}
}
