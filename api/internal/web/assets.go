package web

import (
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"sync"
)

// Fingerprinted asset URLs.
//
// The assets are compiled into the binary, so their contents can only change
// when a new one ships — but the URL never changed, which is the awkward
// case for a cache. Without a fingerprint the choice is between a short
// max-age (a CDN revalidates constantly, and the point is lost) and a long
// one (a corrected stylesheet is stuck in browsers until it expires).
//
// Adding a content hash to the query string resolves it: the URL changes
// exactly when the bytes change, so the response can be immutable for a
// year and a new build invalidates it everywhere at once.

var (
	assetOnce  sync.Once
	assetStamp map[string]string
)

// assetVersions hashes every embedded asset once, at first use.
func assetVersions() map[string]string {
	assetOnce.Do(func() {
		assetStamp = map[string]string{}
		fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, err := staticFS.ReadFile(p)
			if err != nil {
				return nil
			}
			sum := sha256.Sum256(b)
			// Eight base64 characters is 48 bits: ample to tell builds
			// apart, short enough not to bloat every tag on the page.
			assetStamp["/"+p] = base64.RawURLEncoding.EncodeToString(sum[:])[:8]
			return nil
		})
	})
	return assetStamp
}

// assetURL returns a static path with its content hash attached. An unknown
// path is returned unchanged rather than failing the render: a missing
// stylesheet is a visible bug, a blank page is a mysterious one.
func assetURL(p string) string {
	if v, ok := assetVersions()[p]; ok {
		return p + "?v=" + v
	}
	return p
}

// cacheStatic sets the cache policy for the embedded assets.
//
// A fingerprinted request can be held forever; an unfingerprinted one is a
// direct hit or an old link, so it gets a modest window instead.
func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		// The hash is the validator, so a conditional request never needs
		// to compare anything else.
		// This wrapper sits outside StripPrefix, so the path still begins
		// "/static/" — which is exactly how the map is keyed.
		if v := assetVersions()[path.Clean(r.URL.Path)]; v != "" {
			w.Header().Set("ETag", `"`+v+`"`)
		}
		h.ServeHTTP(w, r)
	})
}
