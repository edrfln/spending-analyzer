package web

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

func init() {
	// Slim container images ship without /etc/mime.types, so register the PWA manifest type explicitly.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// noCachePaths must always be revalidated so new deploys reach installed PWAs.
var noCachePaths = map[string]bool{
	"index.html":           true,
	"sw.js":                true,
	"manifest.webmanifest": true,
}

// Handler returns an http.Handler that serves the embedded SPA.
// Non-API routes serve static assets if present, falling back to index.html for client-side routing.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}

	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reject unmatched /api routes with 404
		if strings.HasPrefix(r.URL.Path, "/api") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"api route not found"}}`))
			return
		}

		cleanPath := strings.TrimPrefix(r.URL.Path, "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}

		// If the file exists in dist, serve it
		f, err := sub.Open(cleanPath)
		if err == nil {
			_ = f.Close()
			if noCachePaths[cleanPath] {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// Fallback to index.html for SPA routes
		r2 := new(http.Request)
		*r2 = *r
		r2.URL.Path = "/"
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r2)
	})
}

