package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestV1IndependentClient(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	users := auth.NewStore(db)
	ctx := context.Background()
	if _, _, err := users.EnsureBootstrap(ctx, "admin", "password123"); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Libraries: []config.Library{{ID: "a", Type: "movies", Path: filepath.Join(dir, "a")}, {ID: "b", Type: "movies", Path: filepath.Join(dir, "b")}}}
	s := media.NewStore(db)
	for _, lib := range cfg.Libraries {
		if err := os.Mkdir(lib.Path, 0755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(lib.Path, "movie.mp4")
		if err := os.WriteFile(path, []byte("original bytes"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := s.UpsertItem(ctx, media.Item{LibraryID: lib.ID, Kind: "movie", Title: "Movie " + lib.ID, Path: path, DurationMS: 7200000}); err != nil {
			t.Fatal(err)
		}
	}
	api := New(Options{Config: cfg, Store: s, Auth: users, Log: slog.New(slog.DiscardHandler)})
	defer api.Close()
	srv := httptest.NewServer(api.Routes())
	defer srv.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	do := func(method, path, token, body string, status int) string {
		t.Helper()
		r, err := http.NewRequest(method, srv.URL+"/api/v1/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s %s: %d %s %v", method, path, res.StatusCode, b, err)
		}
		return string(b)
	}
	var spec struct{ Paths map[string]any }
	if err = json.Unmarshal([]byte(do("GET", "openapi.json", "", "", 200)), &spec); err != nil || spec.Paths["/items/{id}/progress"] == nil {
		t.Fatal(spec, err)
	}
	do("GET", "items", "", "", 401)
	type credential struct {
		ID    int64
		Token string
	}
	var admin, read credential
	if err = json.Unmarshal([]byte(do("POST", "auth/login", "", `{"username":"admin","password":"password123"}`, 200)), &admin); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(do("POST", "tokens", admin.Token, `{"libraryId":"a","scope":"read"}`, 201)), &read); err != nil {
		t.Fatal(err)
	}
	if body := do("GET", "items", admin.Token, "", 200); !strings.Contains(body, "Movie b") {
		t.Fatal(body)
	}
	if body := do("GET", "items", read.Token, "", 200); strings.Contains(body, "Movie b") || !strings.Contains(body, "Movie a") {
		t.Fatal(body)
	}
	do("GET", "items/2", read.Token, "", 404)
	do("GET", "items/1/stream", read.Token, "", 403)
	do("POST", "tokens", read.Token, "{}", 403)
	if body := do("GET", "items/1/stream", admin.Token, "", 200); body != "original bytes" {
		t.Fatal(body)
	}
	do("PUT", "items/1/progress", admin.Token, `{"positionMs":180000,"durationMs":7200000,"continuousMs":180000,"state":"paused"}`, 200)
	if body := do("GET", "items/1/progress", admin.Token, "", 200); !strings.Contains(body, `"positionMs":180000`) {
		t.Fatal(body)
	}
	do("PUT", "studio/title/nfo?id=m:1", admin.Token, "{}", 400)
	// An unchanged scan and a rolled-back edit must not appear on replay.
	if _, err := db.Exec("UPDATE media_items SET title=title, path=path"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("UPDATE media_items SET title='rolled back'"); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+read.Token)
	req.Header.Set("Last-Event-ID", "0")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	var events []string
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, "data:") {
			events = append(events, line)
		}
		if line == ": heartbeat" {
			break
		}
	}
	res.Body.Close()
	if len(events) != 1 || !strings.Contains(events[0], `"libraryId":"a"`) {
		t.Fatal(events, lines.Err())
	}
	do("DELETE", fmt.Sprintf("tokens/%d", read.ID), admin.Token, "", 204)
	do("GET", "items", read.Token, "", 401)
}
