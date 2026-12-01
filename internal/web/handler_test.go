package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

const indexBody = "<!doctype html><html><body>humifocus</body></html>"

// built returns a filesystem shaped like a SvelteKit build output, so the
// handler can be tested without running the real frontend build.
func built() fstest.MapFS {
	return fstest.MapFS{
		"index.html":               {Data: []byte(indexBody)},
		"_app/immutable/x.js":      {Data: []byte("console.log('immutable')")},
		"manifest.webmanifest":     {Data: []byte(`{"name":"humifocus"}`)},
		"a.woff2":                  {Data: []byte("wOFF2")},
		"service-worker.js":        {Data: []byte("self.skipWaiting()")},
		"favicon.ico":              {Data: []byte("favicon")},
		"_app/immutable/notes.txt": {Data: []byte("release notes")},
	}
}

func get(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestImmutableAssetsAreCachedForever(t *testing.T) {
	h := Handler(built())
	rec := get(t, h, http.MethodGet, "/_app/immutable/x.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q, want %q", got, "public, max-age=31536000, immutable")
	}
}

func TestShellAndServiceWorkerAreNoCache(t *testing.T) {
	h := Handler(built())
	for _, target := range []string{"/", "/service-worker.js"} {
		rec := get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want %d", target, rec.Code, http.StatusOK)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: Cache-Control = %q, want %q", target, got, "no-cache")
		}
	}
}

func TestUnknownPathServesIndexForSPARouting(t *testing.T) {
	h := Handler(built())
	rec := get(t, h, http.MethodGet, "/analytics")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != indexBody {
		t.Errorf("body = %q, want the index body", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want %q", got, "no-cache")
	}
}

func TestAPIPathsNeverServeTheShell(t *testing.T) {
	h := Handler(built())
	for _, target := range []string{"/api/nope", "/api/"} {
		rec := get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want %d", target, rec.Code, http.StatusNotFound)
		}
		if got := rec.Body.String(); got != `{"error":"not_found"}` {
			t.Errorf("%s: body = %q, want %q", target, got, `{"error":"not_found"}`)
		}
		if got := rec.Header().Get("Content-Type"); got != "application/json" {
			t.Errorf("%s: Content-Type = %q, want %q", target, got, "application/json")
		}
	}
}

func TestMethodsOtherThanGetAndHeadAreRejected(t *testing.T) {
	h := Handler(built())
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := get(t, h, method, "/")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status = %d, want %d", method, rec.Code, http.StatusMethodNotAllowed)
		}
		if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
			t.Errorf("%s: Allow = %q, want %q", method, got, "GET, HEAD")
		}
	}
}

func TestHeadServesHeadersWithoutBody(t *testing.T) {
	h := Handler(built())
	rec := get(t, h, http.MethodHead, "/_app/immutable/x.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != "" {
		t.Errorf("HEAD body = %q, want empty", got)
	}
}

func TestRegisteredMIMETypes(t *testing.T) {
	h := Handler(built())
	cases := []struct {
		target string
		want   string
	}{
		{"/manifest.webmanifest", "application/manifest+json"},
		{"/a.woff2", "font/woff2"},
		{"/favicon.ico", "image/x-icon"},
		{"/_app/immutable/notes.txt", "text/plain; charset=utf-8"},
	}
	for _, tc := range cases {
		rec := get(t, h, http.MethodGet, tc.target)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want %d", tc.target, rec.Code, http.StatusOK)
		}
		if got := rec.Header().Get("Content-Type"); got != tc.want {
			t.Errorf("%s: Content-Type = %q, want %q", tc.target, got, tc.want)
		}
	}
}

func TestMissingIndexIsServiceUnavailable(t *testing.T) {
	h := Handler(fstest.MapFS{})
	for _, target := range []string{"/", "/analytics"} {
		rec := get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status = %d, want %d", target, rec.Code, http.StatusServiceUnavailable)
		}
		if got := rec.Body.String(); got != "frontend not built: run make frontend\n" {
			t.Errorf("%s: body = %q, want the not-built message", target, got)
		}
	}
}
