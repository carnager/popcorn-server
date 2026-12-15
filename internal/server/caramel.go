package server

import (
	"encoding/json"
	"net/http"
)

// Match one shelf against the user's library without querying TMDB or a tracker.
func (a *App) caramelLibrary(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Kind string
		IDs  []int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil || len(in.IDs) > 500 || (in.Kind != "movie" && in.Kind != "tv") {
		http.Error(w, "invalid shelf", 400)
		return
	}
	ids, _ := json.Marshal(in.IDs)
	query := `SELECT tmdb_id, library_id, id, '' FROM media_items WHERE kind='movie' AND tmdb_id!='' AND tmdb_id IN (SELECT CAST(value AS TEXT) FROM json_each(?)) ORDER BY id`
	if in.Kind == "tv" {
		query = `SELECT tmdb_id, library_id, 0, show_title FROM media_shows WHERE tmdb_id IN (SELECT CAST(value AS TEXT) FROM json_each(?)) ORDER BY library_id,show_title`
	}
	rows, err := a.store.DB().QueryContext(r.Context(), query, string(ids))
	if err != nil {
		http.Error(w, "library unavailable", 500)
		return
	}
	defer rows.Close()
	type match struct {
		Library string `json:"libraryId"`
		Item    int64  `json:"libraryItemId,omitempty"`
		Show    string `json:"libraryTitle,omitempty"`
	}
	found := map[string]match{}
	for rows.Next() {
		var key string
		var m match
		if rows.Scan(&key, &m.Library, &m.Item, &m.Show) != nil {
			http.Error(w, "library unavailable", 500)
			return
		}
		if _, exists := found[key]; !exists && user.CanAccessLibrary(m.Library) {
			found[key] = m
		}
	}
	if rows.Err() != nil {
		http.Error(w, "library unavailable", 500)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, 200, found)
}
