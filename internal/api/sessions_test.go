package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

func TestSessionsRange(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	u, cookie := signedIn(t, s, st)
	ctx := t.Context()
	base := c.t.Add(-3 * time.Hour).UnixMilli()
	for _, start := range []int64{base - 1, base, base + 1000, base + 2000} {
		if err := st.UpsertSession(ctx, u.ID, &timer.Session{Start: start, End: start + 500, TotalMs: 500, ProjectID: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	running := c.t.Add(-10 * time.Minute).UnixMilli()
	if err := st.PutTimer(ctx, u.ID, &timer.Timer{ProjectID: "q", StartedAt: running, ResumedAt: running}); err != nil {
		t.Fatal(err)
	}
	get := func(from, to int64) []*store.StateSession {
		t.Helper()
		rec := do(t, s.Handler(), http.MethodGet, "/api/sessions?from="+strconv.FormatInt(from, 10)+"&to="+strconv.FormatInt(to, 10), "", "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d %q", rec.Code, rec.Body.String())
		}
		var body struct {
			Sessions []*store.StateSession `json:"sessions"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Sessions == nil {
			t.Fatalf("body %q: %v", rec.Body.String(), err)
		}
		return body.Sessions
	}
	got := get(base, base+2000)
	if len(got) != 2 || got[0].Start != base || got[1].Start != base+1000 || got[0].ID != strconv.FormatInt(base, 10) || got[0].Live {
		t.Fatalf("sessions = %+v", got)
	}
	got = get(base, c.t.UnixMilli())
	last := got[len(got)-1]
	if len(got) != 4 || !last.Live || last.Start != running || last.TotalMs != 600000 || last.ProjectID != "q" {
		t.Fatalf("sessions = %+v, last %+v", got, last)
	}
	if got := get(0, 1); len(got) != 0 {
		t.Fatalf("empty range = %+v", got)
	}
}

func TestSessionsBadRange(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	for _, q := range []string{"", "?to=5", "?from=x&to=5", "?from=1&to=", "?from=1.5&to=5"} {
		wantJSONError(t, do(t, s.Handler(), http.MethodGet, "/api/sessions"+q, "", "", cookie), http.StatusBadRequest, "invalid_request")
	}
	wantJSONError(t, do(t, s.Handler(), http.MethodGet, "/api/sessions?from=1&to=2", "", ""), http.StatusUnauthorized, "unauthorized")
}
