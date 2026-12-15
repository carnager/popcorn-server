package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"popcorn/internal/auth"
)

type recentTitle struct {
	Kind   string `json:"kind"`
	TMDbID int    `json:"tmdbId"`
	Added  int64  `json:"added"`
}

const recentLifetime = 7 * 24 * time.Hour

func recentLanguage(lang string) string {
	return firstNonEmpty(auth.NormalizeMetadataLanguage(lang), "en-US")
}

func (a *App) acquisitionRecent(w http.ResponseWriter, r *http.Request) {
	if !a.requireAcquisitionAuth(w, r) {
		return
	}
	var feed []recentTitle
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&feed) != nil || len(feed) > 100 {
		http.Error(w, "invalid recent titles", 400)
		return
	}
	now := time.Now()
	for _, t := range feed {
		if t.Kind != "movie" && t.Kind != "tv" || t.TMDbID <= 0 || t.Added <= 0 || t.Added > now.Add(time.Hour).Unix() {
			http.Error(w, "invalid recent title", 400)
			return
		}
	}
	ctx := r.Context()
	db := a.store.DB()
	rows, err := db.QueryContext(ctx, "SELECT DISTINCT metadata_language FROM users")
	if err != nil {
		http.Error(w, "cannot load languages", 500)
		return
	}
	langs := map[string]bool{}
	for rows.Next() {
		var lang string
		if err = rows.Scan(&lang); err != nil {
			break
		}
		langs[recentLanguage(lang)] = true
	}
	rows.Close()
	if err != nil || rows.Err() != nil {
		http.Error(w, "cannot load languages", 500)
		return
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "cannot store recent releases", 500)
		return
	}
	defer tx.Rollback()
	cutoff := now.Add(-recentLifetime).Unix()
	_, err = tx.ExecContext(ctx, "DELETE FROM recent_releases WHERE added<?", cutoff)
	for lang := range langs {
		for _, t := range feed {
			if t.Added < cutoff || err != nil {
				continue
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO recent_releases(kind,tmdb_id,language,added) VALUES(?,?,?,?)
    ON CONFLICT(kind,tmdb_id,language) DO UPDATE SET added=excluded.added,checked_at=0,available=0 WHERE excluded.added>recent_releases.added`, t.Kind, t.TMDbID, lang, t.Added)
		}
		if err != nil {
			break
		}
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "cannot store recent releases", 500)
		return
	}
	select {
	case a.recentWake <- struct{}{}:
	default:
	}
	w.WriteHeader(http.StatusNoContent)
}

// Metadata is hydrated off the request path. Repeated feeds preserve cached
// cards and retry transient failures without blocking Cinnamon or the bridge.
func (a *App) recentWorker() {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-a.recentWake:
		}
		if !a.tmdbConfigured() {
			continue
		}
		a.hydrateRecent(a.ctx)
	}
}

func (a *App) hydrateRecent(ctx context.Context) {
	type key struct {
		kind, lang string
		id         int
	}
	rows, err := a.store.DB().QueryContext(ctx, `SELECT kind,language,tmdb_id FROM recent_releases WHERE metadata='' AND added>=? ORDER BY added DESC`, time.Now().Add(-recentLifetime).Unix())
	if err != nil {
		return
	}
	var pending []key
	for rows.Next() {
		var k key
		if rows.Scan(&k.kind, &k.lang, &k.id) == nil {
			pending = append(pending, k)
		}
	}
	rows.Close()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	failures := 0
	for _, k := range pending {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		var data struct {
			Adult                 bool
			Title, Name, Overview string
			OriginalTitle         string  `json:"original_title"`
			OriginalName          string  `json:"original_name"`
			Poster                string  `json:"poster_path"`
			Release               string  `json:"release_date"`
			FirstAir              string  `json:"first_air_date"`
			Rating                float64 `json:"vote_average"`
		}
		err := a.tmdbGet(ctx, fmt.Sprintf("/3/%s/%d", k.kind, k.id), url.Values{"language": {k.lang}}, &data)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			failures++
			if failures >= 3 {
				a.log.Warn("recent release metadata unavailable, retrying on next feed")
				return
			}
			continue
		}
		failures = 0
		hit := RequestSearchHit{Kind: k.kind, TMDbID: k.id, Title: firstNonEmpty(data.Title, data.Name), OriginalTitle: firstNonEmpty(data.OriginalTitle, data.OriginalName), ReleaseDate: firstNonEmpty(data.Release, data.FirstAir), Overview: data.Overview, Rating: data.Rating}
		if len(hit.ReleaseDate) >= 4 {
			hit.Year, _ = strconv.Atoi(hit.ReleaseDate[:4])
		}
		if data.Poster != "" {
			hit.PosterURL = tmdbPosterBase + data.Poster
		}
		metadata := "null"
		if err == nil && !data.Adult && hit.Title != "" {
			encoded, _ := json.Marshal(hit)
			metadata = string(encoded)
		}
		if _, err = a.store.DB().ExecContext(ctx, "UPDATE recent_releases SET metadata=? WHERE kind=? AND tmdb_id=? AND language=?", metadata, k.kind, k.id, k.lang); err != nil {
			return
		}
	}
}

func (a *App) recentTitles(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	hits := []RequestSearchHit{}
	cfg, _ := a.loadAcquisitionSettings(ctx)
	if !cfg.Providers.bridge() {
		writeJSON(w, 200, hits)
		return
	}
	// Tracker uploads are shared across languages. A miss for one localized
	// search must not hide an upload found under another title.
	rows, err := a.store.DB().QueryContext(ctx, `
		SELECT r.metadata FROM recent_releases r
		WHERE r.language=? AND r.added>=? AND r.metadata NOT IN ('','null')
		  AND EXISTS (
		    SELECT 1 FROM recent_releases variant
		    WHERE variant.kind=r.kind AND variant.tmdb_id=r.tmdb_id AND variant.added=r.added
		      AND (variant.checked_at=0 OR variant.available=1)
		  )
		ORDER BY r.added DESC,r.kind,r.tmdb_id`, recentLanguage(user.MetadataLanguage), time.Now().Add(-recentLifetime).Unix())
	if err != nil {
		http.Error(w, "cannot read recent releases", 500)
		return
	}
	var cards []RequestSearchHit
	for rows.Next() {
		var raw string
		var h RequestSearchHit
		if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &h) == nil {
			cards = append(cards, h)
		}
	}
	rows.Close()
	if len(cards) > 0 {
		scope := a.fastOwnershipScope(ctx).scope
		reqs := a.currentRequestIndex(ctx)
		for _, h := range cards {
			if h.Kind == "movie" {
				if _, owned := scope.ownsMovieByID(h.TMDbID, ""); owned {
					continue
				}
				probe := traktLiveEntry{Kind: "movie", Title: h.Title, Year: h.Year, TMDbID: h.TMDbID}
				matchTraktMovie(&probe, scope.index)
				if probe.InLibrary {
					continue
				}
			} else if scope.ownsShowForTMDb(h.TMDbID, h.Title, h.OriginalTitle) {
				continue
			}
			if req, ok := reqs[fmt.Sprintf("%s:%d", h.Kind, h.TMDbID)]; ok {
				h.RequestStatus = req.Status
				h.RequestID = req.ID
			}
			hits = append(hits, h)
		}
	}
	writeJSON(w, 200, hits)
}
