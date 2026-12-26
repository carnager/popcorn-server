package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

// The TV app names the state only when it changes. Its first report comes too
// early to count, so a later unnamed one has to announce the playback.
func TestHeartbeatStartsScrobble(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	users, store := auth.NewStore(db), media.NewStore(db)
	if _, _, err := users.EnsureBootstrap(ctx, "admin", "password123"); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertItem(ctx, media.Item{LibraryID: "a", Kind: "movie", Title: "Movie", Year: 2020, IMDbID: "tt0001", Path: "/movie.mkv", DurationMS: 7200000}); err != nil {
		t.Fatal(err)
	}
	var userID, itemID int64
	if err := db.QueryRow("SELECT (SELECT id FROM users), (SELECT id FROM media_items)").Scan(&userID, &itemID); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveTraktAccount(ctx, media.TraktAccount{UserID: userID, AccessToken: "token", ExpiresAt: time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	sent := make(chan string, 10)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent <- r.URL.Path
		w.WriteHeader(201)
	}))
	defer upstream.Close()
	app := New(Options{
		Config: config.Config{Libraries: []config.Library{{ID: "a", Type: "movies", Path: "/"}}, TraktClientID: "id", TraktAPIURL: upstream.URL},
		Store:  store, Auth: users, Log: slog.New(slog.DiscardHandler),
	})
	defer app.Close()
	routes := app.Routes()
	call := func(method, path, token, body string) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	login := call("POST", "/api/auth/login", "", `{"username":"admin","password":"password123"}`)
	_, token, _ := strings.Cut(login, `"token":"`)
	token, _, _ = strings.Cut(token, `"`)
	report := func(state string, seconds int, want string) {
		t.Helper()
		call("PUT", fmt.Sprintf("/api/items/%d/progress", itemID), token,
			fmt.Sprintf(`{"positionMs":%d,"durationMs":7200000,"state":%q,"continuousMs":%[1]d}`, seconds*1000, state))
		wait := 5 * time.Second
		if want == "" {
			wait = 100 * time.Millisecond
		}
		got := ""
		select {
		case got = <-sent:
		case <-time.After(wait):
		}
		if got != want {
			t.Fatalf("%q at %d s sent %q, want %q", state, seconds, got, want)
		}
	}
	report("playing", 6, "")
	report("", 60, "")
	report("", 130, "/scrobble/start")
	report("", 140, "")
	report("paused", 150, "/scrobble/pause")
	report("", 150, "")
	report("playing", 151, "/scrobble/start")
	report("", 160, "")
	report("stopped", 170, "/scrobble/pause")
	report("", 170, "")
}
