package cli

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ikirifqi/humifocus/internal/api"
	"github.com/ikirifqi/humifocus/internal/config"
	"github.com/ikirifqi/humifocus/internal/release"
)

// installedUpdater pretends a newer binary was installed.
type installedUpdater struct{}

func (installedUpdater) Enabled() bool { return true }

func (installedUpdater) Check(context.Context) (release.Check, error) {
	return release.Check{Current: "1.2.0", Latest: "1.3.0", Available: true}, nil
}

func (installedUpdater) Update(context.Context) (string, error) { return "1.3.0", nil }

func TestUpdateRestartsInPlaceAfterClosingTheStore(t *testing.T) {
	for _, command := range []string{"server", "all"} {
		t.Run(command, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "restart.db")
			if code, _, stderr := runCLI(t, "correct horse battery\n", "add", "--email", "qa@example.com", "--password-stdin", "--db", db); code != 0 {
				t.Fatalf("user add = %d: %s", code, stderr)
			}

			realUpdater, realReexec := newUpdater, reexec
			t.Cleanup(func() { newUpdater, reexec = realUpdater, realReexec })
			newUpdater = func(*config.Config) api.Updater { return installedUpdater{} }
			var calls int
			var walLeft bool
			// SQLite removes the -wal file when the last connection closes.
			reexec = func() error {
				calls++
				_, err := os.Stat(db + "-wal")
				walLeft = err == nil
				return nil
			}

			addr, stderr, done := startCommand(t, command, "--addr", "127.0.0.1:0", "--db", db)
			jar, err := cookiejar.New(nil)
			if err != nil {
				t.Fatal(err)
			}
			client := &http.Client{Jar: jar}
			resp, err := client.Post("http://"+addr+"/api/login", "application/json",
				strings.NewReader(`{"email":"qa@example.com","password":"correct horse battery"}`))
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("login = %d", resp.StatusCode)
			}
			resp, err = client.Post("http://"+addr+"/api/release/update", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("update = %d", resp.StatusCode)
			}

			if code := waitExit(t, done, stderr); code != 0 {
				t.Fatalf("exit code = %d; stderr: %s", code, stderr.String())
			}
			if calls != 1 {
				t.Errorf("reexec calls = %d, want 1", calls)
			}
			if walLeft {
				t.Error("the database was still open when the process re-executed")
			}
			if !strings.Contains(stderr.String(), "restarting on the updated binary") {
				t.Errorf("stderr %q does not log the restart", stderr.String())
			}
		})
	}
}
