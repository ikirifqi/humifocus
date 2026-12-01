package cli

import (
	"fmt"
	"io"

	"github.com/ikirifqi/humifocus/internal/version"
)

func init() {
	register("version", "print the version", runVersion)
}

func runVersion(_ []string, _ io.Reader, stdout io.Writer, _ io.Writer) int {
	if _, err := fmt.Fprintf(stdout, "humifocus %s\n", version.Version); err != nil {
		return 1
	}
	return 0
}
