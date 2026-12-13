package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
)

func TestRemoteRegisterRejectsForeignDeviceHijack(t *testing.T) {
	app := newAuthGateTestApp(t)
	ctx := context.Background()

	alice, err := app.auth.CreateUser(ctx, auth.CreateUserInput{Username: "alice", Password: "password123"})
	if err != nil {
		t.Fatalf("create alice: %v", err)
	}
	bob, err := app.auth.CreateUser(ctx, auth.CreateUserInput{Username: "bob", Password: "password123"})
	if err != nil {
		t.Fatalf("create bob: %v", err)
	}
	aliceToken, err := app.auth.CreateSession(ctx, alice.ID, time.Hour)
	if err != nil {
		t.Fatalf("alice session: %v", err)
	}
	bobToken, err := app.auth.CreateSession(ctx, bob.ID, time.Hour)
	if err != nil {
		t.Fatalf("bob session: %v", err)
	}

	mux := app.Routes()

	regAlice := httptest.NewRequest(http.MethodPost, "/api/devices/register", strings.NewReader(`{"id":"tv_living_room","name":"Living Room","kind":"tv"}`))
	regAlice.Header.Set("Authorization", "Bearer "+aliceToken)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, regAlice)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice register = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	regBob := httptest.NewRequest(http.MethodPost, "/api/devices/register", strings.NewReader(`{"id":"tv_living_room","name":"Hijacked","kind":"tv"}`))
	regBob.Header.Set("Authorization", "Bearer "+bobToken)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, regBob)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bob re-register foreign device = %d, want 403: %s", rec.Code, rec.Body.String())
	}

	owner, ok := app.remoteDeviceOwner(ctx, "tv_living_room")
	if !ok || owner != alice.ID {
		t.Fatalf("device owner = (%d, %v), want (%d, true)", owner, ok, alice.ID)
	}
}

func TestTraktImportExportRequiresAdmin(t *testing.T) {
	app := newAuthGateTestApp(t)
	ctx := context.Background()

	// Create admin first so second user is non-admin.
	if _, err := app.auth.CreateUser(ctx, auth.CreateUserInput{Username: "admin", Password: "password123", IsAdmin: true}); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	regular, err := app.auth.CreateUser(ctx, auth.CreateUserInput{Username: "guest", Password: "password123", IsAdmin: false})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	token, err := app.auth.CreateSession(ctx, regular.ID, time.Hour)
	if err != nil {
		t.Fatalf("guest session: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/trakt/import-export", bytes.NewBufferString(`{"path":"/etc"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin trakt export import = %d, want 403: %s", rec.Code, rec.Body.String())
	}
}

func TestLocalActorThumbPathEnforcesLibraryBoundary(t *testing.T) {
	libDir := t.TempDir()
	outsideDir := t.TempDir()
	insideFile := filepath.Join(libDir, "Movie (2024)", ".actors", "Jane_Doe.jpg")
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	_ = os.MkdirAll(filepath.Dir(insideFile), 0o755)
	_ = os.WriteFile(insideFile, []byte("jpg"), 0o644)
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o644)

	app := &App{
		cfg: config.Config{
			Libraries: []config.Library{{ID: "movies", Name: "Movies", Type: "movies", Path: libDir}},
		},
	}

	if got := app.localActorThumbPath(insideFile); got == "" {
		t.Fatalf("expected inside library thumb %q to be allowed", insideFile)
	}
	if got := app.localActorThumbPath(outsideFile); got != "" {
		t.Fatalf("expected outside file %q to be rejected, got %q", outsideFile, got)
	}
	if got := app.localActorThumbPath(filepath.Join(libDir, "..", filepath.Base(outsideDir), "secret.txt")); got != "" {
		t.Fatalf("expected traversal path to be rejected, got %q", got)
	}
}

func TestHLSSegmentRejectsParentTraversal(t *testing.T) {
	app := newAuthGateTestApp(t)
	ctx := context.Background()
	user, err := app.auth.CreateUser(ctx, auth.CreateUserInput{Username: "u1", Password: "password123"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	token, err := app.auth.CreateSession(ctx, user.ID, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/items/1/hls/sess1/..", nil)
	req.SetPathValue("session", "sess1")
	req.SetPathValue("segment", "..")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.hlsSegment(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("hlsSegment '..' = %d, want 400", rec.Code)
	}
}

func TestClientIPTrustsForwardedHeaderOnlyFromPrivateProxy(t *testing.T) {
	reqDirect := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	reqDirect.RemoteAddr = "203.0.113.55:43210"
	reqDirect.Header.Set("X-Forwarded-For", "198.51.100.99")
	if got := clientIP(reqDirect); got != "203.0.113.55" {
		t.Fatalf("public remote clientIP = %q, want 203.0.113.55 (ignore spoofed XFF)", got)
	}

	reqProxied := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	reqProxied.RemoteAddr = "127.0.0.1:54321"
	reqProxied.Header.Set("X-Forwarded-For", "198.51.100.99, 10.0.0.1")
	if got := clientIP(reqProxied); got != "198.51.100.99" {
		t.Fatalf("loopback proxy clientIP = %q, want 198.51.100.99", got)
	}
}
