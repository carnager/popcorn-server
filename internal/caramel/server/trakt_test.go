package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func TestTrakt(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var polls, pages, writes atomic.Int32
	inflight := make(chan struct{})
	release := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("trakt-api-key") != "app" || r.Header.Get("trakt-api-version") != "2" {
			t.Error("missing headers")
		}
		b, _ := io.ReadAll(r.Body)
		if strings.HasPrefix(r.URL.Path, "/auth/") && (!bytes.Contains(b, []byte(`"client_id":"app"`)) || bytes.Contains(b, []byte("client_secret"))) {
			t.Error("wrong OAuth payload")
		}

		if strings.HasPrefix(r.URL.Path, "/sync/") && (r.Header.Get("Authorization") != "Bearer rotated" || bytes.Contains(b, []byte("secret"))) {
			t.Error("wrong credentials")
		}
		switch r.URL.Path {
		case "/auth/oauth/device/code":
			fmt.Fprint(w, `{"verification_url":"https://auth.trakt.tv/activate","user_code":"VISIBLE","device_code":"hidden","interval":5,"expires_in":900}`)
		case "/auth/oauth/device/token":
			if !bytes.Contains(b, []byte("hidden")) {
				t.Error("missing device code")
			}
			if polls.Add(1) == 1 {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"access_token":"sensitive","refresh_token":"refreshvalue","expires_in":1}`)
		case "/users/settings":
			fmt.Fprint(w, `{"user":{"username":"viewer","ids":{"uuid":"remote-1"}}}`)
		case "/auth/oauth/token":
			if !bytes.Contains(b, []byte("refreshvalue")) {
				t.Error("wrong refresh")
			}
			fmt.Fprint(w, `{"access_token":"rotated","refresh_token":"rotated-refresh","expires_in":3600}`)
		case "/sync/history":
			w.Header().Set("X-Pagination-Page-Count", "2")
			if r.URL.Query().Get("page") == "1" {
				fmt.Fprint(w, `[{"type":"movie","movie":{"title":"First","ids":{"tmdb":8}},"watched_at":"2026-03-29T00:59:00Z","id":9007199254740992}]`)
			} else if pages.Add(1) == 1 {
				w.WriteHeader(503)
			} else {
				fmt.Fprint(w, `[{"type":"movie","movie":{"title":"First","ids":{"tmdb":8}},"watched_at":"2026-03-29T01:01:00Z","id":9007199254740993},{"type":"episode","show":{"title":"Sky","ids":{"tmdb":7}},"episode":{"season":0,"number":2},"watched_at":"2026-03-29T23:59:00+02:00","id":3}]`)
			}
		case "/sync/ratings":
			fmt.Fprint(w, `[{"type":"movie","movie":{"ids":{"tmdb":8}},"rating":4},{"type":"show","show":{"ids":{"tmdb":7}},"rating":9}]`)
		case "/sync/watchlist":
			if r.Method == "GET" {
				fmt.Fprint(w, `[{"type":"show","show":{"title":"Sky","ids":{"tmdb":7}}},{"type":"season"}]`)
				return
			}
			if string(b) == `{"shows":[{"ids":{"tmdb":7}}]}` {
				fmt.Fprint(w, `{"existing":{"shows":1}}`)
				return
			}
			if string(b) != `{"movies":[{"ids":{"tmdb":42}}]}` {
				t.Errorf("unexpected write %s", b)
			}
			switch writes.Add(1) {
			case 1:
				w.WriteHeader(503)
				return
			case 2:
				close(inflight)
				<-release
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"added":{"movies":1}}`)
		case "/sync/watchlist/remove":
			if r.Method != "POST" || string(b) != `{"movies":[{"ids":{"tmdb":42}}]}` {
				t.Error("invalid remove")
			}
			fmt.Fprint(w, `{"deleted":{"movies":1}}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer provider.Close()
	key := t.TempDir() + "/key"
	var client *Trakt
	var h http.Handler
	restart := func() {
		client, err = NewTrakt("app", "", key)
		if err != nil {
			t.Fatal(err)
		}
		client.base = provider.URL
		client.auth = provider.URL + "/auth"
		h = WithTrakt(db, fstest.MapFS{}, "live", client)
	}
	restart()
	var cookie *http.Cookie
	call := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %d %s", path, w.Code, w.Body.String())
		}
		if path == "register" {
			cookie = w.Result().Cookies()[0]
		}
		value := w.Body.String()
		for _, secret := range []string{"hidden", "sensitive", "refreshvalue", "rotated"} {
			if strings.Contains(value, secret) {
				t.Fatal("secret leaked")
			}
		}
		return value
	}
	post := func(action string) string { t.Helper(); return call("POST", "trakt/"+action, "", 200) }
	check := func(s string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(s, part) {
				t.Fatalf("expected %s in %s", part, s)
			}
		}
	}
	call("POST", "trakt/connect", "", 401)
	call("POST", "register", `{"name":"alice","password":"one example password"}`, 204)
	alice := cookie
	call("PUT", "ratings", `{"target":"movie/8","score":7}`, 204)
	check(post("connect"), "VISIBLE", "https://auth.trakt.tv/activate")
	post("poll")
	if polls.Load() != 0 {
		t.Fatal("early poll")
	}
	d, _ := client.users.Load("user-1")
	d.(*device).next = time.Time{}
	check(post("poll"), "VISIBLE")
	d.(*device).next = time.Time{}
	check(post("poll"), "viewer")
	var raw []byte
	if db.QueryRow("SELECT tokens FROM trakt_links").Scan(&raw) != nil || bytes.Contains(raw, []byte("sensitive")) {
		t.Fatal("bad token storage")
	}
	post("start")
	check(post("next"), `"page":2`)
	call("POST", "trakt/next", "", 409)
	restart()
	check(call("GET", "trakt/status", "", 200), `"page":2`)
	post("next")
	post("next")
	check(post("next"), `"plays":3`, `"ratings":1`, `"conflicts":1`, `"saved":1`, `"skipped":1`)
	check(call("GET", "activity", "", 200), `"plays":[]`)
	post("apply")
	check(call("GET", "activity", "", 200), `"movie/8":7`, `"tv/7":9`, `"tv/7/0/2"`, "21:59:00Z")
	check(call("GET", "tmdb/saved", "", 200), "Sky")
	post("start")
	post("next")
	post("next")
	post("next")
	check(post("next"), `"plays":0`, `"ratings":0`, `"saved":0`, `"queued":0`)
	post("apply")
	cookie = nil
	call("POST", "register", `{"name":"bruno","password":"one example password"}`, 204)
	check(call("GET", "trakt/status", "", 200), `{"configured":true}`)
	check(call("GET", "activity", "", 200), `"plays":[]`)
	call("PUT", "wishlist/movie/10", "", 204)
	cookie = alice
	call("PUT", "wishlist/movie/42", `{"name":"Moon"}`, 204)
	client.sendOne(t.Context(), db)
	check(call("GET", "trakt/status", "", 200), `"failed":1`)
	db.Exec("UPDATE trakt_queue SET due=0")
	done := make(chan struct{})
	go func() { client.sendOne(t.Context(), db); close(done) }()
	select {
	case <-inflight:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("no retry")
	}
	call("DELETE", "wishlist/movie/42", "", 204)
	close(release)
	<-done
	check(call("GET", "trakt/status", "", 200), `"queued":1`)
	client.sendOne(t.Context(), db)
	check(call("GET", "trakt/status", "", 200), `"queued":0`)
	check(post("upload"), `"queued":1`)
	client.sendOne(t.Context(), db)
	check(call("GET", "trakt/status", "", 200), `"queued":0`)
	call("PUT", "wishlist/movie/42", "", 204)
	check(post("upload"), `"queued":2`)
	check(post("upload"), `"queued":2`)
	if _, err = db.Exec("UPDATE trakt_links SET tokens=randomblob(32)"); err != nil {
		t.Fatal(err)
	}
	post("start")
	check(call("POST", "trakt/next", "", 409), "Reconnect")
	check(call("GET", "activity", "", 200), `"tv/7":9`)
	post("disconnect")
	client.sendOne(t.Context(), db)
	if writes.Load() != 2 {
		t.Fatal("write after disconnect")
	}
	check(call("GET", "activity", "", 200), `"tv/7":9`)
}
