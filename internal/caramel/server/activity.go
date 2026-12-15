package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

const activitySchema = `
CREATE TABLE IF NOT EXISTS plays(
 id INTEGER PRIMARY KEY AUTOINCREMENT,user TEXT NOT NULL,target TEXT NOT NULL,
 watched TEXT NOT NULL,nonce TEXT NOT NULL,UNIQUE(user,nonce));
CREATE INDEX IF NOT EXISTS plays_user_date ON plays(user,watched);
CREATE INDEX IF NOT EXISTS plays_user_target ON plays(user,target);
CREATE TABLE IF NOT EXISTS episode_saves(user TEXT,target TEXT,name TEXT NOT NULL,PRIMARY KEY(user,target));
CREATE TABLE IF NOT EXISTS ratings(user TEXT,target TEXT,score INTEGER NOT NULL CHECK(score BETWEEN 1 AND 10),PRIMARY KEY(user,target));
CREATE TABLE IF NOT EXISTS play_info(user TEXT,target TEXT,name TEXT,poster TEXT,created INTEGER,PRIMARY KEY(user,target));
DELETE FROM play_info WHERE created<=unixepoch()-2592000;
`

type Play struct {
	Local   bool      `json:"local,omitempty"`
	ID      int64     `json:"id"`
	Target  string    `json:"target"`
	Watched time.Time `json:"watched"`
	Name    string    `json:"name"`
	Poster  string    `json:"poster"`
}

var targetRE = regexp.MustCompile(`^(movie/[1-9][0-9]{0,8}|tv/[1-9][0-9]{0,8}(/[0-9]{1,4}/[1-9][0-9]{0,4})?)$`)
var nonceRE = regexp.MustCompile(`^[a-zA-Z0-9-]{16,64}$`)

