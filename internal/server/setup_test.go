package server

import (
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

func TestFirstTimeSetupFlow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "popcorn.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		Listen:            ":8097",
		LogLevel:          "info",
		DatabasePath:      dbPath,
		FFmpegPath:        "ffmpeg",
		FFprobePath:       "ffprobe",
		YtDlpPath:         "yt-dlp",
		HWAccel:           "auto",
		AutoScanInterval:  6 * time.Hour,
		ScanTimeout:       30 * time.Minute,
		ReconcileInterval: time.Hour,
	}
	app := New(Options{
		Config: cfg,
		Log:    log,
		Store:  media.NewStore(db),
		Auth:   auth.NewStore(db),
	})
	defer app.Close()
	handler := app.Routes()

	// 1. Fresh DB with no users reports needsSetup=true on both /api/setup/status and /api/health.
	req := httptest.NewRequest(http.MethodGet, "/api/setup/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/setup/status = %d: %s", rec.Code, rec.Body.String())
	}
	var st struct {
		NeedsSetup bool `json:"needsSetup"`
		InProgress bool `json:"inProgress"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.NeedsSetup || st.InProgress {
		t.Fatalf("initial status = %+v, want needsSetup=true inProgress=false", st)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `"needsSetup":true`) {
		t.Fatalf("GET /api/health body = %s, want needsSetup=true", rec.Body.String())
	}

	// 2. Create first admin via POST /api/setup/admin.
	req = httptest.NewRequest(http.MethodPost, "/api/setup/admin", strings.NewReader(`{"username":"owner","displayName":"Owner","password":"strongpassword"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/setup/admin = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Token string `json:"token"`
		User  struct {
			Username string `json:"username"`
			IsAdmin  bool   `json:"isAdmin"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Token == "" || created.User.Username != "owner" || !created.User.IsAdmin {
		t.Fatalf("unexpected setup admin response: %+v", created)
	}

	// 3. Second POST /api/setup/admin must fail with 409 Conflict.
	req = httptest.NewRequest(http.MethodPost, "/api/setup/admin", strings.NewReader(`{"username":"attacker","password":"strongpassword"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second POST /api/setup/admin = %d, want 409", rec.Code)
	}

	// 4. Status now shows needsSetup=false, inProgress=true.
	req = httptest.NewRequest(http.MethodGet, "/api/setup/status", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.NeedsSetup || !st.InProgress {
		t.Fatalf("mid-setup status = %+v, want needsSetup=false inProgress=true", st)
	}

	// 5. Completing setup requires admin auth and clears inProgress.
	req = httptest.NewRequest(http.MethodPost, "/api/setup/complete", strings.NewReader(`{"startScan":false}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth POST /api/setup/complete = %d, want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/setup/complete", strings.NewReader(`{"startScan":false}`))
	req.Header.Set("Authorization", "Bearer "+created.Token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("auth POST /api/setup/complete = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/setup/status", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.NeedsSetup || st.InProgress {
		t.Fatalf("post-setup status = %+v, want needsSetup=false inProgress=false", st)
	}
}
