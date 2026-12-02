package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
)

const (
	testEmail    = "qa@example.com"
	testPassword = "correct horse battery"
)

func addUser(t *testing.T, st *store.Store) *store.User {
	t.Helper()
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(context.Background(), testEmail, hash, 0)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func login(t *testing.T, h http.Handler, email, password string, mod ...func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(loginRequest{Email: email, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return do(t, h, http.MethodPost, "/api/login", "application/json", string(body), mod...)
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie in %v", cookieName, rec.Header().Values("Set-Cookie"))
	return nil
}

func withCookie(c *http.Cookie) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value}) }
}

// whoami is a test-only route behind requireUser.
func whoami(s *Server) http.Handler {
	return s.wrap(s.requireUser(func(w http.ResponseWriter, _ *http.Request, u *store.User) {
		writeJSON(w, http.StatusOK, map[string]string{"id": u.ID})
	}))
}

func TestLoginSetsSessionCookie(t *testing.T) {
	for _, secure := range []bool{false, true} {
		t.Run("secure="+strconv.FormatBool(secure), func(t *testing.T) {
			s, st, _ := newTestServer(t, func(d *Deps) { d.SecureCookies = secure })
			u := addUser(t, st)
			rec := login(t, s.Handler(), "  QA@Example.com ", testPassword)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body %q", rec.Code, rec.Body.String())
			}
			var got struct {
				User store.StateUser `json:"user"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.User.ID != u.ID || got.User.Email != testEmail {
				t.Errorf("user = %+v, want %s %s", got.User, u.ID, testEmail)
			}
			c := sessionCookie(t, rec)
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 90*24*60*60 || c.Secure != secure {
				t.Errorf("cookie = %+v, want HttpOnly Lax Path=/ Max-Age=7776000 Secure=%v", c, secure)
			}
			if rec := do(t, whoami(s), http.MethodGet, "/", "", "", withCookie(c)); rec.Code != http.StatusOK {
				t.Errorf("authenticated request status = %d, want 200", rec.Code)
			}
		})
	}
}

func TestWrongPasswordAndUnknownEmailAnswerAlike(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	addUser(t, st)
	wrong := login(t, s.Handler(), testEmail, "not the password")
	unknown := login(t, s.Handler(), "nobody@example.com", testPassword)
	wantJSONError(t, wrong, http.StatusUnauthorized, "invalid_credentials")
	wantJSONError(t, unknown, http.StatusUnauthorized, "invalid_credentials")
	if wrong.Body.String() != unknown.Body.String() {
		t.Errorf("bodies differ: %q vs %q", wrong.Body.String(), unknown.Body.String())
	}
	if len(wrong.Result().Cookies()) != 0 || len(unknown.Result().Cookies()) != 0 {
		t.Error("a failed login set a cookie")
	}
}

func TestFifthFailureIsThrottled(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	addUser(t, st)
	for i := 1; i <= 4; i++ {
		wantJSONError(t, login(t, s.Handler(), testEmail, "wrong password"), http.StatusUnauthorized, "invalid_credentials")
	}
	for i := 5; i <= 6; i++ {
		rec := login(t, s.Handler(), testEmail, "wrong password")
		wantJSONError(t, rec, http.StatusTooManyRequests, "too_many_attempts")
		if rec.Header().Get("Retry-After") == "" {
			t.Errorf("attempt %d: no Retry-After", i)
		}
	}
	// Even the right password is refused while blocked.
	wantJSONError(t, login(t, s.Handler(), testEmail, testPassword), http.StatusTooManyRequests, "too_many_attempts")
	c.t = c.t.Add(16 * time.Minute)
	if rec := login(t, s.Handler(), testEmail, testPassword); rec.Code != http.StatusOK {
		t.Errorf("after the window: status = %d, want 200", rec.Code)
	}
}

func TestThrottleByClientIP(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	from := func(addr string) func(*http.Request) { return func(r *http.Request) { r.RemoteAddr = addr } }
	emails := []string{"a@x.io", "b@x.io", "c@x.io", "d@x.io", "e@x.io"}
	for _, e := range emails[:4] {
		wantJSONError(t, login(t, s.Handler(), e, "wrong password", from("198.51.100.7:1000")), http.StatusUnauthorized, "invalid_credentials")
	}
	wantJSONError(t, login(t, s.Handler(), emails[4], "wrong password", from("198.51.100.7:2000")), http.StatusTooManyRequests, "too_many_attempts")
	// Another client is not affected.
	wantJSONError(t, login(t, s.Handler(), "f@x.io", "wrong password", from("203.0.113.9:1000")), http.StatusUnauthorized, "invalid_credentials")
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		trust bool
		xff   []string
		want  string
	}{
		{false, nil, "192.0.2.1"},
		{false, []string{"203.0.113.5"}, "192.0.2.1"},
		{true, nil, "192.0.2.1"},
		{true, []string{"203.0.113.5"}, "203.0.113.5"},
		{true, []string{"10.0.0.1, 203.0.113.5"}, "203.0.113.5"},
		{true, []string{"10.0.0.1", "10.0.0.2, 203.0.113.6"}, "203.0.113.6"},
	}
	for _, tc := range cases {
		s, _, _ := newTestServer(t, func(d *Deps) { d.TrustProxyHeaders = tc.trust })
		r := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		r.RemoteAddr = "192.0.2.1:5555"
		for _, v := range tc.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := s.clientIP(r); got != tc.want {
			t.Errorf("trust=%v xff=%q: clientIP = %q, want %q", tc.trust, tc.xff, got, tc.want)
		}
	}
}

func TestLogoutClearsCookieAndEndsLogin(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	addUser(t, st)
	c := sessionCookie(t, login(t, s.Handler(), testEmail, testPassword))
	rec := do(t, s.Handler(), http.MethodPost, "/api/logout", "", "", withCookie(c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", rec.Code)
	}
	cleared := sessionCookie(t, rec)
	if cleared.Value != "" || cleared.MaxAge >= 0 {
		t.Errorf("logout cookie = %+v, want an empty value and Max-Age<0", cleared)
	}
	wantJSONError(t, do(t, whoami(s), http.MethodGet, "/", "", "", withCookie(c)), http.StatusUnauthorized, "unauthorized")
	// Without a cookie logout still answers 204.
	if rec := do(t, s.Handler(), http.MethodPost, "/api/logout", "", ""); rec.Code != http.StatusNoContent {
		t.Errorf("logout without cookie = %d, want 204", rec.Code)
	}
}

func TestRequireUserRejectsMissingOrBadCookie(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	wantJSONError(t, do(t, whoami(s), http.MethodGet, "/", "", ""), http.StatusUnauthorized, "unauthorized")
	for _, v := range []string{"!!not base64!!", "AAAA"} {
		wantJSONError(t, do(t, whoami(s), http.MethodGet, "/", "", "", withCookie(&http.Cookie{Name: cookieName, Value: v})), http.StatusUnauthorized, "unauthorized")
	}
}

func TestLoginIsExtendedUnder89DaysLeft(t *testing.T) {
	s, st, c := newTestServer(t, nil)
	addUser(t, st)
	cookie := sessionCookie(t, login(t, s.Handler(), testEmail, testPassword))

	// 12 hours in, over 89 days are left: no extension, no cookie.
	c.t = c.t.Add(12 * time.Hour)
	rec := do(t, whoami(s), http.MethodGet, "/", "", "", withCookie(cookie))
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("fresh login: status %d cookies %v, want 200 and none", rec.Code, rec.Result().Cookies())
	}

	// 2 days in, under 89 days are left: extended and re-sent.
	c.t = c.t.Add(36 * time.Hour)
	rec = do(t, whoami(s), http.MethodGet, "/", "", "", withCookie(cookie))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	resent := sessionCookie(t, rec)
	if resent.Value != cookie.Value || resent.MaxAge != 90*24*60*60 {
		t.Errorf("re-sent cookie = %+v, want the same token with Max-Age 90 days", resent)
	}

	// The original expiry was 90 days after login; past it the extended
	// login still works, and it dies 90 days after the extension.
	c.t = c.t.Add(89 * 24 * time.Hour)
	if rec := do(t, whoami(s), http.MethodGet, "/", "", "", withCookie(cookie)); rec.Code != http.StatusOK {
		t.Fatalf("after the original expiry: status = %d, want 200", rec.Code)
	}
	c.t = c.t.Add(91 * 24 * time.Hour)
	wantJSONError(t, do(t, whoami(s), http.MethodGet, "/", "", "", withCookie(cookie)), http.StatusUnauthorized, "unauthorized")
}

func TestLoginRejectsMalformedBody(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	for _, body := range []string{`not json`, `{"email":"a","password":"b","x":1}`, `{"email":"a","password":"b"}{}`} {
		wantJSONError(t, do(t, s.Handler(), http.MethodPost, "/api/login", "application/json", body), http.StatusBadRequest, "invalid_request")
	}
	big := `{"email":"a@b.c","password":"` + strings.Repeat("x", 70<<10) + `"}`
	wantJSONError(t, do(t, s.Handler(), http.MethodPost, "/api/login", "application/json", big), http.StatusBadRequest, "invalid_request")
}
