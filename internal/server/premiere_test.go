package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestPremiereRequests(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC()
	today := now.Format(time.DateOnly)
	tomorrow := now.AddDate(0, 0, 1).Format(time.DateOnly)
	db, err := database.Open(filepath.Join(t.TempDir(), "premiere.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	users := auth.NewStore(db)
	_, admin, err := users.EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan MediaRequest, 20)
	var compatible, offline atomic.Bool
	var lookups atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			fmt.Fprintf(w, `{"service":"popcorn-fetch","tvSelection":%t}`, compatible.Load())
		case "/webhook":
			var envelope struct{ Data MediaRequest }
			if json.NewDecoder(r.Body).Decode(&envelope) != nil || r.Header.Get("X-Popcorn-Event") != "request.approved" {
				t.Error("unexpected webhook")
			}
			events <- envelope.Data
		case "/3/tv/88":
			fmt.Fprint(w, `{"name":"Fixture"}`)
		case "/3/tv/88/season/1":
			lookups.Add(1)
			if offline.Load() {
				w.WriteHeader(503)
				return
			}
			fmt.Fprintf(w, `{"episodes":[
				{"season_number":1,"episode_number":2,"air_date":%[1]q},
				{"season_number":1,"episode_number":1,"air_date":%[1]q},
				{"season_number":1,"episode_number":2,"air_date":%[1]q},
				{"season_number":1,"episode_number":3,"air_date":%[2]q},
				{"season_number":1,"episode_number":4,"air_date":null},
				{"season_number":0,"episode_number":5,"air_date":%[1]q}]}`, today, tomorrow)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer mock.Close()
	withTMDbBaseURL(t, mock.URL)
	a := &App{ctx: ctx, log: slog.Default(), store: media.NewStore(db), auth: users,
		cfg: config.Config{TMDbAPIKey: "test"}, cache: responseCache{entries: map[string]cachedResponse{}}}
	for k, v := range map[string]string{"acquisition.apiToken": "mock", "acquisition.webhookUrl": mock.URL + "/webhook"} {
		if err := a.saveAppSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	add := func(n int) {
		t.Helper()
		exec(`INSERT INTO media_items(library_id,kind,path,title,sort_title,show_title,season_number,episode_number,size_bytes,mtime_unix)
			VALUES('tv','episode',?,'Test','test','Localized',1,?,1,1)`, fmt.Sprint(n), n)
	}
	poll := func() []MediaRequest {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/acquisition/wanted", nil)
		req.Header.Set("Authorization", "Bearer mock")
		w := httptest.NewRecorder()
		a.acquisitionWanted(w, req)
		var data struct{ Requests []MediaRequest }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil {
			t.Fatalf("wanted: %d %s", w.Code, w.Body.String())
		}
		deadline := time.Now().Add(3 * time.Second)
		for a.premiereWork.Load() {
			if time.Now().After(deadline) {
				t.Fatal("premiere worker did not finish")
			}
			time.Sleep(time.Millisecond)
		}
		return data.Requests
	}
	nextEvent := func() MediaRequest {
		t.Helper()
		select {
		case req := <-events:
			return req
		case <-time.After(3 * time.Second):
			t.Fatal("missing approval")
			return MediaRequest{}
		}
	}

	exec(`INSERT INTO media_requests(user_id,kind,tmdb_id,title,status,release_date,approved_by,approved_at)
		VALUES(?,'tv',88,'Fixture','upcoming',?,?,CURRENT_TIMESTAMP)`, admin.ID, today, admin.ID)
	a.reconcileFulfilledRequests(ctx)
	first := nextEvent()
	if first.Status != "approved" || len(first.Seasons) != 0 {
		t.Fatal(first)
	}
	exec(`UPDATE media_requests SET status='importing', external_id='original' WHERE id=?`, first.ID)
	exec(`INSERT INTO media_shows(library_id,show_title,sort_title,tmdb_id) VALUES('tv','Localized','localized','88')`)
	add(1)
	poll()
	if r, err := a.getMediaRequest(ctx, first.ID); err != nil || r.Status != "available" || lookups.Load() != 0 {
		t.Fatalf("incompatible bridge: %+v %v", r, err)
	}

	// An already completed request must be recoverable on a later poll.
	compatible.Store(true)
	offline.Store(true)
	poll()
	offline.Store(false)
	poll()
	second := nextEvent()
	if second.ID == first.ID || second.Status != "approved" || !slices.Equal(second.Seasons, []int{1}) ||
		second.Episode != 2 || second.UserID != first.UserID || second.ApprovedBy != first.ApprovedBy ||
		second.ApprovedAt != first.ApprovedAt || second.ExternalID != "" || second.Progress != 0 {
		t.Fatalf("second request: %+v", second)
	}
	if r, err := a.getMediaRequest(ctx, first.ID); err != nil || r.Episode != 1 || r.ExternalID != "original" {
		t.Fatalf("first request: %+v %v", r, err)
	}
	if got := poll(); len(got) != 1 || got[0].ID != second.ID {
		t.Fatalf("wanted after repeat poll: %+v", got)
	}
	add(2)
	if got := poll(); len(got) != 0 || len(events) != 0 || lookups.Load() != 2 {
		t.Fatalf("completed premiere: %+v events=%d lookups=%d", got, len(events), lookups.Load())
	}

	// Repeat with a pack and an out-of-order first arrival.
	exec("DELETE FROM media_requests")
	exec(`INSERT INTO media_requests(user_id,kind,tmdb_id,title,status,release_date,approved_by)
		VALUES(?,'tv',88,'Fixture','available',?,?)`, admin.ID, today, admin.ID)
	poll()
	if len(events) != 0 {
		t.Fatal("already owned premiere requested again")
	}
	exec("DELETE FROM media_items WHERE episode_number=1")
	a.invalidateResponseCache()
	poll()
	if r := nextEvent(); r.Episode != 1 {
		t.Fatalf("missing earlier episode: %+v", r)
	}

	// No schedule lookup for a specific selection, unapproved request,
	// another provider's download or a premiere outside the recovery window.
	exec("DELETE FROM media_requests")
	before := lookups.Load()
	for _, row := range []struct {
		seasons, date, external string
		episode, approvedBy     any
	}{
		{"[1]", today, "", 2, admin.ID},
		{"[1]", today, "", 0, admin.ID},
		{"[1]", today, "", nil, admin.ID},
		{"", today, "", nil, nil},
		{"", today, "sonarr:123", nil, admin.ID},
		{"", tomorrow, "", nil, admin.ID},
		{"", now.AddDate(0, 0, -7).Format(time.DateOnly), "", nil, admin.ID},
	} {
		exec(`INSERT INTO media_requests(user_id,kind,tmdb_id,title,status,seasons_json,release_date,external_id,episode,approved_by)
			VALUES(?,'tv',88,'Fixture','available',?,?,?,?,?)`, admin.ID, row.seasons, row.date, row.external, row.episode, row.approvedBy)
	}
	if err := a.queuePremiereEpisodes(ctx, now); err != nil || lookups.Load() != before || len(events) != 0 {
		t.Fatalf("unrelated requests checked: %v lookups=%d events=%d", err, lookups.Load()-before, len(events))
	}
}

func TestPremiereSplitIsAtomicAndTargeted(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(filepath.Join(t.TempDir(), "split.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	users := auth.NewStore(db)
	_, admin, err := users.EnsureBootstrap(ctx, "admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, store: media.NewStore(db), auth: users}
	_, err = db.Exec(`INSERT INTO media_requests(user_id,kind,tmdb_id,title,status,seasons_json,episode,approved_by)
		VALUES(?,'tv',88,'Show','available','',NULL,?), (?,'tv',88,'Show','declined','[1]',3,NULL)`, admin.ID, admin.ID, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := a.splitPremiere(ctx, 1, 1, []int{2, 3, 4})
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	if again, err := a.splitPremiere(ctx, 1, 1, []int{2, 3, 4}); err != nil || len(again) != 0 {
		t.Fatal(again, err)
	}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"service":"popcorn-fetch","tvSelection":true}`)
	}))
	defer mock.Close()
	for k, v := range map[string]string{"acquisition.apiToken": "mock", "acquisition.webhookUrl": mock.URL + "/webhook"} {
		if err := a.saveAppSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequestWithContext(context.WithValue(ctx, authUserContextKey{}, admin), "POST", "/",
		strings.NewReader(`{"kind":"tv","tmdbId":88,"seasons":[1],"episode":2}`))
	w := httptest.NewRecorder()
	a.requestsCreate(w, req)
	var existing MediaRequest
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &existing) != nil || existing.Episode != 2 {
		t.Fatalf("repeat request: %d %s", w.Code, w.Body.String())
	}
	if _, err := db.Exec("UPDATE media_requests SET status='available' WHERE episode=4"); err != nil {
		t.Fatal(err)
	}
	if got := a.currentRequestIndex(ctx)["tv:88"]; got.Episode != 2 {
		t.Fatalf("unfinished episode hidden: %+v", got)
	}
}
