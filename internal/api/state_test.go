package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
	"github.com/ikirifqi/humifocus/internal/timer"
)

// signedIn adds the test user, signs in and returns a request modifier that
// carries its cookie.
func signedIn(t *testing.T, s *Server, st *store.Store) (*store.User, func(*http.Request)) {
	t.Helper()
	u := addUser(t, st)
	rec := login(t, s.Handler(), testEmail, testPassword)
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d %q", rec.Code, rec.Body.String())
	}
	return u, withCookie(sessionCookie(t, rec))
}

func decodeState(t *testing.T, rec *httptest.ResponseRecorder, status int) *store.State {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	var st store.State
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return &st
}

func getState(t *testing.T, s *Server, cookie func(*http.Request)) *store.State {
	t.Helper()
	return decodeState(t, do(t, s.Handler(), http.MethodGet, "/api/state", "", "", cookie), http.StatusOK)
}

func TestStateOfNewUser(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	u, cookie := signedIn(t, s, st)
	rec := do(t, s.Handler(), http.MethodGet, "/api/state", "", "", cookie)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"timer": "null", "projects": "[]", "sessions": "[]", "plan": `{"day":"2026-12-01","checklists":[]}`} {
		if string(raw[key]) != want {
			t.Errorf("%s = %s, want %s", key, raw[key], want)
		}
	}
	// The optional feature leaves no trace while it is off.
	for _, key := range []string{"features", "city"} {
		if _, ok := raw[key]; ok {
			t.Errorf("state has %q while the optional feature is off: %s", key, raw[key])
		}
	}
	got := decodeState(t, rec, http.StatusOK)
	if got.Now != c.t.UnixMilli() || got.User.ID != u.ID || got.User.Email != testEmail || got.User.Timezone != "UTC" || got.Version == "" {
		t.Fatalf("state = %+v", got)
	}
}

func TestLoginAnswersState(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	u := addUser(t, st)
	rec := login(t, s.Handler(), testEmail, testPassword)
	got := decodeState(t, rec, http.StatusOK)
	if got.User.ID != u.ID || got.Projects == nil || got.Timer != nil {
		t.Fatalf("login state = %+v", got)
	}
	if again := getState(t, s, withCookie(sessionCookie(t, rec))); again.Revision != got.Revision || again.User != got.User {
		t.Fatalf("state after login = %+v, want %+v", again, got)
	}
}

func TestStateNeedsCookie(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	wantJSONError(t, do(t, s.Handler(), http.MethodGet, "/api/state", "", ""), http.StatusUnauthorized, "unauthorized")
}

func TestTimezone(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	for _, tz := range []string{"Mars/Olympus", "", "Local"} {
		wantJSONError(t, do(t, s.Handler(), http.MethodPut, "/api/timezone", "application/json", `{"timezone":"`+tz+`"}`, cookie), http.StatusUnprocessableEntity, "invalid_request")
	}
	before := getState(t, s, cookie)
	got := decodeState(t, do(t, s.Handler(), http.MethodPut, "/api/timezone", "application/json", `{"timezone":"Asia/Jakarta"}`, cookie), http.StatusOK)
	if got.User.Timezone != "Asia/Jakarta" || got.Revision != before.Revision+1 {
		t.Fatalf("state = %+v", got)
	}
	if again := getState(t, s, cookie); again.User.Timezone != "Asia/Jakarta" {
		t.Fatalf("stored timezone = %q", again.User.Timezone)
	}
}

