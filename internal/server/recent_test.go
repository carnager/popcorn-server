package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestRecentAndCheckDoNotRequest(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	_, admin, err := auth.NewStore(db).EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	var searches, details atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			fmt.Fprint(w, `{"service":"popcorn-fetch","indexers":1}`)
		case "/api/search":
			searches.Add(1)
			if r.Header.Get("Authorization") != "Bearer mock-bridge" {
				t.Error("wrong credential")
			}
			var q MediaRequest
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.TMDbID != 42 || q.Title != "Fixture" {
				t.Error("bad check")
			}
			fmt.Fprint(w, `{"results":[{"Accepted":true,"Parsed":{"resolution":"1080p","source":"web-dl"},"Release":{"Title":"private-release"}},{"Accepted":false}]}`)
		case "/3/movie/42", "/3/movie/43", "/3/movie/44":
			details.Add(1)
			fmt.Fprintf(w, `{"title":"Fixture","release_date":"2025-01-02","adult":%t,"poster_path":"/test.jpg","overview":"Summary"}`, r.URL.Path == "/3/movie/44")
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	withTMDbBaseURL(t, mock.URL)
	a := &App{store: media.NewStore(db), ctx: ctx, log: slog.Default(), cfg: config.Config{TMDbAPIKey: "test"}, availabilitySlots: make(chan struct{}, 2), cache: responseCache{entries: map[string]cachedResponse{}}}
	for k, v := range map[string]string{"acquisition.apiToken": "mock-bridge", "acquisition.webhookUrl": mock.URL + "/webhook"} {
		if err := a.saveAppSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO media_items(library_id,kind,path,title,sort_title,tmdb_id,size_bytes,mtime_unix) VALUES('movies','movie','/test/video.mkv','Owned','owned','43',1000,1)`); err != nil {
		t.Fatal(err)
	}
	run := func(f http.HandlerFunc, body string, want int) string {
		t.Helper()
		r := httptest.NewRequestWithContext(context.WithValue(ctx, authUserContextKey{}, admin), "POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		f(w, r)
		if w.Code != want {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	now := time.Now().Unix()
	data, _ := json.Marshal([]recentTitle{{"movie", 42, now}, {"movie", 42, now - 300}, {"movie", 43, now}, {"movie", 44, now}, {"movie", 45, now - 864000}})
	run(a.acquisitionRecent, `[{"kind":"movie","tmdbId":1,"added":1,"url":"private"}]`, 400)
	for range 2 {
		run(a.acquisitionRecent, string(data), 204)
		a.hydrateRecent(ctx)
	}
	var hits []RequestSearchHit
	if err := json.Unmarshal([]byte(run(a.recentTitles, "", 200)), &hits); err != nil || len(hits) != 1 || hits[0].TMDbID != 42 || hits[0].PosterURL == "" || details.Load() != 3 {
		t.Fatalf("recent %+v %v, detail calls %d", hits, err, details.Load())
	}
	for range 2 {
		out := run(a.requestAvailability, `{"kind":"movie","tmdbId":42}`, 200)
		if !strings.Contains(out, "1080p") || !strings.Contains(out, `"matches":1`) || strings.Contains(out, "private-release") {
			t.Fatal(out)
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM media_requests").Scan(&count); err != nil || count != 0 || searches.Load() != 1 {
		t.Fatalf("requests %d searches %d error %v", count, searches.Load(), err)
	}
}
