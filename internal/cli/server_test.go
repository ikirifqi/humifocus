package cli

import (
	"bytes"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// lockedBuffer is written by the server goroutine and read by the test.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startServer runs `server` with args in the background and returns its
// address, its stderr and a channel with its exit code.
func startServer(t *testing.T, args ...string) (string, *lockedBuffer, <-chan int) {
	t.Helper()
	return startCommand(t, "server", args...)
}

// startCommand runs an http-serving command (server or all) like startServer.
func startCommand(t *testing.T, name string, args ...string) (string, *lockedBuffer, <-chan int) {
	t.Helper()
	listening := make(chan string, 1)
	serverListening = func(addr string) { listening <- addr }
	t.Cleanup(func() { serverListening = func(string) {} })

	stderr := &lockedBuffer{}
	done := make(chan int, 1)
	db := filepath.Join(t.TempDir(), "server.db")
	go func() {
		done <- Run(append([]string{name, "--db", db}, args...), strings.NewReader(""), &lockedBuffer{}, stderr)
	}()
	select {
	case addr := <-listening:
		return addr, stderr, done
	case code := <-done:
		t.Fatalf("server exited early with %d: %s", code, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatalf("server did not start: %s", stderr.String())
	}
	return "", nil, nil
}

func waitExit(t *testing.T, done <-chan int, stderr *lockedBuffer) int {
	t.Helper()
	select {
	case code := <-done:
		return code
	case <-time.After(15 * time.Second):
		t.Fatalf("server did not exit: %s", stderr.String())
		return -1
	}
}

func TestServerServesAndExitsZeroOnSIGTERM(t *testing.T) {
	addr, stderr, done := startServer(t, "--addr", "127.0.0.1:0")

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
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, stderr.String())
	}
	out := stderr.String()
	if !strings.Contains(out, "listening") || !strings.Contains(out, addr) {
		t.Errorf("stderr %q does not log the address", out)
	}
	if strings.Contains(out, "secure-cookies") {
		t.Errorf("stderr %q warns on a loopback address", out)
	}
}

func TestServerWarnsWithoutSecureCookiesOnPublicAddress(t *testing.T) {
	for _, tc := range []struct {
		args []string
		warn bool
	}{
		{[]string{"--addr", "0.0.0.0:0"}, true},
		{[]string{"--addr", "0.0.0.0:0", "--secure-cookies"}, false},
	} {
		_, stderr, done := startServer(t, tc.args...)
		if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		if code := waitExit(t, done, stderr); code != 0 {
			t.Fatalf("%v: exit code = %d; stderr: %s", tc.args, code, stderr.String())
		}
		if got := strings.Contains(stderr.String(), "level=WARN"); got != tc.warn {
			t.Errorf("%v: warned = %v, want %v; stderr: %s", tc.args, got, tc.warn, stderr.String())
		}
	}
}

func TestServerUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"--nope"}, {"extra"}, {"--timezone", "Mars/Olympus"}} {
		if code, _, _ := runCli(t, append([]string{"server"}, args...)); code != 2 {
			t.Errorf("server %v exit code = %d, want 2", args, code)
		}
	}
}

func TestServerListenFailureExitsOne(t *testing.T) {
	db := filepath.Join(t.TempDir(), "x.db")
	if code, _, _ := runCli(t, []string{"server", "--db", db, "--addr", "256.0.0.1:1"}); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8080": true, "[::1]:8080": true, "localhost:8080": true,
		"0.0.0.0:8080": false, ":8080": false, "192.168.1.5:80": false, "[::]:80": false,
	} {
		if got := isLoopback(addr); got != want {
			t.Errorf("isLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
}
