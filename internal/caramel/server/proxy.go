package server

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
)

type proxyKey struct{}

func proxyPath(r *http.Request) string {
	path, _ := r.Context().Value(proxyKey{}).(string)
	return path
}

// BehindProxy expects a reverse proxy that strips the prefix and sets
// X-Forwarded-Proto. Direct requests keep their original root and guest access.
func BehindProxy(next http.Handler, files fs.FS, base string) (http.Handler, error) {
	return mountPath(next, files, base, false)
}

func mountPath(next http.Handler, files fs.FS, base string, embedded bool) (http.Handler, error) {
	if !regexp.MustCompile("^(/[a-zA-Z0-9_-]+)+$").MatchString(base) {
		return nil, errors.New("invalid base_path: use a path like /caramel without a trailing slash")
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, err
	}
	marker := []byte(`<base href="/">`)
	if !bytes.Contains(index, marker) {
		return nil, errors.New("missing HTML base element")
	}
	index = bytes.Replace(index, marker, []byte(`<base href="`+base+`/">`), 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "X-Forwarded-Proto")
		if embedded || r.Header.Get("X-Forwarded-Proto") != "" {
			path := r.URL.Path
			if !strings.HasPrefix(path, "/api/") && (!strings.Contains(path, ".") || path == "/index.html") {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.Write(index)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), proxyKey{}, base))
		}
		next.ServeHTTP(w, r)
	}), nil
}
