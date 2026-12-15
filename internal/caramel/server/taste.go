package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"popcorn/internal/caramel/tmdb"
	"strings"
)

const tasteSchema = `
CREATE TABLE IF NOT EXISTS genre_preferences(` + ownerColumn + `, genre INTEGER, affinity INTEGER NOT NULL CHECK(affinity IN (-1,1)), PRIMARY KEY(user,genre));
CREATE TABLE IF NOT EXISTS hidden_titles(` + ownerColumn + `,title TEXT,name TEXT NOT NULL, PRIMARY KEY(user,title));
`

func tasteRoutes(mux *http.ServeMux, db *sql.DB) {
	handle := func(w http.ResponseWriter, r *http.Request) {
		user := dbUser(r)
		if !strings.HasPrefix(current(r).ID, "user-") {
			problem(w, 401, "Sign in first.")
			return
		}
		if r.Method == "PUT" {
			var edit struct {
				Genre, Affinity int
				Title, Name     string
				Hide            bool
			}
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&edit) != nil {
				problem(w, 400, "Invalid preference.")
				return
			}
			var err error
			switch {
			case edit.Title == "" && edit.Genre > 0 && edit.Genre <= 999999 && edit.Affinity >= -1 && edit.Affinity <= 1:
				if edit.Affinity == 0 {
					_, err = db.ExecContext(r.Context(), "DELETE FROM genre_preferences WHERE user=? AND genre=?", user, edit.Genre)
				} else {
					_, err = db.ExecContext(r.Context(), "INSERT OR REPLACE INTO genre_preferences VALUES(?,?,?)", user, edit.Genre, edit.Affinity)
				}
			case edit.Genre == 0 && tmdb.ValidTitle(edit.Title) && (!edit.Hide || strings.TrimSpace(edit.Name) != ""):
				if edit.Hide {
					_, err = db.ExecContext(r.Context(), "INSERT OR REPLACE INTO hidden_titles VALUES(?,?,?)", user, edit.Title, edit.Name)
				} else {
					_, err = db.ExecContext(r.Context(), "DELETE FROM hidden_titles WHERE user=? AND title=?", user, edit.Title)
				}
			default:
				problem(w, 400, "Invalid preference.")
				return
			}
			if err != nil {
				fail(w)
				return
			}
		}
		var genres, hidden []byte
		err := db.QueryRowContext(r.Context(), `SELECT
 (SELECT json_group_object(genre,affinity) FROM genre_preferences WHERE user=?),
 (SELECT json_group_object(title,name) FROM hidden_titles WHERE user=?)`, user, user).Scan(&genres, &hidden)
		if err != nil {
			fail(w)
			return
		}
		json.NewEncoder(w).Encode(map[string]json.RawMessage{"genres": genres, "hidden": hidden})
	}
	mux.HandleFunc("GET /api/v1/taste", handle)
	mux.HandleFunc("PUT /api/v1/taste", handle)
}
