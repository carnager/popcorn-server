package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

func TestPopcornRequests(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var checks, sends, queue atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/capabilities" {
			fmt.Fprint(w, `{"server":"popcornd","api":"v1"}`)
			return
		}
		if r.URL.Path == "/api/v1/auth/login" {
			fmt.Fprint(w, `{"token":"private-token","user":{"username":"viewer"}}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("wrong token")
		}
		const episode = `{"kind":"tv","tmdbId":42,"seasons":[2],"episode":3,"status":"pending","username":"private-viewer","note":"private-message"}`
		if r.Method == "GET" && r.URL.RequestURI() == "/api/requests?mine=1" {
			queue.Add(1)
			fmt.Fprint(w, "["+episode+"]")
			return
		}
		var data map[string]any
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&data) != nil {
			t.Error("invalid method/body")
			return
		}
		id := int(data["tmdbId"].(float64))
		switch r.URL.Path {
		case "/api/v1/requests/availability":
			checks.Add(1)
			if data["title"] != nil || data["seasons"] != nil {
				t.Error(data)
			}
			if id == 98 {
				fmt.Fprint(w, `{"state":"busy","retryAfter":1611,"partial":true,"autoApprove":false}`)
				return
			}
			if id == 99 {
				fmt.Fprint(w, `{"state":"busy","retryAfter":60}`)
				return
			}
			if data["kind"] == "tv" && (data["season"] != float64(2) || data["episode"] == nil) {
				t.Error(data)
			}
			fmt.Fprint(w, `{"state":"available","autoApprove":true,"quality":"1080p"}`)
		case "/api/requests":
			sends.Add(1)
			if data["title"] != "Sky" || data["season"] != nil {
				t.Error(data)
			}
			if data["kind"] == "movie" {
				if data["seasons"] != nil || data["episode"] != nil {
					t.Error(data)
				}
				w.WriteHeader(201)
				fmt.Fprint(w, `{"kind":"movie","tmdbId":7,"status":"approved"}`)
				return
			}
			if fmt.Sprint(data["seasons"]) != "[2]" {
				t.Error(data)
			}
			switch data["episode"] {
			case float64(0):
				w.WriteHeader(409)
			case float64(3):
				fmt.Fprint(w, "{")
			case float64(4):
				w.WriteHeader(503)
			default:
				t.Error(data)
			}
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer upstream.Close()
	p, err := NewPopcorn(upstream.URL, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	h := WithProviders(db, fstest.MapFS{}, "fixture", nil, p)
	var cookie *http.Cookie
	call := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "private-") {
			t.Fatalf("%s %d %s", path, w.Code, w.Body.String())
		}
		if path == "register" {
			cookie = w.Result().Cookies()[0]
		}
		return w.Body.String()
	}
	const route = "popcorn/requests"
	call("GET", route, "", 401)
	call("POST", "register", `{"name":"requester","password":"one example password"}`, 204)
	call("GET", route, "", 403)
	call("POST", "popcorn", `{"username":"viewer","password":"test"}`, 200)
	call("POST", route+"/check", `{"kind":"tv","title":"Sky","tmdbId":42,"season":2}`, 400)
	call("POST", route, `{"receipt":"bogus"}`, 409)
	if checks.Load() != 0 || sends.Load() != 0 {
		t.Fatal("implicit check or write")
	}
	check := func(body string) string {
		t.Helper()
		var result availability
		if json.Unmarshal([]byte(call("POST", route+"/check", body, 200)), &result) != nil || result.Receipt == "" || result.AutoApprove == nil || !*result.AutoApprove {
			t.Fatal(result)
		}
		return fmt.Sprintf(`{"receipt":%q}`, result.Receipt)
	}
	movie := check(`{"kind":"movie","title":"Sky","tmdbId":7}`)
	if sends.Load() != 0 {
		t.Fatal("implicit write")
	}
	call("POST", route, movie, 200)
	call("POST", route, movie, 409)
	for _, tc := range []struct {
		n, status int
		want      string
	}{{0, 409, "conflict"}, {3, 200, "pending"}, {4, 503, "unsupported"}} {
		ticket := check(fmt.Sprintf(`{"kind":"tv","title":"Sky","tmdbId":42,"season":2,"episode":%d}`, tc.n))
		if result := call("POST", route, ticket, tc.status); !strings.Contains(result, tc.want) {
			t.Fatal(result)
		}
	}
	if queue.Load() != 1 || sends.Load() != 4 {
		t.Fatal("lost response was not reconciled exactly once")
	}
	call("GET", route, "", 200)
	for _, target := range []string{`{"kind":"movie","title":"Sky","tmdbId":98}`, `{"kind":"tv","title":"Sky","tmdbId":42,"season":2,"episode":3}`} {
		var busy availability
		if json.Unmarshal([]byte(call("POST", route+"/check", target, 200)), &busy) != nil || busy.Receipt == "" || busy.RetryAfter < 1600 || busy.AutoApprove == nil || *busy.AutoApprove || busy.State != "busy" {
			t.Fatal(busy)
		}
		if busy.Partial {
			continue
		}
		if result := call("POST", route, fmt.Sprintf(`{"receipt":%q}`, busy.Receipt), 200); !strings.Contains(result, "pending") {
			t.Fatal(result)
		}
	}
	if sends.Load() != 5 || checks.Load() != 5 {
		t.Fatal("cooldown must allow confirmation but suppress more searches")
	}
	cookie = nil
	call("POST", "register", `{"name":"unverified","password":"one example password"}`, 204)
	call("POST", "popcorn", `{"username":"viewer","password":"test"}`, 200)
	for range 2 {
		if result := call("POST", route+"/check", `{"kind":"movie","title":"Sky","tmdbId":99}`, 200); !strings.Contains(result, "busy") || strings.Contains(result, "receipt") {
			t.Fatal(result)
		}
	}
	if checks.Load() != 6 {
		t.Fatal("ignored cooldown")
	}
}
