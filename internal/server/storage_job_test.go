package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	"popcorn/internal/organizer"
)

func TestStudioStorageJobOutlivesRequest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "movies")
	for _, name := range []string{"First", "Second", ".hidden"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "movie.nfo"), []byte("<movie/>"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	notes := filepath.Join(root, "Second", "release.nfo")
	if err := os.WriteFile(notes, []byte("release notes"), 0644); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(home, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := &App{log: slog.Default(), ctx: ctx, organizer: organizer.New(ctx, organizer.Options{DB: db, Log: slog.Default(), Libraries: []config.Library{{ID: "movies", Path: root, Type: "movies"}}})}
	request := func(action, body string, status int) storageJob {
		t.Helper()
		reqctx, end := context.WithCancel(context.WithValue(ctx, authUserContextKey{}, auth.User{ID: 1, IsAdmin: true}))
		defer end()
		req := httptest.NewRequestWithContext(reqctx, "POST", "/api/studio/hygiene/"+action+"?background=1", strings.NewReader(body))
		w := httptest.NewRecorder()
		switch action {
		case "scan":
			a.studioHygieneScan(w, req)
		case "apply":
			a.studioHygieneApply(w, req)
		case "progress":
			req.Method = "GET"
			a.studioStorageProgress(w, req)
		}
		if w.Code != status {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body.String())
		}
		var job storageJob
		if status < 300 {
			if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
				t.Fatal(err)
			}
		}
		return job
	}
	wait := func(done func(storageJob) bool) storageJob {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for {
			j := request("progress", "", 200)
			if j.Error != "" {
				t.Fatal(j.Error)
			}
			if done(j) {
				return j
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out: %+v", j)
			}
			time.Sleep(time.Millisecond)
		}
	}
	// Hold the only connection so the second folder pauses on the indexed-path check.
	lock, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	start := request("scan", "", 202)
	current := wait(func(j storageJob) bool {
		return j.Progress != nil && j.Progress.Done == 1 && j.Progress.Current == "movies / Second"
	})
	if current.ID != start.ID || !current.Running || current.Progress.Total != 2 {
		t.Fatal(current)
	}
	request("scan", "", 409)
	lock.Close()
	finished := wait(func(j storageJob) bool { return !j.Running })
	if finished.Report == nil || finished.Report.SceneNFOCount != 1 || finished.FinishedAt == "" {
		t.Fatal(finished)
	}
	request("apply", `{"removeSceneNfos":true}`, 400)
	lock, err = db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	cleanup := request("apply", fmt.Sprintf(`{"removeSceneNfos":true,"fingerprint":%q}`, finished.Report.Fingerprint), 202)
	recheck := wait(func(j storageJob) bool { return j.Progress != nil && j.Progress.Current == "movies / Second" })
	if recheck.Progress.Total != 1 {
		t.Fatalf("unexpected recheck: %+v", recheck.Progress)
	}
	lock.Close()
	final := wait(func(j storageJob) bool { return !j.Running })
	if final.ID != cleanup.ID || final.Result == nil || final.Result.SceneNFOsRemoved != 1 || !final.Applying {
		t.Fatal(final)
	}
	if _, err := os.Stat(notes); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if again := request("progress", "", 200); again.Result == nil || again.ID != final.ID {
		t.Fatal("lost cleanup result")
	}
}

func TestStorageRequestLogsBeforeHandler(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	var id string
	handler := logging(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ = r.Context().Value(storageRequestKey{}).(string)
		if id == "" || !strings.Contains(buf.String(), "request received") || !strings.Contains(buf.String(), "job="+id) {
			t.Fatalf("missing receipt: %s", buf.String())
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/studio/hygiene/apply?background=1", nil))
	if strings.Count(buf.String(), "job="+id) != 2 || !strings.Contains(buf.String(), "status=403") {
		t.Fatalf("missing rejection: %s", buf.String())
	}
}
