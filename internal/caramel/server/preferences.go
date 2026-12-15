package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type preferences struct {
	UI       string `json:"ui"`
	Language string `json:"language"`
	Region   string `json:"region"`
	Zone     string `json:"zone"`
}

func (s preferences) valid() bool {
	if (s.UI != "en" && s.UI != "de") || (s.Language != "en-US" && s.Language != "de-DE") {
		return false
	}
	switch s.Region {
	case "DE", "AT", "CH", "GB", "US":
	default:
		return false
	}
	if s.Zone == "" || s.Zone == "Local" {
		return false
	}
	_, err := time.LoadLocation(s.Zone)
	return err == nil
}

func preferenceRoutes(mux *http.ServeMux, db *sql.DB) {
	mux.HandleFunc("PUT /api/v1/preferences", func(w http.ResponseWriter, r *http.Request) {
		user := dbUser(r)
		if !strings.HasPrefix(current(r).ID, "user-") {
			problem(w, 401, "Sign in first.")
			return
		}
		var p preferences
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&p) != nil || !p.valid() {
			problem(w, 400, "Invalid preferences.")
			return
		}
		query := "INSERT OR REPLACE INTO preferences VALUES(?,?,?,?,?)"
		if r.Header.Get("If-None-Match") == "*" {
			query = "INSERT OR IGNORE INTO preferences VALUES(?,?,?,?,?)"
		}
		result, err := db.ExecContext(r.Context(), query, user, p.UI, p.Language, p.Region, p.Zone)
		if err != nil {
			fail(w)
			return
		}
		if n, _ := result.RowsAffected(); n == 0 {
			w.WriteHeader(412)
			return
		}
		w.WriteHeader(204)
	})
}
