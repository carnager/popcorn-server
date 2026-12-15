package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestProxySession(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files := fstest.MapFS{"index.html": {Data: []byte(`<base href="/">`)}}
	app := NewHandler(db, files, "test")
	if _, err := BehindProxy(app, files, "/../"); err == nil {
		t.Fatal("accepted invalid prefix")
	}
	h, err := BehindProxy(app, files, "/caramel")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, proxy bool, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(`{"name":"Alice","password":"one example password"}`))
		if proxy {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: got %d want %d", path, w.Code, status)
		}
		return w
	}
	call("GET", "wishlist", true, nil, 401)
	call("POST", "register", true, nil, 403)
	direct := call("POST", "register", false, nil, 204).Result().Cookies()[0]
	if direct.Path != "/api/" || direct.Secure {
		t.Fatal("direct cookie changed")
	}
	session := call("POST", "login", true, nil, 204).Result().Cookies()[0]
	if session.Path != "/caramel/api/" || !session.Secure || !session.HttpOnly {
		t.Fatal("bad proxy cookie")
	}
	call("GET", "wishlist", true, session, 200)
	expired := call("POST", "logout", true, session, 204).Result().Cookies()[0]
	if expired.Path != session.Path || expired.MaxAge >= 0 {
		t.Fatal("logout failed to clear cookie")
	}
	call("GET", "wishlist", true, session, 401)
}
