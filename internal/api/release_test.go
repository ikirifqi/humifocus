package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"testing"

	"github.com/ikirifqi/humifocus/internal/release"
	"github.com/ikirifqi/humifocus/internal/version"
)

// fakeUpdater answers Check and Update from its fields. When started is set,
// Update signals on it and then waits for proceed.
type fakeUpdater struct {
	enabled  bool
	check    release.Check
	checkErr error
	updated  string
	err      error
	started  chan struct{}
	proceed  chan struct{}
}

func (f *fakeUpdater) Enabled() bool { return f.enabled }

func (f *fakeUpdater) Check(context.Context) (release.Check, error) { return f.check, f.checkErr }

func (f *fakeUpdater) Update(context.Context) (string, error) {
	if f.started != nil {
		f.started <- struct{}{}
		<-f.proceed
	}
	return f.updated, f.err
}

func newReleaseServer(t *testing.T, u *fakeUpdater, restarts *int) (http.Handler, func(*http.Request)) {
	t.Helper()
	s, st, _ := newTestServer(t, func(d *Deps) {
		if u != nil {
			d.Updater = u
		}
		d.Restart = func() { *restarts++ }
	})
	_, cookie := signedIn(t, s, st)
	return s.Handler(), cookie
}

func TestReleaseRoutesNeedASignedInUser(t *testing.T) {
	var restarts int
	h, _ := newReleaseServer(t, &fakeUpdater{enabled: true}, &restarts)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/release"},
		{http.MethodPost, "/api/release/check"},
		{http.MethodPost, "/api/release/update"},
	} {
		wantJSONError(t, do(t, h, tc.method, tc.path, "", ""), http.StatusUnauthorized, "unauthorized")
	}
}

func TestReleaseInfo(t *testing.T) {
	var restarts int
	for _, tc := range []struct {
		name    string
		updater *fakeUpdater
		enabled bool
	}{
		{"no updater", nil, false},
		{"no key", &fakeUpdater{enabled: false}, false},
		{"enabled", &fakeUpdater{enabled: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cookie := newReleaseServer(t, tc.updater, &restarts)
			rec := do(t, h, http.MethodGet, "/api/release", "", "", cookie)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d %q", rec.Code, rec.Body.String())
			}
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{
				"version": version.Version, "os": runtime.GOOS, "arch": runtime.GOARCH,
				"enabled": tc.enabled, "updating": false, "last_check": nil,
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("GET /api/release = %v, want %v", got, want)
			}
		})
	}
}

func TestReleaseDisabled(t *testing.T) {
	var restarts int
	h, cookie := newReleaseServer(t, &fakeUpdater{enabled: false}, &restarts)
	for _, path := range []string{"/api/release/check", "/api/release/update"} {
		wantJSONError(t, do(t, h, http.MethodPost, path, "", "", cookie), http.StatusConflict, "updates_disabled")
	}
	if restarts != 0 {
		t.Errorf("restarts = %d, want 0", restarts)
	}
}

func TestReleaseCheck(t *testing.T) {
	var restarts int
	u := &fakeUpdater{enabled: true, check: release.Check{Current: "1.2.0", Latest: "1.3.0", Available: true}}
	h, cookie := newReleaseServer(t, u, &restarts)
	rec := do(t, h, http.MethodPost, "/api/release/check", "", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %q", rec.Code, rec.Body.String())
	}
	const want = `{"current_version":"1.2.0","latest_version":"1.3.0","update_available":true,"checked_at":1796126400000}`
	if got := rec.Body.String(); got != want+"\n" {
		t.Errorf("check = %s, want %s", got, want)
	}
	var info struct {
		LastCheck json.RawMessage `json:"last_check"`
	}
	if err := json.Unmarshal(do(t, h, http.MethodGet, "/api/release", "", "", cookie).Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if string(info.LastCheck) != want {
		t.Errorf("last_check = %s, want %s", info.LastCheck, want)
	}
}

func TestReleaseRegistryFailures(t *testing.T) {
	var restarts int
	broken := fmt.Errorf("%w: GET x answered 500", release.ErrUnavailable)
	h, cookie := newReleaseServer(t, &fakeUpdater{enabled: true, checkErr: broken, err: broken}, &restarts)
	wantJSONError(t, do(t, h, http.MethodPost, "/api/release/check", "", "", cookie), http.StatusBadGateway, "release_unavailable")
	wantJSONError(t, do(t, h, http.MethodPost, "/api/release/update", "", "", cookie), http.StatusBadGateway, "update_failed")
	if restarts != 0 {
		t.Errorf("restarts = %d, want 0", restarts)
	}
}

func TestReleaseUpdateUpToDate(t *testing.T) {
	var restarts int
	for _, err := range []error{release.ErrUpToDate, release.ErrDowngrade} {
		h, cookie := newReleaseServer(t, &fakeUpdater{enabled: true, err: err}, &restarts)
		wantJSONError(t, do(t, h, http.MethodPost, "/api/release/update", "", "", cookie), http.StatusConflict, "up_to_date")
	}
	if restarts != 0 {
		t.Errorf("restarts = %d, want 0", restarts)
	}
}

func TestReleaseUpdateInstallsThenRestarts(t *testing.T) {
	var restarts int
	h, cookie := newReleaseServer(t, &fakeUpdater{enabled: true, updated: "1.3.0"}, &restarts)
	rec := do(t, h, http.MethodPost, "/api/release/update", "", "", cookie)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"restarting":true,"version":"1.3.0"}`+"\n" {
		t.Fatalf("update = %d %q", rec.Code, rec.Body.String())
	}
	if restarts != 1 {
		t.Errorf("restarts = %d, want 1", restarts)
	}
}

func TestReleaseUpdateOneAtATime(t *testing.T) {
	var restarts int
	u := &fakeUpdater{enabled: true, updated: "1.3.0", started: make(chan struct{}), proceed: make(chan struct{})}
	h, cookie := newReleaseServer(t, u, &restarts)

	first := make(chan int, 1)
	go func() { first <- do(t, h, http.MethodPost, "/api/release/update", "", "", cookie).Code }()
	<-u.started

	wantJSONError(t, do(t, h, http.MethodPost, "/api/release/update", "", "", cookie), http.StatusConflict, "update_in_progress")
	var info struct{ Updating bool }
	if err := json.Unmarshal(do(t, h, http.MethodGet, "/api/release", "", "", cookie).Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if !info.Updating {
		t.Error("updating = false during an update")
	}

	close(u.proceed)
	if code := <-first; code != http.StatusOK {
		t.Errorf("first update = %d, want 200", code)
	}
	if restarts != 1 {
		t.Errorf("restarts = %d, want 1", restarts)
	}
}
