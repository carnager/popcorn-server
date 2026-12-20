package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/version"
)

type integrationScopeKey struct{}

//go:embed api.html
var apiGuide []byte

type v1Operation struct {
	method, path, description, scope string
	handler                          http.HandlerFunc
}

// Register and describe the same operations. Legacy clients retain their
// existing URLs. The v1 router denies integration keys by default.
func (a *App) v1Routes() http.Handler {
	mux := http.NewServeMux()
	operations := []v1Operation{
		{"GET", "/capabilities", "Discover the server version and API features", "public", a.capabilities},
		{"POST", "/auth/login", "Create a session with username and password", "public", a.login},
		{"POST", "/auth/logout", "End the current session", "session", a.logout},
		{"GET", "/auth/me", "Read the signed-in user", "session", a.me},
		{"GET", "/search", "Search visible media by field", "read", a.search},
		{"GET", "/tv/shows", "Browse and search series", "read", a.tvShows},
		{"GET", "/tv/seasons", "List seasons of a series", "read", a.tvSeasons},
		{"GET", "/tv/episodes", "List episodes of a series or season", "read", a.tvEpisodes},
		{"GET", "/items/{id}/ratings", "Read indexed ratings and schedule stale provider refreshes", "read", a.itemRatings},
		{"GET", "/items/{id}/streams", "List media tracks and codecs", "read", a.streams},
		{"GET", "/scan", "Read scan status for accessible libraries", "read", a.scanStatus},
		{"POST", "/scan", "Start an administrator library scan", "session", a.scan},
		{"GET", "/studio/titles", "Browse the Studio inventory", "session", a.studioCatalog},
		{"POST", "/studio/title/rescrape/preview", "Preview provider metadata changes", "session", a.studioRescrapePreview},
		{"POST", "/studio/title/rescrape", "Refresh selected metadata from a provider", "session", a.studioRescrape},
		{"GET", "/inbox/jobs", "List up to 30 recent imports, active jobs first", "session", a.inboxJobs},
		{"POST", "/inbox/jobs/{id}/cancel", "Cancel an import job", "session", a.inboxJobCancel},
		{"GET", "/acquisition/wanted", "Read active requests and monitored series", "acquisition", a.acquisitionWanted},
		{"POST", "/acquisition/recent", "Publish recent title identifiers", "acquisition", a.acquisitionRecent},
		{"POST", "/requests/availability", "Check a title without submitting a request", "session", a.requestAvailability},
		{"GET", "/requests/ratings", "Look up ratings for a movie or series by TMDb ID", "session", a.discoverRatings},
		{"GET", "/requests/recent", "List recent releases missing from the library", "session", a.recentTitles},
		{"POST", "/acquisition/status", "Report acquisition progress", "acquisition", a.acquisitionStatus},
		{"POST", "/acquisition/arrived", "Acknowledge a completed Inbox delivery", "acquisition", a.acquisitionArrived},
		{"GET", "/libraries", "List accessible libraries", "read", a.libraries},
		{"GET", "/items", "Browse and search items", "read", a.items},
		{"GET", "/items/{id}", "Read an item and cast", "read", a.item},
		{"GET", "/items/{id}/image/{kind}", "Read artwork", "read", a.image},
		{"GET", "/items/{id}/external-subtitles", "List companion text subtitles", "play", a.externalSubtitles},
		{"GET", "/items/{id}/external-subtitles/{track}", "Read a companion subtitle", "play", a.externalSubtitles},
		{"GET", "/items/{id}/stream", "Stream original media with HTTP range support", "play", a.stream},
		{"GET", "/items/{id}/progress", "Read resume position", "play", a.progressGet},
		{"PUT", "/items/{id}/progress", "Save playback progress", "play", a.progressSave},
		{"POST", "/scan/path", "Queue a scoped scan", "scan", a.scanPath},
		{"GET", "/studio/title", "Read Studio metadata", "session", a.studioTitleDetail},
		{"GET", "/studio/playback", "List playback sessions across all accounts (admin)", "session", a.studioPlayback},
		{"GET", "/studio/exports", "List pending NFO exports, conflicts and paused libraries", "session", a.studioExports},
		{"GET", "/studio/title/export", "Review conflicting NFO versions", "session", a.studioExportReview},
		{"POST", "/studio/title/export", "Choose the reviewed disk or saved version", "session", a.studioExportReview},
		{"PUT", "/studio/title/nfo", "Save metadata at a given revision", "session", a.studioSaveNFO},
		{"GET", "/playback/active", "List your active playback sessions", "session", a.nowPlaying},
		{"GET", "/events", "Subscribe to library changes", "read", a.libraryEvents},
		{"POST", "/tokens", "Create a library integration token", "session", a.issueKey},
		{"DELETE", "/tokens/{id}", "Revoke a library integration token", "session", a.revokeKey},
	}
	for _, op := range operations {
		mux.HandleFunc(op.method+" /api/v1"+op.path, func(w http.ResponseWriter, r *http.Request) {
			// Bridge handlers enforce their own credential or administrator check.
			if op.scope != "public" && op.scope != "acquisition" {
				user, scope, ok := a.v1Identity(w, r, op.scope)
				if !ok {
					return
				}
				ctx := context.WithValue(r.Context(), authUserContextKey{}, user)
				r = r.WithContext(context.WithValue(ctx, integrationScopeKey{}, scope))
			}
			if op.path == "/items" || op.path == "/search" || op.path == "/tv/shows" {
				for _, name := range []string{"limit", "offset"} {
					if raw := r.URL.Query().Get(name); raw != "" {
						n, err := strconv.Atoi(raw)
						if err != nil || n < 0 || name == "limit" && n == 0 {
							http.Error(w, "invalid "+name, 400)
							return
						}
					}
				}
			}
			if op.path == "/studio/title/nfo" && r.URL.Query().Get("revision") == "" {
				http.Error(w, "missing revision", http.StatusBadRequest)
				return
			}
			op.handler(w, r)
		})
	}
	spec := apiSpec(operations)
	mux.HandleFunc("GET /api/v1/openapi.json", func(w http.ResponseWriter, r *http.Request) { writeJSONBytes(w, 200, spec) })
	mux.HandleFunc("GET /api/v1/docs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(apiGuide)
	})
	return v1Errors(mux)
}

