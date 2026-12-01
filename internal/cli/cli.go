// Package cli implements the humifocus command registry and dispatcher.
//
// Every subcommand lives in its own file and registers itself from an init
// function, so adding a command never edits this file.
package cli

import (
	"fmt"
	"io"
	"sort"
)

// runFunc is the signature of a subcommand. It returns the process exit code.
type runFunc func(args []string, stdin io.Reader, stdout, stderr io.Writer) int

type command struct {
	usage string
	run   runFunc
}

var commands = make(map[string]command)

// register adds a subcommand to the registry. Command files call it from
// their own init function.
func register(name, usage string, run runFunc) {
	commands[name] = command{usage: usage, run: run}
}

// Run dispatches args to the subcommand named by args[0] and returns its
// exit code. No arguments or an unknown command prints usage to stderr and
// returns 2.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	cmd, ok := commands[args[0]]
	if !ok {
		printUsage(stderr)
		return 2
	}
	return cmd.run(args[1:], stdin, stdout, stderr)
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "usage: humifocus <command>")
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "commands:")
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		_, _ = fmt.Fprintf(w, "  %s  %s\n", name, commands[name].usage)
	}
}
