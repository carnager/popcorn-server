package media

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// BackfillSidecars fills only missing projections on pre-upgrade rows.
// NULL means pending, including unreadable files. Never hold a SQLite
// transaction over NAS I/O or overwrite a concurrent scanner update.
func (s *Store) BackfillSidecars(ctx context.Context, library string, log *slog.Logger) error {
	for _, show := range []bool{true, false} {
		query := `SELECT id,COALESCE(nfo_path,''),kind,path FROM media_items WHERE library_id=? AND ((source_ratings IS NULL AND COALESCE(nfo_path,'')<>'') OR
 (kind='episode' AND NOT EXISTS(SELECT 1 FROM studio_metadata WHERE title_id='e:'||media_items.id)))`
		if show {
			query = `SELECT rowid,nfo_path,'show','' FROM media_shows WHERE library_id=? AND tmdb_id IS NULL AND COALESCE(nfo_path,'')<>''`
		}
		var after int64
		for {
			rows, err := s.db.QueryContext(ctx, query+` AND rowid>? ORDER BY rowid LIMIT 128`, library, after)
			if err != nil {
				return err
			}
			type job struct {
				id                     int64
				path, kind, video, raw string
				meta                   nfoMovie
				ratings                []byte
			}
			var batch []job
			for rows.Next() {
				var j job
				if err := rows.Scan(&j.id, &j.path, &j.kind, &j.video); err != nil {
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
				if j.kind == "episode" && j.path == "" {
					j.ratings = []byte("{}")
					continue
				}
				b, err := os.ReadFile(j.path)
				if err == nil {
					err = xml.Unmarshal(b, &j.meta)
				}
				if err != nil {
					log.Warn("sidecar backfill deferred", "path", j.path, "error", err)
					continue
				}
				if j.kind == "episode" {
					j.raw = string(b)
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
				if err == nil && j.kind == "episode" {
					var needed bool
					err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media_items WHERE id=? AND path=? AND COALESCE(nfo_path,'')=? AND NOT EXISTS(SELECT 1 FROM studio_metadata WHERE title_id='e:'||media_items.id))`, j.id, j.video, j.path).Scan(&needed)
					if err == nil && needed {
						if j.path == "" {
							j.path = strings.TrimSuffix(j.video, filepath.Ext(j.video)) + ".nfo"
						}
						err = RememberEpisodeTx(ctx, tx, j.id, library, j.video, j.path, j.raw)
					}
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