func (a *App) capabilities(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"server": "popcornd", "version": version.Version, "api": "v1", "openapi": "/api/v1/openapi.json", "features": []string{"library", "stream", "externalSubtitles", "progress", "activePlayback", "events", "studio", "scopedTokens", "search", "tv", "scan", "acquisition", "problemDetails"}})
}

func (a *App) v1Identity(w http.ResponseWriter, r *http.Request, needed string) (auth.User, string, bool) {
	token := bearerToken(r)
	if !strings.HasPrefix(token, "pc1_") {
		// Recheck the underlying session on long-lived subscriptions.
		user, ok := a.requireUser(w, r.WithContext(context.WithValue(r.Context(), authUserContextKey{}, auth.User{})))
		return user, "session", ok
	}
	var owner int64
	var library, scope string
	hash := sha256.Sum256([]byte(token))
	err := a.store.DB().QueryRowContext(r.Context(), "SELECT owner,library_id,scope FROM integration_keys WHERE digest=?", hash[:]).Scan(&owner, &library, &scope)
	if err != nil || a.auth == nil {
		http.Error(w, "invalid token", 401)
		return auth.User{}, "", false
	}
	u, err := a.auth.User(r.Context(), owner)
	if err != nil || u.Disabled || !u.IsAdmin || !(scope == needed || (scope == "play" && needed == "read") || (scope == "scan" && needed == "read" && r.URL.Path == "/api/v1/scan" && (r.Method == "GET" || r.Method == "HEAD"))) {
		http.Error(w, "forbidden", 403)
		return auth.User{}, "", false
	}
	u.IsAdmin = false
	u.RestrictLibraries = true
	u.AllowedLibraries = []string{library}
	return u, scope, true
}

