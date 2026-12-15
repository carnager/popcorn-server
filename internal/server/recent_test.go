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
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				t.Error("invalid search")
				return
			}
			switch q.TMDbID {
			case 46:
				if q.Title != "Your Mother Your Mother Your Mother" {
					t.Error("wrong title")
				}
				fmt.Fprint(w, `{"results":[]}`)
				return
			case 47:
				fmt.Fprint(w, `{"results":[{"accepted":false}]}`)
				return
			case 48:
				fmt.Fprint(w, `{"results":[],"errors":["timeout"]}`)
				return
			case 49:
				fmt.Fprint(w, `{"results":[{"accepted":true,"release":{"seeders":0}}]}`)
				return
			case 42, 43:
				if q.Title != "Fixture" {
					t.Error("wrong title")
				}
			default:
				t.Error("bad check")
			}
			fmt.Fprint(w, `{"results":[{"Accepted":true,"Parsed":{"resolution":"1080p","source":"web-dl"},"Release":{"Title":"private-release","seeders":3}},{"Accepted":false}]}`)
		case "/3/movie/46":
			fmt.Fprint(w, `{"title":"Your Mother Your Mother Your Mother"}`)
		case "/3/movie/42", "/3/movie/43", "/3/movie/44", "/3/movie/47", "/3/movie/48", "/3/movie/49":
			details.Add(1)
			fmt.Fprintf(w, `{"title":"Fixture","release_date":"2025-01-02","adult":%t,"poster_path":"/test.jpg","overview":"Summary","vote_average":7.6,"imdb_id":"tt1234567"}`, r.URL.Path == "/3/movie/44")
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

	t.Run("ratings reuse provider cache", func(t *testing.T) {
		a.ratingsSlots = make(chan struct{}, 1)
		if err := a.store.SaveIMDbRating(ctx, media.IMDbRating{IMDbID: "tt1234567", Rating: 8.1, RottenTomatoes: 83, Metacritic: 74}); err != nil {
			t.Fatal(err)
		}
		before := details.Load()
		for range 2 {
			r := httptest.NewRequestWithContext(context.WithValue(ctx, authUserContextKey{}, admin), "GET", "/?kind=movie&tmdbId=42", nil)
			w := httptest.NewRecorder()
			a.discoverRatings(w, r)
			var scores externalRatings
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &scores) != nil || scores.TMDbRating != 7.6 || scores.IMDbRating != 8.1 || scores.RottenTomatoesRating != 83 || scores.MetacriticRating != 74 {
				t.Fatal(w.Body.String())
			}
		}
		if details.Load() != before+1 {
			t.Fatal("ratings cache miss")
		}
	})
	t.Run("full week without count cap", func(t *testing.T) {
		for page := range 3 {
			var batch []recentTitle
			for i := range 80 {
				batch = append(batch, recentTitle{"movie", 1000 + page*80 + i, now - 6*86400})
			}
			data, _ := json.Marshal(batch)
			run(a.acquisitionRecent, string(data), 204)
		}
		if _, err := db.Exec(`UPDATE recent_releases SET metadata=json_object('kind',kind,'tmdbId',tmdb_id,'title','Fixture '||tmdb_id) WHERE tmdb_id>=1000`); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(run(a.recentTitles, "", 200)), &hits); err != nil || len(hits) != 241 {
			t.Fatalf("got %d hits, err %v", len(hits), err)
		}
	})
	t.Run("feed is immediate and direct misses hide only the affected upload", func(t *testing.T) {
		data, _ := json.Marshal([]recentTitle{{"movie", 46, now - 30}, {"movie", 47, now - 30}, {"movie", 48, now - 30}, {"movie", 49, now - 30}})
		run(a.acquisitionRecent, string(data), 204)
		a.hydrateRecent(ctx)
		check := func(want int) {
			t.Helper()
			if err := json.Unmarshal([]byte(run(a.recentTitles, "", 200)), &hits); err != nil || len(hits) != want {
				t.Fatalf("got %d hits, want %d, err %v", len(hits), want, err)
			}
		}
		check(245)
		if searches.Load() != 1 {
			t.Fatal("Browse triggered tracker searches")
		}
		for id := 46; id <= 49; id++ {
			run(a.requestAvailability, fmt.Sprintf(`{"kind":"movie","tmdbId":%d}`, id), 200)
		}
		run(a.acquisitionRecent, string(data), 204)
		check(242)
		if hits[1].TMDbID != 48 {
			t.Fatal("partial result hid a listing")
		}
		data, _ = json.Marshal([]recentTitle{{"movie", 46, now}})
		run(a.acquisitionRecent, string(data), 204)
		check(243)
	})
	t.Run("localized miss cannot hide a verified upload", func(t *testing.T) {
		const id = 1284046
		before := searches.Load()
		for _, variant := range []struct {
			lang, title string
			available   bool
		}{
			{"de-DE", "Onslaught - Der perfekte Soldat", false},
			{"en-US", "Onslaught", true},
		} {
			_, err := db.Exec(`INSERT INTO recent_releases(kind,tmdb_id,language,added,metadata,checked_at,available)
				VALUES('movie',?,?,?,json_object('kind','movie','tmdbId',?,'title',?),?,?)`,
				id, variant.lang, now, id, variant.title, now, variant.available)
			if err != nil {
				t.Fatal(err)
			}
		}
		old := admin.MetadataLanguage
		defer func() { admin.MetadataLanguage = old }()
		admin.MetadataLanguage = "de-DE"
		if err := json.Unmarshal([]byte(run(a.recentTitles, "", 200)), &hits); err != nil || len(hits) != 1 || hits[0].Title != "Onslaught - Der perfekte Soldat" {
			t.Fatalf("German Browse lost the localized title: %v %v", hits, err)
		}
		if _, err := db.Exec("UPDATE recent_releases SET added=added-1 WHERE tmdb_id=? AND language='en-US'", id); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(run(a.recentTitles, "", 200)), &hits); err != nil || len(hits) != 0 || searches.Load() != before {
			t.Fatal("an older upload or a new tracker search affected Browse")
		}
	})
}
