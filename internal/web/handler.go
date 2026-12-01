package web

import (
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

const (
	cacheImmutable  = "public, max-age=31536000, immutable"
	cacheNoCache    = "no-cache"
	immutablePrefix = "/_app/immutable/"
)

func init() {
	// Registered so systems without /etc/mime.types serve these files with
	// the right Content-Type. Idempotent: registration wins if already set.
	mime.AddExtensionType(".webmanifest", "application/manifest+json")
	mime.AddExtensionType(".woff2", "font/woff2")
	mime.AddExtensionType(".ico", "image/x-icon")
	mime.AddExtensionType(".txt", "text/plain; charset=utf-8")
}

// Handler serves the built frontend from fsys and is the catch-all route
// for everything the API mux does not match.
//
// Existing files are served directly; content-hashed assets under
// /_app/immutable/ are cached forever and everything else, index.html and
// service-worker.js included, is revalidated on every request. Unknown GET
// paths outside /api/ fall back to index.html so client-side routing works.
// Paths under /api/ never fall back: they answer a JSON 404 so a missing
// API route is not masked by the HTML shell. Only GET and HEAD are allowed.
// When the frontend was never built, every request answers 503.
func Handler(fsys fs.FS) http.Handler {
	fileServer := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
				if strings.HasPrefix("/"+name, immutablePrefix) {
					w.Header().Set("Cache-Control", cacheImmutable)
				} else {
					w.Header().Set("Cache-Control", cacheNoCache)
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		w.Header().Set("Cache-Control", cacheNoCache)
		serveIndex(w, r, fsys)
	})
}

// serveIndex writes index.html through http.ServeContent. http.ServeFileFS
// would redirect a request whose path ends in "/index.html", so the content
// is streamed directly instead. A filesystem without index.html means the
// frontend was never built, which is a 503, not a missing page.
func serveIndex(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	f, err := fsys.Open("index.html")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			http.Error(w, "frontend not built: run make frontend", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		http.Error(w, "index.html is not seekable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", info.ModTime(), rs)
}
