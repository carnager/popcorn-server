package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/argon2"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const accountSchema = `
CREATE TABLE IF NOT EXISTS accounts(
 id INTEGER PRIMARY KEY,
 name TEXT NOT NULL UNIQUE COLLATE NOCASE,
 salt BLOB NOT NULL, digest BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(
 token BLOB PRIMARY KEY, account INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 expires INTEGER NOT NULL);
DELETE FROM sessions WHERE expires<=unixepoch();
`

type profile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type profileKey struct{}

func current(r *http.Request) profile {
	if p, ok := r.Context().Value(profileKey{}).(profile); ok {
		return p
	}
	return profile{"demo", "Demo profile"}
}
func problem(w http.ResponseWriter, code int, message string) {
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
func digest(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

const cookieName = "caramel_session"
const lifetime = 30 * 24 * 60 * 60

func setCookie(w http.ResponseWriter, r *http.Request, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: proxyPath(r) + "/api/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || (proxyPath(r) != "" && r.Header.Get("X-Forwarded-Proto") == "https"), MaxAge: age})
}
func profiles(db *sql.DB, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		p := profile{"tmdb-demo", "Guest"}
		if cookie, err := r.Cookie(cookieName); err == nil {
			var id int64
			err = db.QueryRowContext(r.Context(), `SELECT a.id,a.name FROM sessions s JOIN accounts a ON a.id=s.account WHERE token=? AND expires>unixepoch()`, digest(cookie.Value)).Scan(&id, &p.Name)
			switch {
			case err == nil:
				p.ID = "user-" + strconv.FormatInt(id, 10)
			case errors.Is(err, sql.ErrNoRows):
				setCookie(w, r, "", -1)
				if r.Method != "GET" {
					problem(w, 401, "Session expired. Reload to continue.")
					return
				}
			default:
				fail(w)
				return
			}
		}
		if proxyPath(r) != "" {
			if r.URL.Path == "/api/v1/register" {
				problem(w, 403, "Registration disabled.")
				return
			}
			if p.ID == "tmdb-demo" && r.URL.Path != "/api/v1/login" {
				if r.Method == "GET" && r.URL.Path == "/api/v1/catalog" {
					json.NewEncoder(w).Encode(map[string]any{"profile": p, "loginRequired": true})
				} else {
					problem(w, 401, "Sign in required.")
				}
				return
			}
		}
		if expected := r.Header.Get("X-Caramel-Profile"); expected != "" && expected != p.ID {
			problem(w, 409, "Profile changed. Reload to continue.")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), profileKey{}, p)))
	})
}

var accountName = regexp.MustCompile(`^[a-zA-Z0-9._-]{2,32}$`)

func accountRoutes(mux *http.ServeMux, db *sql.DB) {
	hashing := make(chan struct{}, 2)
	auth := func(w http.ResponseWriter, r *http.Request) {
		if current(r).ID != "tmdb-demo" {
			problem(w, 409, "Sign out before switching accounts.")
			return
		}
		var form struct{ Name, Password string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&form) != nil || !accountName.MatchString(form.Name) || strings.EqualFold(form.Name, "guest") || len(form.Password) < 12 || len(form.Password) > 256 {
			problem(w, 400, "Use a name of 2–32 letters, numbers, dots, dashes or underscores and a password of 12–256 bytes. Guest is reserved.")
			return
		}
		select {
		case hashing <- struct{}{}:
			defer func() { <-hashing }()
		default:
			problem(w, 429, "Please try again shortly.")
			return
		}
		var id int64
		var stored []byte
		salt := make([]byte, 16)
		rand.Read(salt)
		signup := r.URL.Path == "/api/v1/register"
		if !signup {
			err := db.QueryRowContext(r.Context(), "SELECT id,salt,digest FROM accounts WHERE name=?", form.Name).Scan(&id, &salt, &stored)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				fail(w)
				return
			}
		}
		hash := argon2.IDKey([]byte(form.Password), salt, 2, 32*1024, 1, 32)
		if !signup && subtle.ConstantTimeCompare(stored, hash) != 1 {
			problem(w, 401, "Incorrect name or password.")
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			fail(w)
			return
		}
		defer tx.Rollback()
		if signup {
			err = tx.QueryRow("INSERT INTO accounts(name,salt,digest) VALUES(?,?,?) ON CONFLICT(name) DO NOTHING RETURNING id", form.Name, salt, hash).Scan(&id)
			if errors.Is(err, sql.ErrNoRows) {
				problem(w, 409, "That account name is taken.")
				return
			}
			if err != nil {
				fail(w)
				return
			}
		}
		token := rand.Text() + rand.Text()
		if _, err = tx.Exec("INSERT INTO sessions VALUES (?,?,unixepoch()+?)", digest(token), id, lifetime); err != nil || tx.Commit() != nil {
			fail(w)
			return
		}
		setCookie(w, r, token, lifetime)
		w.WriteHeader(204)
	}
	mux.HandleFunc("POST /api/v1/register", auth)
	mux.HandleFunc("POST /api/v1/login", auth)
	mux.HandleFunc("POST /api/v1/logout", func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(cookieName); err == nil {
			if _, err = db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=?", digest(cookie.Value)); err != nil {
				fail(w)
				return
			}
		}
		setCookie(w, r, "", -1)
		w.WriteHeader(204)
	})
}