func activityRoutes(mux *http.ServeMux, db *sql.DB) {
	readHistory := func(w http.ResponseWriter, r *http.Request) {
		user := current(r).ID
		events := []Play{}
		ratings := map[string]int{}
		session, _ := r.Context().Value(sessionKey{}).(Session)
		var local []Play
		if session.LocalHistory != nil {
			var err error
			local, err = session.LocalHistory(r.Context())
			if err != nil {
				fail(w)
				return
			}
		}
		rows, err := db.QueryContext(r.Context(), `SELECT p.id,p.target,p.watched,coalesce(i.name,''),coalesce(i.poster,'') FROM plays p LEFT JOIN play_info i ON p.user=i.user AND p.target=i.target AND i.created>unixepoch()-2592000 WHERE p.user=? ORDER BY p.watched DESC,p.id DESC`, user)
		if err != nil {
			fail(w)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var item Play
			var stamp string
			if rows.Scan(&item.ID, &item.Target, &stamp, &item.Name, &item.Poster) != nil {
				fail(w)
				return
			}
			item.Watched, err = time.Parse(time.RFC3339, stamp)
			if err != nil {
				fail(w)
				return
			}
			events = append(events, item)
		}
		if rows.Err() != nil {
			fail(w)
			return
		}
		if len(local) > 0 {
			// A manual mark and a local completion can describe the same viewing.
			known := make(map[string]bool, len(events))
			for _, p := range events {
				known[p.Target+"@"+p.Watched.UTC().Format(time.RFC3339)] = true
			}
			for _, p := range local {
				key := p.Target + "@" + p.Watched.UTC().Format(time.RFC3339)
				if !known[key] && targetRE.MatchString(p.Target) {
					events = append(events, p)
					known[key] = true
				}
			}
			sort.SliceStable(events, func(i, j int) bool { return events[i].Watched.After(events[j].Watched) })
		}
		rows, err = db.QueryContext(r.Context(), "SELECT target,score FROM ratings WHERE user=?", user)
		if err != nil {
			fail(w)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var target string
			var score int
			if rows.Scan(&target, &score) != nil {
				fail(w)
				return
			}
			ratings[target] = score
		}
		if rows.Err() != nil {
			fail(w)
			return
		}
		saved := map[string]string{}
		rows, err = db.QueryContext(r.Context(), "SELECT target,name FROM episode_saves WHERE user=? ORDER BY rowid DESC", user)
		if err != nil {
			fail(w)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var target, name string
			if rows.Scan(&target, &name) != nil {
				fail(w)
				return
			}
			saved[target] = name
		}
		if rows.Err() != nil {
			fail(w)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"plays": events, "ratings": ratings, "episodeSaves": saved})
	}
	mux.HandleFunc("GET /api/v1/history", readHistory)
	mux.HandleFunc("GET /api/v1/activity", readHistory) // Older clients.
	mux.HandleFunc("PUT /api/v1/episode-saves", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Target, Name string
			Saved        *bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil || !episodeTarget(body.Target) || body.Name == "" || body.Saved == nil {
			problem(w, 400, "Invalid episode.")
			return
		}
		user := current(r).ID
		var err error
		if *body.Saved {
			_, err = db.ExecContext(r.Context(), "INSERT OR REPLACE INTO episode_saves VALUES(?,?,?)", user, body.Target, body.Name)
		} else {
			_, err = db.ExecContext(r.Context(), "DELETE FROM episode_saves WHERE user=? AND target=?", user, body.Target)
		}
		if err != nil {
			fail(w)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/v1/history/batch", func(w http.ResponseWriter, r *http.Request) {
		var batch struct {
			Nonce, Poster string
			Episodes      []struct{ Target, Name string }
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&batch) != nil || !nonceRE.MatchString(batch.Nonce) || len(batch.Episodes) == 0 || len(batch.Episodes) > 20000 || len(batch.Poster) > 512 {
			problem(w, 400, "Invalid viewing event.")
			return
		}
		user := current(r).ID
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			fail(w)
			return
		}
		defer tx.Rollback()
		now := time.Now().UTC().Format(time.RFC3339)
		for _, e := range batch.Episodes {
			if !episodeTarget(e.Target) || e.Name == "" {
				problem(w, 400, "Invalid viewing event.")
				return
			}
			res, err := tx.Exec(`INSERT INTO plays(user,target,watched,nonce)
 SELECT ?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM plays WHERE user=? AND target=?)
 ON CONFLICT(user,nonce) DO NOTHING`, user, e.Target, now, "batch:"+batch.Nonce+":"+e.Target, user, e.Target)
			if err != nil {
				fail(w)
				return
			}
			if n, _ := res.RowsAffected(); n > 0 {
				if _, err = tx.Exec("INSERT OR REPLACE INTO play_info VALUES(?,?,?,?,unixepoch())", user, e.Target, e.Name, batch.Poster); err != nil {
					fail(w)
					return
				}
			}
		}
		if tx.Commit() != nil {
			fail(w)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("DELETE /api/v1/history/batch/{nonce}", func(w http.ResponseWriter, r *http.Request) {
		nonce := r.PathValue("nonce")
		if !nonceRE.MatchString(nonce) {
			problem(w, 400, "Invalid viewing event.")
			return
		}
		if _, err := db.ExecContext(r.Context(), "DELETE FROM plays WHERE user=? AND nonce GLOB ?", current(r).ID, "batch:"+nonce+":*"); err != nil {
			fail(w)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("POST /api/v1/history", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Target, Name, Poster, Nonce string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil || !targetRE.MatchString(body.Target) || body.Name == "" || !nonceRE.MatchString(body.Nonce) {
			problem(w, 400, "Invalid viewing event.")
			return
		}
		user := current(r).ID
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			fail(w)
			return
		}
		defer tx.Rollback()
		res, err := tx.Exec("INSERT INTO plays(user,target,watched,nonce) VALUES(?,?,?,?) ON CONFLICT(user,nonce) DO NOTHING", user, body.Target, time.Now().UTC().Format(time.RFC3339), body.Nonce)
		if err != nil {
			fail(w)
			return
		}
		if count, _ := res.RowsAffected(); count > 0 {
			if _, err = tx.Exec("INSERT OR REPLACE INTO play_info VALUES(?,?,?,?,unixepoch())", user, body.Target, body.Name, body.Poster); err != nil {
				fail(w)
				return
			}
		}
		var id int64
		if tx.QueryRow("SELECT id FROM plays WHERE user=? AND nonce=? AND target=?", user, body.Nonce, body.Target).Scan(&id) != nil {
			problem(w, 409, "Watch identifier already used.")
			return
		}
		if tx.Commit() != nil {
			fail(w)
			return
		}
		json.NewEncoder(w).Encode(map[string]int64{"id": id})
	})
	mux.HandleFunc("DELETE /api/v1/history/{id}", func(w http.ResponseWriter, r *http.Request) {
		if _, err := db.ExecContext(r.Context(), "DELETE FROM plays WHERE user=? AND id=?", current(r).ID, r.PathValue("id")); err != nil {
			fail(w)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("PUT /api/v1/ratings", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Target string
			Score  *int
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body) != nil || !targetRE.MatchString(body.Target) || body.Score == nil || *body.Score < 0 || *body.Score > 10 {
			problem(w, 400, "Invalid rating.")
			return
		}
		user := current(r).ID
		var err error
		if *body.Score == 0 {
			_, err = db.ExecContext(r.Context(), "DELETE FROM ratings WHERE user=? AND target=?", user, body.Target)
		} else {
			_, err = db.ExecContext(r.Context(), "INSERT OR REPLACE INTO ratings VALUES(?,?,?)", user, body.Target, *body.Score)
		}
		if err != nil {
			fail(w)
			return
		}
		w.WriteHeader(204)
	})
}

func episodeTarget(target string) bool {
	return targetRE.MatchString(target) && strings.Count(target, "/") == 3
}
