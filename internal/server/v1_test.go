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
	var checkResponse func(*http.Request, int, []byte)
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
		if checkResponse != nil && status < 300 && strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
			checkResponse(r, status, b)
		}
		return string(b)
	}
	checkResponse = schemaChecks(t, do("GET", "openapi.json", "", "", 200))
	do("GET", "capabilities", "", "", 200)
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
	do("GET", "auth/me", admin.Token, "", 200)
	do("GET", "libraries", admin.Token, "", 200)
	do("GET", "items/1", admin.Token, "", 200)
	if body := do("GET", "items", admin.Token, "", 200); !strings.Contains(body, "Movie b") {
		t.Fatal(body)
	}
	if body := do("GET", "items", read.Token, "", 200); strings.Contains(body, "Movie b") || !strings.Contains(body, "Movie a") {
		t.Fatal(body)
	}
	do("GET", "items/2", read.Token, "", 404)
	do("GET", "items/1/stream", read.Token, "", 403)
	const subPath = "items/1/external-subtitles"
	do("GET", subPath, read.Token, "", 403)
	do("GET", subPath, "", "", 401)
	for _, name := range []string{"movie.de.forced.SRT", "movie.ass", "movie2.en.srt", "movie.txt"} {
		if err := os.WriteFile(filepath.Join(dir, "a", name), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("movie.txt", filepath.Join(dir, "a", "movie.alias.srt")); err != nil {
		t.Fatal(err)
	}
	var tracks []externalTrack
	if err := json.Unmarshal([]byte(do("GET", subPath, admin.Token, "", 200)), &tracks); err != nil || len(tracks) != 2 || tracks[1].Label != "de.forced" || tracks[1].Format != "srt" {
		t.Fatal(tracks, err)
	}
	do("GET", subPath+"/movie.ass", admin.Token, "", 404)
	do("GET", subPath+"/"+tracks[1].ID, read.Token, "", 403)
	if body := do("GET", subPath+"/"+tracks[1].ID, admin.Token, "", 200); body != "movie.de.forced.SRT" {
		t.Fatal(body)
	}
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
	do("GET", "playback/active", "", "", 401)
	do("GET", "playback/active", read.Token, "", 403)
	for _, state := range []string{"play", "playing", "stop", "stopped"} {
		continuous := 180000
		if state == "stopped" || state == "stop" {
			continuous = 0
		}
		do("PUT", "items/1/progress", admin.Token, fmt.Sprintf(`{"positionMs":185000,"continuousMs":%d,"state":"%s"}`, continuous, state), 200)
		active := do("GET", "playback/active", admin.Token, "", 200)
		if strings.Contains(active, `"itemId":1`) != (continuous > 0) {
			t.Fatalf("state %s returned %s", state, active)
		}
	}
	if _, err := db.Exec(`INSERT INTO organizer_jobs(release_id,title,status) VALUES('sample','test','running');
 UPDATE organizer_jobs SET status='done';
 INSERT INTO media_requests(user_id,kind,tmdb_id,title) SELECT id,'movie',1,'test' FROM users WHERE username='admin';
 UPDATE media_requests SET status='available';
 UPDATE media_requests SET status='available';`); err != nil {
		t.Fatal(err)
	}
	replay := func(token string) ([]string, []string) {
		req, _ := http.NewRequest("GET", srv.URL+"/api/v1/events", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Last-Event-ID", "0")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		lines := bufio.NewScanner(res.Body)
		var events, topics []string
		for lines.Scan() {
			line := lines.Text()
			if strings.HasPrefix(line, "event: ") {
				topics = append(topics, strings.TrimPrefix(line, "event: "))
			}
			if strings.HasPrefix(line, "data:") {
				events = append(events, line)
			}
			if line == ": heartbeat" {
				break
			}
		}
		if lines.Err() != nil {
			t.Fatal(lines.Err())
		}
		return events, topics
	}
	do("GET", "studio/exports", admin.Token, "", 200)
	do("GET", "studio/exports", read.Token, "", 403)
	do("GET", "inbox/jobs", admin.Token, "", 200)
	do("GET", "inbox/jobs", read.Token, "", 403)
	do("GET", "acquisition/wanted", admin.Token, "", 200)
	member, err := users.CreateUser(ctx, auth.CreateUserInput{Username: "viewer", Password: "password123"})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := users.CreateSession(ctx, member.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	do("GET", "studio/playback", "", "", 401)
	do("GET", "studio/playback", viewer, "", 403)
	do("GET", "studio/playback", read.Token, "", 403)
	do("GET", "studio/playback?before=bad", admin.Token, "", 400)
	history := func(query string) []playbackEntry {
		t.Helper()
		var page playbackPage
		if err := json.Unmarshal([]byte(do("GET", "studio/playback"+query, admin.Token, "", 200)), &page); err != nil {
			t.Fatal(err)
		}
		return page.Sessions
	}
	do("PUT", "items/1/progress", admin.Token, `{"state":"start","continuousMs":0}`, 200)
	if !strings.Contains(do("GET", "playback/active", admin.Token, "", 200), `"state":"start"`) || strings.TrimSpace(do("GET", "playback/active", viewer, "", 200)) != "[]" {
		t.Fatal("live session missing or leaked")
	}
	heartbeat := func() {
		do("PUT", "items/1/progress", admin.Token, `{"state":"","positionMs":1234,"continuousMs":0}`, 200)
	}
	heartbeat()
	if rows := history("?q=movie"); len(rows) != 2 || rows[0].Username != "admin" || rows[0].Title != "Movie a" || rows[0].PositionMS != 1234 || rows[0].State != "start" || rows[1].State != "ended" {
		t.Fatalf("unexpected session history: %+v", rows)
	} else if older := history(fmt.Sprintf("?before=%d", rows[0].ID)); len(older) != 1 || older[0].ID != rows[1].ID {
		t.Fatalf("unexpected previous page: %+v", older)
	}
	if got := do("GET", "playback/active", admin.Token, "", 200); !strings.Contains(got, `"positionMs":1234`) || !strings.Contains(got, `"state":"start"`) {
		t.Fatal(got)
	}
	do("PUT", "items/1/progress", admin.Token, `{"state":"stop","continuousMs":0}`, 200)
	heartbeat()
	if got := do("GET", "playback/active", admin.Token, "", 200); strings.TrimSpace(got) != "[]" {
		t.Fatal(got)
	}
	if rows := history("?q=admin"); len(rows) != 2 || rows[0].State != "ended" || rows[0].LastAt == "" || rows[0].StartedAt == "" {
		t.Fatalf("unexpected stopped playback: %+v", rows)
	}
	if rows := history("?q=viewer"); len(rows) != 0 {
		t.Fatalf("unexpected viewer playback: %+v", rows)
	}
	if _, topics := replay(viewer); strings.Join(topics, ",") != "library.item.added,library.item.added" {
		t.Fatalf("private events visible to other user: %v", topics)
	}
	_, topics := replay(admin.Token)
	if got := strings.Join(topics, ","); got != "library.item.added,library.item.added,playback.started,playback.stopped,import.completed,request.fulfilled" {
		t.Fatal(got)
	}
	var player credential
	if err := json.Unmarshal([]byte(do("POST", "tokens", admin.Token, `{"libraryId":"a","scope":"play"}`, 201)), &player); err != nil {
		t.Fatal(err)
	}
	if _, topics := replay(player.Token); strings.Join(topics, ",") != "library.item.added,playback.started,playback.stopped" {
		t.Fatal(topics)
	}
	events, _ := replay(read.Token)
	if len(events) != 1 || !strings.Contains(events[0], `"libraryId":"a"`) {
		t.Fatal(events)
	}
	for _, lib := range cfg.Libraries {
		if err := s.UpsertItem(ctx, media.Item{LibraryID: lib.ID, Kind: "episode", Path: filepath.Join(lib.Path, "episode.mkv"), ShowTitle: "Show " + lib.ID, Title: "Pilot", SeasonNumber: 1, EpisodeNumber: 1}); err != nil {
			t.Fatal(err)
		}
		if err := s.SetScanStatus(ctx, media.ScanStatus{LibraryID: lib.ID, Status: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	do("PUT", "items/3/progress", viewer, `{"state":"playing","positionMs":15000,"durationMs":900000}`, 200)
	if rows := history("?q=show"); len(rows) != 1 || rows[0].Username != "viewer" || rows[0].Title != "Show a - S01E01 - Pilot" || rows[0].State != "playing" {
		t.Fatalf("unexpected viewer episode: %+v", rows)
	}
	do("PUT", "items/3/progress", viewer, `{"state":"stopped","positionMs":900000,"durationMs":900000,"continuousMs":900000,"completed":true}`, 200)
	do("PUT", "items/1/progress", viewer, `{"state":"manual","completed":true}`, 200)
	if rows := history("?q=viewer"); len(rows) != 1 || !rows[0].Completed || rows[0].State != "ended" {
		t.Fatalf("unexpected completion or manual play: %+v", rows)
	}
	for _, path := range []string{"search?q=Movie", "tv/shows", "scan"} {
		if body := do("GET", path, admin.Token, "", 200); !strings.Contains(body, `"libraryId":"b"`) {
			t.Fatal(path, body)
		}
		if body := do("GET", path, read.Token, "", 200); strings.Contains(body, `"libraryId":"b"`) || !strings.Contains(body, `"libraryId":"a"`) {
			t.Fatal(path, body)
		}
	}
	var limited credential
	if err := json.Unmarshal([]byte(do("POST", "tokens", admin.Token, `{"libraryId":"b","scope":"read"}`, 201)), &limited); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"search?q=Movie&limit=1", "tv/shows?limit=1", "items?limit=1"} {
		if body := do("GET", path, limited.Token, "", 200); !strings.Contains(body, `"libraryId":"b"`) {
			t.Fatal("scope must precede pagination", path, body)
		}
	}
	do("GET", "tv/episodes?libraryId=b&showTitle=Show+b", read.Token, "", 403)
	do("GET", "tv/seasons?libraryId=a&showTitle=Show+a", read.Token, "", 200)
	do("GET", "tv/episodes?libraryId=a&showTitle=Show+a&season=1", read.Token, "", 200)
	do("POST", "scan", read.Token, "{}", 403)
	do("GET", "acquisition/wanted", read.Token, "", 401)
	var watcher credential
	if err := json.Unmarshal([]byte(do("POST", "tokens", admin.Token, `{"libraryId":"a","scope":"scan"}`, 201)), &watcher); err != nil {
		t.Fatal(err)
	}
	if body := do("GET", "scan", watcher.Token, "", 200); strings.Contains(body, `"libraryId":"b"`) {
		t.Fatal(body)
	}
	do("GET", "search", watcher.Token, "", 403)
	do("POST", "scan", watcher.Token, "{}", 403)
	bad, _ := http.NewRequest("GET", srv.URL+"/api/v1/items?offset=-1", nil)
	bad.Header.Set("Accept", "application/problem+json")
	bad.Header.Set("Authorization", "Bearer "+read.Token)
	failure, err := client.Do(bad)
	if err != nil {
		t.Fatal(err)
	}
	defer failure.Body.Close()
	var problem problemDetails
	if err := json.NewDecoder(failure.Body).Decode(&problem); err != nil || problem.Code != "bad_request" || problem.Status != 400 || failure.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatal(problem, err)
	}
	do("DELETE", fmt.Sprintf("tokens/%d", read.ID), admin.Token, "", 204)
	do("GET", "items", read.Token, "", 401)
}
