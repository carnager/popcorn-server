package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"popcorn/internal/media"
)

// Let the initial whole-show search take a pack if one is available. Once
// the library has been scanned we know exactly which premiere episodes the
// release covered. Also check recent requests completed before an upgrade.
func (a *App) checkPremieres() {
	if !a.tmdbConfigured() || media.ScanInProgress() || !a.premiereWork.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.premiereWork.Store(false)
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		if err := a.queuePremiereEpisodes(ctx, time.Now().UTC()); err != nil {
			a.log.Warn("checking TV premieres", "error", err)
		}
	}()
}

func (a *App) queuePremiereEpisodes(ctx context.Context, now time.Time) error {
	rows, err := a.store.DB().QueryContext(ctx, `
		SELECT id,tmdb_id,title,release_date FROM media_requests
		WHERE kind='tv' AND status='available' AND approved_by IS NOT NULL
		AND episode IS NULL AND seasons_json='' AND external_id NOT LIKE 'sonarr:%'
		AND release_date BETWEEN ? AND ?`,
		now.AddDate(0, 0, -6).Format(time.DateOnly), now.Format(time.DateOnly))
	if err != nil {
		return err
	}
	var candidates []MediaRequest
	for rows.Next() {
		var r MediaRequest
		if err := rows.Scan(&r.ID, &r.TMDbID, &r.Title, &r.ReleaseDate); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	verified := false
	for _, r := range candidates {
		key := fmt.Sprintf("premiere:%d:%s", r.ID, r.ReleaseDate)
		if _, ok := a.cachedResponse(key); ok {
			continue
		}
		if !verified {
			if !a.supportsTVSelection(ctx) {
				return nil
			}
			verified = true
		}
		var season struct {
			Episodes []struct {
				Season int    `json:"season_number"`
				Number int    `json:"episode_number"`
				Date   string `json:"air_date"`
			} `json:"episodes"`
		}
		if err := a.tmdbGet(ctx, fmt.Sprintf("/3/tv/%d/season/1", r.TMDbID), nil, &season); err != nil {
			continue // Retry on a later wanted poll.
		}
		var premiere []int
		for _, ep := range season.Episodes {
			if ep.Season == 1 && ep.Number > 0 && ep.Date == r.ReleaseDate {
				premiere = append(premiere, ep.Number)
			}
		}
		slices.Sort(premiere)
		premiere = slices.Compact(premiere)
		if len(premiere) < 2 || premiere[0] != 1 {
			// Air dates can still be filled in or corrected on release day.
			a.storeCachedResponse(key, nil, time.Hour)
			continue
		}

		have := a.requestEpisodes(ctx, r.TMDbID, r.Title)
		var arrived int
		var missing []int
		for _, ep := range premiere {
			if !have[[2]int{1, ep}] {
				missing = append(missing, ep)
			} else if arrived == 0 {
				arrived = ep
			}
		}
		if arrived == 0 || media.ScanInProgress() {
			continue
		}
		if len(missing) == 0 {
			a.storeCachedResponse(key, nil, time.Hour)
			continue
		}
		ids, err := a.splitPremiere(ctx, r.ID, arrived, missing)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if req, err := a.getMediaRequest(ctx, id); err == nil && req.Status == reqStatusApproved {
				a.dispatchAcquisitionWebhook("request.approved", req)
			}
		}
	}
	return nil
}

// Scope the original row to the episode already delivered and give each
// missing episode its own approval, retry and progress state. The conditional
// update also prevents later polls from recreating cancelled requests.
func (a *App) splitPremiere(ctx context.Context, id int64, arrived int, missing []int) ([]int64, error) {
	tx, err := a.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE media_requests SET seasons_json='[1]',episode=?
		WHERE id=? AND status='available' AND episode IS NULL AND seasons_json=''`, arrived, id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, err
	}
	episodes, err := json.Marshal(missing)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		INSERT INTO media_requests(user_id,kind,tmdb_id,imdb_id,tvdb_id,title,year,release_date,
			poster_url,overview,seasons_json,episode,status,note,approved_by,approved_at)
		SELECT user_id,kind,tmdb_id,imdb_id,tvdb_id,title,year,release_date,
			poster_url,overview,'[1]',ep.value,'approved',note,approved_by,approved_at
		FROM media_requests r CROSS JOIN json_each(?) ep WHERE r.id=? AND NOT EXISTS (
			SELECT 1 FROM media_requests other WHERE other.kind='tv' AND other.tmdb_id=r.tmdb_id
			AND other.seasons_json='[1]' AND other.episode IN (0,ep.value)
		) RETURNING id`, string(episodes), id)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var newID int64
		if err := rows.Scan(&newID); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, newID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, tx.Commit()
}
