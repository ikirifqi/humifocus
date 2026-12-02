package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ikirifqi/humifocus/internal/config"
	"github.com/ikirifqi/humifocus/internal/importer"
	"github.com/ikirifqi/humifocus/internal/store"
)

func init() {
	register("import", "load a history exported by scripts/export_firestore.sh", runImport)
}

func runImport(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	set := config.Register(fs, config.GroupDB)
	email := fs.String("email", "", "the account to import into")
	file := fs.String("file", "", "the exported json file")
	replace := fs.Bool("replace", false, "delete the account's projects and sessions first")
	cfg, code := parseArgs(fs, set, "import", args, stderr)
	if code != 0 {
		return code
	}
	if *email == "" || *file == "" {
		_, _ = fmt.Fprintln(stderr, "import: --email and --file are required")
		return 2
	}

	data, err := readImportFile(*file)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "import: %v\n", err)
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
	if err := importer.Import(ctx, s, u.ID, data, *replace); err != nil {
		if errors.Is(err, importer.ErrHasHistory) {
			_, _ = fmt.Fprintf(stderr, "import: %s already has projects or sessions; pass --replace to delete them first\n", *email)
			return 1
		}
		_, _ = fmt.Fprintf(stderr, "import: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "imported %d projects and %d sessions\n", len(data.Projects), len(data.Sessions))
	return 0
}

func readImportFile(path string) (*importer.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return importer.Read(f)
}
