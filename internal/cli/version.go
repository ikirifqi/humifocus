package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/ikirifqi/humifocus/internal/version"
)

func init() {
	register("version", "print the version", runVersion)
}

// runVersion prints `humifocus <version>`, or {"version":"<version>"} with
// --json, which the updater runs to verify a downloaded binary.
func runVersion(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the version as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "version: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	var err error
	if *asJSON {
		err = json.NewEncoder(stdout).Encode(map[string]string{"version": version.Version})
	} else {
		_, err = fmt.Fprintf(stdout, "humifocus %s\n", version.Version)
	}
	if err != nil {
		return 1
	}
	return 0
}
