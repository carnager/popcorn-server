package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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

func TestAdminSettingsLiveReloadAndPersistence(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "popcorn.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	levelVar := new(slog.LevelVar)
	levelVar.Set(slog.LevelInfo)
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: levelVar}))

	baseCfg := config.Config{
		Listen:            ":8097",
		LogLevel:          "info",
		DatabasePath:      dbPath,
		FFmpegPath:        "ffmpeg",
		FFprobePath:       "ffprobe",
		YtDlpPath:         "yt-dlp",
		HWAccel:           "auto",
		HWDevice:          "/dev/dri/renderD128",
		AutoScanInterval:  6 * time.Hour,
		ScanTimeout:       30 * time.Minute,
		ReconcileInterval: time.Hour,
		EnvOverrides:      map[string]bool{"omdbApiKey": true},
		OMDbAPIKey:        "env-locked-key",
	}

	authStore := auth.NewStore(db)
	mediaStore := media.NewStore(db)
	app := New(Options{
		Config:      baseCfg,
		Log:         log,
		LogLevelVar: levelVar,
		Store:       mediaStore,
		Auth:        authStore,
	})
	defer app.Close()

	var hookCalls atomic.Int32
	app.SetConfigChangeHook(func(c config.Config) {
		hookCalls.Add(1)
	})

	ctx := context.Background()
	admin, err := authStore.CreateUser(ctx, auth.CreateUserInput{Username: "admin", Password: "password123", IsAdmin: true})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	guest, err := authStore.CreateUser(ctx, auth.CreateUserInput{Username: "guest", Password: "password123", IsAdmin: false})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	adminTok, _ := authStore.CreateSession(ctx, admin.ID, time.Hour)
	guestTok, _ := authStore.CreateSession(ctx, guest.ID, time.Hour)
	mux := app.Routes()

	// Non-admin is forbidden.
	req := httptest.NewRequest(http.MethodGet, "/api/admin/settings", nil)
	req.Header.Set("Authorization", "Bearer "+guestTok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("guest GET settings = %d, want 403", rec.Code)
	}

	// Admin updates settings live (including attempting to change env-locked omdbApiKey).
	body := `{
		"logLevel": "debug",
		"transcode": { "hwAccel": "vaapi" },
		"scanner": { "autoScan": true, "autoScanInterval": "10m" },
		"integrations": { "tmdbApiKey": "my-tmdb-secret-9999", "omdbApiKey": "should-be-ignored" }
	}`
	req = httptest.NewRequest(http.MethodPut, "/api/admin/settings", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin PUT settings = %d: %s", rec.Code, rec.Body.String())
	}

	var resp adminSettingsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.LogLevel != "debug" || levelVar.Level() != slog.LevelDebug {
		t.Fatalf("logLevel = %q (var=%v), want debug", resp.LogLevel, levelVar.Level())
	}
	if resp.Transcode.HWAccel != "vaapi" {
		t.Fatalf("hwAccel = %q, want vaapi", resp.Transcode.HWAccel)
	}
	if !resp.Scanner.AutoScan || resp.Scanner.AutoScanInterval != "10m" {
		t.Fatalf("scanner = %+v, want autoScan=true 10m", resp.Scanner)
	}
	if !resp.Integrations.TMDbAPIKeySet || resp.Integrations.TMDbAPIKeyPreview != "••••9999" {
		t.Fatalf("tmdb preview = %+v, want masked ••••9999", resp.Integrations)
	}
	if app.CurrentConfig().OMDbAPIKey != "env-locked-key" {
		t.Fatalf("env-locked omdbApiKey was overwritten: %q", app.CurrentConfig().OMDbAPIKey)
	}
	if hookCalls.Load() == 0 {
		t.Fatalf("expected config change hook to fire")
	}

	// Library CRUD via API
	moviesDir := t.TempDir()
	libReq := httptest.NewRequest(http.MethodPost, "/api/admin/libraries", bytes.NewBufferString(`{"name":"Movies","type":"movies","path":`+jsonString(moviesDir)+`}`))
	libReq.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, libReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST library = %d: %s", rec.Code, rec.Body.String())
	}
	if libs := app.CurrentConfig().Libraries; len(libs) != 1 || libs[0].ID != "movies" {
		t.Fatalf("libraries after create = %+v", libs)
	}

	// Older clients omit the export switch when renaming a library.
	for _, body := range []string{`{"pauseNfoExports":true}`, `{"name":"Films"}`} {
		edit := httptest.NewRequest(http.MethodPut, "/api/admin/libraries/movies", bytes.NewBufferString(body))
		edit.Header.Set("Authorization", "Bearer "+adminTok)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, edit)
		if rec.Code != http.StatusOK || !app.CurrentConfig().Libraries[0].PauseNFOExports {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}

	// A second library, then reorder so it comes first.
	showsDir := t.TempDir()
	libReq = httptest.NewRequest(http.MethodPost, "/api/admin/libraries", bytes.NewBufferString(`{"name":"Shows","type":"tv","path":`+jsonString(showsDir)+`}`))
	libReq.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, libReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST second library = %d: %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{"ids":["shows"]}`, `{"ids":["shows","shows"]}`, `{"ids":["shows","nope"]}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/libraries/reorder", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("reorder %s = %d, want 400", body, rec.Code)
		}
	}
	reorder := httptest.NewRequest(http.MethodPost, "/api/admin/libraries/reorder", bytes.NewBufferString(`{"ids":["shows","movies"]}`))
	reorder.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reorder)
	if rec.Code != http.StatusOK {
		t.Fatalf("reorder = %d: %s", rec.Code, rec.Body.String())
	}
	if libs := app.CurrentConfig().Libraries; len(libs) != 2 || libs[0].ID != "shows" || libs[1].ID != "movies" {
		t.Fatalf("libraries after reorder = %+v", libs)
	}

	// Restarting App with same DB reloads persisted settings and libraries.
	app2 := New(Options{
		Config: baseCfg,
		Log:    log,
		Store:  mediaStore,
		Auth:   authStore,
	})
	defer app2.Close()
	cfg2 := app2.CurrentConfig()
	if cfg2.LogLevel != "debug" || cfg2.TMDbAPIKey != "my-tmdb-secret-9999" || len(cfg2.Libraries) != 2 || cfg2.Libraries[0].ID != "shows" || cfg2.Libraries[1].ID != "movies" || !cfg2.Libraries[1].PauseNFOExports {
		t.Fatalf("restarted config did not persist runtime settings: %+v", cfg2)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
