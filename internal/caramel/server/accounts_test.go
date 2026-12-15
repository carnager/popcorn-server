package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAccountIsolation(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewHandler(db, fstest.MapFS{}, "test-only")
	request := func(cookie *http.Cookie, method, path, body string, status int, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s got %d want %d %s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}
	const a = `{"name":"Alice","password":"one example password"}`
	const b = `{"name":"Bruno","password":"another example password"}`
	request(nil, "POST", "register", a, 403, "Sec-Fetch-Site", "cross-site")
	request(nil, "POST", "register", `{"name":"Alice","password":"123"}`, 400)
	request(nil, "PUT", "wishlist/movie/3", "", 204)
	alice := request(nil, "POST", "register", a, 204).Result().Cookies()[0]
	if !alice.HttpOnly || alice.SameSite != http.SameSiteStrictMode || alice.MaxAge <= 0 {
		t.Fatal("missing session attributes")
	}
	request(nil, "POST", "register", a, 409)
	bruno := request(nil, "POST", "register", b, 204).Result().Cookies()[0]
	get := func(c *http.Cookie, path string) string {
		return strings.TrimSpace(request(c, "GET", path, "", 200).Body.String())
	}
	const prefs = `{"ui":"de","language":"en-US","region":"AT","zone":"Europe/Vienna"}`
	request(nil, "PUT", "preferences", prefs, 401)
	request(alice, "PUT", "preferences", prefs, 204, "If-None-Match", "*")
	request(alice, "PUT", "preferences", strings.Replace(prefs, "de", "en", 1), 412, "If-None-Match", "*")
	request(alice, "PUT", "preferences", strings.Replace(prefs, "Europe/Vienna", "Invalid", 1), 400)
	if !strings.Contains(get(alice, "catalog"), prefs) || strings.Contains(get(bruno, "catalog"), "preferences") {
		t.Fatal("preference isolation")
	}
	if get(alice, "wishlist") != "[]" || get(bruno, "wishlist") != "[]" {
		t.Fatal("guest data exposed")
	}
	for i, c := range []*http.Cookie{alice, bruno} {
		request(c, "PUT", "wishlist/movie/1", fmt.Sprintf(`{"name":"Film %d"}`, i), 204)
		request(c, "PUT", "ratings", fmt.Sprintf(`{"target":"movie/1","score":%d}`, i+5), 204)
	}
	request(alice, "PUT", "ratings", `{"target":"movie/1","score":12}`, 400)
	request(alice, "PUT", "ratings", `{"target":"tv/1/1/3","score":8}`, 204)
	const play = `{"target":"movie/1","name":"First","nonce":"aaaaaaaaaaaaaaaa"}`
	for range 2 {
		if id := request(alice, "POST", "history", play, 200).Body.String(); strings.TrimSpace(id) != `{"id":1}` {
			t.Fatal(id)
		}
	}
	request(alice, "POST", "history", strings.Replace(play, "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb", 1), 200)
	request(bruno, "POST", "history", strings.Replace(play, "First", "Second", 1), 200)
	request(bruno, "DELETE", "history/1", "", 204)
	request(bruno, "DELETE", "wishlist/movie/1", "", 204)
	request(bruno, "PUT", "wishlist/movie/2", "", 409, "X-Caramel-Profile", "user-1")
	if get(alice, "wishlist") != `["movie/1"]` || get(bruno, "tmdb/saved") != "{}" || !strings.Contains(get(alice, "tmdb/saved"), "Film 0") {
		t.Fatal("wishlist leak")
	}
	if data := get(alice, "activity"); strings.Count(data, "First") != 2 || strings.Contains(data, "Second") || !strings.Contains(data, `"movie/1":5`) {
		t.Fatal(data)
	}
	if data := get(bruno, "activity"); strings.Contains(data, "First") || strings.Contains(data, "tv/") || !strings.Contains(data, `"movie/1":6`) {
		t.Fatal(data)
	}
	const episode = `{"target":"tv/1/1/1","name":"First episode","saved":true}`
	request(alice, "PUT", "episode-saves", episode, 204)
	if strings.Contains(get(bruno, "activity"), "First episode") || !strings.Contains(get(alice, "activity"), "First episode") {
		t.Fatal("episode save isolation")
	}
	request(alice, "PUT", "episode-saves", strings.Replace(episode, "true", "false", 1), 204)
	const batch = `{"nonce":"batch-identifier-1","episodes":[{"target":"tv/1/1/1","name":"First episode"},{"target":"tv/1/1/2","name":"Second episode"}]}`
	request(alice, "POST", "history/batch", strings.Replace(batch, "tv/1/1/2", "movie/1", 1), 400)
	if strings.Contains(get(alice, "activity"), "First episode") {
		t.Fatal("partial batch")
	}
	request(alice, "POST", "history", `{"target":"tv/1/1/1","name":"Previously watched","nonce":"original-episode-1"}`, 200)
	for range 2 {
		request(alice, "POST", "history/batch", batch, 204)
	}
	request(bruno, "DELETE", "history/batch/batch-identifier-1", "", 204)
	if data := get(alice, "activity"); strings.Count(data, "Second episode") != 1 || !strings.Contains(data, "Previously watched") || strings.Contains(data, "First episode") {
		t.Fatal(data)
	}
	request(alice, "DELETE", "history/batch/batch-identifier-1", "", 204)
	if data := get(alice, "activity"); strings.Contains(data, "Second episode") || !strings.Contains(data, "Previously watched") {
		t.Fatal(data)
	}
	request(nil, "GET", "taste", "", 401)
	request(alice, "PUT", "taste", `{"genre":18,"affinity":1}`, 200)
	request(alice, "PUT", "taste", `{"genre":27,"affinity":-1}`, 200)
	request(alice, "PUT", "taste", `{"title":"movie/1","hide":true,"name":"First"}`, 200)
	request(alice, "PUT", "taste", `{"genre":27,"affinity":2}`, 400)
	request(alice, "PUT", "taste", `{"title":"tv/1/1/1","hide":true,"name":"Episode"}`, 400)
	if data := get(alice, "taste"); !strings.Contains(data, `"18":1`) || !strings.Contains(data, `"27":-1`) || !strings.Contains(data, `"movie/1":"First"`) {
		t.Fatal(data)
	}
	if data := get(bruno, "taste"); data != `{"genres":{},"hidden":{}}` {
		t.Fatal(data)
	}
	request(alice, "PUT", "taste", `{"genre":18,"affinity":0}`, 200)
	request(alice, "PUT", "taste", `{"title":"movie/1","hide":false}`, 200)
	if data := get(alice, "taste"); data != `{"genres":{"27":-1},"hidden":{}}` {
		t.Fatal(data)
	}
	request(alice, "POST", "logout", "", 204)
	request(alice, "POST", "history", play, 401)
	request(nil, "POST", "login", strings.Replace(a, "one", "wrong", 1), 401)
	newSession := request(nil, "POST", "login", a, 204).Result().Cookies()[0]
	if newSession.Value == alice.Value || strings.Count(get(newSession, "activity"), "First") != 2 {
		t.Fatal("failed to restore account")
	}
	if _, err := db.Exec("UPDATE sessions SET expires=0 WHERE token=?", digest(newSession.Value)); err != nil {
		t.Fatal(err)
	}
	request(newSession, "DELETE", "wishlist/movie/3", "", 401)
	if get(nil, "wishlist") != `["movie/3"]` || !strings.Contains(get(bruno, "catalog"), "Bruno") {
		t.Fatal("session isolation failed")
	}
}
