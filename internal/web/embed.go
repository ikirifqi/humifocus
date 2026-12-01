// Package web embeds the built SvelteKit single-page app and serves it over
// HTTP.
//
// Build-order invariant: the embed pattern below requires internal/web/dist
// to exist, which is why dist/.gitkeep is committed. Before the frontend
// build runs (make frontend), the embedded filesystem contains only
// .gitkeep, and the handler answers 503 so the app is never served empty.
package web

import (
	"embed"
	"io/fs"
)

// dist holds the compiled SPA, rooted at "dist".
//
// The all: prefix keeps files and directories whose names start with "_"
// or ".", which the default pattern skips; SvelteKit's content-hashed
// assets live under _app/immutable/.
//
//go:embed all:dist
var dist embed.FS

// FS returns the embedded SPA with "dist" stripped, so index.html is at the
// root.
func FS() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}
