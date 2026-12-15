package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"popcorn/internal/auth"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestArrDispatchAndQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	db, err := database.Open(filepath.Join(t.TempDir(), "arr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	defer cancel()
	_, admin, err := auth.NewStore(db).EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, log: slog.New(slog.NewTextHandler(io.Discard, nil)), store: media.NewStore(db)}
	for _, row := range []struct {
		kind, status, seasons string
		id                    int
	}{{"tv", "approved", "[2]", 10}, {"movie", "approved", "", 20}, {"tv", "pending", "", 30}, {"movie", "declined", "", 40}} {
		if _, err := db.Exec(`INSERT INTO media_requests(user_id,kind,title,tmdb_id,tvdb_id,seasons_json,status,year) VALUES(?,?,?,?,?,?,?,2001)`, admin.ID, row.kind, "Fixture", row.id, row.id+1, row.seasons, row.status); err != nil {
			t.Fatal(err)
		}
	}
	var adds atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			t.Error("wrong credential")
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /sonarr/api/v3/series", "GET /radarr/api/v3/movie":
			fmt.Fprint(w, "[]")
		case "GET /sonarr/api/v3/series/lookup":
			if r.URL.Query().Get("term") != "tvdb:11" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `[{"tvdbId":12},{"tvdbId":11,"seasons":[{"seasonNumber":1},{"seasonNumber":2}]}]`)
		case "GET /radarr/api/v3/movie/lookup":
			if r.URL.Query().Get("term") != "tmdb:20" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `[{"tmdbId":20}]`)
		case "POST /sonarr/api/v3/series", "POST /radarr/api/v3/movie":
			adds.Add(1)
			var body struct {
				QualityProfileID, TVDbID, TMDbID int
				RootFolderPath                   string
				Seasons                          []struct{ Monitored bool }
				AddOptions                       struct {
					SearchForMovie, SearchForMissingEpisodes bool
					Monitor                                  string
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.QualityProfileID != 7 || body.RootFolderPath != "/media" {
				t.Errorf("bad destination %+v", body)
			}
			if strings.HasPrefix(r.URL.Path, "/sonarr") {
				if body.TVDbID != 11 || !body.AddOptions.SearchForMissingEpisodes || body.AddOptions.Monitor != "skip" || len(body.Seasons) != 2 || body.Seasons[0].Monitored || !body.Seasons[1].Monitored {
					t.Errorf("bad season scope %+v", body)
				}
			} else if body.TMDbID != 20 || !body.AddOptions.SearchForMovie {
				t.Errorf("bad movie %+v", body)
			}
			fmt.Fprint(w, `{"id":123}`)
		case "GET /sonarr/api/v3/queue":
			fmt.Fprint(w, `{"records":[{"seriesId":123,"episode":{"seasonNumber":1},"size":900,"sizeleft":900},{"seriesId":123,"episode":{"seasonNumber":2},"size":100,"sizeleft":25,"status":"downloading"}]}`)
		case "GET /radarr/api/v3/queue":
			fmt.Fprint(w, `{"records":[{"movieId":123,"size":100,"sizeleft":0,"status":"completed"}]}`)
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	endpoint := func(name string) arrEndpoint {
		return arrEndpoint{URL: server.URL + "/" + name, APIKey: "secret", RootFolder: "/media", QualityProfileID: 7}
	}
	p := acquisitionProviders{Provider: "arr", Sonarr: endpoint("sonarr"), Radarr: endpoint("radarr")}
	for i := 0; i < 3; i++ {
		a.syncArr(ctx, p, map[int]bool{})
	}
	if adds.Load() != 2 {
		t.Fatalf("expected one submission per approved title, got %d", adds.Load())
	}
	show, err := a.getMediaRequest(ctx, 1)
	if err != nil || show.Status != "downloading" || show.Progress != 75 || show.ExternalID != "Sonarr:123" {
		t.Fatalf("show %+v %v", show, err)
	}
	// A delayed second approval cannot reset queue progress or start another search.
	req := httptest.NewRequestWithContext(context.WithValue(ctx, authUserContextKey{}, admin), "POST", "/", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	a.requestsApprove(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"downloading"`) {
		t.Fatal(rec.Body.String())
	}
	movie, err := a.getMediaRequest(ctx, 2)
	if err != nil || movie.Status != "importing" || movie.ExternalID != "Radarr:123" {
		t.Fatalf("movie %+v %v", movie, err)
	}
}

func TestArrSettingsAndOptions(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "arr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := &App{ctx: ctx, store: media.NewStore(db), log: slog.Default(), arrWake: make(chan struct{}, 1)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			t.Error("bad key")
		}
		switch r.URL.Path {
		case "/api/v3/system/status":
			fmt.Fprint(w, `{"appName":"Sonarr"}`)
		case "/api/v3/qualityprofile":
			fmt.Fprint(w, `[{"id":2,"name":"HD"}]`)
		case "/api/v3/rootfolder":
			fmt.Fprint(w, `[{"path":"/tv"}]`)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	handler := func(body string, f http.HandlerFunc, want int) string {
		t.Helper()
		req := httptest.NewRequestWithContext(context.WithValue(ctx, authUserContextKey{}, auth.User{ID: 1, IsAdmin: true}), "POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		f(w, req)
		if w.Code != want || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("%d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	if err := a.saveAppSetting(ctx, "acquisition.apiToken", "bridge-token"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := a.loadAcquisitionSettings(ctx)
	if !cfg.Providers.bridge() {
		t.Fatal("lost existing bridge")
	}
	body := fmt.Sprintf(`{"providers":{"provider":"arr","sonarr":{"url":%q,"apiKey":"secret","rootFolder":"/tv","qualityProfileId":2}}}`, server.URL)
	handler(body, a.adminAcquisitionSave, 200)
	handler("", a.adminAcquisitionGet, 200)
	opts := handler(fmt.Sprintf(`{"service":"sonarr","url":%q}`, server.URL), a.adminArrOptions, 200)
	if !strings.Contains(opts, "HD") || !strings.Contains(opts, "/tv") {
		t.Error(opts)
	}
	handler(`{"service":"sonarr","url":"https://other.invalid"}`, a.adminArrOptions, 400)
	handler(strings.Replace(body, `"apiKey":"secret",`, "", 1), a.adminAcquisitionSave, 200)
	handler(`{"providers":{"provider":"disabled"}}`, a.adminAcquisitionSave, 200)
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Api-Key", "bridge-token")
	if a.requireAcquisitionAuth(httptest.NewRecorder(), req) {
		t.Error("disabled bridge still admitted token")
	}
}

func TestSonarrExistingSeriesAndMonitoring(t *testing.T) {
	var commands, added atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v3/series":
			if r.URL.Query().Get("tvdbId") == "123" {
				fmt.Fprint(w, `[{"id":44,"tvdbId":123,"monitored":false}]`)
			} else {
				fmt.Fprint(w, "[]")
			}
		case "POST /api/v3/command":
			commands.Add(1)
			var body struct {
				Name                   string
				SeriesID, SeasonNumber int
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Name != "SeasonSearch" || body.SeriesID != 44 || body.SeasonNumber != 3 {
				t.Errorf("command %+v", body)
			}
			fmt.Fprint(w, "{}")
		case "GET /api/v3/series/lookup":
			fmt.Fprint(w, `[{"tvdbId":456}]`)
		case "POST /api/v3/series":
			added.Add(1)
			var body struct {
				AddOptions struct {
					Monitor                  string
					SearchForMissingEpisodes bool
				}
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.AddOptions.Monitor != "future" || body.AddOptions.SearchForMissingEpisodes {
				t.Errorf("unexpected backfill %+v", body)
			}
			fmt.Fprint(w, `{"id":45}`)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	svc := arrService{arrEndpoint{URL: server.URL, APIKey: "test"}, "Sonarr", "series", "tvdbId"}
	for _, c := range []struct {
		id     int
		future bool
	}{{123, false}, {123, true}, {456, true}} {
		if _, err := svc.submit(t.Context(), MediaRequest{Kind: "tv", TVDbID: c.id, Seasons: []int{3}}, c.future); err != nil {
			t.Fatal(err)
		}
	}
	if commands.Load() != 1 || added.Load() != 1 {
		t.Fatalf("commands=%d, added=%d", commands.Load(), added.Load())
	}
	if _, err := svc.submit(t.Context(), MediaRequest{Kind: "tv"}, false); err == nil {
		t.Fatal("missing TVDB ID allowed")
	}
	if _, err := svc.submit(t.Context(), MediaRequest{Kind: "tv", TVDbID: 789}, false); err == nil {
		t.Fatal("inexact lookup allowed")
	}
}
