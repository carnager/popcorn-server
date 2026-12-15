package server

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/caramel"
)

// CaramelHistory reads completed items at request time so unwatches and
// changes to library access take effect without importing or syncing plays.
func (a *App) CaramelHistory(ctx context.Context, user auth.User) ([]caramel.Play, error) {
	account, err := a.store.TraktAccount(ctx, user.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if account.AccessToken != "" && a.traktConfigured() {
		return nil, nil
	}
	// Episode TMDb IDs identify episodes, whereas Caramel targets use show IDs.
	rows, err := a.store.DB().QueryContext(ctx, `
 SELECT i.library_id, -i.id,
 CASE i.kind WHEN 'movie' THEN 'movie/'||i.tmdb_id
 ELSE 'tv/'||s.tmdb_id||'/'||i.season_number||'/'||i.episode_number END AS target,
 CASE i.kind WHEN 'movie' THEN i.title ELSE i.show_title END,
 unixepoch(p.updated_at)
 FROM playback_progress p JOIN media_items i ON i.id=p.item_id
 LEFT JOIN media_shows s ON i.kind='episode' AND s.library_id=i.library_id AND s.show_title=i.show_title
 WHERE p.user_id=? AND p.completed=1 AND i.kind IN ('movie','episode')
 AND target IS NOT NULL AND unixepoch(p.updated_at) IS NOT NULL ORDER BY p.updated_at DESC,i.id DESC`, user.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plays []caramel.Play
	for rows.Next() {
		var p caramel.Play
		var library string
		var stamp int64
		if err := rows.Scan(&library, &p.ID, &p.Target, &p.Name, &stamp); err != nil {
			return nil, err
		}
		if !user.CanAccessLibrary(library) {
			continue
		}
		// Negative IDs keep these read-only rows distinct from Caramel's own plays.
		p.Local = true
		p.Watched = time.Unix(stamp, 0).UTC()
		plays = append(plays, p)
	}
	return plays, rows.Err()
}
