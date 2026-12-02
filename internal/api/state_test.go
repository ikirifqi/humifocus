package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ikirifqi/humifocus/internal/store"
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
