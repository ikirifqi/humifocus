package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/store"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestServer(t *testing.T, mutate func(*Deps)) (*Server, *store.Store, *clock) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	deps := Deps{Store: st, Now: c.now, Location: time.UTC}
	if mutate != nil {
		mutate(&deps)
	}
	return New(deps), st, c
}

func newTextLogger(w io.Writer) *slog.Logger { return slog.New(slog.NewTextHandler(w, nil)) }

func do(t *testing.T, h http.Handler, method, target, contentType, body string, mod ...func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, m := range mod {
		m(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func wantJSONError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if got, want := strings.TrimSpace(rec.Body.String()), `{"error":"`+code+`"}`; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		wantJSONError(t, do(t, s.Handler(), method, "/api/nope", "", ""), http.StatusNotFound, "not_found")
	}
}

func TestNonAPIPathGoesToFrontend(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	rec := do(t, s.Handler(), http.MethodGet, "/projects", "", "")
	if rec.Code == http.StatusNotFound || strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("GET /projects = %d %q, want the frontend handler", rec.Code, rec.Body.String())
	}
}

func TestCrossSiteRequestIsForbidden(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	rec := do(t, s.Handler(), http.MethodPost, "/api/login", "application/json", `{}`, func(r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	})
	wantJSONError(t, rec, http.StatusForbidden, "forbidden")
}

func TestBodyWithoutJSONContentTypeIs415(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		rec := do(t, s.Handler(), http.MethodPost, "/api/login", ct, `{"email":"a@b.c","password":"x"}`)
		wantJSONError(t, rec, http.StatusUnsupportedMediaType, "unsupported_media_type")
	}
}

func TestBodyOverLimitIs400(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	h := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v map[string]string
		if decode(w, r, &v) {
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	big := `{"a":"` + strings.Repeat("x", 70<<10) + `"}`
	wantJSONError(t, do(t, h, http.MethodPost, "/x", "application/json; charset=utf-8", big), http.StatusBadRequest, "invalid_request")
	if rec := do(t, h, http.MethodPost, "/x", "application/json", `{"a":"b"}`); rec.Code != http.StatusNoContent {
		t.Errorf("small body status = %d, want 204", rec.Code)
	}
}

func TestProjectRequestTrailingJSON(t *testing.T) {
	s, st, _ := newTestServer(t, nil)
	_, cookie := signedIn(t, s, st)
	const body = `{"name":"Project","color":"#123456"}`
	for _, tc := range []struct {
		name   string
		suffix string
		status int
	}{
		{"extra closing brace", "}", http.StatusBadRequest},
		{"extra closing bracket", "]", http.StatusBadRequest},
		{"second value", `{}`, http.StatusBadRequest},
		{"whitespace", " \t\r\n", http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, s.Handler(), http.MethodPost, "/api/projects", "application/json", body+tc.suffix, cookie)
			if tc.status == http.StatusBadRequest {
				wantJSONError(t, rec, tc.status, "invalid_request")
			} else if rec.Code != tc.status {
				t.Errorf("status = %d, want %d (body %q)", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
}

func TestPanicBecomesJSON500AndIsLogged(t *testing.T) {
	var logs bytes.Buffer
	s, _, _ := newTestServer(t, nil)
	s.log = newTextLogger(&logs)
	h := s.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	wantJSONError(t, do(t, h, http.MethodGet, "/x", "", ""), http.StatusInternalServerError, "internal_error")
	if !strings.Contains(logs.String(), "handler panic") || !strings.Contains(logs.String(), "status=500") {
		t.Errorf("logs = %q, want the panic and a status=500 request line", logs.String())
	}
}

func TestRequestLogOmitsBodyAndCookies(t *testing.T) {
	var logs bytes.Buffer
	s, _, _ := newTestServer(t, nil)
	s.log = newTextLogger(&logs)
	h := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	do(t, h, http.MethodPost, "/x?secret=q", "application/json", `{"password":"hunter2hunter2"}`, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "humifocus_session", Value: "tokenvalue"})
	})
	out := logs.String()
	for _, want := range []string{"method=POST", "path=/x", "status=418", "duration="} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q lacks %q", out, want)
		}
	}
	for _, secret := range []string{"hunter2", "tokenvalue", "secret=q"} {
		if strings.Contains(out, secret) {
			t.Errorf("log %q leaks %q", out, secret)
		}
	}
}
