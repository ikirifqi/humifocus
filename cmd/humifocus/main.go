// Command humifocus is the single binary that runs the humifocus server,
// worker and administration commands.
package main

import (
	"os"

	// Blank import embeds the timezone database so the binary works on
	// systems without zoneinfo files.
	_ "time/tzdata"

	"github.com/ikirifqi/humifocus/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
