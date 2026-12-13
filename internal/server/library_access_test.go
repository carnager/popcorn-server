package server

import (
	"context"
	"encoding/json"
	"io"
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

func TestPerUserLibraryAccessRestrictions(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "popcorn.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	moviesDir := t.TempDir()
	kidsDir := t.TempDir()
	tvDir := t.TempDir()

	cfg := config.Config{
		Listen:       ":8097",
		LogLevel:     "info",
		DatabasePath: dbPath,
		Libraries: []config.Library{
			{ID: "movies", Name: "Movies", Type: "movies", Path: moviesDir},
			{ID: "kids", Name: "Kids", Type: "movies", Path: kidsDir},
			{ID: "tv", Name: "TV Shows", Type: "tv", Path: tvDir},
		},
		ScanTimeout: 30 * time.Minute,
	}

	authStore := auth.NewStore(db)
	mediaStore := media.NewStore(db)
	app := New(Options{
		Config: cfg,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store:  mediaStore,
		Auth:   authStore,
	})
	defer app.Close()

	ctx := context.Background()
	// Seed one movie in "movies", one movie in "kids", and one episode in "tv".
	res1, err := db.ExecContext(ctx, `INSERT INTO media_items(library_id, path, kind, title, sort_title, mtime_unix) VALUES ('movies', ?, 'movie', 'Adult Film', 'adult film', 100)`, filepath.Join(moviesDir, "Adult Film.mkv"))
	if err != nil {
		t.Fatalf("seed movies: %v", err)
	}
	adultID, _ := res1.LastInsertId()

	res2, err := db.ExecContext(ctx, `INSERT INTO media_items(library_id, path, kind, title, sort_title, mtime_unix) VALUES ('kids', ?, 'movie', 'Pixar Short', 'pixar short', 101)`, filepath.Join(kidsDir, "Pixar Short.mkv"))
	if err != nil {
		t.Fatalf("seed kids: %v", err)
	}
	kidsID, _ := res2.LastInsertId()

	_, err = db.ExecContext(ctx, `INSERT INTO media_items(library_id, path, kind, title, sort_title, show_title, season_number, episode_number, mtime_unix) VALUES ('tv', ?, 'episode', 'Pilot', 'pilot', 'Dark Show', 1, 1, 102)`, filepath.Join(tvDir, "Dark Show", "S01E01.mkv"))
	if err != nil {
		t.Fatalf("seed tv: %v", err)
	}

	admin, err := authStore.CreateUser(ctx, auth.CreateUserInput{Username: "admin", Password: "password123", IsAdmin: true})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	kid, err := authStore.CreateUser(ctx, auth.CreateUserInput{
		Username:          "kid",
		Password:          "password123",
		IsAdmin:           false,
		RestrictLibraries: true,
		AllowedLibraries:  []string{"kids"},
	})
	if err != nil {
		t.Fatalf("create kid: %v", err)
	}
	fullUser, err := authStore.CreateUser(ctx, auth.CreateUserInput{Username: "partner", Password: "password123", IsAdmin: false})
	if err != nil {
		t.Fatalf("create partner: %v", err)
	}

	adminTok, _ := authStore.CreateSession(ctx, admin.ID, time.Hour)
	kidTok, _ := authStore.CreateSession(ctx, kid.ID, time.Hour)
	fullTok, _ := authStore.CreateSession(ctx, fullUser.ID, time.Hour)
	mux := app.Routes()

	get := func(tok, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. GET /api/libraries
	rec := get(kidTok, "/api/libraries")
	if rec.Code != http.StatusOK {
		t.Fatalf("kid /api/libraries = %d", rec.Code)
	}
	var kidLibs []config.Library
	_ = json.Unmarshal(rec.Body.Bytes(), &kidLibs)
	if len(kidLibs) != 1 || kidLibs[0].ID != "kids" {
		t.Fatalf("kid libraries = %+v, want only [kids]", kidLibs)
	}

	rec = get(fullTok, "/api/libraries")
	var fullLibs []config.Library
	_ = json.Unmarshal(rec.Body.Bytes(), &fullLibs)
	if len(fullLibs) != 3 {
		t.Fatalf("unrestricted user libraries = %d, want 3", len(fullLibs))
	}

	// 2. Direct item access via /api/items/{id}
	if rec := get(kidTok, "/api/items/"+itoa(adultID)); rec.Code != http.StatusNotFound {
		t.Fatalf("kid GET disallowed item = %d, want 404", rec.Code)
	}
	if rec := get(kidTok, "/api/items/"+itoa(kidsID)); rec.Code != http.StatusOK {
		t.Fatalf("kid GET allowed item = %d, want 200", rec.Code)
	}
	if rec := get(adminTok, "/api/items/"+itoa(adultID)); rec.Code != http.StatusOK {
		t.Fatalf("admin GET adult item = %d, want 200", rec.Code)
	}

	// 3. Listing /api/items with explicit disallowed libraryId -> 403; unfiltered -> only allowed items
	if rec := get(kidTok, "/api/items?libraryId=movies"); rec.Code != http.StatusForbidden {
		t.Fatalf("kid GET /api/items?libraryId=movies = %d, want 403", rec.Code)
	}
	rec = get(kidTok, "/api/items")
	if rec.Code != http.StatusOK {
		t.Fatalf("kid GET /api/items = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Adult Film") || !strings.Contains(rec.Body.String(), "Pixar Short") {
		t.Fatalf("kid unfiltered /api/items leaked disallowed content: %s", rec.Body.String())
	}

	// 4. Search omits disallowed items
	rec = get(kidTok, "/api/search?q=Film")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Adult Film") {
		t.Fatalf("kid search leaked disallowed movie: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. TV endpoints forbid disallowed TV library
	if rec := get(kidTok, "/api/tv/shows?libraryId=tv"); rec.Code != http.StatusForbidden {
		t.Fatalf("kid GET /api/tv/shows?libraryId=tv = %d, want 403", rec.Code)
	}
	if rec := get(kidTok, "/api/tv/seasons?libraryId=tv&showTitle=Dark+Show"); rec.Code != http.StatusForbidden {
		t.Fatalf("kid GET /api/tv/seasons = %d, want 403", rec.Code)
	}
	if rec := get(kidTok, "/api/tv/theme?libraryId=tv&showTitle=Dark+Show"); rec.Code != http.StatusForbidden {
		t.Fatalf("kid GET /api/tv/theme = %d, want 403", rec.Code)
	}

	// 6. Playback plan rejects disallowed item
	planReq := httptest.NewRequest(http.MethodPost, "/api/playback/plan", strings.NewReader(`{"itemId":`+itoa(adultID)+`}`))
	planReq.Header.Set("Authorization", "Bearer "+kidTok)
	planRec := httptest.NewRecorder()
	mux.ServeHTTP(planRec, planReq)
	if planRec.Code != http.StatusNotFound {
		t.Fatalf("kid POST /api/playback/plan disallowed item = %d, want 404", planRec.Code)
	}

	// 7. Home payload only lists allowed libraries & items
	homeRec := get(kidTok, "/api/home")
	if homeRec.Code != http.StatusOK {
		t.Fatalf("kid GET /api/home = %d: %s", homeRec.Code, homeRec.Body.String())
	}
	if strings.Contains(homeRec.Body.String(), "Adult Film") || strings.Contains(homeRec.Body.String(), "Dark Show") {
		t.Fatalf("kid /api/home leaked disallowed library items: %s", homeRec.Body.String())
	}
	if !strings.Contains(homeRec.Body.String(), "Pixar Short") {
		t.Fatalf("kid /api/home missing allowed kids item: %s", homeRec.Body.String())
	}

	// 8. Admin updates user via PUT /api/users/{id} to grant access to "movies" too
	updReq := httptest.NewRequest(http.MethodPut, "/api/users/"+itoa(kid.ID), strings.NewReader(`{"restrictLibraries":true,"allowedLibraries":["kids","movies"]}`))
	updReq.Header.Set("Authorization", "Bearer "+adminTok)
	updRec := httptest.NewRecorder()
	mux.ServeHTTP(updRec, updReq)
	if updRec.Code != http.StatusOK {
		t.Fatalf("admin PUT user libraries = %d: %s", updRec.Code, updRec.Body.String())
	}
	if rec := get(kidTok, "/api/items/"+itoa(adultID)); rec.Code != http.StatusOK {
		t.Fatalf("kid GET newly allowed item = %d, want 200", rec.Code)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
