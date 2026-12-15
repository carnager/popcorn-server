package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type rejectNetwork struct{ t *testing.T }

func (r rejectNetwork) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Fatalf("unexpected outbound request %s", req.URL)
	return nil, nil
}
func TestLocalDiscovery(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = rejectNetwork{t}
	defer func() { http.DefaultTransport = old }()
	path := filepath.Join(t.TempDir(), "test.db")
	var handler http.Handler
	reopen := func() func() {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		handler = Handler(db, fstest.MapFS{"index.html": {Data: []byte("shell")}})
		return func() { db.Close() }
	}
	check := func(method, path string, status int, want string) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		if w.Code != status || want != "" && w.Body.String() != want {
			t.Fatalf("%s %s: %d %q", method, path, w.Code, w.Body.String())
		}
	}
	closeDB := reopen()
	const list = "/api/v1/wishlist"
	check("GET", "/api/v1/catalog", 200, "")
	check("GET", "/api/v1/missing", 404, "")
	check("GET", "/tv/1", 200, "shell")
	check("GET", list, 200, "[]\n")
	for _, key := range []string{"tv/1", "movie/1", "movie/1", "movie/2", "movie/7"} {
		check("PUT", list+"/"+key, 204, "")
	}
	check("PUT", list+"/person/1", 404, "")
	check("DELETE", list+"/movie/2", 204, "")
	closeDB()
	defer reopen()()
	check("GET", list, 200, `["movie/7","movie/1","tv/1"]`+"\n")
}

func TestProviderSeparation(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	live := NewHandler(db, fstest.MapFS{}, "test-only")
	demo := Handler(db, fstest.MapFS{})
	check := func(h http.Handler, method, path string, code int, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/"+path, nil))
		if w.Code != code || !strings.Contains(w.Body.String(), body) || strings.Contains(w.Body.String(), "test-only") {
			t.Fatal(w)
		}
	}
	check(live, "GET", "catalog", 200, `"provider":"tmdb"`)
	check(live, "PUT", "wishlist/movie/1", 204, "")
	check(live, "PUT", "wishlist/person/1", 404, "")
	check(demo, "GET", "wishlist", 200, "[]")
	check(demo, "GET", "tmdb/movie/1", 404, "")
	check(live, "GET", "wishlist", 200, "movie/1")
}

func TestSavedSnapshot(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHandler(db, fstest.MapFS{}, "test-only")
	request := func(method, path, body string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body)))
		if w.Code >= 400 {
			t.Fatal(w)
		}
		return strings.TrimSpace(w.Body.String())
	}
	for _, action := range []string{"expiry", "delete"} {
		request("PUT", "wishlist/movie/10", `{"name":"Sun","year":"2018","poster":"/still.jpg"}`)
		if !strings.Contains(request("GET", "tmdb/saved", ""), "Sun") {
			t.Fatal("missing snapshot")
		}
		if action == "expiry" {
			if _, err = db.Exec("UPDATE summaries SET created=0"); err != nil {
				t.Fatal(err)
			}
			if request("GET", "wishlist", "") != `["movie/10"]` {
				t.Fatal("lost save")
			}
		} else {
			request("DELETE", "wishlist/movie/10", "")
		}
		if request("GET", "tmdb/saved", "") != "{}" {
			t.Fatal("obsolete snapshot")
		}
	}
}
