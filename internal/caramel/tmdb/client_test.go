package tmdb

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mock(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-only" || strings.Contains(r.URL.String(), "test-only") {
			t.Error("wrong credential handling")
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	client := New("test-only")
	client.base = server.URL + "/"
	client.now = func() time.Time { return time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC) }
	return client
}
func read(c *Client, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/tmdb/"+path, nil))
	return w
}
func TestWindowsAndSeasonDates(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/discover/movie":
			if q.Get("release_date.gte") != "2026-12-03" || q.Get("release_date.lte") != "2026-12-16" || q.Get("region") != "GB" || q.Get("language") != "de-DE" || q.Get("with_release_type") != "4" {
				t.Errorf("unexpected query %v", q)
			}
			fmt.Fprint(w, `{"results":[]}`)
		case "/discover/tv":
			if q.Get("air_date.lte") != "2026-12-15" || q.Get("timezone") != "America/New_York" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"results":[{"id":7},{"id":9}]}`)
		case "/tv/7":
			fmt.Fprint(w, `{"id":7,"first_air_date":"2016-01-01","seasons":[{"season_number":1,"air_date":"2016-01-01"},{"season_number":2,"air_date":"2026-12-04"},{"season_number":3,"air_date":null}]}`)
		case "/tv/9":
			fmt.Fprint(w, `{"id":9,"seasons":[{"season_number":1,"air_date":"2026-12-04"},{"season_number":2,"air_date":"2026-11-29"}]}`)
		default:
			t.Error(r.URL)
		}
	})
	if w := read(c, "digital?language=de-DE&region=GB"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	w := read(c, "returns?zone=America%2FNew_York")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"season":2`) || strings.Contains(w.Body.String(), `"id":9`) {
		t.Fatal(w.Body.String())
	}
}
func TestSharedCacheAndFailures(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			if r.URL.Path != "/search/multi" || r.URL.Query().Get("query") != "Léa & Tom" {
				t.Error(r.URL)
			}
			time.Sleep(20 * time.Millisecond)
			fmt.Fprint(w, `{"results":[]}`)
			return
		}
		w.Header().Set("Retry-After", "90")
		http.Error(w, "test-only", 429)
	})
	const search = "search?q=L%C3%A9a+%26+Tom"
	var group sync.WaitGroup
	for range 12 {
		group.Go(func() {
			if got := read(c, search); got.Code != 200 {
				t.Error(got.Code)
			}
		})
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	now := c.now().Add(time.Hour)
	c.now = func() time.Time { return now }
	if w := read(c, search); w.Code != 200 || w.Header().Get("X-Caramel-Stale") != "true" {
		t.Error(w)
	}
	if w := read(c, search+"&language=de-DE"); w.Code != 429 || w.Header().Get("Retry-After") != "90" || strings.Contains(w.Body.String(), "test-only") || calls.Load() != 2 {
		t.Error(w)
	}
	now = now.Add(24 * time.Hour)
	if w := read(c, search); w.Code != 429 || calls.Load() != 3 {
		t.Error(w)
	}
}
func TestAllowedRoutes(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/41/season/0" || r.URL.Query().Get("language") != "en-US" || r.URL.Query().Has("api_key") {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"episodes":[]}`)
	})
	for _, p := range []string{"account", "movie/01", "person/-1", "tv/42/season/-1", "image/w500/../../foo.jpg", "search?q=", "cinema?region=BAD", "digital?zone=Bad", "digital?language=BAD"} {
		if read(c, p).Code < 400 {
			t.Error(p)
		}
	}
	if w := read(c, "tv/41/season/0?api_key=no"); w.Code != 200 {
		t.Error(w)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestImageIsolatedFromAPIToken(t *testing.T) {
	c := New("test-only")
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://image.tmdb.org/t/p/w500/example.jpg" || r.Header.Get("Authorization") != "" {
			t.Fatal(r.URL, r.Header)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("test image")), Header: http.Header{"Content-Type": {"image/jpeg"}}}, nil
	})
	w := read(c, "image/w500/example.jpg")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Body.String() != "test image" {
		t.Error(w)
	}
}
func TestOutageKeepsStaleDetailsButNotAuthFailures(t *testing.T) {
	var code atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/movie/3" || r.URL.Query().Get("append_to_response") != "credits,recommendations,external_ids" {
			t.Error(r.URL)
		}
		if code.Load() != 0 {
			http.Error(w, "upstream detail hidden", int(code.Load()))
			return
		}
		fmt.Fprint(w, `{"id":3,"title":"Midnight Line"}`)
	})
	if read(c, "movie/3").Code != 200 {
		t.Fatal("cache did not warm")
	}
	now := c.now().Add(20 * time.Minute)
	c.now = func() time.Time { return now }
	code.Store(503)
	if w := read(c, "movie/3"); w.Code != 200 || !strings.Contains(w.Body.String(), "Midnight Line") || w.Header().Get("X-Caramel-Stale") != "true" {
		t.Error(w)
	}
	code.Store(401)
	if w := read(c, "movie/3"); w.Code != 401 || strings.Contains(w.Body.String(), "upstream") {
		t.Error(w)
	}
	code.Store(503)
	if read(c, "movie/3").Code != 502 {
		t.Fatal("served data after authorization failure")
	}
}

