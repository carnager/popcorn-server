package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"popcorn/internal/caramel/tmdb"
	"slices"
	"strconv"
	"strings"
)

func movieMix(db *sql.DB, client *tmdb.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		args := r.URL.Query()
		language := args.Get("language")
		if language == "" {
			language = "en-US"
		}
		parts := strings.Split(args.Get("ids"), ",")
		if len(parts) > 4 || (language != "en-US" && language != "de-DE") {
			problem(w, 400, "Invalid movie mix.")
			return
		}
		ids := []int{}
		for _, part := range parts {
			id, err := strconv.Atoi(part)
			if err != nil || !tmdb.ValidTitle("movie/"+part) || slices.Contains(ids, id) {
				problem(w, 400, "Choose one to four distinct movies.")
				return
			}
			ids = append(ids, id)
		}
		seeds, status := client.MovieSeeds(r.Context(), ids, language)
		if status != 200 {
			if status != 429 && status != 404 {
				status = 502
			}
			problem(w, status, "Could not load the selected movies.")
			return
		}
		excluded, genres, err := mixPreferences(db, r)
		if err != nil {
			fail(w)
			return
		}
		results := rankMix(seeds, excluded, genres, language)
		json.NewEncoder(w).Encode(map[string]any{"results": results})
	}
}

func mixPreferences(db *sql.DB, r *http.Request) (map[int]bool, map[int]int, error) {
	excluded := map[int]bool{}
	genres := map[int]int{}
	query := `SELECT target FROM plays WHERE user=?1 AND target LIKE 'movie/%'
 UNION SELECT target FROM ratings WHERE user=?1 AND target LIKE 'movie/%'
 UNION SELECT title FROM hidden_titles WHERE user=?1 AND title LIKE 'movie/%'`
	if session, ok := r.Context().Value(sessionKey{}).(Session); ok {
		query += ` UNION SELECT target FROM discovery_progress WHERE user=?1 AND target LIKE 'movie/%'`
		if session.TraktConfigured {
			query += ` AND NOT EXISTS(SELECT 1 FROM trakt_accounts WHERE user_id=?1 AND access_token!='')`
		}
	}
	rows, err := db.QueryContext(r.Context(), `SELECT 0,CAST(substr(target,7) AS INTEGER) FROM (`+query+`)
 UNION ALL SELECT affinity,genre FROM genre_preferences WHERE user=?1`, dbUser(r))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var affinity, id int
		if err := rows.Scan(&affinity, &id); err != nil {
			return nil, nil, err
		}
		if affinity == 0 {
			excluded[id] = true
		} else {
			genres[id] = affinity
		}
	}
	return excluded, genres, rows.Err()
}

type mixPick struct {
	tmdb.Movie
	Reason  string `json:"reason"`
	sources []string
	score   int
}

func rankMix(seeds []tmdb.MovieSeed, excluded map[int]bool, affinity map[int]int, language string) []mixPick {
	pool := map[int]*mixPick{}
	genreCounts := map[int]int{}
	names := map[int]string{}
	for _, seed := range seeds {
		excluded[seed.ID] = true
		for _, genre := range seed.Genres {
			genreCounts[genre.ID]++
			names[genre.ID] = genre.Name
		}
	}
	for _, seed := range seeds {
		seen := map[int]bool{}
		for list, results := range [][]tmdb.Movie{seed.Recommendations.Results, seed.Similar.Results} {
			for rank, m := range results {
				if m.ID <= 0 || m.Adult || m.Title == "" || excluded[m.ID] || seen[m.ID] {
					continue
				}
				seen[m.ID] = true
				p := pool[m.ID]
				if p == nil {
					p = &mixPick{Movie: m}
					pool[m.ID] = p
				}
				p.sources = append(p.sources, seed.Title)
				p.score += max(1, 20-rank) / (list + 1)
			}
		}
	}
	picks := []mixPick{}
	for _, p := range pool {
		best := 0
		hidden := false
		for _, id := range p.Genres {
			if affinity[id] < 0 {
				hidden = true
				break
			}
			p.score += genreCounts[id]*3 + affinity[id]*5
			if genreCounts[id] > genreCounts[best] {
				best = id
			}
		}
		if hidden {
			continue
		}
		prefix := "Like "
		if language == "de-DE" {
			prefix = "Ähnlich wie "
		}
		p.Reason = prefix + strings.Join(p.sources, " + ")
		if names[best] != "" {
			p.Reason += " · " + names[best]
		}
		picks = append(picks, *p)
	}
	// Agreement between different inputs always beats a high single-list rank.
	slices.SortFunc(picks, func(a, b mixPick) int {
		if len(a.sources) != len(b.sources) {
			return len(b.sources) - len(a.sources)
		}
		if a.score != b.score {
			return b.score - a.score
		}
		return a.ID - b.ID
	})
	return picks[:min(30, len(picks))]
}
