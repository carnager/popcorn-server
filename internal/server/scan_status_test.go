package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestStaleRunningScanResetOnStartupAndStatusEndpoint(t *testing.T) {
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
		t.Fatalf("create session: %v", err)
	}
	if err := store.SetScanStatus(ctx, media.ScanStatus{
		LibraryID: "alma-shows",
		StartedAt: "2026-12-13T17:01:00Z",
		Status:    "running",
		FilesSeen: 960,
	}); err != nil {
		t.Fatalf("seed stale running row: %v", err)
	}

	app := New(Options{
		Config: config.Config{DatabasePath: dbPath},
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store:  store,
		Auth:   authStore,
	})
	defer app.Close()

	// Startup should have cleared the leftover running row immediately.
	got, err := store.ScanStatus(ctx)
	if err != nil {
		t.Fatalf("ScanStatus after New: %v", err)
	}
	if len(got) != 1 || got[0].Status != "failed" || got[0].Message != "interrupted by server restart" {
		t.Fatalf("after startup got %+v, want failed/interrupted by server restart", got)
	}

	// Even if a stale running row is inserted later while no scan lease is held,
	// GET /api/scan must not report status="running" and block Studio.
	if err := store.SetScanStatus(ctx, media.ScanStatus{
		LibraryID: "alma-shows",
		StartedAt: "2026-12-13T17:05:00Z",
		Status:    "running",
	}); err != nil {
		t.Fatalf("re-seed stale running row: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/scan", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/scan code = %d, want 200", rec.Code)
	}
	var resp []media.ScanStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode /api/scan: %v", err)
	}
	if len(resp) != 1 || resp[0].Status != "failed" {
		t.Fatalf("GET /api/scan = %+v, want stale running row normalized to failed", resp)
	}

	// While an actual in-memory scan lease IS held, GET /api/scan must preserve status="running".
	release, ok := media.TryStartScan()
	if !ok {
		t.Fatal("TryStartScan failed unexpectedly")
	}
	defer release()

	if err := store.SetScanStatus(ctx, media.ScanStatus{
		LibraryID: "alma-shows",
		StartedAt: "2026-12-13T17:10:00Z",
		Status:    "running",
	}); err != nil {
		t.Fatalf("seed active running row: %v", err)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/scan", nil)
	req2.Header.Set("Authorization", "Bearer "+adminTok)
	rec2 := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /api/scan (active) code = %d, want 200", rec2.Code)
	}
	var resp2 []media.ScanStatus
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("decode /api/scan (active): %v", err)
	}
	if len(resp2) != 1 || resp2[0].Status != "running" {
		t.Fatalf("GET /api/scan while lease held = %+v, want running", resp2)
	}
}