// The server zone is UTC; only the user's Jakarta zone makes 00:05 a new day.
func TestStateRollsOverAtUserMidnight(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	u, cookie := signedIn(t, s, st)
	do(t, s.Handler(), http.MethodPut, "/api/timezone", "application/json", `{"timezone":"Asia/Jakarta"}`, cookie)
	jkt, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 23, 50, 0, 0, jkt)
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, jkt)
	if err := st.PutTimer(t.Context(), u.ID, &timer.Timer{ProjectID: "p", StartedAt: start.UnixMilli(), ResumedAt: start.UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	c.t = midnight.Add(5 * time.Minute)
	before, err := st.Revisions(t.Context(), []string{u.ID})
	if err != nil {
		t.Fatal(err)
	}
	got := getState(t, s, cookie)
	if got.Revision != before[u.ID]+1 || got.Timer != nil || len(got.Sessions) != 1 || got.Sessions[0].End != midnight.UnixMilli() || got.Sessions[0].ID != strconv.FormatInt(start.UnixMilli(), 10) {
		t.Fatalf("state = %+v sessions %+v", got, got.Sessions)
	}
}

func TestCityNeedsPrayerFeatures(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	wantJSONError(t, do(t, s.Handler(), http.MethodPut, "/api/city", "application/json", `{"city":"Jakarta"}`, cookie), http.StatusNotFound, "not_found")
	wantJSONError(t, do(t, s.Handler(), http.MethodPut, "/api/city", "application/json", `{"city":"Jakarta"}`), http.StatusNotFound, "not_found")
}

func TestCity(t *testing.T) {
	s, st, _ := newTestServer(t, func(d *Deps) { d.EnablePrayerFeatures = true })
	_, cookie := signedIn(t, s, st)
	if got := getState(t, s, cookie); got.Features == nil || !got.Features.Prayer || got.City != nil {
		t.Fatalf("state = %+v", got)
	}
	for _, city := range []string{"  ", strings.Repeat("a", 101)} {
		wantJSONError(t, do(t, s.Handler(), http.MethodPut, "/api/city", "application/json", `{"city":"`+city+`"}`, cookie), http.StatusUnprocessableEntity, "invalid_request")
	}
	got := decodeState(t, do(t, s.Handler(), http.MethodPut, "/api/city", "application/json", `{"city":" Jakarta "}`, cookie), http.StatusOK)
	if got.City == nil || *got.City != "Jakarta" {
		t.Fatalf("city = %v", got.City)
	}
	if again := getState(t, s, cookie); again.City == nil || *again.City != "Jakarta" {
		t.Fatalf("stored city = %v", again.City)
	}
}

// Every write raises the revision by exactly one; reads leave it alone.
func TestRevisionRisesOncePerWrite(t *testing.T) {
	s, st, c := newTestServer(t, func(d *Deps) { d.EnablePrayerFeatures = true })
	u, cookie := signedIn(t, s, st)
	rev := getState(t, s, cookie).Revision
	writes := []struct{ method, target, body string }{
		{http.MethodPost, "/api/projects", `{"name":"a","color":"#000000"}`},
		{http.MethodPut, "/api/timezone", `{"timezone":"Asia/Jakarta"}`},
		{http.MethodPut, "/api/city", `{"city":"Bandung"}`},
	}
	for _, wr := range writes {
		c.t = c.t.Add(time.Second)
		rec := do(t, s.Handler(), wr.method, wr.target, "application/json", wr.body, cookie)
		got := decodeState(t, rec, rec.Code)
		if got.Revision != rev+1 || got.Now != c.t.UnixMilli() {
			t.Fatalf("%s %s: revision %d after %d, now %d", wr.method, wr.target, got.Revision, rev, got.Now)
		}
		rev = got.Revision
		if read := getState(t, s, cookie); read.Revision != rev {
			t.Fatalf("read revision %d, want %d", read.Revision, rev)
		}
	}
	// A session 92 days old leaves State but still counts in loggedMs.
	p := getState(t, s, cookie).Projects[0]
	old := c.t.AddDate(0, 0, -92).UnixMilli()
	if err := st.UpsertSession(t.Context(), u.ID, &timer.Session{Start: old, End: old + 5000, TotalMs: 5000, ProjectID: p.ID}); err != nil {
		t.Fatal(err)
	}
	if got := getState(t, s, cookie); len(got.Sessions) != 0 || got.Projects[0].LoggedMs != 5000 {
		t.Fatalf("sessions %+v projects %+v", got.Sessions, got.Projects)
	}
}
