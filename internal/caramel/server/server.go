package server

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"io/fs"
	_ "modernc.org/sqlite"
	"net/http"
	"popcorn/internal/caramel/tmdb"
	"strings"
)

//go:embed catalog.json
var catalog []byte

// Production tables belong to Popcorn users. Only the standalone browser
// fixtures and legacy migration tests use string profile keys.
const ownerColumn = "user INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE"
const standaloneWishlist = `
 CREATE TABLE IF NOT EXISTS wishlist(user TEXT,title TEXT,PRIMARY KEY(user,title));
 CREATE TRIGGER IF NOT EXISTS clear_summary AFTER DELETE ON wishlist BEGIN
 DELETE FROM summaries WHERE user=OLD.user AND title=OLD.title;
 END;`
const DiscoverySchema = sharedWishlist + dataSchema + progressView
const dataSchema = `
 CREATE TABLE IF NOT EXISTS summaries(
 ` + ownerColumn + `, title TEXT, name TEXT, poster TEXT, year TEXT, created INTEGER,
 PRIMARY KEY(user,title));

 ` + activitySchema + eventView + traktSchema + tasteSchema + `
 CREATE TABLE IF NOT EXISTS preferences(` + ownerColumn + ` PRIMARY KEY, ui TEXT, language TEXT, region TEXT, zone TEXT);
`

// Open creates the old standalone schema for test fixtures.
func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA foreign_keys=ON;
 BEGIN;
 ` + accountSchema + popcornSchema + standaloneWishlist + strings.ReplaceAll(dataSchema, ownerColumn, "user TEXT") + `
 DELETE FROM summaries WHERE created <= unixepoch()-2592000;
 DELETE FROM play_info WHERE created<=unixepoch()-2592000;
 PRAGMA user_version=7;
 COMMIT;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func Handler(db *sql.DB, files fs.FS) http.Handler {
	return NewHandler(db, files, "")
}
func NewHandler(db *sql.DB, files fs.FS, token string) http.Handler {
	return WithTrakt(db, files, token, nil)
}
func WithTrakt(db *sql.DB, files fs.FS, token string, trakt *Trakt) http.Handler {
	return WithProviders(db, files, token, trakt, nil)
}
func WithProviders(db *sql.DB, files fs.FS, token string, trakt *Trakt, popcorn *Popcorn) http.Handler {
	var data struct{ Titles []struct{ Key string } }
	if err := json.Unmarshal(catalog, &data); err != nil {
		panic(err)
	}
	valid := map[string]bool{}
	for _, item := range data.Titles {
		valid[item.Key] = true
	}
	mux := http.NewServeMux()
	var handler http.Handler = mux
	if token != "" {
		if popcorn != nil && popcorn.session != nil {
			handler = popcorn.profiles(mux)
		} else {
			accountRoutes(mux, db)
			handler = profiles(db, mux)
		}
		preferenceRoutes(mux, db)
		activityRoutes(mux, db)
		tasteRoutes(mux, db)
		trakt.routes(mux, db)
		popcorn.routes(mux, db)
		client := tmdb.New(token)
		mux.Handle("GET /api/v1/tmdb/", client)
		mux.HandleFunc("GET /api/v1/tmdb/mix", movieMix(db, client))
		mux.HandleFunc("GET /api/v1/tmdb/saved", savedSummaries(db))
	}
	mux.HandleFunc("GET /api/v1/catalog", func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			data := map[string]any{"provider": "tmdb", "profile": current(r)}
			if popcorn != nil && popcorn.session != nil {
				data["popcornSession"] = true
			}
			var prefs preferences
			err := db.QueryRowContext(r.Context(), "SELECT ui,language,region,zone FROM preferences WHERE user=?", dbUser(r)).Scan(&prefs.UI, &prefs.Language, &prefs.Region, &prefs.Zone)
			if err == nil {
				data["preferences"] = prefs
			} else if err == sql.ErrNoRows {
				// Inherit dynamically so later Popcorn language changes reach all
				// clients until the user explicitly saves Caramel settings.
				if s, ok := r.Context().Value(sessionKey{}).(Session); ok {
					switch strings.SplitN(s.MetadataLanguage, "-", 2)[0] {
					case "de":
						data["preferences"] = map[string]string{"language": "de-DE"}
					case "en":
						data["preferences"] = map[string]string{"language": "en-US"}
					}
				}
			} else {
				fail(w)
				return
			}
			json.NewEncoder(w).Encode(data)
			return
		}
		w.Write(catalog)
	})
	mux.HandleFunc("GET /api/v1/wishlist", func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.QueryContext(r.Context(), "SELECT title FROM wishlist WHERE user=? ORDER BY rowid DESC", dbUser(r))
		if err != nil {
			fail(w)
			return
		}
		defer rows.Close()
		keys := []string{}
		for rows.Next() {
			var key string
			if rows.Scan(&key) != nil {
				fail(w)
				return
			}
			keys = append(keys, key)
		}
		if rows.Err() != nil {
			fail(w)
			return
		}
		json.NewEncoder(w).Encode(keys)
	})
	edit := func(w http.ResponseWriter, r *http.Request) {
		user := dbUser(r)
		key := r.PathValue("kind") + "/" + r.PathValue("id")
		if (token == "" && !valid[key]) || (token != "" && !tmdb.ValidTitle(key)) {
			missing(w, r)
			return
		}
		if trakt != nil && trakt.shared != nil {
			// A newly linked Popcorn account may save before opening Trakt settings.
			var exists bool
			if err := db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1 FROM trakt_links WHERE user=?)", user).Scan(&exists); err != nil {
				fail(w)
				return
			}
			if !exists {
				if _, _, _, err := trakt.managed(r.Context(), db, user); err != nil && err != sql.ErrNoRows {
					problem(w, 503, "Check your Trakt connection in Popcorn settings.")
					return
				}
			}
		}
		editWishlist(w, r, db, user, key, token != "")
	}
	mux.HandleFunc("PUT /api/v1/wishlist/{kind}/{id}", edit)
	mux.HandleFunc("DELETE /api/v1/wishlist/{kind}/{id}", edit)
	mux.HandleFunc("/api/", missing)
	static := http.FileServerFS(files)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ".") {
			r.URL.Path = "/"
		}
		static.ServeHTTP(w, r)
	})
	handler = http.NewCrossOriginProtection().Handler(handler)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
		}
		handler.ServeHTTP(w, r)
	})
}
func fail(w http.ResponseWriter) {
	w.WriteHeader(500)
	w.Write([]byte(`{"error":"local storage unavailable"}`))
}
func missing(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(404)
	w.Write([]byte(`{"error":"not found"}`))
}
