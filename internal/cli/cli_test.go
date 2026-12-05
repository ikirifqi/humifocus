package cli

import (
	"bytes"
	"strings"
	"testing"
)

// runCli runs the cli with args and returns the exit code and captured output.
func runCli(t *testing.T, args []string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Run(args, strings.NewReader(""), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunNoArgsPrintsUsageAndReturnsTwo(t *testing.T) {
	code, stdout, stderr := runCli(t, nil)
	if code != 2 {
		t.Errorf("Run(nil) exit code = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("Run(nil) stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "usage:") {
		t.Errorf("Run(nil) stderr = %q, want usage text", stderr)
	}
}

func TestRunUnknownCommandPrintsUsageAndReturnsTwo(t *testing.T) {
	code, stdout, stderr := runCli(t, []string{"nope"})
	if code != 2 {
		t.Errorf("Run(nope) exit code = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("Run(nope) stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "usage:") {
		t.Errorf("Run(nope) stderr = %q, want usage text", stderr)
	}
}

func TestRunVersionPrintsVersion(t *testing.T) {
	code, stdout, stderr := runCli(t, []string{"version"})
	if code != 0 {
		t.Errorf("Run(version) exit code = %d, want 0", code)
	}
	if stdout != "humifocus dev\n" {
		t.Errorf("Run(version) stdout = %q, want %q", stdout, "humifocus dev\n")
	}
	if stderr != "" {
		t.Errorf("Run(version) stderr = %q, want empty", stderr)
	}
}

func TestRunVersionJSON(t *testing.T) {
	code, stdout, stderr := runCli(t, []string{"version", "--json"})
	if code != 0 || stdout != "{\"version\":\"dev\"}\n" || stderr != "" {
		t.Errorf("version --json = %d %q %q, want 0 and {\"version\":\"dev\"}", code, stdout, stderr)
	}
	if code, _, _ := runCli(t, []string{"version", "--nope"}); code != 2 {
		t.Errorf("version --nope exit code = %d, want 2", code)
	}
}