func (a *App) issueKey(w http.ResponseWriter, r *http.Request) {
	u, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	var body struct {
		LibraryID string `json:"libraryId"`
		Scope     string `json:"scope"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.LibraryID == "" || a.libraryRoot(body.LibraryID) == "" || (body.Scope != "read" && body.Scope != "play" && body.Scope != "scan") {
		http.Error(w, "provide a configured libraryId and read, play or scan scope", 400)
		return
	}
	token := "pc1_" + rand.Text()
	digest := sha256.Sum256([]byte(token))
	res, err := a.store.DB().ExecContext(r.Context(), "INSERT INTO integration_keys(digest,owner,library_id,scope) VALUES(?,?,?,?)", digest[:], u.ID, body.LibraryID, body.Scope)
	if err != nil {
		http.Error(w, "could not issue token", 500)
		return
	}
	id, _ := res.LastInsertId()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, map[string]any{"id": id, "token": token})
}
func (a *App) revokeKey(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	if _, err := a.store.DB().ExecContext(r.Context(), "DELETE FROM integration_keys WHERE id=?", r.PathValue("id")); err != nil {
		http.Error(w, "could not revoke token", 500)
		return
	}
	w.WriteHeader(204)
}

func (a *App) libraryEvents(w http.ResponseWriter, r *http.Request) {
	f, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", 503)
		return
	}
	ctx := r.Context()
	var cursor int64
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			http.Error(w, "invalid event ID", 400)
			return
		}
		cursor = n
	} else if err := a.store.DB().QueryRowContext(ctx, "SELECT COALESCE(max(id),0) FROM library_events").Scan(&cursor); err != nil {
		http.Error(w, "events unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprintf(w, "id: %d\n: connected\n\n", cursor)
	f.Flush()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var heartbeat time.Time
	for {
		var first, last int64
		if err := a.store.DB().QueryRowContext(ctx, "SELECT COALESCE((SELECT min(id) FROM library_events),0),COALESCE((SELECT max(id) FROM library_events),0)").Scan(&first, &last); err != nil {
			return
		}
		// Idle connections only need authentication when sending data or
		// a keepalive. Recheck access before every replay batch.
		if cursor != last || time.Now().After(heartbeat) {
			user, scope, ok := a.v1Identity(discardResponse{header: http.Header{}}, r, "read")
			if !ok {
				return
			}
			if cursor < first-1 || cursor > last {
				cursor = last
				fmt.Fprintf(w, "id: %d\nevent: reset\ndata: {}\n\n", last)
			}
			if cursor < last {
				rows, err := a.store.DB().QueryContext(ctx, "SELECT id,library_id,topic,resource,coalesce(audience_user,0) FROM library_events WHERE id>? ORDER BY id LIMIT 128", cursor)
				if err != nil {
					return
				}
				var batch strings.Builder
				for rows.Next() {
					var lib, topic, resource string
					var owner int64
					if rows.Scan(&cursor, &lib, &topic, &resource, &owner) != nil {
						rows.Close()
						return
					}
					if !canReadEvent(user, scope, lib, topic, owner) {
						continue
					}
					payload := map[string]string{"resourceId": resource}
					if lib != "" {
						payload["libraryId"] = lib
					}
					data, _ := json.Marshal(payload)
					fmt.Fprintf(&batch, "id: %d\nevent: %s\ndata: %s\n\n", cursor, topic, data)
				}
				rows.Close()
				if rows.Err() != nil {
					return
				}
				if _, err := fmt.Fprint(w, batch.String()); err != nil {
					return
				}
				f.Flush()
				if cursor < last {
					continue
				}
			}
			if _, err := fmt.Fprintf(w, "id: %d\n: heartbeat\n\n", cursor); err != nil {
				return
			}
			f.Flush()
			heartbeat = time.Now().Add(20 * time.Second)
		}
		select {
		case <-a.ctx.Done():
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func canReadEvent(user auth.User, scope, lib, topic string, owner int64) bool {
	switch topic {
	case "import.completed":
		return scope == "session" && user.IsAdmin
	case "request.fulfilled":
		return scope == "session" && (user.IsAdmin || user.ID == owner)
	case "playback.started", "playback.stopped":
		return (scope == "play" || scope == "session") && user.ID == owner && user.CanAccessLibrary(lib)
	default:
		return owner == 0 && lib != "" && user.CanAccessLibrary(lib)
	}
}

type discardResponse struct{ header http.Header }

func (d discardResponse) Header() http.Header       { return d.header }
func (discardResponse) WriteHeader(int)             {}
func (discardResponse) Write(b []byte) (int, error) { return len(b), nil }
