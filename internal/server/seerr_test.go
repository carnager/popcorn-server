package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
)

func TestSeerrRoutes(t *testing.T) {
	var posts atomic.Int32
	var lookupFails, quota atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			t.Error("missing key")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/user":
			if lookupFails.Load() {
				w.WriteHeader(503)
				return
			}
			switch r.URL.Query().Get("skip") {
			case "0":
				fmt.Fprint(w, `{"pageInfo":{"pages":2,"results":2},"results":[{"id":1,"username":"owner","displayName":"alice"}]}`)
			case "1":
				fmt.Fprint(w, `{"pageInfo":{"pages":2,"results":2},"results":[{"id":27,"username":"Alice"}]}`)
			default:
				t.Errorf("unexpected offset %s", r.URL)
				w.WriteHeader(400)
			}
		case "POST /api/v1/request":
			posts.Add(1)
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			got, _ := json.Marshal(payload)
			want := `{"mediaId":42,"mediaType":"movie","userId":27}`
			if payload["mediaType"] == "tv" {
				want = `{"mediaId":7,"mediaType":"tv","seasons":[2,3]}`
			}
			if string(got) != want {
				t.Errorf("got %s, want %s", got, want)
			}
			if quota.Load() {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"message":"quota exceeded"}`)
				return
			}
			fmt.Fprint(w, `{"id":5,"media":{"status":2}}`)
		case "GET /api/v1/search":
			if r.URL.Query().Get("query") != "A film" {
				t.Errorf("query %v", r.URL)
			}
			fmt.Fprint(w, `{"results":[{"id":42,"title":"A film","mediaType":"movie"}]}`)
		case "GET /api/v1/discover/trending":
			fmt.Fprint(w, `{"totalPages":3,"results":[{"mediaType":"tv","id":7,"name":"Show"}]}`)
		case "GET /api/v1/tv/7":
			fmt.Fprint(w, `{"name":"Show","seasons":[{"seasonNumber":2,"episodeCount":8}],"mediaInfo":{"seasons":[{"seasonNumber":2,"status":5}]}}`)
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer mock.Close()
	app := newAuthGateTestApp(t)
	defer app.Close()
	login := func(name string) string {
		u, err := app.auth.CreateUser(t.Context(), auth.CreateUserInput{Username: name, Password: "password123"})
		if err != nil {
			t.Fatal(err)
		}
		token, err := app.auth.CreateSession(t.Context(), u.ID, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	alice, bob := login("alice"), login("bob")
	routes := app.Routes()
	check := func(token, path, body string, status int, contains string) {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/seerr/"+path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	const movie = `{"mediaType":"movie","tmdbId":42,"userId":1,"ignoreQuota":true,"rootFolder":"/other"}`
	check(alice, "search?q=A", "", 200, `"configured":false`)
	check(alice, "request", movie, 503, "")
	app.cfgMu.Lock()
	app.cfg.Seerr = config.Seerr{URL: mock.URL, APIKey: "secret"}
	app.cfgMu.Unlock()
	check("", "request", movie, 401, "")
	check(alice, "search?q=A%20film", "", 200, `"tmdbId":42`)
	check(alice, "discover?section=trending", "", 200, `"title":"Show"`)
	check(alice, "title?mediaType=tv&tmdbId=7", "", 200, `"status":5`)
	check(alice, "request", movie, 200, `"requestId":5`)
	check(bob, "request", `{"mediaType":"tv","tmdbId":7,"seasons":[2,3],"userId":27}`, 200, `"status":2`)
	quota.Store(true)
	check(alice, "request", movie, 502, "quota exceeded")
	lookupFails.Store(true)
	check(alice, "request", movie, 502, "lookup failed")
	if posts.Load() != 3 {
		t.Fatalf("submitted %d requests", posts.Load())
	}
}
