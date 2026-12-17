package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Session is supplied only by the hosting daemon, never by browser headers.
type Session struct {
	MetadataLanguage     string
	UserID               int64
	Profile, Name, Token string
	TraktConfigured      bool
}
type SessionLookup func(*http.Request) (Session, error)
type sessionKey struct{}

// The browser's opaque profile key guards against stale tabs. Only the
// authenticated Popcorn ID is used for database operations in the daemon.
func dbUser(r *http.Request) string {
	if s, ok := r.Context().Value(sessionKey{}).(Session); ok {
		return strconv.FormatInt(s.UserID, 10)
	}
	return current(r).ID
}

func (p *Popcorn) profiles(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		s, err := p.session(r)
		if errors.Is(err, sql.ErrNoRows) {
			if r.Method == "GET" && r.URL.Path == "/api/v1/catalog" {
				json.NewEncoder(w).Encode(map[string]any{"profile": profile{"tmdb-demo", "Guest"}, "loginRequired": true, "popcornSession": true})
			} else {
				problem(w, 401, "Sign in required.")
			}
			return
		}
		if err != nil || s.UserID <= 0 || !strings.HasPrefix(s.Profile, "user-") || s.Token == "" || s.Name == "" {
			problem(w, 503, "Popcorn session unavailable.")
			return
		}
		if expected := r.Header.Get("X-Caramel-Profile"); expected != "" && expected != s.Profile {
			problem(w, 409, "Profile changed. Reload to continue.")
			return
		}
		ctx := context.WithValue(r.Context(), profileKey{}, profile{s.Profile, s.Name})
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, sessionKey{}, s)))
	})
}

// Dispatch the same bounded API requests through popcornd's normal auth and
// library checks without opening another socket or saving another session.
type localAPI struct{ handler http.Handler }

func (a localAPI) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	if r.URL.Host != "popcornd" || !strings.HasPrefix(r.URL.Path, "/api/") {
		return nil, pcOffline
	}
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	return w.Result(), nil
}

func Embedded(db *sql.DB, files fs.FS, token string, trakt *Trakt, api http.Handler, lookup SessionLookup) (http.Handler, error) {
	if token == "" || api == nil || lookup == nil {
		return nil, errors.New("Caramel requires TMDB and Popcorn sessions")
	}
	pc := &Popcorn{base: "http://popcornd", session: lookup, client: http.Client{Timeout: 5 * time.Second, Transport: localAPI{api}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	h, err := mountPath(WithProviders(db, files, token, trakt, pc), files, "/caramel", true)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/caramel/", http.StripPrefix("/caramel", h))
	// The embedded client shares the library's lists. Standalone Caramel
	// still serves its own Saved and History pages.
	mux.Handle("GET /caramel/saved", http.RedirectHandler("/watchlist", http.StatusFound))
	mux.Handle("GET /caramel/history", http.RedirectHandler("/history", http.StatusFound))
	// Preserve bookmarks from Cinnamon's former Discover and Requests tabs.
	for _, pattern := range []string{"GET /discover", "GET /discover/{$}", "GET /requests", "GET /requests/{$}"} {
		mux.HandleFunc(pattern, legacyDiscover)
	}
	mux.Handle("/", api)
	return mux, nil
}

func legacyDiscover(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dest := "/caramel/discover"
	switch {
	case strings.TrimSuffix(r.URL.Path, "/") == "/requests" || q.Get("tab") == "requests":
		dest = "/caramel/requests"
	case q.Get("tab") == "request" || q.Get("q") != "":
		dest = "/caramel/search"
		if term := q.Get("q"); term != "" {
			dest += "?q=" + url.QueryEscape(term)
		}
	}
	http.Redirect(w, r, dest, http.StatusFound)
}
