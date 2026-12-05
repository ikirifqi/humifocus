package release

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// registry is a fake package registry serving one latest version and its
// binary for this platform.
type registry struct {
	latest       string
	versionsCode int    // status of the version check; 0 means 200
	downloadCode int    // status of the download; 0 means 200
	body         string // the binary; "" serves an empty body
	truncate     bool   // announce more bytes than are sent
}

func (r *registry) server(t *testing.T, u *Updater) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	pkg := "/shinobi/humifocus/" + u.Package()
	mux.HandleFunc("GET "+pkg+"/versions", func(w http.ResponseWriter, req *http.Request) {
		if user, pass, ok := req.BasicAuth(); !ok || user != "token" || pass != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got := req.URL.Query().Get("current_version"); got != u.Current {
			t.Errorf("current_version = %q, want %q", got, u.Current)
		}
		if r.versionsCode != 0 {
			w.WriteHeader(r.versionsCode)
			return
		}
		_, _ = fmt.Fprintf(w, `{"latest":false,"latest_version":%q,"package":%q}`, r.latest, u.Package())
	})
	mux.HandleFunc("GET "+pkg+"/{version}/{file}", func(w http.ResponseWriter, req *http.Request) {
		if _, pass, _ := req.BasicAuth(); pass != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if req.PathValue("version") != r.latest || req.PathValue("file") != u.File() {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.downloadCode != 0 {
			w.WriteHeader(r.downloadCode)
			return
		}
		if r.truncate {
			w.Header().Set("Content-Length", strconv.Itoa(len(r.body)+100))
		}
		_, _ = w.Write([]byte(r.body))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// setup returns an updater for a fake installed binary at version current,
// served by reg, and the binary's path. The verifier reads the version from
// the downloaded file's content.
func setup(t *testing.T, current string, reg *registry) (*Updater, string) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "humifocus")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := &Updater{Token: "key", Current: current, Executable: exe}
	u.Verify = func(_ context.Context, path string) (string, error) {
		b, err := os.ReadFile(path)
		return string(b), err
	}
	u.BaseURL = reg.server(t, u).URL + "/shinobi/humifocus/"
	return u, exe
}

func wantUntouched(t *testing.T, exe string) {
	t.Helper()
	if b, err := os.ReadFile(exe); err != nil || string(b) != "old" {
		t.Errorf("binary = %q, %v; want it untouched", b, err)
	}
	entries, err := os.ReadDir(filepath.Dir(exe))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory holds %d files, want only the binary: the temp file was left behind", len(entries))
	}
}

func TestCheck(t *testing.T) {
	for _, tc := range []struct {
		current, latest string
		available       bool
	}{
		{"1.2.0", "1.2.0", false},
		{"1.2.0", "1.3.0", true},
		{"1.2.0", "v1.2.1", true},
		{"1.3.0-beta.1", "1.3.0", true},
		{"1.3.0", "1.3.0-beta.2", false},
		{"1.10.0", "1.9.0", false},
		{"dev", "1.0.0", false},
	} {
		u, _ := setup(t, tc.current, &registry{latest: tc.latest})
		check, err := u.Check(context.Background())
		if err != nil {
			t.Fatalf("%s -> %s: %v", tc.current, tc.latest, err)
		}
		if check.Available != tc.available || check.Current != tc.current {
			t.Errorf("%s -> %s: check = %+v, want available %v", tc.current, tc.latest, check, tc.available)
		}
	}
}

func TestCheckErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		reg  registry
		want error
	}{
		{"unauthorized", registry{latest: "1.3.0", versionsCode: http.StatusUnauthorized}, ErrRefused},
		{"forbidden", registry{latest: "1.3.0", versionsCode: http.StatusForbidden}, ErrRefused},
		{"not found", registry{latest: "1.3.0", versionsCode: http.StatusNotFound}, ErrUnavailable},
		{"server error", registry{latest: "1.3.0", versionsCode: http.StatusInternalServerError}, ErrUnavailable},
		{"not semver", registry{latest: "latest"}, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, _ := setup(t, "1.2.0", &tc.reg)
			if _, err := u.Check(context.Background()); !errors.Is(err, tc.want) {
				t.Errorf("Check error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestCheckWithoutKeyIsDisabled(t *testing.T) {
	u, _ := setup(t, "1.2.0", &registry{latest: "1.3.0"})
	u.Token = ""
	if u.Enabled() {
		t.Error("Enabled() = true without a key")
	}
	if _, err := u.Check(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("Check error = %v, want ErrDisabled", err)
	}
	if _, err := u.Update(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Errorf("Update error = %v, want ErrDisabled", err)
	}
}

func TestUpdateReplacesTheBinary(t *testing.T) {
	u, exe := setup(t, "1.2.0", &registry{latest: "1.3.0", body: "1.3.0"})
	got, err := u.Update(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != "1.3.0" {
		t.Errorf("Update = %q, want 1.3.0", got)
	}
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "1.3.0" {
		t.Errorf("binary = %q, want the download", b)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
}

func TestUpdateFollowsASymlink(t *testing.T) {
	u, exe := setup(t, "1.2.0", &registry{latest: "1.3.0", body: "1.3.0"})
	link := filepath.Join(t.TempDir(), "humifocus")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	u.Executable = link
	if _, err := u.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(link); err != nil || target != exe {
		t.Errorf("link = %q, %v; want it to still point at %s", target, err, exe)
	}
	if b, _ := os.ReadFile(exe); string(b) != "1.3.0" {
		t.Errorf("binary behind the link = %q, want the download", b)
	}
}

func TestUpdateFailuresLeaveTheBinary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		current string
		reg     registry
		want    error
	}{
		{"up to date", "1.3.0", registry{latest: "1.3.0", body: "1.3.0"}, ErrUpToDate},
		{"downgrade", "1.4.0", registry{latest: "1.3.0", body: "1.3.0"}, ErrDowngrade},
		{"refused download", "1.2.0", registry{latest: "1.3.0", downloadCode: http.StatusForbidden}, ErrRefused},
		{"missing download", "1.2.0", registry{latest: "1.3.0", downloadCode: http.StatusNotFound}, ErrUnavailable},
		{"empty body", "1.2.0", registry{latest: "1.3.0"}, ErrUnavailable},
		{"truncated body", "1.2.0", registry{latest: "1.3.0", body: "1.3.0", truncate: true}, ErrUnavailable},
		{"wrong version", "1.2.0", registry{latest: "1.3.0", body: "1.2.9"}, ErrVerify},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, exe := setup(t, tc.current, &tc.reg)
			if _, err := u.Update(context.Background()); !errors.Is(err, tc.want) {
				t.Fatalf("Update error = %v, want %v", err, tc.want)
			}
			wantUntouched(t, exe)
		})
	}
}

func TestUpdateVerifierFailureLeavesTheBinary(t *testing.T) {
	u, exe := setup(t, "1.2.0", &registry{latest: "1.3.0", body: "1.3.0"})
	u.Verify = func(context.Context, string) (string, error) { return "", errors.New("exec format error") }
	if _, err := u.Update(context.Background()); !errors.Is(err, ErrVerify) {
		t.Fatalf("Update error = %v, want ErrVerify", err)
	}
	wantUntouched(t, exe)
}

func TestUpdateUnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to read-only directories")
	}
	u, exe := setup(t, "1.2.0", &registry{latest: "1.3.0", body: "1.3.0"})
	dir := filepath.Dir(exe)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, err := u.Update(context.Background()); !errors.Is(err, ErrNotWritable) {
		t.Fatalf("Update error = %v, want ErrNotWritable", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Errorf("binary = %q, want it untouched", b)
	}
}

func TestCompareVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.10.0", "1.9.9", 1},
		{"2.0.0", "1.99.99", 1},
		{"1.0.0-alpha", "1.0.0", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1},
		{"1.0.0-rc.1", "1.0.0-beta.11", 1},
		{"1.0.0+build", "1.0.0", 0},
	} {
		got, ok := compareVersions(tc.a, tc.b)
		if !ok || got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, %v; want %d", tc.a, tc.b, got, ok, tc.want)
		}
	}
	for _, bad := range []string{"dev", "", "1.0", "1.0.0.0", "01.0.0", "1.0.0-", "1.0.0-a..b"} {
		if _, ok := compareVersions(bad, "1.0.0"); ok {
			t.Errorf("compareVersions(%q, ...) accepted a non-version", bad)
		}
	}
}
