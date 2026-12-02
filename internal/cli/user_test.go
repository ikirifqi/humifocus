package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/store"
)

func testStorePath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "humifocus.db")
}

func openForAssert(t *testing.T, path string) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func runCLI(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = Run(append([]string{"user"}, args...), strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestUserAddThenList(t *testing.T) {
	path := testStorePath(t)
	code, stdout, stderr := runCLI(t, "correct horse battery\n", "add", "--email", "qa@example.com", "--password-stdin", "--db", path)
	if code != 0 {
		t.Fatalf("add: exit %d, stderr %q", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("add wrote to stdout: %q", stdout)
	}
	s := openForAssert(t, path)
	u, err := s.UserByEmail(t.Context(), "qa@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stderr, "correct horse battery") || strings.Contains(stderr, u.PasswordHash) {
		t.Fatal("add printed the password or its hash")
	}
	if !auth.VerifyPassword("correct horse battery", u.PasswordHash) {
		t.Fatal("stored hash does not verify the added password")
	}

	code, stdout, stderr = runCLI(t, "", "list", "--db", path)
	if code != 0 {
		t.Fatalf("list: exit %d, stderr %q", code, stderr)
	}
	want := u.Email + "\t" + time.UnixMilli(u.CreatedAt).UTC().Format(time.RFC3339) + "\n"
	if stdout != want {
		t.Fatalf("list output = %q, want %q", stdout, want)
	}
}

func TestUserAddDuplicateEmailFails(t *testing.T) {
	path := testStorePath(t)
	if code, _, stderr := runCLI(t, "password-one\n", "add", "--email", "dup@example.com", "--password-stdin", "--db", path); code != 0 {
		t.Fatalf("first add: exit %d, stderr %q", code, stderr)
	}
	code, _, stderr := runCLI(t, "password-two\n", "add", "--email", "dup@example.com", "--password-stdin", "--db", path)
	if code != 1 {
		t.Fatalf("second add: exit %d, want 1", code)
	}
	if !strings.Contains(stderr, "already exists") {
		t.Fatalf("stderr = %q, want it to say already exists", stderr)
	}
}

func TestUserAddShortPasswordFails(t *testing.T) {
	path := testStorePath(t)
	code, _, stderr := runCLI(t, "1234567\n", "add", "--email", "b@example.com", "--password-stdin", "--db", path)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (stderr %q)", code, stderr)
	}
	if code, stdout, _ := runCLI(t, "", "list", "--db", path); code != 0 || stdout != "" {
		t.Fatalf("short-password add left a user behind: list exit %d, output %q", code, stdout)
	}
}

func TestUserAddStdinNotTerminalWithoutFlagFails(t *testing.T) {
	path := testStorePath(t)
	code, _, stderr := runCLI(t, "", "add", "--email", "c@example.com", "--db", path)
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(stderr, "--password-stdin") {
		t.Fatalf("stderr = %q, want it to name --password-stdin", stderr)
	}
}

func TestUserAddPipedFileWithoutFlagFails(t *testing.T) {
	// A real *os.File that is not a terminal, like `humifocus user add < /dev/null`.
	path := testStorePath(t)
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pw.Close() })
	var out, errOut bytes.Buffer
	code := Run([]string{"user", "add", "--email", "c@example.com", "--db", path}, pr, &out, &errOut)
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "--password-stdin") {
		t.Fatalf("stderr = %q, want it to name --password-stdin", errOut.String())
	}
}

func TestUserPasswdChangesPasswordAndDropsLogins(t *testing.T) {
	path := testStorePath(t)
	if code, _, stderr := runCLI(t, "old password\n", "add", "--email", "p@example.com", "--password-stdin", "--db", path); code != 0 {
		t.Fatalf("add: exit %d, stderr %q", code, stderr)
	}
	s := openForAssert(t, path)
	u, err := s.UserByEmail(t.Context(), "p@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateLogin(t.Context(), u.ID, []byte("token"), 0, 1<<40); err != nil {
		t.Fatal(err)
	}

	if code, _, stderr := runCLI(t, "new password\n", "passwd", "--email", "p@example.com", "--password-stdin", "--db", path); code != 0 {
		t.Fatalf("passwd: exit %d, stderr %q", code, stderr)
	}
	got, err := s.UserByEmail(t.Context(), "p@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if auth.VerifyPassword("old password", got.PasswordHash) {
		t.Fatal("old password still verifies after passwd")
	}
	if !auth.VerifyPassword("new password", got.PasswordHash) {
		t.Fatal("new password does not verify after passwd")
	}
	if _, err := s.LoginUser(t.Context(), []byte("token"), 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("login survived passwd: %v", err)
	}
}

func TestUserRemove(t *testing.T) {
	path := testStorePath(t)
	if code, _, stderr := runCLI(t, "password-x\n", "add", "--email", "r@example.com", "--password-stdin", "--db", path); code != 0 {
		t.Fatalf("add: exit %d, stderr %q", code, stderr)
	}
	if code, _, stderr := runCLI(t, "", "remove", "--email", "r@example.com", "--db", path); code != 0 {
		t.Fatalf("remove: exit %d, stderr %q", code, stderr)
	}
	if code, stdout, _ := runCLI(t, "", "list", "--db", path); code != 0 || stdout != "" {
		t.Fatalf("user survived remove: list exit %d, output %q", code, stdout)
	}
}

func TestUserRemoveUnknownEmailFails(t *testing.T) {
	path := testStorePath(t)
	code, _, stderr := runCLI(t, "", "remove", "--email", "ghost@example.com", "--db", path)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (stderr %q)", code, stderr)
	}
}

func TestUserAddUsesDBEnvironment(t *testing.T) {
	envDB := filepath.Join(t.TempDir(), "env.db")
	t.Setenv("HUMIFOCUS_DB", envDB)
	if code, _, stderr := runCLI(t, "env password\n", "add", "--email", "env@example.com", "--password-stdin"); code != 0 {
		t.Fatalf("add: exit %d, stderr %q", code, stderr)
	}
	s := openForAssert(t, envDB)
	if _, err := s.UserByEmail(t.Context(), "env@example.com"); err != nil {
		t.Fatalf("user was not created in the HUMIFOCUS_DB database: %v", err)
	}
}

func TestUserUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "no subcommand"},
		{name: "unknown subcommand", args: []string{"frobnicate"}},
		{name: "add without email", args: []string{"add", "--password-stdin"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, _ := runCLI(t, "password-long-enough\n", tt.args...)
			if code != 2 {
				t.Fatalf("exit %d, want 2", code)
			}
		})
	}
}
