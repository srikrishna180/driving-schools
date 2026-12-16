package directory

import (
	"embed"
	"net/http"
)

// The home page's pictures: phone screenshots of the staff app, built
// into the binary so the deploy stays one file.
//
//go:embed static
var staticFS embed.FS

func staticFiles() http.Handler {
	files := http.FileServerFS(staticFS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		files.ServeHTTP(w, r)
	})
}