func TestBrowseFilters(t *testing.T) {
	for _, tc := range []struct {
		query, path string
		values      map[string]string
	}{
		{"browse?kind=movie&list=rated&genre=18&minutes=90&decade=1990&score=7&page=2", "/discover/movie", map[string]string{"page": "2", "with_genres": "18", "with_runtime.lte": "90", "primary_release_date.gte": "1990-01-01", "primary_release_date.lte": "1999-12-31", "vote_average.gte": "7", "vote_count.gte": "300", "sort_by": "vote_average.desc"}},
		{"browse?kind=tv&list=latest&decade=2020", "/discover/tv", map[string]string{"first_air_date.lte": "2026-12-16", "sort_by": "first_air_date.desc"}},
		{"browse?kind=tv&list=trending&page=4", "/trending/tv/week", map[string]string{"page": "4"}},
		{"browse?kind=movie&list=upcoming&region=AT", "/discover/movie", map[string]string{"region": "AT", "release_date.gte": "2026-12-17", "release_date.lte": "2027-02-14", "with_release_type": "3"}},
		{"search?kind=person&q=lea&page=5", "/search/person", map[string]string{"query": "lea", "page": "5"}},
		{"genres/tv?language=de-DE", "/genre/tv/list", map[string]string{"language": "de-DE"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			c := mock(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path {
					t.Error(r.URL)
				}
				for k, v := range tc.values {
					if r.URL.Query().Get(k) != v {
						t.Errorf("%s want %s in %s", k, v, r.URL)
					}
				}
				fmt.Fprint(w, `{"results":[],"total_pages":5}`)
			})
			if w := read(c, tc.query); w.Code != 200 {
				t.Error(w)
			}
		})
	}
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected provider call") })
	for _, path := range []string{"browse?kind=movie&page=501", "search?q=paper&page=-1", "browse?kind=tv&list=cinema", "browse?kind=movie&score=20", "browse?kind=movie&decade=1999", "browse?kind=movie&genre=2%7C3", "browse?kind=person", "search?q=test&kind=bad"} {
		if read(c, path).Code != 400 {
			t.Error(path)
		}
	}
}

func TestImportedPoster(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.RawQuery != "language=de-DE" {
			t.Error(r.URL)
		}
		switch r.URL.Path {
		case "/tv/7":
			fmt.Fprint(w, `{"poster_path":"/sky.jpg"}`)
		case "/movie/7":
			fmt.Fprint(w, `{"poster_path":"//other.example/poster.jpg"}`)
		default:
			t.Error(r.URL)
		}
	})
	for _, prefix := range []string{"", "/caramel"} {
		w := read(c, "poster/tv/7?language=de-DE")
		base := url.URL{Path: prefix + "/api/v1/tmdb/poster/tv/7", RawQuery: "language=de-DE"}
		target, err := base.Parse(w.Header().Get("Location"))
		if w.Code != 302 || err != nil || target.String() != prefix+"/api/v1/tmdb/image/w500/sky.jpg" {
			t.Fatal(w.Code, w.Header())
		}
	}
	for _, path := range []string{"poster/movie/7?language=de-DE", "poster/tv/7/2/3", "poster/person/7"} {
		if read(c, path).Code != 404 {
			t.Error(path)
		}
	}
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestFavoriteGenres(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/discover/tv" || r.URL.Query().Get("with_genres") != "18|35" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"results":[]}`)
	})
	const path = "browse?kind=tv&list=popular&favorites="
	if w := read(c, path+"18,35"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	for _, bad := range []string{"", "0", "18,-2", "18%7C35", "18&genre=35"} {
		if read(c, path+bad).Code != 400 {
			t.Error(bad)
		}
	}
}

func TestBilingual(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("language") == "de-DE" {
			fmt.Fprint(w, `{"results":[{"media_type":"movie","id":9,"title":"Der Mond"},{"media_type":"movie","id":2,"title":"Nacht"}],"total_pages":3}`)
		} else {
			fmt.Fprint(w, `{"results":[{"media_type":"person","id":9,"name":"Sky"},{"media_type":"movie","id":9,"title":"Moon"}],"total_pages":1}`)
		}
	})
	w := read(c, "search?q=Der+Mond&bilingual=1")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"alternate_title":"Der Mond"`) || !strings.Contains(w.Body.String(), `"total_pages":3`) || strings.Count(w.Body.String(), `"id":9`) != 2 || strings.Index(w.Body.String(), "Moon") > strings.Index(w.Body.String(), "Sky") {
		t.Fatal(w.Body)
	}
	w = read(c, "search?q=Moon&language=de-DE&bilingual=1")
	if !strings.Contains(w.Body.String(), `"alternate_title":"Moon"`) {
		t.Fatal(w.Body)
	}
}

func TestTrailer(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/3/videos":
			if r.URL.Query().Get("language") == "de-DE" {
				fmt.Fprint(w, `{"results":[{"site":"YouTube","type":"Clip","key":"abcdefghijk"},{"site":"YouTube","type":"Trailer","key":"bad&url=123"},{"site":"Vimeo","type":"Trailer","key":"abcdefghijk"}]}`)
				return
			}
			fmt.Fprint(w, `{"results":[{"site":"YouTube","type":"Trailer","key":"abcdefghijk"},{"site":"YouTube","type":"Trailer","key":"ZYX_987-654","official":true}]}`)
		case "/movie/1/videos":
			fmt.Fprint(w, `{"results":[]}`)
		default:
			t.Error(r.URL)
		}
	})
	for path, want := range map[string]string{"tv/3?language=de-DE": `{"key":"ZYX_987-654"}`, "movie/1": `{"key":""}`} {
		if w := read(c, "trailer/"+path); w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	if w := read(c, "trailer/person/1"); w.Code == 200 {
		t.Fatal("accepted person")
	}
}
