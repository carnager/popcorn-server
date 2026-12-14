package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestStandalonePlayback(t *testing.T) {
	if os.Getenv("POPCORN_TEST_MPV") != "1" {
		t.Skip("set POPCORN_TEST_MPV=1 to run the real-time mpv example")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "fixture.mp4")
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if data, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=128x72:rate=10:duration=34", "-c:v", "mpeg4", video).CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	db, err := database.Open(filepath.Join(dir, "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	users := auth.NewStore(db)
	_, admin, err := users.EnsureBootstrap(ctx, "admin", "fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	store := media.NewStore(db)
	if err := store.UpsertItem(ctx, media.Item{LibraryID: "movies", Kind: "movie", Path: video, Title: "Test", DurationMS: 34000}); err != nil {
		t.Fatal(err)
	}
	app := New(Options{Config: config.Config{Libraries: []config.Library{{ID: "movies", Type: "movies", Path: dir}}}, Store: store, Auth: users, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	defer app.Close()
	srv := httptest.NewServer(app.Routes())
	defer srv.Close()
	run := func() string {
		cmd := exec.CommandContext(ctx, "python3", "../../scripts/play-example.py", srv.URL, "--headless", "--stop-after", "32")
		cmd.Stdin = strings.NewReader("admin\nfixture-password\n1\n")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return string(out)
	}
	first := run()
	p, err := store.Progress(ctx, admin.ID, 1)
	if err != nil || p.PositionMS < 30000 || p.PositionMS >= 34000 {
		t.Fatal(first, p, err)
	}
	if second := run(); !strings.Contains(second, "Starting position (ms) "+strconv.FormatInt(p.PositionMS, 10)) {
		t.Fatal(second)
	}
}
