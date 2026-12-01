// Package version holds the humifocus version, injected at build time.
package version

// Version is the humifocus version. It is "dev" unless overridden at build
// time with -ldflags "-X github.com/ikirifqi/humifocus/internal/version.Version=<version>".
var Version = "dev"
