package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
)

// A save can include the summary the user just saw. Rendering Saved then
// needs one local read even when the upstream catalogue is offline.
type summary struct {
	Name   string `json:"name"`
	Poster string `json:"poster"`
	Year   string `json:"year"`
}

func editWishlist(w http.ResponseWriter, r *http.Request, db *sql.DB, user, key string, live bool) {
	save := r.Method == "PUT"
	summarySent := live && save && r.ContentLength != 0
	var item summary
	if summarySent {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&item); err != nil || item.Name == "" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid summary"}`))
			return
		}
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w)
		return
	}
	defer tx.Rollback()
	// SQLite does not count changes made by INSTEAD OF triggers on views.
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM wishlist WHERE user=? AND title=?)", user, key).Scan(&exists); err != nil {
		fail(w)
		return
	}
	query := "INSERT OR IGNORE INTO wishlist(user,title) VALUES (?,?)"
	if !save {
		query = "DELETE FROM wishlist WHERE user=? AND title=?"
	}
	_, err = tx.Exec(query, user, key)
	if err != nil {
		fail(w)
		return
	}
	if exists != save && live {
		if _, err = tx.Exec(`INSERT OR REPLACE INTO trakt_queue(user,target,wanted) SELECT user,?,? FROM trakt_links WHERE user=?`, key, save, user); err != nil {
			fail(w)
			return
		}
	}
	if summarySent {
		if _, err = tx.Exec("INSERT OR REPLACE INTO summaries VALUES (?,?,?,?,?,unixepoch())", user, key, item.Name, item.Poster, item.Year); err != nil {
			fail(w)
			return
		}
	}
	if tx.Commit() != nil {
		fail(w)
		return
	}
	w.WriteHeader(204)
}
func savedSummaries(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := db.ExecContext(r.Context(), "DELETE FROM summaries WHERE created <= unixepoch()-2592000"); err != nil {
			fail(w)
			return
		}
		rows, err := db.QueryContext(r.Context(), "SELECT title,name,poster,year FROM summaries JOIN wishlist USING(user,title) WHERE user=?", dbUser(r))
		if err != nil {
			fail(w)
			return
		}
		defer rows.Close()
		items := map[string]summary{}
		for rows.Next() {
			var key string
			var item summary
			if rows.Scan(&key, &item.Name, &item.Poster, &item.Year) != nil {
				fail(w)
				return
			}
			items[key] = item
		}
		if rows.Err() != nil {
			fail(w)
			return
		}
		json.NewEncoder(w).Encode(items)
	}
}
