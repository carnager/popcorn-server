package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestRequestsAndAcquisitionBridgeLifecycle(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "popcorn.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	store := media.NewStore(db)
	authStore := auth.NewStore(db)
	_, admin, err := authStore.EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	adminTok, err := authStore.CreateSession(ctx, admin.ID, time.Hour)
	if err != nil {
		t.Fatalf("create admin session: %v", err)
	}
	member, err := authStore.CreateUser(ctx, auth.CreateUserInput{
		Username: "alice",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	memberTok, err := authStore.CreateSession(ctx, member.ID, time.Hour)
	if err != nil {
		t.Fatalf("create member session: %v", err)
	}

	// Capture outbound webhook deliveries.
	var (
		hookMu     sync.Mutex
		hookEvents []string
		hookAuth   string
		hookCh     = make(chan struct{}, 4)
	)
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hookMu.Lock()
		hookEvents = append(hookEvents, r.Header.Get("X-Popcorn-Event"))
		hookAuth = r.Header.Get("Authorization")
		hookMu.Unlock()
		select {
		case hookCh <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer webhookSrv.Close()

	app := New(Options{
		Config: config.Config{DatabasePath: dbPath},
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store:  store,
		Auth:   authStore,
	})
	defer app.Close()
	handler := app.Routes()

	doJSON := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rdr)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Configure acquisition bridge + generate shared token.
	rec := doJSON(http.MethodPut, "/api/admin/acquisition", adminTok, map[string]any{
		"webhookUrl":      webhookSrv.URL,
		"generateToken":   true,
		"autoApproveMode": "admin",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/admin/acquisition = %d: %s", rec.Code, rec.Body.String())
	}
	var acqCfg AcquisitionConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &acqCfg); err != nil {
		t.Fatalf("decode acquisition config: %v", err)
	}
	if acqCfg.APIToken == "" || !acqCfg.APITokenSet {
		t.Fatalf("expected generated apiToken, got %+v", acqCfg)
	}
	svcToken := acqCfg.APIToken

	// 2. Unauthenticated call to /api/acquisition/wanted must be rejected.
	if r := doJSON(http.MethodGet, "/api/acquisition/wanted", "", nil); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/acquisition/wanted = %d, want 401", r.Code)
	}

	// 3. Regular user requests a movie -> starts pending.
	rec = doJSON(http.MethodPost, "/api/requests", memberTok, map[string]any{
		"kind":   "movie",
		"tmdbId": 603,
		"imdbId": "tt0133093",
		"title":  "The Matrix",
		"year":   1999,
		"note":   "4K please",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/requests = %d: %s", rec.Code, rec.Body.String())
	}
	var created MediaRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created request: %v", err)
	}
	if created.Status != reqStatusPending || created.Username != "alice" {
		t.Fatalf("expected pending request by alice, got %+v", created)
	}

	// 4. Admin approves -> becomes approved + fires outbound webhook with Bearer token.
	rec = doJSON(http.MethodPost, "/api/requests/1/approve", adminTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/requests/1/approve = %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case <-hookCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for acquisition webhook")
	}
	hookMu.Lock()
	if len(hookEvents) == 0 || hookEvents[0] != "request.approved" || hookAuth != "Bearer "+svcToken {
		t.Fatalf("unexpected webhook delivery: events=%v auth=%q", hookEvents, hookAuth)
	}
	hookMu.Unlock()

	// 5. Add a monitored show + seed one episode in DB, verify /api/acquisition/wanted.
	_, err = db.ExecContext(ctx, `
		INSERT INTO media_items(library_id, kind, path, title, sort_title, show_title, season_number, episode_number, tmdb_id, size_bytes, mtime_unix)
		VALUES ('tv', 'episode', '/shows/Severance/Season 1/S01E01.mkv', 'Good News About Hell', 'good news about hell', 'Severance', 1, 1, '95396', 1000, 1)`)
	if err != nil {
		t.Fatalf("seed episode: %v", err)
	}
	rec = doJSON(http.MethodPost, "/api/requests/monitored", adminTok, map[string]any{
		"tmdbId":    95396,
		"imdbId":    "tt11280740",
		"title":     "Severance",
		"year":      2022,
		"libraryId": "tv",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/requests/monitored = %d: %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(http.MethodGet, "/api/acquisition/wanted", svcToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/acquisition/wanted = %d: %s", rec.Code, rec.Body.String())
	}
	var wanted struct {
		Requests       []MediaRequest  `json:"requests"`
		MonitoredShows []MonitoredShow `json:"monitoredShows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wanted); err != nil {
		t.Fatalf("decode wanted: %v", err)
	}
	if len(wanted.Requests) != 1 || wanted.Requests[0].TMDbID != 603 {
		t.Fatalf("wanted.Requests = %+v, want TMDb 603", wanted.Requests)
	}
	if len(wanted.MonitoredShows) != 1 || len(wanted.MonitoredShows[0].HaveEpisodes[1]) != 1 || wanted.MonitoredShows[0].HaveEpisodes[1][0] != 1 {
		t.Fatalf("wanted.MonitoredShows = %+v, want Severance with S01E01", wanted.MonitoredShows)
	}

	bridge := doJSON(http.MethodGet, "/api/v1/acquisition/wanted", svcToken, nil)
	if bridge.Code != 200 || !bytes.Contains(bridge.Body.Bytes(), []byte("Severance")) {
		t.Fatal(bridge.Code, bridge.Body.String())
	}
	if rec := doJSON(http.MethodGet, "/api/v1/acquisition/wanted", memberTok, nil); rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	// 6. External service pushes live download progress.
	rec = doJSON(http.MethodPost, "/api/acquisition/status", svcToken, map[string]any{
		"requestId":  created.ID,
		"status":     "downloading",
		"progress":   64.5,
		"message":    "Downloading 64% (18 MB/s)",
		"externalId": "hash-abc123",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/acquisition/status = %d: %s", rec.Code, rec.Body.String())
	}
	var updated MediaRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode status update: %v", err)
	}
	if updated.Status != reqStatusDownloading || updated.Progress != 64.5 || updated.ExternalID != "hash-abc123" {
		t.Fatalf("unexpected updated request: %+v", updated)
	}

	// 7. Client /api/calendar includes the active request even without Trakt linked.
	rec = doJSON(http.MethodGet, "/api/calendar", memberTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/calendar = %d: %s", rec.Code, rec.Body.String())
	}
	var cal struct {
		TraktLinked bool           `json:"traktLinked"`
		Requests    []MediaRequest `json:"requests"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cal); err != nil {
		t.Fatalf("decode calendar: %v", err)
	}
	if len(cal.Requests) != 1 || cal.Requests[0].Status != reqStatusDownloading {
		t.Fatalf("calendar requests = %+v", cal.Requests)
	}

	// 8. Once movie lands in media_items, GET /api/requests auto-reconciles to available.
	_, err = db.ExecContext(ctx, `
		INSERT INTO media_items(library_id, kind, path, title, sort_title, year, tmdb_id, imdb_id, size_bytes, mtime_unix)
		VALUES ('movies', 'movie', '/movies/The Matrix (1999)/The Matrix (1999).mkv', 'The Matrix', 'matrix', 1999, '603', 'tt0133093', 5000, 1)`)
	if err != nil {
		t.Fatalf("seed movie: %v", err)
	}
	rec = doJSON(http.MethodGet, "/api/requests", memberTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/requests = %d: %s", rec.Code, rec.Body.String())
	}
	var list []MediaRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode requests list: %v", err)
	}
	if len(list) != 1 || list[0].Status != reqStatusAvailable {
		t.Fatalf("expected auto-reconciled available status, got %+v", list)
	}
}

func TestTraktUpcomingRecommendationsPersonalizationAndRequestStatus(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "popcorn.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	store := media.NewStore(db)
	authStore := auth.NewStore(db)
	_, admin, err := authStore.EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	tok, err := authStore.CreateSession(ctx, admin.ID, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := store.SaveTraktAccount(ctx, media.TraktAccount{
		UserID:       admin.ID,
		AccessToken:  "trakt-access",
		RefreshToken: "trakt-refresh",
		ExpiresAt:    time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("save trakt account: %v", err)
	}
	// Seed one movie already in library so it gets filtered out.
	_, err = db.ExecContext(ctx, `
		INSERT INTO media_items(library_id, kind, path, title, sort_title, year, tmdb_id, size_bytes, mtime_unix)
		VALUES ('movies', 'movie', '/movies/Owned (2026)/Owned (2026).mkv', 'Owned Movie', 'owned movie', 2026, '111', 1000, 1)`)
	if err != nil {
		t.Fatalf("seed owned movie: %v", err)
	}

	traktSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/sync/watchlist/movies":
			_, _ = w.Write([]byte(`[
				{"listed_at":"2026-12-01T00:00:00Z","movie":{"title":"Old 2013 Movie","year":2013,"ids":{"tmdb":212167,"imdb":"tt2981768"}}},
				{"listed_at":"2026-12-01T00:00:00Z","movie":{"title":"Watchlisted Gem","year":2027,"ids":{"tmdb":222,"imdb":"tt222"}}}
			]`))
		case r.URL.Path == "/sync/watchlist/shows":
			_, _ = w.Write([]byte(`[]`))
		case r.URL.Path == "/sync/watchlist/episodes":
			_, _ = w.Write([]byte(`[]`))
		case r.URL.Path == "/movies/anticipated":
			_, _ = w.Write([]byte(`[
				{"list_count":50000,"movie":{"title":"Owned Movie","year":2026,"ids":{"tmdb":111}}},
				{"list_count":25000,"movie":{"title":"Big Upcoming","year":2027,"ids":{"tmdb":333,"imdb":"tt333"}}}
			]`))
		case r.URL.Path == "/shows/anticipated":
			_, _ = w.Write([]byte(`[{"list_count":15000,"show":{"title":"New SciFi Show","year":2027,"ids":{"tmdb":444,"tvdb":4444}}}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer traktSrv.Close()

	app := New(Options{
		Config: config.Config{
			DatabasePath:  dbPath,
			TraktClientID: "test-client",
			TraktAPIURL:   traktSrv.URL,
		},
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store: store,
		Auth:  authStore,
	})
	defer app.Close()
	handler := app.Routes()

	// Create a request for TMDb 333 so we verify live requestStatus annotation.
	reqBody := bytes.NewBufferString(`{"kind":"movie","tmdbId":333,"title":"Big Upcoming","year":2027}`)
	rCreate := httptest.NewRequest(http.MethodPost, "/api/requests", reqBody)
	rCreate.Header.Set("Authorization", "Bearer "+tok)
	rCreate.Header.Set("Content-Type", "application/json")
	recCreate := httptest.NewRecorder()
	handler.ServeHTTP(recCreate, rCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create request = %d: %s", recCreate.Code, recCreate.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/api/trakt/live/upcoming-recommendations?kind=all&days=30", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/trakt/live/upcoming-recommendations = %d: %s", rec.Code, rec.Body.String())
	}
	var list traktLiveList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode upcoming recs: %v", err)
	}
	// Owned Movie (111) and Old 2013 Movie (212167) must be excluded; Watchlisted Gem (222) must rank #1; Big Upcoming (333) must carry requestStatus="approved".
	if len(list.Entries) != 3 {
		t.Fatalf("got %d entries, want 3 (owned & 2013 filtered out): %+v", len(list.Entries), list.Entries)
	}
	if list.Entries[0].TMDbID != 222 {
		t.Fatalf("expected watchlisted entry 222 ranked first, got %+v", list.Entries[0])
	}
	var found333 bool
	for _, e := range list.Entries {
		if e.TMDbID == 111 {
			t.Fatal("owned movie 111 should have been filtered out")
		}
		if e.TMDbID == 333 {
			found333 = true
			if e.RequestStatus != reqStatusApproved || e.RequestID <= 0 {
				t.Fatalf("expected requestStatus=approved on entry 333, got %+v", e)
			}
		}
	}
	if !found333 {
		t.Fatal("expected entry 333 in upcoming recommendations")
	}
}

func TestWantedUsesSeriesIdentityAndCachedTitles(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "wanted.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := New(Options{Store: media.NewStore(db), Log: slog.New(slog.DiscardHandler)})
	defer a.Close()
	_, err = db.Exec(`
 INSERT INTO monitored_shows(tmdb_id,title,library_id) VALUES(10,'English','tv');
 INSERT INTO media_shows(library_id,show_title,sort_title,tmdb_id) VALUES('tv','Deutsch','deutsch','10'),('tv','English','english','11');
 INSERT INTO media_items(library_id,kind,path,title,sort_title,show_title,season_number,episode_number,tmdb_id,size_bytes,mtime_unix)
 VALUES('tv','episode','a','A','a','Deutsch',1,3,'100',1,1),
 ('tv','episode','b','B','b','English',1,2,'10',1,1),
 ('other','episode','c','C','c','English',1,4,'10',1,1);`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.store.SaveTMDbTitleTranslation(ctx, "tv", 10, "de-DE", media.TMDbTitleTranslation{Title: "Deutsch"}); err != nil {
		t.Fatal(err)
	}
	shows, err := a.listMonitoredShows(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.populateWanted(ctx, nil, shows); err != nil {
		t.Fatal(err)
	}
	if eps := shows[0].HaveEpisodes[1]; len(eps) != 1 || eps[0] != 3 {
		t.Fatal(shows)
	}
	if len(shows[0].AltTitles) != 1 || shows[0].AltTitles[0] != "Deutsch" {
		t.Fatal(shows)
	}
}

func BenchmarkWantedEpisodes(b *testing.B) {
	for _, size := range []int{0, 10000} {
		b.Run(fmt.Sprintf("unrelated-%d", size), func(b *testing.B) {
			db, err := database.Open(filepath.Join(b.TempDir(), "bench.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			_, err = db.Exec(`
INSERT INTO monitored_shows(tmdb_id,title,library_id) VALUES(10,'English','tv');
INSERT INTO media_shows(library_id,show_title,sort_title,tmdb_id) VALUES('tv','Deutsch','deutsch','10');
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<100)
INSERT INTO media_items(library_id,kind,path,title,sort_title,show_title,season_number,episode_number,size_bytes,mtime_unix)
 SELECT 'tv','episode','ep'||i,'A','a','Deutsch',1,i,1,1 FROM n;`)
			if err != nil {
				b.Fatal(err)
			}
			if size > 0 {
				_, err = db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?)
INSERT INTO media_items(library_id,kind,path,title,sort_title,show_title,season_number,episode_number,size_bytes,mtime_unix)
 SELECT 'tv','episode','other'||i,'B','b','Other'||i,1,1,1,1 FROM n`, size)
				if err != nil {
					b.Fatal(err)
				}
			}
			a := &App{store: media.NewStore(db)}
			b.ReportAllocs()
			for b.Loop() {
				shows := []MonitoredShow{{TMDbID: 10}}
				if err := a.wantedEpisodes(b.Context(), shows); err != nil || len(shows[0].HaveEpisodes[1]) != 100 {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestReconcileOutsideRecentHistory(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, user, err := auth.NewStore(db).EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	app := New(Options{Store: media.NewStore(db), Log: slog.New(slog.DiscardHandler)})
	defer app.Close()
	if _, err = db.Exec(`INSERT INTO media_requests(user_id,kind,title,tmdb_id,status,release_date)
 VALUES(?,'movie','Older request',500,'upcoming','2001-01-01')`, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<205)
 INSERT INTO media_requests(user_id,kind,title,tmdb_id,status) SELECT ?,'movie','Recent',i,'available' FROM n`, user.ID); err != nil {
		t.Fatal(err)
	}
	app.reconcileFulfilledRequests(ctx)
	active, err := app.listMediaRequests(ctx, "active", 0)
	if err != nil || len(active) != 1 || active[0].Status != reqStatusApproved {
		t.Fatal(active, err)
	}
}
