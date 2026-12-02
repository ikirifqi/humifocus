package scripts

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// checkVersionPath is the check_version.sh beside this test file, so the
// test works no matter where the test binary runs from.
func checkVersionPath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(file), "check_version.sh")
}

// gitTag runs git in dir with the given arguments and fails the test on
// any error.
func gitTag(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// newTagRepo makes a temporary git repository with the given tags on its
// first commit.
func newTagRepo(t *testing.T, tags ...string) string {
	t.Helper()
	for _, tool := range []string{"sh", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s not on PATH (run through mise exec): %v", tool, err)
		}
	}
	dir := t.TempDir()
	gitTag(t, dir, "init", "-b", "main")
	gitTag(t, dir, "config", "user.email", "test@example.com")
	gitTag(t, dir, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTag(t, dir, "add", "f")
	gitTag(t, dir, "commit", "-m", "init")
	for _, tag := range tags {
		gitTag(t, dir, "tag", tag)
	}
	return dir
}

// runCheckVersion runs the script in dir and returns the exit code, stdout
// and stderr, plus the tag=/prerelease= stdout lines as a map.
func runCheckVersion(t *testing.T, dir, arg string) (code int, stdout, stderr string, lines map[string]string) {
	t.Helper()
	cmd := exec.Command("sh", checkVersionPath(t), arg)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	stdout, stderr = out.String(), errOut.String()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	lines = make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			lines[key] = value
		}
	}
	return code, stdout, stderr, lines
}

func TestCheckVersion(t *testing.T) {
	dir := newTagRepo(t, "v0.9.4", "v1.0.0")

	rejects := []struct {
		arg  string
		want string
	}{
		{"0.9.5", "sort above"},
		{"1.0.0", "exists"},
		{"1.0", "semantic version"},
		{"x", "semantic version"},
		{"1.0.0-rc.1", "sort above"},
	}
	for _, tc := range rejects {
		code, stdout, stderr, _ := runCheckVersion(t, dir, tc.arg)
		if code == 0 {
			t.Errorf("check_version %q: expected non-zero exit, got 0 (stdout %q)", tc.arg, stdout)
		}
		if !strings.Contains(stderr, tc.want) {
			t.Errorf("check_version %q: stderr %q does not contain %q", tc.arg, stderr, tc.want)
		}
	}

	accepts := []struct {
		arg        string
		tag        string
		prerelease string
	}{
		{"1.0.1", "v1.0.1", "false"},
		{"v1.1.0", "v1.1.0", "false"},
		{"2.0.0-beta.1", "v2.0.0-beta.1", "true"},
	}
	for _, tc := range accepts {
		code, stdout, stderr, lines := runCheckVersion(t, dir, tc.arg)
		if code != 0 {
			t.Errorf("check_version %q: exit %d, stderr %q", tc.arg, code, stderr)
			continue
		}
		if lines["tag"] != tc.tag {
			t.Errorf("check_version %q: tag %q, want %q (stdout %q)", tc.arg, lines["tag"], tc.tag, stdout)
		}
		if lines["prerelease"] != tc.prerelease {
			t.Errorf("check_version %q: prerelease %q, want %q (stdout %q)", tc.arg, lines["prerelease"], tc.prerelease, stdout)
		}
		if got := len(strings.Fields(strings.TrimSpace(stdout))); got != 2 {
			t.Errorf("check_version %q: expected exactly two output lines, got %d", tc.arg, got)
		}
	}
}

func TestCheckVersionFailureOutput(t *testing.T) {
	// The plan's failure QA: an existing tag names itself as taken.
	dir := newTagRepo(t, "v0.9.4", "v1.0.0")
	code, _, stderr, _ := runCheckVersion(t, dir, "0.9.4")
	if code == 0 {
		t.Fatal("check_version 0.9.4: expected non-zero exit, got 0")
	}
	if !strings.Contains(stderr, "tag v0.9.4 already exists") {
		t.Errorf("stderr %q does not say the tag exists", stderr)
	}
}

func TestCheckVersionRejectsSameTriplePrerelease(t *testing.T) {
	// A prerelease of an existing release sorts below that release.
	dir := newTagRepo(t, "v1.0.0")
	code, _, stderr, _ := runCheckVersion(t, dir, "1.0.0-rc.1")
	if code == 0 {
		t.Fatal("check_version 1.0.0-rc.1: expected non-zero exit, got 0")
	}
	if !strings.Contains(stderr, "sort above") {
		t.Errorf("stderr %q does not name the sort rule", stderr)
	}
}

func TestCheckVersionAcceptsStableAfterItsOwnPrerelease(t *testing.T) {
	// A release may follow its own prerelease: the point of shipping a
	// release candidate is to ship the release it led to next.
	dir := newTagRepo(t, "v2.0.0-rc.1")
	code, stdout, stderr, lines := runCheckVersion(t, dir, "2.0.0")
	if code != 0 {
		t.Fatalf("check_version 2.0.0: exit %d, stderr %q", code, stderr)
	}
	if lines["tag"] != "v2.0.0" || lines["prerelease"] != "false" {
		t.Errorf("tag=%q prerelease=%q, want v2.0.0/false (stdout %q)", lines["tag"], lines["prerelease"], stdout)
	}

	// A later prerelease of the same, still-unreleased, triple is also fine.
	code, _, stderr, lines = runCheckVersion(t, dir, "2.0.0-rc.2")
	if code != 0 {
		t.Fatalf("check_version 2.0.0-rc.2: exit %d, stderr %q", code, stderr)
	}
	if lines["tag"] != "v2.0.0-rc.2" || lines["prerelease"] != "true" {
		t.Errorf("tag=%q prerelease=%q, want v2.0.0-rc.2/true", lines["tag"], lines["prerelease"])
	}
}

func TestCheckVersionRejectsPrereleaseOfAnAlreadyShippedVersion(t *testing.T) {
	// Once a version has shipped stable, a release candidate for it makes
	// no sense: there is nothing left to candidate for.
	dir := newTagRepo(t, "v2.0.0")
	code, _, stderr, _ := runCheckVersion(t, dir, "2.0.0-rc.1")
	if code == 0 {
		t.Fatal("check_version 2.0.0-rc.1: expected non-zero exit, got 0")
	}
	if !strings.Contains(stderr, "sort above") {
		t.Errorf("stderr %q does not name the sort rule", stderr)
	}
}

func TestCheckVersionFreshRepo(t *testing.T) {
	// With no tags, the first version is accepted.
	dir := newTagRepo(t)
	code, stdout, stderr, lines := runCheckVersion(t, dir, "0.1.0")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if lines["tag"] != "v0.1.0" {
		t.Errorf("tag %q, want v0.1.0 (stdout %q)", lines["tag"], stdout)
	}
	if lines["prerelease"] != "false" {
		t.Errorf("prerelease %q, want false", lines["prerelease"])
	}
	if len(lines) != 2 {
		t.Errorf("expected exactly tag= and prerelease=, got %d lines: %q", len(lines), stdout)
	}
}
