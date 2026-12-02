package cli

import (
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestWorkerExitsZeroOnSIGTERM(t *testing.T) {
	started := make(chan struct{}, 1)
	workerStarted = func() { started <- struct{}{} }
	t.Cleanup(func() { workerStarted = func() {} })

	stderr := &lockedBuffer{}
	done := make(chan int, 1)
	db := filepath.Join(t.TempDir(), "worker.db")
	go func() { done <- Run([]string{"worker", "--db", db}, strings.NewReader(""), &lockedBuffer{}, stderr) }()
	select {
	case <-started:
	case code := <-done:
		t.Fatalf("worker exited early with %d: %s", code, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatalf("worker did not start: %s", stderr.String())
	}
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := waitExit(t, done, stderr); code != 0 {
		t.Fatalf("exit code = %d; stderr: %s", code, stderr.String())
	}
	if out := stderr.String(); strings.Contains(out, "listening") || !strings.Contains(out, "worker stopped") {
		t.Errorf("stderr %q", out)
	}
}

func TestWorkerUsageErrors(t *testing.T) {
	// The worker has no http, so the http settings are unknown flags.
	for _, args := range [][]string{{"--addr", "127.0.0.1:0"}, {"--secure-cookies"}, {"extra"}} {
		if code, _, _ := runCli(t, append([]string{"worker"}, args...)); code != 2 {
			t.Errorf("worker %v exit code = %d, want 2", args, code)
		}
	}
}

func TestAllServesRunsWorkerAndExitsZeroOnSIGTERM(t *testing.T) {
	addr, stderr, done := startCommand(t, "all", "--addr", "127.0.0.1:0")
	resp, err := http.Get("http://" + addr + "/api/nope")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET /api/nope = %d, want 404", resp.StatusCode)
	}
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code := waitExit(t, done, stderr); code != 0 {
		t.Fatalf("exit code = %d; stderr: %s", code, stderr.String())
	}
	if out := stderr.String(); !strings.Contains(out, "worker started") || !strings.Contains(out, "worker stopped") {
		t.Errorf("stderr %q does not show the worker running", out)
	}
}

func TestAllStopsWorkerWhenServerFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	db := filepath.Join(t.TempDir(), "x.db")
	code, _, stderr := runCli(t, []string{"all", "--db", db, "--addr", ln.Addr().String()})
	if code != 1 || !strings.Contains(stderr, "address already in use") || !strings.Contains(stderr, "worker stopped") {
		t.Fatalf("exit code = %d; stderr: %s", code, stderr)
	}
}
