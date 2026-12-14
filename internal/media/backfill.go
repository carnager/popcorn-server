package media

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"log/slog"
	"os"
)

// BackfillSidecars fills only missing projections on pre-upgrade rows.
// NULL means pending, including unreadable files. Never hold a SQLite
// transaction over NAS I/O or overwrite a concurrent scanner update.
func (s *Store) BackfillSidecars(ctx context.Context, library string, log *slog.Logger) error {
	for _, show := range []bool{true, false} {
		query := `SELECT id,nfo_path FROM media_items WHERE library_id=? AND source_ratings IS NULL`
		if show {
			query = `SELECT rowid,nfo_path FROM media_shows WHERE library_id=? AND tmdb_id IS NULL`
		}
		var after int64
		for {
			rows, err := s.db.QueryContext(ctx, query+` AND nfo_path IS NOT NULL AND nfo_path<>'' AND rowid>? ORDER BY rowid LIMIT 128`, library, after)
			if err != nil {
				return err
			}
			type job struct {
				id      int64
				path    string
				meta    nfoMovie
				ratings []byte
			}
			var batch []job
			for rows.Next() {
				var j job
				if err := rows.Scan(&j.id, &j.path); err != nil {
					rows.Close()
					return err
				}
				batch = append(batch, j)
				after = j.id
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			if len(batch) == 0 {
				break
			}
			for i := range batch {
				if err := ctx.Err(); err != nil {
					return err
				}
				j := &batch[i]
				b, err := os.ReadFile(j.path)
				if err == nil {
					err = xml.Unmarshal(b, &j.meta)
				}
				if err != nil {
					log.Warn("sidecar backfill deferred", "path", j.path, "error", err)
					continue
				}
				j.ratings, err = json.Marshal(j.meta.sourceRatings())
				if err != nil {
					return err
				}
			}
			tx, err := s.db.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			for _, j := range batch {
				if j.ratings == nil {
					continue
				}
				if show {
					_, err = tx.ExecContext(ctx, `UPDATE media_shows SET imdb_id=?,tmdb_id=?,tvdb_id=? WHERE rowid=? AND library_id=? AND nfo_path=? AND tmdb_id IS NULL`, j.meta.imdbID(), j.meta.tmdbID(), j.meta.tvdbID(), j.id, library, j.path)
				} else {
					_, err = tx.ExecContext(ctx, `UPDATE media_items SET source_ratings=?,imdb_id=COALESCE(NULLIF(imdb_id,''),?),tmdb_id=COALESCE(NULLIF(tmdb_id,''),?),tvdb_id=COALESCE(NULLIF(tvdb_id,''),?) WHERE id=? AND library_id=? AND nfo_path=? AND source_ratings IS NULL`, string(j.ratings), j.meta.imdbID(), j.meta.tmdbID(), j.meta.tvdbID(), j.id, library, j.path)
				}
				if err != nil {
					tx.Rollback()
					return err
				}
			}
			if err := tx.Commit(); err != nil {
				return err
			}
		}
	}
	return nil
}
