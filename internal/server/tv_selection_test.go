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

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestTVSelectionAndMonitoring(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(filepath.Join(t.TempDir(), "picker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	users := auth.NewStore(db)
	_, admin, err := users.EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	member, err := users.CreateUser(ctx, auth.CreateUserInput{Username: "viewer", Password: "password123"})
	if err != nil {
		t.Fatal(err)
	}
	var searches atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			fmt.Fprint(w, `{"service":"popcorn-fetch","indexers":1,"tvSelection":true}`)
		case "/3/tv/88":
			fmt.Fprint(w, `{"name":"Fixture","seasons":[{"season_number":0,"episode_count":4},{"season_number":1,"episode_count":1},{"season_number":2,"episode_count":3}],"overview":"Test","external_ids":{"tvdb_id":8,"imdb_id":"tt1234567"}}`)
		case "/api/search":
			searches.Add(1)
			var q struct {
				Season  int
				Episode *int
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.Season != 2 || q.Episode == nil {
				t.Error("unscoped tracker query")
			}
			fmt.Fprint(w, `{"tvOptions":[{"season":1,"resolution":"1080p"},{"season":2,"episode":1},{"season":2,"episode":3,"resolution":"private-release"}],"results":[{"accepted":true,"release":{"seeders":3}}]}`)
		case "/webhook":
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer mock.Close()
	withTMDbBaseURL(t, mock.URL)
	a := &App{ctx: ctx, log: slog.Default(), store: media.NewStore(db), auth: users, cfg: config.Config{TMDbAPIKey: "test"}, availabilitySlots: make(chan struct{}, 2), cache: responseCache{entries: map[string]cachedResponse{}}}
	for k, v := range map[string]string{"acquisition.apiToken": "mock", "acquisition.webhookUrl": mock.URL + "/webhook"} {
		if err := a.saveAppSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	run := func(user auth.User, handler http.HandlerFunc, payload string, want int) string {
		t.Helper()
		req := httptest.NewRequestWithContext(context.WithValue(ctx, authUserContextKey{}, user), "POST", "/", strings.NewReader(payload))
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != want {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	add := func(ep int) {
		t.Helper()
		_, err := db.Exec(`INSERT INTO media_items(library_id,kind,path,title,sort_title,show_title,season_number,episode_number,size_bytes,mtime_unix) VALUES('shows','episode',?,'Test','test','Fixture',2,?,1000,1)`, fmt.Sprintf("/test/%d.mkv", ep), ep)
		if err != nil {
			t.Fatal(err)
		}
	}
	add(1)
	if _, err := db.Exec("INSERT INTO recent_releases(kind,tmdb_id,language,added,available) VALUES('tv',88,?,1,1)", recentLanguage(member.MetadataLanguage)); err != nil {
		t.Fatal(err)
	}
	out := run(member, a.requestAvailability, `{"kind":"tv","tmdbId":88}`, 200)
	var guide Availability
	if json.Unmarshal([]byte(out), &guide) != nil || guide.State != "guide" || len(guide.TVOptions) != 6 || !guide.TVOptions[3].InLibrary || guide.TVOptions[2].InLibrary || searches.Load() != 0 {
		t.Fatal(out)
	}
	run(member, a.requestAvailability, `{"kind":"tv","tmdbId":88,"season":2}`, 400)
	for _, ep := range []int{0, 2, 3, 3} {
		out = run(member, a.requestAvailability, fmt.Sprintf(`{"kind":"tv","tmdbId":88,"season":2,"episode":%d}`, ep), 200)
		var result Availability
		if json.Unmarshal([]byte(out), &result) != nil || (result.State == "available") != (ep == 3) || strings.Contains(out, "private-release") {
			t.Fatal(out)
		}
	}
	var checked int
	if err := db.QueryRow("SELECT checked_at FROM recent_releases WHERE tmdb_id=88").Scan(&checked); err != nil || checked != 0 {
		t.Fatalf("target changed Browse: %v %d", err, checked)
	}
	if searches.Load() != 3 {
		t.Fatal("target cache not isolated")
	}
	run(member, a.requestsCreate, `{"kind":"tv","tmdbId":88,"episode":3}`, 400)
	run(member, a.requestsCreate, `{"kind":"tv","tmdbId":88,"seasons":[1,2],"episode":3}`, 400)
	out = run(member, a.requestsCreate, `{"kind":"tv","tmdbId":88,"seasons":[2],"episode":3}`, 201)
	var created MediaRequest
	if json.Unmarshal([]byte(out), &created) != nil || created.Episode != 3 || created.Status != "pending" {
		t.Fatal(out)
	}
	run(member, a.requestsCreate, `{"kind":"tv","tmdbId":88,"seasons":[2],"episode":0}`, 409)
	a.reconcileFulfilledRequests(ctx)
	list, err := a.listMediaRequests(ctx, "", 0)
	if err != nil || len(list) != 1 || list[0].Episode != 3 || list[0].Status != "pending" {
		t.Fatalf("wrong episode fulfilled request: %+v %v", list, err)
	}
	add(3)
	a.reconcileFulfilledRequests(ctx)
	got, err := a.getMediaRequest(ctx, created.ID)
	if err != nil || got.Status != "available" {
		t.Fatalf("exact episode: %+v %v", got, err)
	}
	out = run(member, a.requestsCreate, `{"kind":"tv","tmdbId":88,"seasons":[2],"episode":0}`, 201)
	var pack MediaRequest
	if json.Unmarshal([]byte(out), &pack) != nil {
		t.Fatal(out)
	}
	a.reconcileFulfilledRequests(ctx)
	if got, err := a.getMediaRequest(ctx, pack.ID); err != nil || got.Status != "pending" {
		t.Fatalf("partial library fulfilled pack: %+v %v", got, err)
	}
	if _, err := db.Exec("UPDATE media_requests SET status='importing',updated_at=CURRENT_TIMESTAMP WHERE id=?", pack.ID); err != nil {
		t.Fatal(err)
	}
	add(2)
	a.reconcileFulfilledRequests(ctx)
	if got, err := a.getMediaRequest(ctx, pack.ID); err != nil || got.Status != "available" {
		t.Fatalf("imported pack: %+v %v", got, err)
	}
	const monitor = `{"tmdbId":88,"enabled":true}`
	run(member, a.requestsMonitoredUpsert, monitor, 403)
	run(admin, a.requestsMonitoredUpsert, monitor, 200)
	shows, err := a.listMonitoredShows(ctx, true)
	if err != nil || len(shows) != 1 || shows[0].TMDbID != 88 {
		t.Fatal(shows, err)
	}
	run(admin, a.requestsMonitoredUpsert, `{"tmdbId":88,"enabled":false}`, 200)
	shows, err = a.listMonitoredShows(ctx, true)
	if err != nil || len(shows) != 0 {
		t.Fatal(shows, err)
	}
}

func TestRateLimitedPicker(t *testing.T) {
	r := Availability{State: "busy", RetryAfter: 241, TVOptions: []tvOption{{Season: 1}}}
	if msg := r.describe("tv"); !strings.Contains(msg, "5 minutes") || !strings.Contains(msg, "missing") {
		t.Fatal(msg)
	}
	r.RetryAfter = 0
	if msg := r.describe("tv"); strings.Contains(msg, "rate limit") {
		t.Fatal(msg)
	}
}
