package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

type mixTransport struct{ calls atomic.Int32 }

func (m *mixTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	m.calls.Add(1)
	if r.URL.Host != "api.themoviedb.org" || r.URL.Query().Get("append_to_response") != "recommendations,similar" || r.URL.Query().Get("language") != "en-US" {
		return nil, fmt.Errorf("unexpected mix request %v", r.URL)
	}
	var body string
	switch r.URL.Path {
	case "/3/movie/1":
		body = `{"id":1,"title":"Sun","genres":[{"id":18,"name":"Drama"}],
 "recommendations":{"results":[{"id":2,"title":"Sky"},{"id":3,"title":"One list"},{"id":4,"title":"Hidden"},{"id":5,"title":"Seen"},{"id":6,"title":"Rated"},{"id":7,"title":"Disliked","genre_ids":[27]},{"id":8,"title":"Adult","adult":true},{"id":9,"title":"Both","genre_ids":[18]}]},
 "similar":{"results":[{"id":3,"title":"One list"}]}}`
	case "/3/movie/2":
		body = `{"id":2,"title":"Sky","genres":[{"id":18,"name":"Drama"}],"similar":{"results":[{"id":9,"title":"Both","genre_ids":[18]}]}}`
	default:
		return nil, fmt.Errorf("unknown film")
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func TestMovieMixer(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO hidden_titles VALUES('tmdb-demo','movie/4','Hidden'),('user-2','movie/9','Both');
 INSERT INTO ratings VALUES('tmdb-demo','movie/6',9);
 INSERT INTO plays(user,target,watched,nonce) VALUES('tmdb-demo','movie/5','2026-01-01','test');
 INSERT INTO genre_preferences VALUES('tmdb-demo',27,-1);`)
	if err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	transport := &mixTransport{}
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = old }()
	h := NewHandler(db, fstest.MapFS{}, "test")
	get := func(ids string, status int) []mixPick {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/tmdb/mix?ids="+ids, nil))
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", ids, w.Code, w.Body.String())
		}
		var out struct{ Results []mixPick }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Results
	}
	for _, ids := range []string{"", "1,1", "0", "2,3,4,5,6", "movie/1", "1,,2", "-1", "1&language=xx"} {
		get(ids, 400)
	}
	if transport.calls.Load() != 0 {
		t.Fatal("invalid mix contacted provider")
	}
	results := get("1,2", 200)
	if len(results) != 2 || results[0].ID != 9 || results[0].Reason != "Like Sun + Sky · Drama" || results[1].Reason != "Like Sun" {
		t.Fatalf("mix: %+v", results)
	}
	if got := get("2,1", 200); got[0].Reason != "Like Sky + Sun · Drama" || transport.calls.Load() != 2 {
		t.Fatal("seed order or cache")
	}
	get("1,99", 502)
}

func TestMovieMixEmbeddedHistory(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE discovery_progress(user INTEGER,target TEXT);
 INSERT INTO discovery_progress VALUES(7,'movie/42'),(8,'movie/43'),(7,'tv/99/1/1');
 CREATE TABLE trakt_accounts(user_id INTEGER,access_token TEXT);
 INSERT INTO genre_preferences VALUES('7',18,1);`)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, Session{UserID: 7, TraktConfigured: true}))
	excluded, genres, err := mixPreferences(db, r)
	if err != nil || !excluded[42] || len(excluded) != 1 || genres[18] != 1 {
		t.Fatalf("%v %v %v", excluded, genres, err)
	}
	if _, err := db.Exec("INSERT INTO trakt_accounts VALUES(7,'test')"); err != nil {
		t.Fatal(err)
	}
	excluded, _, err = mixPreferences(db, r)
	if err != nil || excluded[42] {
		t.Fatalf("linked account: %v %v", excluded, err)
	}
}
