package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"time"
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
	query := `SELECT tmdb_id, library_id, id, '', COALESCE(imdb_id,'') FROM media_items WHERE kind='movie' AND tmdb_id!='' AND tmdb_id IN (SELECT CAST(value AS TEXT) FROM json_each(?)) ORDER BY id`
	if in.Kind == "tv" {
		query = `SELECT tmdb_id, library_id, 0, show_title, COALESCE(imdb_id,'') FROM media_shows WHERE tmdb_id IN (SELECT CAST(value AS TEXT) FROM json_each(?)) ORDER BY library_id,show_title`
	}
	rows, err := a.store.DB().QueryContext(r.Context(), query, string(ids))
	if err != nil {
		http.Error(w, "library unavailable", 500)
		return
	}
	defer rows.Close()
	type match struct {
		caramelScore
		imdbID  string
		Library string `json:"libraryId"`
		Item    int64  `json:"libraryItemId,omitempty"`
		Show    string `json:"libraryTitle,omitempty"`
	}
	found := map[string]match{}
	var imdbIDs []string
	for rows.Next() {
		var key string
		var m match
		if rows.Scan(&key, &m.Library, &m.Item, &m.Show, &m.imdbID) != nil {
			http.Error(w, "library unavailable", 500)
			return
		}
		if _, exists := found[key]; !exists && user.CanAccessLibrary(m.Library) {
			found[key] = m
			if m.imdbID != "" {
				imdbIDs = append(imdbIDs, m.imdbID)
			}
		}
	}
	if rows.Err() != nil {
		http.Error(w, "library unavailable", 500)
		return
	}
	// Do not hold up the availability badges while a cold index loads.
	ctx, cancel := context.WithTimeout(r.Context(), 250*time.Millisecond)
	defer cancel()
	scores := a.caramelScores(ctx, imdbIDs)
	for key, m := range found {
		m.caramelScore = scores[m.imdbID]
		found[key] = m
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, 200, found)
}

type caramelScore struct {
	Rating float64 `json:"imdbRating,omitempty"`
	Votes  int     `json:"imdbVotes,omitempty"`
}

// Use the daily export and fall back to previously cached ratings. Never
// request individual titles from a provider when rendering a shelf.
func (a *App) caramelScores(ctx context.Context, ids []string) map[string]caramelScore {
	scores := make(map[string]caramelScore, len(ids))
	cached, _ := a.store.IMDbRatings(ctx, ids)
	for _, id := range ids {
		score := caramelScore{Rating: cached[id].Rating}
		if a.organizer != nil && ctx.Err() == nil {
			if rating, votes := a.organizer.IMDbScore(ctx, id); rating > 0 {
				score = caramelScore{Rating: rating, Votes: votes}
			}
		}
		scores[id] = score
	}
	return scores
}

var caramelIMDbID = regexp.MustCompile("^tt[0-9]{7,10}$")

func (a *App) caramelIMDb(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireUser(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	if !caramelIMDbID.MatchString(id) {
		http.Error(w, "invalid IMDb title", http.StatusBadRequest)
		return
	}
	score := a.caramelScores(r.Context(), []string{id})[id]
	if score.Rating > 0 {
		w.Header().Set("Cache-Control", "private, max-age=3600")
	}
	writeJSON(w, http.StatusOK, score)
}
