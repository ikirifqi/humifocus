package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/ikirifqi/humifocus/internal/auth"
	"github.com/ikirifqi/humifocus/internal/config"
	"github.com/ikirifqi/humifocus/internal/store"
)

func init() {
	register("user", "manage accounts (add, list, passwd, remove)", runUser)
}

func runUser(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: humifocus user <add|list|passwd|remove> [flags]")
		return 2
	}
	switch args[0] {
	case "add":
		return runUserAdd(args[1:], stdin, stdout, stderr)
	case "list":
		return runUserList(args[1:], stdin, stdout, stderr)
	case "passwd":
		return runUserPasswd(args[1:], stdin, stdout, stderr)
	case "remove":
		return runUserRemove(args[1:], stdin, stdout, stderr)
	}
	_, _ = fmt.Fprintf(stderr, "user: unknown command %q\n", args[0])
	return 2
}

func userFlagSet(name string, stderr io.Writer) (*flag.FlagSet, *config.Set) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs, config.Register(fs, config.GroupDB)
}

// parseArgs parses args and resolves the configuration flags. On a usage
// error it returns the exit code 2 with the error already written to stderr.
func parseArgs(fs *flag.FlagSet, set *config.Set, name string, args []string, stderr io.Writer) (*config.Config, int) {
	if err := fs.Parse(args); err != nil {
		return nil, 2 // the flag package already wrote the error and usage to stderr
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: unexpected argument %q\n", name, fs.Arg(0))
		return nil, 2
	}
	cfg, err := set.Parse(nil, nil)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return nil, 2
	}
	return cfg, 0
}

// readPassword returns the new password and its validation code path. With
// passwordStdin it is the first line of stdin; otherwise it is prompted twice
// with no echo when stdin is a terminal. Any other combination is a usage
// error naming --password-stdin.
func readPassword(stdin io.Reader, stderr io.Writer, passwordStdin bool) (string, int, error) {
	if passwordStdin {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", 1, fmt.Errorf("read password: %w", err)
		}
		return strings.TrimRight(line, "\r\n"), 0, nil
	}
	f, ok := stdin.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return "", 2, errors.New("stdin is not a terminal; pass --password-stdin to read the password from stdin")
	}
	first, err := promptPassword(int(f.Fd()), "Password: ", stderr)
	if err != nil {
		return "", 1, fmt.Errorf("read password: %w", err)
	}
	second, err := promptPassword(int(f.Fd()), "Repeat password: ", stderr)
	if err != nil {
		return "", 1, fmt.Errorf("read password: %w", err)
	}
	if first != second {
		return "", 1, errors.New("passwords do not match")
	}
	return first, 0, nil
}

func promptPassword(fd int, prompt string, stderr io.Writer) (string, error) {
	if _, err := fmt.Fprint(stderr, prompt); err != nil {
		return "", err
	}
	password, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(stderr)
	if err != nil {
		return "", err
	}
	return string(password), nil
}

func openStore(db string) (*store.Store, error) {
	return store.Open(context.Background(), db)
}

func runUserAdd(args []string, stdin io.Reader, _ io.Writer, stderr io.Writer) int {
	fs, set := userFlagSet("user add", stderr)
	email := fs.String("email", "", "the account email")
	passwordStdin := fs.Bool("password-stdin", false, "read the password from stdin")
	cfg, code := parseArgs(fs, set, "user add", args, stderr)
	if code != 0 {
		return code
	}
	if *email == "" {
		_, _ = fmt.Fprintln(stderr, "user add: --email is required")
		return 2
	}
	password, code, err := readPassword(stdin, stderr, *passwordStdin)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return code
	}
	if err := auth.ValidatePassword(password); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	s, err := openStore(cfg.DB)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	if _, err := s.CreateUser(ctx, *email, hash, time.Now().UnixMilli()); err != nil {
		if errors.Is(err, store.ErrEmailTaken) {
			_, _ = fmt.Fprintf(stderr, "%s already exists\n", *email)
			return 1
		}
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func runUserList(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs, set := userFlagSet("user list", stderr)
	cfg, code := parseArgs(fs, set, "user list", args, stderr)
	if code != 0 {
		return code
	}
	s, err := openStore(cfg.DB)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer func() { _ = s.Close() }()
	users, err := s.ListUsers(context.Background())
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	for _, u := range users {
		if _, err := fmt.Fprintf(stdout, "%s\t%s\n", u.Email, time.UnixMilli(u.CreatedAt).UTC().Format(time.RFC3339)); err != nil {
			return 1
		}
	}
	return 0
}

func runUserPasswd(args []string, stdin io.Reader, _ io.Writer, stderr io.Writer) int {
	fs, set := userFlagSet("user passwd", stderr)
	email := fs.String("email", "", "the account email")
	passwordStdin := fs.Bool("password-stdin", false, "read the password from stdin")
	cfg, code := parseArgs(fs, set, "user passwd", args, stderr)
	if code != 0 {
		return code
	}
	if *email == "" {
		_, _ = fmt.Fprintln(stderr, "user passwd: --email is required")
		return 2
	}
	password, code, err := readPassword(stdin, stderr, *passwordStdin)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return code
	}
	if err := auth.ValidatePassword(password); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	s, err := openStore(cfg.DB)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	u, err := s.UserByEmail(ctx, *email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			_, _ = fmt.Fprintf(stderr, "%s: no such user\n", *email)
			return 1
		}
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if err := s.SetPassword(ctx, u.ID, hash); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func runUserRemove(args []string, _ io.Reader, _ io.Writer, stderr io.Writer) int {
	fs, set := userFlagSet("user remove", stderr)
	email := fs.String("email", "", "the account email")
	cfg, code := parseArgs(fs, set, "user remove", args, stderr)
	if code != 0 {
		return code
	}
	if *email == "" {
		_, _ = fmt.Fprintln(stderr, "user remove: --email is required")
		return 2
	}
	s, err := openStore(cfg.DB)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	u, err := s.UserByEmail(ctx, *email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			_, _ = fmt.Fprintf(stderr, "%s: no such user\n", *email)
			return 1
		}
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
