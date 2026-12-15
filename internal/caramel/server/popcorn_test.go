package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

func TestPopcornAccount(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var revoked, expired atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/capabilities" {
			fmt.Fprint(w, `{"server":"popcornd","api":"v1","features":["activePlayback"]}`)
			return
		}
		if r.URL.Path == "/api/v1/auth/login" && r.Method == "POST" {
			fmt.Fprint(w, `{"token":"private-session","user":{"username":"moviebuff"}}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer private-session" {
			t.Error("wrong credentials")
		}
		if expired.Load() {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v1/playback/active":
			fmt.Fprint(w, `[{"itemId":18,"showTmdbId":"32","state":"playing","positionMs":15000,"durationMs":40000}]`)
		case "/api/v1/items/18":
			fmt.Fprint(w, `{"tmdbId":"888","kind":"episode","title":"Pilot","showTitle":"Sky","seasonNumber":1,"episodeNumber":1,"actors":[{"name":"Jane","role":"Lead","thumb":"private-file"}]}`)
		case "/api/v1/auth/logout":
			revoked.Store(true)
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	key := t.TempDir() + "/key"
	p, err := NewPopcorn(upstream.URL, key)
	if err != nil {
		t.Fatal(err)
	}
	h := WithProviders(db, fstest.MapFS{}, "fixture", nil, p)
	call := func(c *http.Cookie, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %d %s", path, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "private-") {
			t.Fatal("upstream secret or path leaked")
		}
		return w
	}
	call(nil, "GET", "popcorn", "", 401)
	register := func(name string) *http.Cookie {
		return call(nil, "POST", "register", fmt.Sprintf(`{"name":"%s","password":"one example password"}`, name), 204).Result().Cookies()[0]
	}
	a, b := register("alice"), register("bruno")
	call(a, "POST", "popcorn", `{"username":"moviebuff","password":"private-password"}`, 200)
	var blob []byte
	if db.QueryRow("SELECT token FROM popcorn_links").Scan(&blob) != nil || bytes.Contains(blob, []byte("private-")) {
		t.Fatal("token storage")
	}
	p, err = NewPopcorn(upstream.URL, key)
	if err != nil {
		t.Fatal(err)
	}
	h = WithProviders(db, fstest.MapFS{}, "fixture", nil, p)
	get := func(c *http.Cookie) string { return call(c, "GET", "popcorn", "", 200).Body.String() }
	if data := get(a); !strings.Contains(data, `"tmdbId":"32"`) || !strings.Contains(data, "Jane") || strings.Contains(data, "888") {
		t.Fatal(data)
	}
	if data := get(b); strings.Contains(data, "moviebuff") || strings.Contains(data, "Jane") {
		t.Fatal("cross-account leak")
	}
	expired.Store(true)
	if !strings.Contains(get(a), `"expired":true`) {
		t.Fatal("missing reconnect")
	}
	expired.Store(false)
	call(a, "DELETE", "popcorn", "", 200)
	if !revoked.Load() || strings.Contains(get(a), "Jane") {
		t.Fatal("disconnect")
	}
}

func TestLegacyPlayback(t *testing.T) {
	var pos atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC().Format("2006-01-02 15:04:05")
		switch r.URL.Path {
		case "/api/devices":
			fmt.Fprintf(w, `[{"id":"tv","lastSeenAt":"%s"},{"id":"stale","lastSeenAt":"2000-01-01 00:00:00"}]`, now)
		case "/api/devices/tv/state":
			fmt.Fprintf(w, `{"state":"playing","itemId":1,"updatedAt":"%s"}`, now)
		case "/api/progress":
			fmt.Fprintf(w, `[{"itemId":2,"positionMs":%d,"updatedAt":"%s"}]`, pos.Load(), now)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	p, err := NewPopcorn(upstream.URL, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	s := &pcState{}
	for _, n := range []int{1, 1, 2} {
		if n == 2 {
			pos.Add(5000)
		}
		got, err := p.legacy(context.Background(), "test", s)
		if err != nil || len(got) != n || got[0].ItemID != 1 || (n == 2 && got[1].State != "estimated") {
			t.Fatal(got, err)
		}
	}
}
