package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	for key, want := range map[string]string{"timer": "null", "city": "null", "projects": "[]", "sessions": "[]", "features": `{"prayer":false}`} {
		if string(raw[key]) != want {
			t.Errorf("%s = %s, want %s", key, raw[key], want)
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
