package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"popcorn/internal/auth"
	legacyserver "popcorn/internal/caramel/server"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
	"popcorn/internal/server"
)

func TestSharedSession(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{DatabasePath: filepath.Join(dir, "popcorn.db"), TMDbReadToken: "fixture"}
	db, err := database.Open(cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := auth.NewStore(db)
	admin, err := store.BootstrapAdmin(t.Context(), "owner", "Owner", "password123")
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := store.CreateUser(t.Context(), auth.CreateUserInput{Username: "viewer", Password: "password123", RestrictLibraries: true, AllowedLibraries: []string{"other"}})
	if err != nil {
		t.Fatal(err)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sync/history/movies":
			fmt.Fprint(w, `[{"id":10,"watched_at":"2026-02-01T10:00:00Z","movie":{"title":"Test","ids":{"tmdb":42}}}]`)
			return
		case "/sync/history/episodes":
			fmt.Fprint(w, `[{"id":11,"watched_at":"2026-02-02T10:00:00Z","show":{"title":"Series","ids":{"tmdb":343}},"episode":{"season":1,"number":2,"title":"Pilot","ids":{"tmdb":999}}},
             {"id":12,"watched_at":"2026-02-03T10:00:00Z","show":{"title":"Series","ids":{"tmdb":343}},"episode":{"season":1,"number":3,"title":"Next"}}]`)
			return
		}
		if r.URL.Path != "/users/settings" || r.Header.Get("trakt-api-key") != "popcorn-app" {
			w.WriteHeader(404)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer first":
			fmt.Fprint(w, `{"user":{"username":"alice","ids":{"uuid":"original"}}}`)
		case "Bearer changed":
			fmt.Fprint(w, `{"user":{"username":"bob","ids":{"uuid":"different"}}}`)
		default:
			w.WriteHeader(401)
		}
	}))
	defer provider.Close()
	cfg.TraktClientID = "popcorn-app"
	cfg.TraktAPIURL = provider.URL
	app := server.New(server.Options{Config: cfg, Store: media.NewStore(db), Auth: store, Log: slog.New(slog.DiscardHandler)})
	defer app.Close()
	api := app.Routes()
	// Simulate a pre-existing, differently numbered standalone profile.
	legacy, err := legacyserver.Open(cfg.DatabasePath + ".caramel.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO accounts VALUES(17,'old-name',x'00',x'00');
 INSERT INTO plays(user,target,watched,nonce) VALUES('user-17','movie/42','2025-11-07T01:02:03Z','fixture');
 INSERT INTO preferences VALUES('user-17','de','de-DE','DE','Europe/Berlin')`); err != nil {
		t.Fatal(err)
	}
	legacy.Close()
	previous := *caramelConfig
	defer func() { *caramelConfig = previous }()
	*caramelConfig = filepath.Join(dir, "guide.toml")
	if err = os.WriteFile(*caramelConfig, []byte(fmt.Sprintf("database='popcorn.db.caramel.db'\n[popcorn_profiles]\n%d=17\n", admin.ID)), 0600); err != nil {
		t.Fatal(err)
	}
	h, closeMount, err := mount(t.Context(), cfg, db, store, app, api)
	if err != nil {
		t.Fatal(err)
	}
	defer closeMount()
	var cookie *http.Cookie
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d", method, path, w.Code, status)
		}
		return w
	}
	login := func(name string) {
		t.Helper()
		cookie = call("POST", "/api/auth/login", fmt.Sprintf(`{"username":%q,"password":"password123"}`, name), 200).Result().Cookies()[0]
	}
	for old, want := range map[string]string{
		"/caramel/history":                     "/history",
		"/caramel/saved":                       "/watchlist",
		"/discover":                            "/caramel/discover",
		"/discover/?tab=upcoming":              "/caramel/discover",
		"/discover?tab=request&q=M%26M+Berlin": "/caramel/search?q=M%26M+Berlin",
		"/discover?tab=requests":               "/caramel/requests",
		"/requests":                            "/caramel/requests",
	} {
		if got := call("GET", old, "", 302).Header().Get("Location"); got != want {
			t.Errorf("%s redirected to %q, want %q", old, got, want)
		}
	}
	const base = "/caramel/api/v1/"
	if !strings.Contains(call("GET", "/caramel/journal", "", 200).Body.String(), `<base href="/caramel/">`) {
		t.Fatal("missing embedded UI")
	}
	if !strings.Contains(call("GET", base+"catalog", "", 200).Body.String(), `"loginRequired":true`) {
		t.Fatal("missing login prompt")
	}
	call("GET", base+"history", "", 401)
	call("POST", base+"register", "", 401)
	login("owner")
	if err := media.NewStore(db).UpsertItem(t.Context(), media.Item{LibraryID: "movies", Path: filepath.Join(dir, "movie.mp4"), Kind: "movie", Title: "Test", TMDbID: "42"}); err != nil {
		t.Fatal(err)
	}
	const lookup = `{"kind":"movie","ids":[42]}`
	if !strings.Contains(call("POST", "/api/caramel/library", lookup, 200).Body.String(), "libraryItemId") {
		t.Fatal("missing local movie")
	}

	native := func(token string, status int) string {
		t.Helper()
		r := httptest.NewRequest("GET", base+"trakt/status", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("native Trakt status: %d want %d", w.Code, status)
		}
		return w.Body.String()
	}
	native("invalid", 401)
	if strings.Contains(native(cookie.Value, 200), `"name"`) {
		t.Fatal("unlinked profile")
	}
	// Both users have the same progress, but only the owner can see this library.
	if _, err := db.Exec(`
    INSERT INTO media_shows(library_id,show_title,sort_title,tmdb_id) VALUES('movies','Series','Series','343');
    INSERT INTO media_items(library_id,path,kind,title,sort_title,show_title,season_number,episode_number,tmdb_id,mtime_unix)
    VALUES('movies','episode.mkv','episode','Pilot','Pilot','Series',1,2,'999',0),
          ('movies','started.mkv','movie','Partial','Partial',NULL,NULL,NULL,'93',0);
    INSERT INTO playback_progress(user_id,item_id,position_ms,completed,updated_at)
    SELECT u.id,i.id,300,i.title!='Partial','2026-01-03 04:05:06' FROM users u CROSS JOIN media_items i;`); err != nil {
		t.Fatal(err)
	}
	history := func() string { return call("GET", base+"history", "", 200).Body.String() }
	local := history()
	if strings.Count(local, `"local":true`) != 2 || !strings.Contains(local, "tv/343/1/2") || !strings.Contains(local, "2026-01-03T04:05:06Z") || strings.Contains(local, "movie/93") || strings.Count(local, "movie/42") != 2 {
		t.Fatal("incorrect local history", local)
	}
	if _, err := db.Exec("DELETE FROM playback_progress WHERE user_id=? AND item_id IN (SELECT id FROM media_items WHERE kind='episode')", admin.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(history(), "tv/343/1/2") {
		t.Fatal("unwatched episode remained in history")
	}
	// A catalogue save should become playable automatically, and either
	// client can remove it. Only one entry appears for overlapping saves.
	var itemID int64
	if err := db.QueryRow("SELECT id FROM media_items WHERE tmdb_id='42'").Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	saved := func() string { return call("GET", base+"wishlist", "", 200).Body.String() }
	library := func() media.Watchlist {
		t.Helper()
		w, err := media.NewStore(db).ListWatchlist(t.Context(), admin.ID, 200)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	call("PUT", base+"wishlist/movie/42", `{"name":"Test"}`, 204)
	call("PUT", base+"wishlist/tv/343", `{"name":"Series"}`, 204)
	call("PUT", base+"wishlist/movie/900", `{"name":"Later"}`, 204)
	if w := library(); len(w.Items) != 1 || len(w.Shows) != 1 || w.Items[0].ID != itemID || w.Shows[0].Title != "Series" {
		t.Fatalf("shared watchlist: %+v", w)
	}
	call("PUT", base+"episode-saves", `{"target":"tv/343/1/2","name":"Pilot","saved":true}`, 204)
	checkWatchlist := func(n int) {
		t.Helper()
		var data struct {
			Missing  []struct{ Target, Name string }
			Episodes []struct {
				Target string
				Item   *media.Item
			}
		}
		if err := json.Unmarshal(call("GET", "/api/watchlist?catalogue=1&limit=1000", "", 200).Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		if len(data.Missing) != n || n == 1 && (data.Missing[0].Target != "movie/900" || data.Missing[0].Name != "Later") {
			t.Fatalf("missing titles: %v", data.Missing)
		}
		if len(data.Episodes) != 1 || data.Episodes[0].Item == nil || data.Episodes[0].Item.EpisodeNumber != 2 {
			t.Fatal("saved episode not linked")
		}
	}
	checkWatchlist(1)
	if err := media.NewStore(db).UpsertItem(t.Context(), media.Item{LibraryID: "movies", Path: filepath.Join(dir, "later.mp4"), Kind: "movie", Title: "Later", TMDbID: "900"}); err != nil {
		t.Fatal(err)
	}
	checkWatchlist(0)
	if len(library().Items) != 2 {
		t.Fatal("newly available title did not appear")
	}
	itemPath := fmt.Sprintf("/api/items/%d/watchlist", itemID)
	call("DELETE", itemPath, "", 204)
	if strings.Contains(saved(), "movie/42") {
		t.Fatal("library removal not reflected in Saved")
	}
	call("PUT", itemPath, "", 200)
	if !strings.Contains(saved(), "movie/42") {
		t.Fatal("missing local bookmark")
	}
	call("DELETE", base+"wishlist/movie/42", "", 204)
	if len(library().Items) != 1 {
		t.Fatal("catalogue removal not reflected in library")
	}
	call("DELETE", base+"wishlist/tv/343", "", 204)
	if len(library().Shows) != 0 {
		t.Fatal("series remained on watchlist")
	}
	call("PUT", base+"ratings", `{"target":"movie/42","score":7}`, 204)
	call("PUT", base+"taste", `{"genre":18,"affinity":1}`, 200)
	if !strings.Contains(history(), `"movie/42":7`) {
		t.Fatal("rating lost")
	}
	call("POST", base+"history", `{"target":"movie/808","name":"Manual play","nonce":"manualplaytesting01"}`, 200)
	if !strings.Contains(call("GET", "/api/history", "", 200).Body.String(), "Manual play") {
		t.Fatal("missing manual play in Popcorn history")
	}
	link := func(value string) {
		if err := media.NewStore(db).SaveTraktAccount(t.Context(), media.TraktAccount{UserID: admin.ID, AccessToken: value, RefreshToken: "fixture", ExpiresAt: "2099-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	checkMatches := func(allowed bool) {
		t.Helper()
		var data struct {
			Source string
			Items  []struct {
				Target, ShowTitle string
				Item              *media.Item
			}
		}
		if err := json.Unmarshal(call("GET", "/api/history", "", 200).Body.Bytes(), &data); err != nil || data.Source != "trakt" {
			t.Fatalf("Trakt history: %v %s", err, data.Source)
		}
		found := map[string]bool{}
		for _, entry := range data.Items {
			found[entry.Target] = entry.Item != nil
			if entry.Target == "tv/343/1/3" && entry.ShowTitle != "Series" {
				t.Fatal("missing series name")
			}
		}
		for target, want := range map[string]bool{"movie/42": allowed, "tv/343/1/2": allowed, "tv/343/1/3": false} {
			if got, ok := found[target]; !ok || got != want {
				t.Fatalf("library match for %s: %v", target, found)
			}
		}
	}
	link("first")
	checkMatches(true)
	if strings.Contains(history(), `"local":true`) {
		t.Fatal("linked user received local progress")
	}
	if !strings.Contains(native(cookie.Value, 200), `"name":"alice"`) {
		t.Fatal("shared Trakt link missing")
	}
	// A managed Trakt preview imports through the same watchlist view,
	// with no upload queued for the change that came from Trakt itself.
	if _, err := db.Exec(`UPDATE trakt_links SET phase='preview' WHERE user=?`, admin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO trakt_stage(user,source,rkey,target,stamp,name,year,score)
    VALUES(?,'watchlist','movie/88','movie/88','','Eighty Eight','2024',0)`, admin.ID); err != nil {
		t.Fatal(err)
	}
	call("POST", base+"trakt/apply", "", 200)
	if !strings.Contains(saved(), "movie/88") {
		t.Fatal("missing imported Trakt bookmark")
	}
	var queued int
	if err := db.QueryRow("SELECT count(*) FROM trakt_queue WHERE user=?", admin.ID).Scan(&queued); err != nil || queued != 0 {
		t.Fatal("Trakt import echoed", err, queued)
	}
	if !strings.Contains(call("GET", base+"tmdb/saved", "", 200).Body.String(), "Eighty Eight") {
		t.Fatal("missing saved summary")
	}
	call("POST", base+"trakt/disconnect", "", 403)
	link("changed")
	native(cookie.Value, 409)
	link("first")
	native(cookie.Value, 200)

	if !strings.Contains(call("GET", "/api/auth/me", "", 200).Body.String(), `"caramel":true`) {
		t.Fatal("missing navigation")
	}
	if !strings.Contains(call("GET", base+"catalog", "", 200).Body.String(), "de-DE") {
		t.Fatal("preferences missing")
	}
	if !strings.Contains(call("GET", base+"history", "", 200).Body.String(), "movie/42") {
		t.Fatal("legacy history missing")
	}
	var playback struct {
		Name             string
		Offline, Expired bool
	}
	if json.Unmarshal(call("GET", base+"popcorn", "", 200).Body.Bytes(), &playback) != nil || playback.Name != "owner" || playback.Offline || playback.Expired {
		t.Fatal("shared playback unavailable", playback)
	}
	call("GET", base+"popcorn/requests", "", 200)
	call("DELETE", base+"popcorn", "", 403)
	call("POST", "/api/auth/logout", "", 204)
	call("GET", base+"history", "", 401)
	login("viewer")
	if err := media.NewStore(db).SaveTraktAccount(t.Context(), media.TraktAccount{UserID: viewer.ID, AccessToken: "fixture", ExpiresAt: "2099-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	checkMatches(false)
	checkLanguage := func(want string) {
		t.Helper()
		for _, bearer := range []bool{false, true} {
			req := httptest.NewRequest("GET", base+"catalog", nil)
			if bearer {
				req.Header.Set("Authorization", "Bearer "+cookie.Value)
			} else {
				req.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			var catalog struct{ Preferences struct{ Language string } }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &catalog) != nil || catalog.Preferences.Language != want {
				t.Fatalf("bearer=%v: got catalogue language %q, want %q", bearer, catalog.Preferences.Language, want)
			}
		}
	}
	for _, pair := range [][2]string{{"de-DE", "de-DE"}, {"en-GB", "en-US"}, {"de-AT", "de-DE"}} {
		if err := store.SetMetadataLanguage(t.Context(), viewer.ID, pair[0]); err != nil {
			t.Fatal(err)
		}
		checkLanguage(pair[1])
	}
	call("PUT", base+"preferences", `{"ui":"de","language":"en-US","region":"AT","zone":"Europe/Vienna"}`, 204)
	checkLanguage("en-US")
	if strings.Contains(call("POST", "/api/caramel/library", lookup, 200).Body.String(), "libraryItemId") {
		t.Fatal("restricted library leaked")
	}

	if strings.Contains(history(), "movie/42") || strings.Contains(history(), "tv/343/1/2") {
		t.Fatal("history crossed accounts")
	}
	r := httptest.NewRequest("GET", base+"history", nil)
	r.AddCookie(cookie)
	r.Header.Set("X-Caramel-Profile", "user-17")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 409 {
		t.Fatal("stale profile guard", w.Code)
	}
}

func TestCompatibility(t *testing.T) {
	h := legacyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/caramel/api/v1/history?x=1" || r.Header.Get("Cookie") != "popcorn_token=fixture" {
			t.Error("lost path or session")
		}
		w.WriteHeader(204)
	}), "192.168.0.200:8097")
	r := httptest.NewRequest("GET", "/api/v1/history?x=1", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("Cookie", "popcorn_token=fixture")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	r = httptest.NewRequest("GET", "/history?month=2026-12", nil)
	r.Host = "other.invalid"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Header().Get("Location") != "http://192.168.0.200:8097/caramel/history?month=2026-12" {
		t.Fatal(w.Header())
	}
}
