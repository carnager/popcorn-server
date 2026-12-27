package media

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/database"
)

type Store struct {
	db *sql.DB
}

type SearchOptions struct {
	LibraryScope []string // nil allows all libraries, an empty slice allows none.
	Query        string
	LibraryID    string
	Kind         string
	Genre        string
	Decades      string
	// Filter-shelf dimensions. Studio and Country match a substring of the
	// comma-separated columns; MaxDurationMS and ContentRatings are ignored
	// when zero and empty.
	Studio         string
	Country        string
	ContentRatings string
	MaxDurationMS  int64
	// Per-dimension match mode, "any" (default) or "all".
	GenreMatch     string
	StudioMatch    string
	CountryMatch   string
	Sort           string
	SeenStatus     string
	UserID         int64
	NameStartsWith string
	TitleOnly      bool
	SearchFields   string
	MinRating      float64
	Limit          int
	Offset         int
}

type ShowOptions struct {
	LibraryScope []string // nil allows all libraries, an empty slice allows none.
	Query        string
	// ShowTitle selects shows by exact title. Query is a fuzzy search over
	// descriptions and cast too, so it cannot be used to look up one show.
	ShowTitle string
	LibraryID string
	Genre     string
	Decades   string
	// Matched against the episodes that make up the show, the same columns the
	// item search filters on.
	Studio         string
	Country        string
	ContentRatings string
	MaxDurationMS  int64
	GenreMatch     string
	StudioMatch    string
	CountryMatch   string
	Sort           string
	SeenStatus     string
	UserID         int64
	NameStartsWith string
	SearchFields   string
	MinRating      float64
	Limit          int
	Offset         int
}

type AlphabetOptions struct {
	LibraryID string
	Kind      string
	Genre     string
	Decades   string
}

func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked") ||
		strings.Contains(msg, "sqlite_busy")
}

func retrySQLiteBusy(ctx context.Context, fn func() error) error {
	var err error
	delay := 50 * time.Millisecond
	for attempt := range 5 {
		err = fn()
		if err == nil || !isSQLiteBusy(err) || attempt == 4 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
			delay *= 2
		}
	}
	return err
}

func (s *Store) UpsertItem(ctx context.Context, item Item) error {
	return retrySQLiteBusy(ctx, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := upsertItemTx(ctx, tx, item); err != nil {
			return err
		}
		return tx.Commit()
	})
}

func (s *Store) UpsertItems(ctx context.Context, items []Item) error {
	if len(items) == 0 {
		return nil
	}
	return retrySQLiteBusy(ctx, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, item := range items {
			if err := upsertItemTx(ctx, tx, item); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
}

func upsertItemTx(ctx context.Context, tx *sql.Tx, item Item) error {
	if item.ShowMetadata != nil && item.ShowMetadata.NFOPath != "" {
		// Episode NFOs can retain an earlier show title after a Studio rename.
		var title string
		err := tx.QueryRowContext(ctx, `SELECT json_extract(CAST(detail AS TEXT),'$.title.title') FROM studio_metadata WHERE library_id=? AND media_path=? AND revision>0`, item.LibraryID, filepath.Dir(item.ShowMetadata.NFOPath)).Scan(&title)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if title != "" {
			item.ShowTitle = title
			show := *item.ShowMetadata
			show.Title = title
			show.SortTitle = sortKey(title)
			item.ShowMetadata = &show
			if item.SeasonMetadata != nil {
				season := *item.SeasonMetadata
				season.ShowTitle = title
				item.SeasonMetadata = &season
			}
		}
	}
	if item.Kind == "movie" || item.Kind == "episode" {
		// A watcher can see the previous file while an edit is being exported.
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_metadata WHERE library_id=? AND media_path=? AND state!='synced')`, item.LibraryID, item.Path).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return nil
		}
	}
	if err := reconcileItemIdentityTx(ctx, tx, item); err != nil {
		return err
	}
	ratings, err := json.Marshal(item.SourceRatings)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO media_items (source_ratings,
	library_id, path, kind, title, sort_title, original_title, year, duration_ms, container,
	video_codec, audio_codec, imdb_id, tmdb_id, tvdb_id, width, height, bit_rate, size_bytes, mtime_unix,
	nfo_path, nfo_mtime_unix, poster_path, poster_mtime_unix, backdrop_path, backdrop_mtime_unix,
	overview, tagline, official_rating, genres, tags, studios, directors, writers, countries, rating, premiered,
	show_title, season_number, episode_number, episode_title, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(path) DO UPDATE SET
 source_ratings=excluded.source_ratings,
	library_id=excluded.library_id,
	kind=excluded.kind,
	title=excluded.title,
	sort_title=excluded.sort_title,
	original_title=excluded.original_title,
	year=excluded.year,
	duration_ms=excluded.duration_ms,
	container=excluded.container,
	video_codec=excluded.video_codec,
	audio_codec=excluded.audio_codec,
	imdb_id=excluded.imdb_id,
	tmdb_id=excluded.tmdb_id,
	tvdb_id=excluded.tvdb_id,
	width=excluded.width,
	height=excluded.height,
	bit_rate=excluded.bit_rate,
	size_bytes=excluded.size_bytes,
	mtime_unix=excluded.mtime_unix,
	nfo_path=excluded.nfo_path,
	nfo_mtime_unix=excluded.nfo_mtime_unix,
	poster_path=excluded.poster_path,
	poster_mtime_unix=excluded.poster_mtime_unix,
	backdrop_path=excluded.backdrop_path,
	backdrop_mtime_unix=excluded.backdrop_mtime_unix,
	overview=excluded.overview,
	tagline=excluded.tagline,
	official_rating=excluded.official_rating,
	genres=excluded.genres,
	tags=excluded.tags,
	studios=excluded.studios,
	directors=excluded.directors,
	writers=excluded.writers,
	countries=excluded.countries,
	rating=excluded.rating,
	premiered=excluded.premiered,
	show_title=excluded.show_title,
	season_number=excluded.season_number,
	episode_number=excluded.episode_number,
	episode_title=excluded.episode_title,
	updated_at=CURRENT_TIMESTAMP`,
		string(ratings), item.LibraryID, item.Path, item.Kind, item.Title, item.SortTitle, nullString(item.OriginalTitle), nullableInt(item.Year),
		nullableInt64(item.DurationMS), item.Container, item.VideoCodec, item.AudioCodec,
		nullString(item.IMDbID), nullString(item.TMDbID), nullString(item.TVDbID),
		nullableInt(item.Width), nullableInt(item.Height), item.BitRate, item.SizeBytes, item.MTimeUnix,
		nullString(item.NFOPath), item.NFOMTimeUnix, nullString(item.PosterPath), item.PosterMTimeUnix,
		nullString(item.BackdropPath), item.BackdropMTimeUnix,
		nullString(item.Overview), nullString(item.Tagline), nullString(item.OfficialRating), nullString(item.Genres),
		nullString(item.Tags), nullString(item.Studios), nullString(item.Directors), nullString(item.Writers), nullString(item.Countries),
		nullableFloat(item.Rating), nullString(item.Premiered),
		nullString(item.ShowTitle), nullableInt(item.SeasonNumber), nullableInt(item.EpisodeNumber),
		nullString(item.EpisodeTitle)); err != nil {
		return err
	}
	var itemID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM media_items WHERE path = ?`, item.Path).Scan(&itemID); err != nil {
		return err
	}
	if item.Kind == "episode" && item.episodeXML != nil {
		path := item.NFOPath
		if path == "" {
			path = strings.TrimSuffix(item.Path, filepath.Ext(item.Path)) + ".nfo"
		}
		if err := RememberEpisodeTx(ctx, tx, itemID, item.LibraryID, item.Path, path, *item.episodeXML); err != nil {
			return err
		}
	}
	if err := replaceActorsTx(ctx, tx, "item", itemID, item.LibraryID, item.ShowTitle, item.SeasonNumber, item.Actors); err != nil {
		return err
	}
	if item.StreamsKnown {
		if err := replaceMediaStreamsTx(ctx, tx, itemID, item.Streams); err != nil {
			return err
		}
	}
	if item.ShowMetadata != nil {
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_metadata WHERE library_id=? AND media_path=? AND state!='synced')`, item.LibraryID, filepath.Dir(item.ShowMetadata.NFOPath)).Scan(&pending); err != nil {
			return err
		}
		if !pending {
			if err := upsertShowMetadataTx(ctx, tx, *item.ShowMetadata); err != nil {
				return err
			}
		}
	}
	if item.SeasonMetadata != nil {
		if err := upsertSeasonMetadataTx(ctx, tx, *item.SeasonMetadata); err != nil {
			return err
		}
	}
	return nil
}

func reconcileItemIdentityTx(ctx context.Context, tx *sql.Tx, item Item) error {
	if strings.TrimSpace(item.Path) == "" || strings.TrimSpace(item.LibraryID) == "" {
		return nil
	}
	if item.Kind == "episode" && strings.TrimSpace(item.ShowTitle) != "" && item.SeasonNumber > 0 && item.EpisodeNumber > 0 {
		return reconcileEpisodeIdentityTx(ctx, tx, item)
	}
	if item.Kind == "movie" && hasStableMovieID(item) {
		return reconcileMovieIdentityTx(ctx, tx, item)
	}
	return reconcilePathCaseTx(ctx, tx, item)
}

func hasStableMovieID(item Item) bool {
	return strings.TrimSpace(item.IMDbID) != "" || strings.TrimSpace(item.TMDbID) != "" || strings.TrimSpace(item.TVDbID) != ""
}

func reconcileMovieIdentityTx(ctx context.Context, tx *sql.Tx, item Item) error {
	rows, err := tx.QueryContext(ctx, `
SELECT id, path
FROM media_items
WHERE library_id = ?
AND kind = 'movie'
AND (
	(? != '' AND imdb_id = ?)
	OR (? != '' AND tmdb_id = ?)
	OR (? != '' AND tvdb_id = ?)
)
ORDER BY id`, item.LibraryID, strings.TrimSpace(item.IMDbID), strings.TrimSpace(item.IMDbID), strings.TrimSpace(item.TMDbID), strings.TrimSpace(item.TMDbID), strings.TrimSpace(item.TVDbID), strings.TrimSpace(item.TVDbID))
	if err != nil {
		return err
	}
	defer rows.Close()
	candidates, err := scanIdentityCandidates(rows)
	if err != nil {
		return err
	}
	return claimIdentityCandidatesTx(ctx, tx, item, candidates)
}

type identityCandidate struct {
	id   int64
	path string
}

func scanIdentityCandidates(rows *sql.Rows) ([]identityCandidate, error) {
	candidates := []identityCandidate{}
	for rows.Next() {
		var c identityCandidate
		if err := rows.Scan(&c.id, &c.path); err != nil {
			return nil, err
		}
		candidates = append(candidates, c)
	}
	return candidates, rows.Err()
}

// claimIdentityCandidatesTx reconciles item against existing rows that share
// its logical identity (external IDs for movies, show/season/episode for
// episodes). A candidate whose file is gone from disk is the same item renamed
// or moved, so the row is claimed (keeping watch state) and its path updated.
// A candidate whose file still exists is a different physical file that merely
// claims the same identity (e.g. a misfiled release); it must be left alone,
// otherwise the two files would steal one row from each other on every scan.
func claimIdentityCandidatesTx(ctx context.Context, tx *sql.Tx, item Item, candidates []identityCandidate) error {
	var keep identityCandidate
	var claimable []identityCandidate
	for _, c := range candidates {
		switch {
		case c.path == item.Path:
			keep = c
		case fileGone(c.path):
			claimable = append(claimable, c)
		}
		// A candidate whose file still exists belongs to another live file and
		// is deliberately left untouched.
	}
	merge := claimable
	if keep.id == 0 && len(claimable) > 0 {
		keep, merge = claimable[0], claimable[1:]
	}
	if keep.id == 0 {
		return reconcilePathCaseTx(ctx, tx, item)
	}
	for _, c := range merge {
		if err := mergeDuplicateItemTx(ctx, tx, keep.id, c.id); err != nil {
			return err
		}
	}
	if keep.path != item.Path {
		if _, err := tx.ExecContext(ctx, `UPDATE media_items SET path = ? WHERE id = ?`, item.Path, keep.id); err != nil {
			return err
		}
	}
	return nil
}

// fileGone reports whether nothing exists at path anymore, meaning a database
// row pointing there may be claimed by a renamed/moved file. Stat errors other
// than "not exist" (permissions, flaky mounts) count as still present so a
// transient failure never lets one file hijack another's row.
func fileGone(path string) bool {
	if strings.TrimSpace(path) == "" {
		return true
	}
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

func reconcilePathCaseTx(ctx context.Context, tx *sql.Tx, item Item) error {
	var id int64
	var path string
	err := tx.QueryRowContext(ctx, `
SELECT id, path
FROM media_items
WHERE library_id = ? AND lower(path) = lower(?)
ORDER BY id
LIMIT 1`, item.LibraryID, item.Path).Scan(&id, &path)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if path == item.Path {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE media_items SET path = ? WHERE id = ?`, item.Path, id)
	return err
}

func reconcileEpisodeIdentityTx(ctx context.Context, tx *sql.Tx, item Item) error {
	rows, err := tx.QueryContext(ctx, `
SELECT id, path
FROM media_items
WHERE library_id = ?
AND kind = 'episode'
AND show_title = ?
AND COALESCE(season_number, 0) = ?
AND COALESCE(episode_number, 0) = ?
ORDER BY id`, item.LibraryID, item.ShowTitle, item.SeasonNumber, item.EpisodeNumber)
	if err != nil {
		return err
	}
	defer rows.Close()
	candidates, err := scanIdentityCandidates(rows)
	if err != nil {
		return err
	}
	return claimIdentityCandidatesTx(ctx, tx, item, candidates)
}

func mergeDuplicateItemTx(ctx context.Context, tx *sql.Tx, keepID, duplicateID int64) error {
	if keepID == duplicateID {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE playback_progress
SET item_id = ?
WHERE item_id = ?
AND NOT EXISTS (
	SELECT 1 FROM playback_progress keep
	WHERE keep.user_id = playback_progress.user_id AND keep.item_id = ?
)`, keepID, duplicateID, keepID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM playback_progress WHERE item_id = ?`, duplicateID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE user_watchlist
SET item_id = ?
WHERE item_id = ?
AND NOT EXISTS (
	SELECT 1 FROM user_watchlist keep
	WHERE keep.user_id = user_watchlist.user_id AND keep.watch_key = user_watchlist.watch_key
)`, keepID, duplicateID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE recommendation_exclusions
SET item_id = ?, exclusion_key = ?
WHERE item_id = ?
AND NOT EXISTS (
	SELECT 1 FROM recommendation_exclusions keep
	WHERE keep.user_id = recommendation_exclusions.user_id AND keep.exclusion_key = ?
)`, keepID, itemWatchKey(keepID), duplicateID, itemWatchKey(keepID)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recommendation_exclusions WHERE item_id = ?`, duplicateID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM external_ratings_cache WHERE item_id = ? AND EXISTS(SELECT 1 FROM external_ratings_cache WHERE item_id = ?)`, duplicateID, keepID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE external_ratings_cache SET item_id = ? WHERE item_id = ?`, keepID, duplicateID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM media_items WHERE id = ?`, duplicateID)
	return err
}

func replaceMediaStreamsTx(ctx context.Context, tx *sql.Tx, itemID int64, streams []MediaStream) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_streams WHERE item_id = ?`, itemID); err != nil {
		return err
	}
	for _, stream := range streams {
		if strings.TrimSpace(stream.Type) == "" || strings.TrimSpace(stream.Codec) == "" {
			continue
		}
		dispositionJSON := stream.DispositionJSON
		if dispositionJSON == "" {
			b, _ := json.Marshal(map[string]any{"default": stream.Default, "forced": stream.Forced})
			dispositionJSON = string(b)
		}
		rawJSON := stream.RawJSON
		if rawJSON == "" {
			rawJSON = "{}"
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO media_streams(
	item_id, stream_index, type, codec, codec_long_name, profile, level, width, height,
	pix_fmt, color_range, color_space, color_transfer, color_primaries, hdr_format, bit_rate,
	channels, channel_layout, sample_rate, language, title, is_default, is_forced, disposition_json, raw_json, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
			itemID, stream.Index, stream.Type, stream.Codec, nullString(stream.CodecLongName), nullString(stream.Profile), nullableInt(stream.Level),
			nullableInt(stream.Width), nullableInt(stream.Height), nullString(stream.PixelFormat), nullString(stream.ColorRange), nullString(stream.ColorSpace),
			nullString(stream.ColorTransfer), nullString(stream.ColorPrimaries), nullString(stream.HDRFormat), nullableInt64(stream.BitRate),
			nullableInt(stream.Channels), nullString(stream.ChannelLayout), nullableInt(stream.SampleRate), nullString(stream.Language), nullString(stream.Title),
			boolInt(stream.Default), boolInt(stream.Forced), nullString(dispositionJSON), rawJSON); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ReplaceMediaStreams(ctx context.Context, itemID int64, streams []MediaStream) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := replaceMediaStreamsTx(ctx, tx, itemID, streams); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) MediaStreams(ctx context.Context, itemID int64) ([]MediaStream, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT item_id, stream_index, type, COALESCE(codec, ''), COALESCE(codec_long_name, ''), COALESCE(profile, ''),
	COALESCE(level, 0), COALESCE(width, 0), COALESCE(height, 0), COALESCE(pix_fmt, ''), COALESCE(color_range, ''),
	COALESCE(color_space, ''), COALESCE(color_transfer, ''), COALESCE(color_primaries, ''), COALESCE(hdr_format, ''),
	COALESCE(bit_rate, 0), COALESCE(channels, 0), COALESCE(channel_layout, ''), COALESCE(sample_rate, 0),
	COALESCE(language, ''), COALESCE(title, ''), COALESCE(is_default, 0), COALESCE(is_forced, 0),
	COALESCE(disposition_json, ''), COALESCE(raw_json, '')
FROM media_streams
WHERE item_id = ?
ORDER BY stream_index`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaStream{}
	for rows.Next() {
		var stream MediaStream
		var isDefault, isForced int
		if err := rows.Scan(&stream.ItemID, &stream.Index, &stream.Type, &stream.Codec, &stream.CodecLongName, &stream.Profile,
			&stream.Level, &stream.Width, &stream.Height, &stream.PixelFormat, &stream.ColorRange, &stream.ColorSpace,
			&stream.ColorTransfer, &stream.ColorPrimaries, &stream.HDRFormat, &stream.BitRate, &stream.Channels,
			&stream.ChannelLayout, &stream.SampleRate, &stream.Language, &stream.Title, &isDefault, &isForced,
			&stream.DispositionJSON, &stream.RawJSON); err != nil {
			return nil, err
		}
		stream.Default = isDefault != 0
		stream.Forced = isForced != 0
		out = append(out, stream)
	}
	return out, rows.Err()
}

func (s *Store) MediaStreamCount(ctx context.Context, itemID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_streams WHERE item_id = ?`, itemID).Scan(&n)
	return n, err
}

func upsertShowMetadataTx(ctx context.Context, tx *sql.Tx, meta ShowMetadata) error {
	if strings.TrimSpace(meta.LibraryID) == "" || strings.TrimSpace(meta.Title) == "" {
		return nil
	}
	if meta.SortTitle == "" {
		meta.SortTitle = sortKey(meta.Title)
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO media_shows(imdb_id,tmdb_id,tvdb_id,library_id, show_title, sort_title, original_title, year, nfo_path, nfo_mtime_unix, overview, genres, rating, premiered, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(library_id, show_title) DO UPDATE SET
 imdb_id=excluded.imdb_id,tmdb_id=excluded.tmdb_id,tvdb_id=excluded.tvdb_id,
	sort_title=excluded.sort_title,
	original_title=excluded.original_title,
	year=excluded.year,
	nfo_path=excluded.nfo_path,
	nfo_mtime_unix=excluded.nfo_mtime_unix,
	overview=excluded.overview,
	genres=excluded.genres,
	rating=excluded.rating,
	premiered=excluded.premiered,
	updated_at=CURRENT_TIMESTAMP`,
		meta.IMDbID, meta.TMDbID, meta.TVDbID, meta.LibraryID, meta.Title, meta.SortTitle, nullString(meta.OriginalTitle), nullableInt(meta.Year),
		nullString(meta.NFOPath), meta.NFOMTimeUnix, nullString(meta.Overview), nullString(meta.Genres),
		nullableFloat(meta.Rating), nullString(meta.Premiered))
	if err != nil {
		return err
	}
	return replaceActorsTx(ctx, tx, "show", 0, meta.LibraryID, meta.Title, 0, meta.Actors)
}

func upsertSeasonMetadataTx(ctx context.Context, tx *sql.Tx, meta SeasonMetadata) error {
	if strings.TrimSpace(meta.LibraryID) == "" || strings.TrimSpace(meta.ShowTitle) == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO media_seasons(library_id, show_title, season_number, title, nfo_path, nfo_mtime_unix, poster_path, poster_mtime_unix, overview, rating, premiered, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(library_id, show_title, season_number) DO UPDATE SET
	title=excluded.title,
	nfo_path=excluded.nfo_path,
	nfo_mtime_unix=excluded.nfo_mtime_unix,
	poster_path=excluded.poster_path,
	poster_mtime_unix=excluded.poster_mtime_unix,
	overview=excluded.overview,
	rating=excluded.rating,
	premiered=excluded.premiered,
	updated_at=CURRENT_TIMESTAMP`,
		meta.LibraryID, meta.ShowTitle, meta.SeasonNumber, nullString(meta.Title), nullString(meta.NFOPath), meta.NFOMTimeUnix,
		nullString(meta.PosterPath), meta.PosterMTimeUnix, nullString(meta.Overview), nullableFloat(meta.Rating), nullString(meta.Premiered))
	if err != nil {
		return err
	}
	return replaceActorsTx(ctx, tx, "season", 0, meta.LibraryID, meta.ShowTitle, meta.SeasonNumber, meta.Actors)
}

func replaceActorsTx(ctx context.Context, tx *sql.Tx, scope string, itemID int64, libraryID, showTitle string, seasonNumber int, actors []Actor) error {
	switch scope {
	case "item":
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_actors WHERE scope = 'item' AND item_id = ?`, itemID); err != nil {
			return err
		}
	case "show":
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_actors WHERE scope = 'show' AND library_id = ? AND show_title = ?`, libraryID, showTitle); err != nil {
			return err
		}
	case "season":
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_actors WHERE scope = 'season' AND library_id = ? AND show_title = ? AND season_number = ?`, libraryID, showTitle, seasonNumber); err != nil {
			return err
		}
	default:
		return nil
	}
	for i, actor := range actors {
		name := strings.TrimSpace(actor.Name)
		if name == "" {
			continue
		}
		order := actor.Order
		if order == 0 {
			order = i + 1
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO media_actors(scope, item_id, library_id, show_title, season_number, name, role, thumb, sort_order)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			scope, nullableInt64(itemID), nullString(libraryID), nullString(showTitle), nullableInt(seasonNumber), name, nullString(actor.Role), nullString(actor.Thumb), order); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) RemoveMissing(ctx context.Context, libraryID string, seen map[string]struct{}) error {
	rows, err := s.db.QueryContext(ctx, `SELECT path FROM media_items WHERE library_id = ?`, libraryID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var missing []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		if _, ok := seen[path]; !ok {
			missing = append(missing, path)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, path := range missing {
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_items WHERE path = ?`, path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) RemovePaths(ctx context.Context, libraryID string, paths []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_items WHERE library_id = ? AND path = ?`, libraryID, path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) RemovePathPrefix(ctx context.Context, libraryID, prefix string) error {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return nil
	}
	start, end := descendantRange(prefix)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM media_items WHERE library_id=? AND (path=? OR (path>=? AND path<?))`, libraryID, prefix, start, end); err != nil {
		return err
	}
	return nil
}

// PruneOrphanShowRows deletes show- and season-level metadata rows (and their
// actor links) that no longer have any episodes — e.g. a ghost show scanned
// from a release folder that an external renamer has since moved away. It
// returns the number of show and season rows removed.
func (s *Store) PruneOrphanShowRows(ctx context.Context, libraryID string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
DELETE FROM media_actors
WHERE scope = 'show' AND library_id = ? AND NOT EXISTS (
	SELECT 1 FROM media_items mi
	WHERE mi.library_id = media_actors.library_id AND mi.show_title = media_actors.show_title
)`, libraryID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM media_actors
WHERE scope = 'season' AND library_id = ? AND NOT EXISTS (
	SELECT 1 FROM media_items mi
	WHERE mi.library_id = media_actors.library_id AND mi.show_title = media_actors.show_title
	  AND COALESCE(mi.season_number, 0) = media_actors.season_number
)`, libraryID); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `
DELETE FROM media_shows
WHERE library_id = ? AND NOT EXISTS (
	SELECT 1 FROM media_items mi
	WHERE mi.library_id = media_shows.library_id AND mi.show_title = media_shows.show_title
)`, libraryID)
	if err != nil {
		return 0, err
	}
	shows, _ := res.RowsAffected()
	res, err = tx.ExecContext(ctx, `
DELETE FROM media_seasons
WHERE library_id = ? AND NOT EXISTS (
	SELECT 1 FROM media_items mi
	WHERE mi.library_id = media_seasons.library_id AND mi.show_title = media_seasons.show_title
	  AND COALESCE(mi.season_number, 0) = media_seasons.season_number
)`, libraryID)
	if err != nil {
		return 0, err
	}
	seasons, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return shows + seasons, nil
}

func (s *Store) ItemPathExists(ctx context.Context, libraryID, path string) (bool, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, `
SELECT 1
FROM media_items
WHERE library_id = ? AND path = ?
LIMIT 1`, libraryID, path).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) ListItems(ctx context.Context, libraryID, q, genre, sort string, minRating float64, limit, offset int) ([]Item, error) {
	return s.ListItemsForUser(ctx, libraryID, q, genre, "", sort, "", 0, minRating, limit, offset)
}

func (s *Store) ListItemsForUser(ctx context.Context, libraryID, q, genre, decades, sort, seenStatus string, userID int64, minRating float64, limit, offset int) ([]Item, error) {
	return s.BrowseItems(ctx, SearchOptions{
		Query:      q,
		LibraryID:  libraryID,
		Genre:      genre,
		Decades:    decades,
		Sort:       sort,
		SeenStatus: seenStatus,
		UserID:     userID,
		MinRating:  minRating,
		Limit:      limit,
		Offset:     offset,
	})
}

func (s *Store) BrowseItems(ctx context.Context, opts SearchOptions) ([]Item, error) {
	if opts.Limit <= 0 {
		opts.Limit = 250
	}
	opts.Limit = min(2000, opts.Limit)
	opts.Offset = max(0, opts.Offset)
	return s.searchItems(ctx, opts)
}

func (s *Store) SearchItems(ctx context.Context, opts SearchOptions) ([]Item, error) {
	if opts.Limit <= 0 {
		opts.Limit = 100
	}
	if opts.Limit > 500 {
		opts.Limit = 500
	}
	if opts.Offset < 0 {
		opts.Offset = 0
	}
	return s.searchItems(ctx, opts)
}

func (s *Store) AlphabetIndex(ctx context.Context, opts AlphabetOptions) ([]AlphabetEntry, error) {
	var (
		rows *sql.Rows
		err  error
	)
	genres := splitFilterList(opts.Genre)
	switch opts.Kind {
	case "tv":
		// Same key the show grid sorts by (media_shows.sort_title, articles
		// stripped): with the raw title, "The 100" counted under T while the
		// grid lists it first, and every letter's offset was off.
		genreWhere, genreArgs := itemGenreFilterSQL("mi.genres", genres, "")
		decadeHaving := decadeFilterSQL(showYearExpr, opts.Decades)
		if decadeHaving != "" {
			decadeHaving = "HAVING 1 = 1 " + decadeHaving
		}
		args := []any{opts.LibraryID, opts.LibraryID}
		args = append(args, genreArgs...)
		rows, err = s.db.QueryContext(ctx, `
SELECT COALESCE(ms.sort_title, LOWER(COALESCE(mi.show_title, ''))) AS sort_title
FROM media_items mi
LEFT JOIN media_shows ms ON ms.library_id = mi.library_id AND ms.show_title = mi.show_title
WHERE mi.kind = 'episode'
AND (? = '' OR mi.library_id = ?)
`+genreWhere+`
AND mi.show_title IS NOT NULL AND mi.show_title != ''
GROUP BY mi.library_id, mi.show_title
`+decadeHaving+`
ORDER BY sort_title`, args...)
	default:
		genreWhere, genreArgs := itemGenreFilterSQL("genres", genres, "")
		decadeWhere := decadeFilterSQL(itemYearExpr, opts.Decades)
		args := []any{opts.LibraryID, opts.LibraryID}
		args = append(args, genreArgs...)
		rows, err = s.db.QueryContext(ctx, `
SELECT LOWER(COALESCE(NULLIF(sort_title, ''), title, '')) AS sort_title
FROM media_items
WHERE kind = 'movie'
AND (? = '' OR library_id = ?)
`+genreWhere+`
`+decadeWhere+`
ORDER BY sort_title`, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlphabetEntry{}
	byLetter := map[string]int{}
	offset := 0
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, err
		}
		letter := alphabetLetter(title)
		if idx, ok := byLetter[letter]; ok {
			out[idx].Count++
		} else {
			byLetter[letter] = len(out)
			out = append(out, AlphabetEntry{Letter: letter, Offset: offset, Count: 1})
		}
		offset++
	}
	return out, rows.Err()
}

// ListDecades returns the decades (1990, 2000, ...) that have at least one
// movie (default) or show (kind "tv") in the library, ascending. Items
// without a year are skipped.
func (s *Store) ListDecades(ctx context.Context, libraryID, kind string) ([]int, error) {
	var (
		rows *sql.Rows
		err  error
	)
	switch kind {
	case "tv":
		rows, err = s.db.QueryContext(ctx, `
SELECT (`+showYearExpr+` / 10) * 10 AS decade
FROM media_items mi
LEFT JOIN media_shows ms ON ms.library_id = mi.library_id AND ms.show_title = mi.show_title
WHERE mi.kind = 'episode'
AND (? = '' OR mi.library_id = ?)
AND mi.show_title IS NOT NULL AND mi.show_title != ''
GROUP BY mi.library_id, mi.show_title`, libraryID, libraryID)
	default:
		rows, err = s.db.QueryContext(ctx, `
SELECT DISTINCT (`+itemYearExpr+` / 10) * 10 AS decade
FROM media_items
WHERE kind = 'movie'
AND (? = '' OR library_id = ?)`, libraryID, libraryID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[int]bool{}
	out := []int{}
	for rows.Next() {
		var decade int
		if err := rows.Scan(&decade); err != nil {
			return nil, err
		}
		if decade > 0 && !seen[decade] {
			seen[decade] = true
			out = append(out, decade)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Ints(out)
	return out, nil
}

func alphabetLetter(title string) string {
	title = strings.TrimSpace(title)
	runes := []rune(title)
	if len(runes) == 0 {
		return "#"
	}
	r := runes[0]
	switch {
	case r >= 'a' && r <= 'z':
		return strings.ToUpper(string(r))
	case r >= 'A' && r <= 'Z':
		return string(r)
	default:
		return "#"
	}
}

func (s *Store) searchItems(ctx context.Context, opts SearchOptions) ([]Item, error) {
	q := opts.Query
	libraryID := opts.LibraryID
	kind := opts.Kind
	genre := opts.Genre
	genres := splitFilterList(genre)
	genreWhere, genreArgs := itemGenreFilterSQL("genres", genres, opts.GenreMatch)
	decadeWhere := decadeFilterSQL(itemYearExpr, opts.Decades)
	nameStartsWith := strings.TrimSpace(opts.NameStartsWith)
	studioWhere, studioArgs := likeAnyFilterSQL("studios", opts.Studio, opts.StudioMatch)
	countryWhere, countryArgs := likeAnyFilterSQL("countries", opts.Country, opts.CountryMatch)
	contentRatingWhere, contentRatingArgs := contentRatingFilterSQL(opts.ContentRatings)
	seenStatus := normalizedSeenStatus(opts.SeenStatus)
	userID := opts.UserID
	sortMode := normalizedSort(opts.Sort)
	orderBy := itemOrderBy(sortMode)
	if sortMode == "" {
		orderBy = `ORDER BY
	CASE
		WHEN ? = '' THEN 0
		WHEN title LIKE ? || '%' THEN 0
		WHEN original_title LIKE ? || '%' THEN 1
		WHEN show_title LIKE ? || '%' THEN 2
		WHEN episode_title LIKE ? || '%' THEN 3
		ELSE 3
	END,
	sort_title, season_number, episode_number`
	}
	// nq is a relaxed, normalized form of the query (lowercased, punctuation and
	// diacritics stripped) compared against searchnorm()-normalized columns so
	// "Lets Dance" matches "Let's Dance". The empty-query guard still tests the
	// raw query so a query that is only punctuation isn't treated as empty.
	nq := database.SearchNormalize(q)
	fields := normalizedSearchFields(opts.SearchFields)
	if opts.TitleOnly {
		fields = map[string]bool{"title": true, "original": true}
	}
	textParts := []string{"? = ''"}
	textArgs := []any{q}
	if fields["title"] {
		textParts = append(textParts,
			"searchnorm(title) LIKE '%' || ? || '%'",
			"searchnorm(sort_title) LIKE '%' || ? || '%'",
			"searchnorm(show_title) LIKE '%' || ? || '%'",
			"searchnorm(episode_title) LIKE '%' || ? || '%'",
		)
		textArgs = append(textArgs, nq, nq, nq, nq)
	}
	if fields["original"] {
		textParts = append(textParts, "searchnorm(original_title) LIKE '%' || ? || '%'")
		textArgs = append(textArgs, nq)
	}
	if fields["description"] {
		textParts = append(textParts,
			"searchnorm(overview) LIKE '%' || ? || '%'",
			"searchnorm(tagline) LIKE '%' || ? || '%'",
		)
		textArgs = append(textArgs, nq, nq)
	}
	if fields["people"] {
		textParts = append(textParts, `EXISTS (
		SELECT 1 FROM media_actors ma
		WHERE ma.scope = 'item'
		AND ma.item_id = media_items.id
		AND searchnorm(ma.name) LIKE '%' || ? || '%'
	)`)
		textArgs = append(textArgs, nq)
	}
	textWhere := "AND (\n\t" + strings.Join(textParts, "\n\tOR ") + "\n)"
	if opts.LibraryScope != nil {
		scope, err := json.Marshal(opts.LibraryScope)
		if err != nil {
			return nil, err
		}
		textWhere += " AND library_id IN (SELECT value FROM json_each(?))"
		textArgs = append(textArgs, string(scope))
	}
	query := itemSelect + `
FROM media_items
WHERE (? = '' OR library_id = ?)
AND (? = '' OR kind = ?)
` + genreWhere + `
` + decadeWhere + `
AND (? <= 0 OR COALESCE(rating, 0) >= ?)
` + studioWhere + `
` + countryWhere + `
AND (? <= 0 OR (COALESCE(duration_ms, 0) > 0 AND duration_ms <= ?))
` + contentRatingWhere + `
AND (
	? = ''
	OR (? = 'seen' AND ? > 0 AND EXISTS (
		SELECT 1 FROM playback_progress pp
		WHERE pp.user_id = ? AND pp.item_id = media_items.id AND pp.completed = 1
	))
	OR (? = 'unseen' AND (? <= 0 OR NOT EXISTS (
		SELECT 1 FROM playback_progress pp
		WHERE pp.user_id = ? AND pp.item_id = media_items.id AND pp.completed = 1
	)))
	OR (? = 'started' AND ? > 0 AND EXISTS (
		SELECT 1 FROM playback_progress pp
		WHERE pp.user_id = ? AND pp.item_id = media_items.id
		AND pp.completed = 0
		AND pp.position_ms >= 60000
		AND (pp.duration_ms <= 0 OR pp.duration_ms - pp.position_ms >= 60000)
	))
)
AND (
	? = ''
	OR (? = '#' AND LOWER(COALESCE(NULLIF(sort_title, ''), title, '')) NOT GLOB '[a-z]*')
	OR (? != '#' AND LOWER(COALESCE(NULLIF(sort_title, ''), title, '')) LIKE LOWER(?) || '%')
)
` + textWhere + `
` + orderBy + `, media_items.id
LIMIT ? OFFSET ?`
	args := []any{
		libraryID, libraryID,
		kind, kind,
	}
	args = append(args, genreArgs...)
	args = append(args, opts.MinRating, opts.MinRating)
	args = append(args, studioArgs...)
	args = append(args, countryArgs...)
	args = append(args, opts.MaxDurationMS, opts.MaxDurationMS)
	args = append(args, contentRatingArgs...)
	args = append(args,
		seenStatus, seenStatus, userID, userID, seenStatus, userID, userID, seenStatus, userID, userID,
		nameStartsWith, nameStartsWith, nameStartsWith, nameStartsWith,
	)
	args = append(args, textArgs...)
	if sortMode == "" {
		args = append(args, q, q, q, q, q)
	}
	args = append(args, opts.Limit, opts.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func itemOrderBy(sortMode string) string {
	switch sortMode {
	case "title_desc":
		return `ORDER BY sort_title DESC, season_number DESC, episode_number DESC`
	case "year":
		return `ORDER BY COALESCE(year, 0), sort_title, season_number, episode_number`
	case "year_desc":
		return `ORDER BY COALESCE(year, 0) DESC, sort_title, season_number, episode_number`
	case "recent":
		return `ORDER BY updated_at DESC, sort_title, season_number, episode_number`
	case "recent_asc":
		return `ORDER BY updated_at, sort_title, season_number, episode_number`
	case "mtime":
		return `ORDER BY mtime_unix DESC, sort_title, season_number, episode_number`
	case "mtime_asc":
		return `ORDER BY mtime_unix, sort_title, season_number, episode_number`
	case "rating":
		return `ORDER BY COALESCE(rating, 0) DESC, sort_title, season_number, episode_number`
	case "rating_asc":
		return `ORDER BY COALESCE(rating, 0), sort_title, season_number, episode_number`
	case "random":
		return `ORDER BY RANDOM()`
	default:
		return `ORDER BY sort_title, season_number, episode_number`
	}
}

func normalizedSort(sortMode string) string {
	switch strings.ToLower(strings.TrimSpace(sortMode)) {
	case "title_desc", "year", "year_desc", "recent", "recent_asc", "mtime", "mtime_asc", "rating", "rating_asc", "random":
		return strings.ToLower(strings.TrimSpace(sortMode))
	default:
		return ""
	}
}

func normalizedSeenStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "seen", "unseen", "started":
		return strings.ToLower(strings.TrimSpace(status))
	default:
		return ""
	}
}

func normalizedSearchFields(value string) map[string]bool {
	fields := map[string]bool{}
	if strings.TrimSpace(value) == "" {
		return map[string]bool{"title": true, "original": true, "people": true, "description": true}
	}
	for _, field := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return r == ',' || r == '|' }) {
		switch strings.TrimSpace(field) {
		case "title", "original", "people", "description":
			fields[strings.TrimSpace(field)] = true
		}
	}
	if len(fields) == 0 {
		fields["title"] = true
	}
	return fields
}

func splitFilterList(value string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '|' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key := strings.ToLower(part)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, part)
	}
	return out
}

// Year expressions for decade filtering. NFOs frequently carry only a
// premiered date and no <year>, so both fall back to the date's year part.
const itemYearExpr = "COALESCE(NULLIF(year, 0), CAST(NULLIF(SUBSTR(COALESCE(premiered, ''), 1, 4), '') AS INTEGER), 0)"
const showYearExpr = "COALESCE(ms.year, CAST(NULLIF(SUBSTR(COALESCE(ms.premiered, ''), 1, 4), '') AS INTEGER), MIN(NULLIF(mi.year, 0)), CAST(NULLIF(SUBSTR(MAX(COALESCE(mi.premiered, '')), 1, 4), '') AS INTEGER), 0)"

// decadeFilterSQL matches yearExpr against a comma-separated decade list
// ("1990,2000" keeps years 1990-1999 and 2000-2009). The decades are parsed
// to ints and inlined, so the fragment is safe to splice into a query.
// An empty or unparsable list returns "".
func decadeFilterSQL(yearExpr, decades string) string {
	clauses := []string{}
	for _, part := range splitFilterList(decades) {
		start, err := strconv.Atoi(part)
		if err != nil || start < 1000 || start > 2999 {
			continue
		}
		start -= start % 10
		clauses = append(clauses, "("+yearExpr+" >= "+strconv.Itoa(start)+" AND "+yearExpr+" < "+strconv.Itoa(start+10)+")")
	}
	if len(clauses) == 0 {
		return ""
	}
	return "AND (" + strings.Join(clauses, " OR ") + ")"
}

// likeAnyFilterSQL matches a comma-separated column against any of the wanted
// values, which is how studios and countries are stored: one row can read
// "Vereinigtes Königreich, Vereinigte Staaten".
func likeAnyFilterSQL(column, values, mode string) (string, []any) {
	wanted := splitFilterList(values)
	if len(wanted) == 0 {
		return "", nil
	}
	clauses := make([]string, 0, len(wanted))
	args := make([]any, 0, len(wanted))
	for _, value := range wanted {
		clauses = append(clauses, "COALESCE("+column+", '') LIKE '%' || ? || '%'")
		args = append(args, value)
	}
	return "AND (" + strings.Join(clauses, matchJoiner(mode)) + ")", args
}

// contentRatingFilterSQL keeps a shelf to a set of certificates ("G,PG,FSK 6"),
// which is how a family shelf is expressed. Ratings vary by country, so this
// matches the values as written rather than trying to rank them.
func contentRatingFilterSQL(ratings string) (string, []any) {
	values := splitFilterList(ratings)
	if len(values) == 0 {
		return "", nil
	}
	clauses := make([]string, 0, len(values))
	args := make([]any, 0, len(values))
	for _, value := range values {
		clauses = append(clauses, "UPPER(COALESCE(official_rating, '')) = UPPER(?)")
		args = append(args, value)
	}
	return "AND (" + strings.Join(clauses, " OR ") + ")", args
}

// matchJoiner turns a match mode into the operator between the values of one
// dimension: "all" wants every value present on the item, anything else wants
// any of them. Dimensions always AND with each other regardless.
func matchJoiner(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "all") {
		return " AND "
	}
	return " OR "
}

func itemGenreFilterSQL(column string, genres []string, mode string) (string, []any) {
	if len(genres) == 0 {
		return "", nil
	}
	clauses := make([]string, 0, len(genres))
	args := make([]any, 0, len(genres))
	for _, genre := range genres {
		clauses = append(clauses, column+" LIKE '%' || ? || '%'")
		args = append(args, genre)
	}
	return "AND (" + strings.Join(clauses, matchJoiner(mode)) + ")", args
}

func showGenreFilterSQL(genres []string, mode string) (string, []any) {
	if len(genres) == 0 {
		return "", nil
	}
	clauses := make([]string, 0, len(genres))
	args := make([]any, 0, len(genres)*2)
	for _, genre := range genres {
		clauses = append(clauses, "(mi.genres LIKE '%' || ? || '%' OR ms.genres LIKE '%' || ? || '%')")
		args = append(args, genre, genre)
	}
	return "AND (" + strings.Join(clauses, matchJoiner(mode)) + ")", args
}

const itemSelectColumns = `SELECT id, library_id, path, kind, title, sort_title, COALESCE(original_title, ''), COALESCE(year, 0), COALESCE(duration_ms, 0),
COALESCE(container, ''), COALESCE(video_codec, ''), COALESCE(audio_codec, ''), COALESCE(imdb_id, ''), COALESCE(tmdb_id, ''), COALESCE(tvdb_id, ''), COALESCE(width, 0),
COALESCE(height, 0), COALESCE(bit_rate, 0), size_bytes, mtime_unix, COALESCE(nfo_path, ''), COALESCE(nfo_mtime_unix, 0), COALESCE(poster_path, ''), COALESCE(poster_mtime_unix, 0), COALESCE(backdrop_path, ''), COALESCE(backdrop_mtime_unix, 0),
COALESCE(poster_thumbhash, ''), COALESCE(backdrop_thumbhash, ''),
COALESCE(overview, ''), COALESCE(tagline, ''), COALESCE(official_rating, ''), COALESCE(genres, ''), COALESCE(tags, ''),
COALESCE(studios, ''), COALESCE(directors, ''), COALESCE(writers, ''), COALESCE(countries, ''), COALESCE(rating, 0), COALESCE(premiered, ''),
COALESCE(show_title, ''), COALESCE(season_number, 0), COALESCE(episode_number, 0), COALESCE(episode_title, ''),`

const itemSelect = itemSelectColumns + `
0`

const itemSelectWithStreamState = itemSelectColumns + `
EXISTS(SELECT 1 FROM media_streams ms WHERE ms.item_id = id LIMIT 1)`

const itemSelectMIColumns = `SELECT mi.id, mi.library_id, mi.path, mi.kind, mi.title, mi.sort_title, COALESCE(mi.original_title, ''), COALESCE(mi.year, 0), COALESCE(mi.duration_ms, 0),
COALESCE(mi.container, ''), COALESCE(mi.video_codec, ''), COALESCE(mi.audio_codec, ''), COALESCE(mi.imdb_id, ''), COALESCE(mi.tmdb_id, ''), COALESCE(mi.tvdb_id, ''), COALESCE(mi.width, 0),
COALESCE(mi.height, 0), COALESCE(mi.bit_rate, 0), mi.size_bytes, mi.mtime_unix, COALESCE(mi.nfo_path, ''), COALESCE(mi.nfo_mtime_unix, 0), COALESCE(mi.poster_path, ''), COALESCE(mi.poster_mtime_unix, 0), COALESCE(mi.backdrop_path, ''), COALESCE(mi.backdrop_mtime_unix, 0),
COALESCE(mi.poster_thumbhash, ''), COALESCE(mi.backdrop_thumbhash, ''),
COALESCE(mi.overview, ''), COALESCE(mi.tagline, ''), COALESCE(mi.official_rating, ''), COALESCE(mi.genres, ''), COALESCE(mi.tags, ''),
COALESCE(mi.studios, ''), COALESCE(mi.directors, ''), COALESCE(mi.writers, ''), COALESCE(mi.countries, ''), COALESCE(mi.rating, 0), COALESCE(mi.premiered, ''),
COALESCE(mi.show_title, ''), COALESCE(mi.season_number, 0), COALESCE(mi.episode_number, 0), COALESCE(mi.episode_title, ''),`

const itemSelectMI = itemSelectMIColumns + `
0`

func (s *Store) GetItem(ctx context.Context, id int64) (Item, error) {
	row := s.db.QueryRowContext(ctx, itemSelect+` FROM media_items WHERE id = ?`, id)
	item, err := scanItem(row)
	if err != nil {
		return Item{}, err
	}
	item.Actors, err = s.ListItemActors(ctx, item.ID)
	return item, err
}

func (s *Store) ItemsByIDs(ctx context.Context, ids []int64) ([]Item, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	seen := map[int64]bool{}
	orderedIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		orderedIDs = append(orderedIDs, id)
	}
	if len(orderedIDs) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(orderedIDs))
	args := make([]any, len(orderedIDs))
	for i, id := range orderedIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, itemSelect+`
FROM media_items
WHERE id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int64]Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		byID[item.ID] = item
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(byID))
	for _, id := range orderedIDs {
		if item, ok := byID[id]; ok {
			out = append(out, item)
		}
	}
	return out, nil
}

// ItemsByExternalIDs returns library items whose tmdb_id or imdb_id is in the
// given sets. Used to intersect external recommendations with the local
// library. Order is not significant; the caller re-orders by its own ranking.
func (s *Store) ItemsByExternalIDs(ctx context.Context, kind string, tmdbIDs, imdbIDs []string) ([]Item, error) {
	tmdbIDs = nonEmptyUniqueStrings(tmdbIDs)
	imdbIDs = nonEmptyUniqueStrings(imdbIDs)
	if len(tmdbIDs) == 0 && len(imdbIDs) == 0 {
		return nil, nil
	}
	var conds []string
	var args []any
	if kind = strings.TrimSpace(kind); kind != "" {
		conds = append(conds, "kind = ?")
		args = append(args, kind)
	}
	var idConds []string
	if len(tmdbIDs) > 0 {
		ph := make([]string, len(tmdbIDs))
		for i, v := range tmdbIDs {
			ph[i] = "?"
			args = append(args, v)
		}
		idConds = append(idConds, "tmdb_id IN ("+strings.Join(ph, ",")+")")
	}
	if len(imdbIDs) > 0 {
		ph := make([]string, len(imdbIDs))
		for i, v := range imdbIDs {
			ph[i] = "?"
			args = append(args, v)
		}
		idConds = append(idConds, "imdb_id IN ("+strings.Join(ph, ",")+")")
	}
	conds = append(conds, "("+strings.Join(idConds, " OR ")+")")
	rows, err := s.db.QueryContext(ctx, itemSelect+` FROM media_items WHERE `+strings.Join(conds, " AND "), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func nonEmptyUniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// ItemsByPaths returns the items stored at the given file paths. Used to turn
// the paths a scan reports as new into the items a Trakt back-fill can match.
func (s *Store) ItemsByPaths(ctx context.Context, paths []string) ([]Item, error) {
	paths = nonEmptyUniqueStrings(paths)
	if len(paths) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(paths))
	args := make([]any, len(paths))
	for i, path := range paths {
		placeholders[i] = "?"
		args[i] = path
	}
	rows, err := s.db.QueryContext(ctx, itemSelect+`
FROM media_items
WHERE path IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// EpisodesByDir returns all episode rows whose path resides directly or
// recursively under dir, using the path B-tree index instead of scanning the
// entire media_items table.
func (s *Store) EpisodesByDir(ctx context.Context, dir string) ([]Item, error) {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if clean == "" || clean == "." {
		return nil, nil
	}
	sep := string(filepath.Separator)
	low := clean
	if !strings.HasSuffix(low, sep) {
		low += sep
	}
	// ASCII '/' (47) + 1 = '0' (48), which turns a prefix match into an index range scan.
	high := clean + string(filepath.Separator+1)
	rows, err := s.db.QueryContext(ctx, itemSelect+`
FROM media_items
WHERE kind = 'episode' AND path >= ? AND path < ?
ORDER BY season_number, episode_number, id`, low, high)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) AllItems(ctx context.Context) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, itemSelect+` FROM media_items ORDER BY kind, sort_title, season_number, episode_number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) LibrarySnapshot(ctx context.Context, libraryID string) (map[string]Item, error) {
	rows, err := s.db.QueryContext(ctx, itemSelectWithStreamState+` FROM media_items WHERE library_id = ?`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out[item.Path] = item
	}
	return out, rows.Err()
}

func (s *Store) ShowSampleItem(ctx context.Context, libraryID, showTitle string) (Item, error) {
	row := s.db.QueryRowContext(ctx, itemSelect+`
FROM media_items
WHERE library_id = ? AND show_title = ? AND kind = 'episode'
ORDER BY season_number, episode_number, id
LIMIT 1`, libraryID, showTitle)
	return scanItem(row)
}

func (s *Store) MetadataBackfillNeeded(ctx context.Context, libraryID, name string) (bool, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM metadata_backfills WHERE library_id = ? AND name = ?`, libraryID, name).Scan(&exists)
	if err == nil {
		return false, nil
	}
	if err == sql.ErrNoRows {
		return true, nil
	}
	return false, err
}

func (s *Store) MarkMetadataBackfillComplete(ctx context.Context, libraryID, name string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO metadata_backfills(library_id, name, completed_at)
VALUES (?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(library_id, name) DO UPDATE SET completed_at = CURRENT_TIMESTAMP`, libraryID, name)
	return err
}

// ShowNFOPath returns the tvshow.nfo recorded for a show, or "" when the
// show has none. Its uniqueids are the only show-level IDs the library keeps.
func (s *Store) ShowNFOPath(ctx context.Context, libraryID, showTitle string) (string, error) {
	var path sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT nfo_path FROM media_shows WHERE library_id = ? AND show_title = ?`, libraryID, showTitle).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return path.String, err
}

func (s *Store) ListShows(ctx context.Context, libraryID, q, genre, sort string, minRating float64, limit, offset int) ([]ShowSummary, error) {
	return s.ListShowsForUser(ctx, libraryID, q, genre, "", sort, "", 0, minRating, limit, offset)
}

func (s *Store) ListShowsForUser(ctx context.Context, libraryID, q, genre, decades, sort, seenStatus string, userID int64, minRating float64, limit, offset int) ([]ShowSummary, error) {
	return s.ListShowsForUserWithFields(ctx, libraryID, q, genre, decades, sort, seenStatus, userID, minRating, "", limit, offset)
}

func (s *Store) ListShowsForUserWithFields(ctx context.Context, libraryID, q, genre, decades, sort, seenStatus string, userID int64, minRating float64, searchFields string, limit, offset int) ([]ShowSummary, error) {
	return s.SearchShows(ctx, ShowOptions{
		Query:        q,
		LibraryID:    libraryID,
		Genre:        genre,
		Decades:      decades,
		Sort:         sort,
		SeenStatus:   seenStatus,
		UserID:       userID,
		MinRating:    minRating,
		SearchFields: searchFields,
		Limit:        limit,
		Offset:       offset,
	})
}

// Per-show watch counters for the seen filter. They aggregate the already
// joined progress row instead of running a correlated EXISTS per episode: the
// subquery form could not use the (library_id, show_title) index and rescanned
// every episode in the library for every episode row, which cost seconds on a
// few thousand episodes.
const showCompletedEpisodes = `SUM(CASE WHEN pp.completed = 1 THEN 1 ELSE 0 END)`

const showStartedEpisodes = `SUM(CASE WHEN pp.item_id IS NOT NULL AND (
	pp.completed = 1
	OR (
		pp.completed = 0
		AND pp.position_ms >= 60000
		AND (pp.duration_ms <= 0 OR pp.duration_ms - pp.position_ms >= 60000)
	)
) THEN 1 ELSE 0 END)`

// ShowByTitle returns one show by its exact library and title, or
// sql.ErrNoRows.
func (s *Store) ShowByTitle(ctx context.Context, libraryID, showTitle string) (ShowSummary, error) {
	if libraryID == "" || showTitle == "" {
		return ShowSummary{}, sql.ErrNoRows
	}
	shows, err := s.SearchShows(ctx, ShowOptions{LibraryID: libraryID, ShowTitle: showTitle, Limit: 1})
	if err != nil {
		return ShowSummary{}, err
	}
	if len(shows) == 0 {
		return ShowSummary{}, sql.ErrNoRows
	}
	return shows[0], nil
}

func (s *Store) SearchShows(ctx context.Context, opts ShowOptions) ([]ShowSummary, error) {
	libraryID := opts.LibraryID
	q := opts.Query
	nq := database.SearchNormalize(q)
	genre := opts.Genre
	genres := splitFilterList(genre)
	genreWhere, genreArgs := showGenreFilterSQL(genres, opts.GenreMatch)
	decadeHaving := decadeFilterSQL(showYearExpr, opts.Decades)
	nameStartsWith := strings.TrimSpace(opts.NameStartsWith)
	studioWhere, studioArgs := likeAnyFilterSQL("mi.studios", opts.Studio, opts.StudioMatch)
	countryWhere, countryArgs := likeAnyFilterSQL("mi.countries", opts.Country, opts.CountryMatch)
	contentRatingWhere, contentRatingArgs := contentRatingFilterSQL(opts.ContentRatings)
	contentRatingWhere = strings.ReplaceAll(contentRatingWhere, "official_rating", "mi.official_rating")
	seenStatus := normalizedSeenStatus(opts.SeenStatus)
	userID := opts.UserID
	limit := opts.Limit
	offset := opts.Offset
	if limit <= 0 {
		limit = 250
	}
	if limit > 1000 {
		limit = 1000
	}
	fields := normalizedSearchFields(opts.SearchFields)
	textParts := []string{"? = ''"}
	textArgs := []any{q}
	if fields["title"] {
		textParts = append(textParts, "searchnorm(mi.show_title) LIKE '%' || ? || '%'")
		textArgs = append(textArgs, nq)
	}
	if fields["original"] {
		textParts = append(textParts,
			"searchnorm(mi.original_title) LIKE '%' || ? || '%'",
			"searchnorm(ms.original_title) LIKE '%' || ? || '%'",
		)
		textArgs = append(textArgs, nq, nq)
	}
	if fields["description"] {
		textParts = append(textParts,
			"searchnorm(ms.overview) LIKE '%' || ? || '%'",
			"searchnorm(mi.overview) LIKE '%' || ? || '%'",
		)
		textArgs = append(textArgs, nq, nq)
	}
	if fields["people"] {
		textParts = append(textParts, `EXISTS (
		SELECT 1 FROM media_actors ma
		WHERE searchnorm(ma.name) LIKE '%' || ? || '%'
		AND (
			(ma.scope = 'show' AND ma.library_id = mi.library_id AND ma.show_title = mi.show_title)
			OR (ma.scope = 'season' AND ma.library_id = mi.library_id AND ma.show_title = mi.show_title)
			OR (ma.scope = 'item' AND ma.item_id = mi.id)
		)
	)`)
		textArgs = append(textArgs, nq)
	}
	textWhere := "AND (\n\t" + strings.Join(textParts, "\n\tOR ") + "\n)"
	if opts.LibraryScope != nil {
		scope, err := json.Marshal(opts.LibraryScope)
		if err != nil {
			return nil, err
		}
		textWhere += " AND mi.library_id IN (SELECT value FROM json_each(?))"
		textArgs = append(textArgs, string(scope))
	}
	if opts.ShowTitle != "" {
		textWhere += " AND mi.show_title = ?"
		textArgs = append(textArgs, opts.ShowTitle)
	}
	orderBy := "ORDER BY sort_title"
	var orderArgs []any
	if nq != "" && strings.TrimSpace(opts.Sort) == "" {
		// A search without an explicit order puts the best title match first:
		// exact, prefix, substring, then description and cast matches.
		orderBy = `ORDER BY CASE
	WHEN searchnorm(mi.show_title) = ? OR searchnorm(ms.original_title) = ? THEN 0
	WHEN searchnorm(mi.show_title) LIKE ? || '%' OR searchnorm(ms.original_title) LIKE ? || '%' THEN 1
	WHEN searchnorm(mi.show_title) LIKE '%' || ? || '%' OR searchnorm(ms.original_title) LIKE '%' || ? || '%' THEN 2
	ELSE 3 END, sort_title`
		orderArgs = []any{nq, nq, nq, nq, nq, nq}
	}
	switch normalizedSort(opts.Sort) {
	case "title_desc":
		orderBy = "ORDER BY sort_title DESC"
	case "year":
		orderBy = "ORDER BY COALESCE(ms.year, MIN(NULLIF(mi.year, 0)), 0), sort_title"
	case "year_desc":
		orderBy = "ORDER BY COALESCE(ms.year, MIN(NULLIF(mi.year, 0)), 0) DESC, sort_title"
	case "recent":
		orderBy = "ORDER BY MAX(mi.updated_at) DESC, sort_title"
	case "recent_asc":
		orderBy = "ORDER BY MAX(mi.updated_at), sort_title"
	case "mtime":
		orderBy = "ORDER BY MAX(mi.mtime_unix) DESC, sort_title"
	case "mtime_asc":
		orderBy = "ORDER BY MAX(mi.mtime_unix), sort_title"
	case "rating":
		orderBy = "ORDER BY COALESCE(ms.rating, MAX(mi.rating), 0) DESC, sort_title"
	case "rating_asc":
		orderBy = "ORDER BY COALESCE(ms.rating, MAX(mi.rating), 0), sort_title"
	case "random":
		orderBy = "ORDER BY RANDOM()"
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT mi.library_id,
	COALESCE(mi.show_title, '') AS show_title,
	COALESCE(ms.sort_title, LOWER(COALESCE(mi.show_title, ''))) AS sort_title,
	COALESCE(ms.original_title, CASE WHEN COUNT(DISTINCT NULLIF(mi.original_title, '')) = 1 THEN COALESCE(MAX(NULLIF(mi.original_title, '')), '') ELSE '' END, ''),
	COALESCE(ms.year, MIN(NULLIF(mi.year, 0)), 0),
	COALESCE(MAX(NULLIF(mi.year, 0)), 0),
	COUNT(*),
	COUNT(DISTINCT mi.season_number),
	COALESCE(MIN(CASE WHEN mi.poster_path IS NOT NULL AND mi.poster_path != '' THEN mi.id END), 0),
	COALESCE(MAX(mi.poster_mtime_unix), 0),
	COALESCE(MIN(CASE WHEN mi.backdrop_path IS NOT NULL AND mi.backdrop_path != '' THEN mi.id END), 0),
	COALESCE(MAX(mi.backdrop_mtime_unix), 0),
	-- Every episode of a show points at the same show artwork, so the one
	-- distinct non-null hash in the group is that artwork's. MAX just picks it.
	COALESCE(MAX(CASE WHEN mi.poster_path IS NOT NULL AND mi.poster_path != '' THEN mi.poster_thumbhash END), ''),
	COALESCE(MAX(CASE WHEN mi.backdrop_path IS NOT NULL AND mi.backdrop_path != '' THEN mi.backdrop_thumbhash END), ''),
	COALESCE(ms.overview, MAX(NULLIF(mi.overview, '')), ''),
	COALESCE(ms.genres, MAX(NULLIF(mi.genres, '')), ''),
	COALESCE(ms.rating, MAX(mi.rating), 0),
	COALESCE(ms.premiered, MAX(NULLIF(mi.premiered, '')), ''),
	COALESCE(ms.tmdb_id, '')
FROM media_items mi
LEFT JOIN media_shows ms ON ms.library_id = mi.library_id AND ms.show_title = mi.show_title
LEFT JOIN playback_progress pp ON pp.user_id = ? AND pp.item_id = mi.id
WHERE mi.kind = 'episode'
AND (? = '' OR mi.library_id = ?)
`+genreWhere+`
AND mi.show_title IS NOT NULL AND mi.show_title != ''
`+studioWhere+`
`+countryWhere+`
AND (? <= 0 OR (COALESCE(mi.duration_ms, 0) > 0 AND mi.duration_ms <= ?))
`+contentRatingWhere+`
AND (
	? = ''
	OR (? = '#' AND LOWER(COALESCE(NULLIF(ms.sort_title, ''), mi.show_title, '')) NOT GLOB '[a-z]*')
	OR (? != '#' AND LOWER(COALESCE(NULLIF(ms.sort_title, ''), mi.show_title, '')) LIKE LOWER(?) || '%')
)
`+textWhere+`
GROUP BY mi.library_id, mi.show_title
HAVING (? <= 0 OR COALESCE(ms.rating, MAX(mi.rating), 0) >= ?)
`+decadeHaving+`
AND (
	? = ''
	OR (? = 'seen' AND ? > 0 AND `+showCompletedEpisodes+` = COUNT(*))
	OR (? = 'unseen' AND (? <= 0 OR `+showCompletedEpisodes+` < COUNT(*)))
	OR (? = 'started' AND ? > 0 AND `+showStartedEpisodes+` > 0 AND `+showCompletedEpisodes+` < COUNT(*))
)
`+orderBy+`, mi.library_id, mi.show_title
LIMIT ? OFFSET ?`, append(append(append(append(append(append(append([]any{userID, libraryID, libraryID}, genreArgs...), studioArgs...), countryArgs...), opts.MaxDurationMS, opts.MaxDurationMS), contentRatingArgs...), nameStartsWith, nameStartsWith, nameStartsWith, nameStartsWith), append(append(append(textArgs, opts.MinRating, opts.MinRating, seenStatus, seenStatus, userID, seenStatus, userID, seenStatus, userID), orderArgs...), limit, offset)...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	shows := []ShowSummary{}
	for rows.Next() {
		var show ShowSummary
		if err := rows.Scan(&show.LibraryID, &show.Title, &show.SortTitle, &show.OriginalTitle, &show.Year, &show.EndYear, &show.EpisodeCount, &show.SeasonCount, &show.PosterItemID, &show.PosterMTimeUnix, &show.BackdropItemID, &show.BackdropMTimeUnix, &show.PosterThumbhash, &show.BackdropThumbhash, &show.Overview, &show.Genres, &show.Rating, &show.Premiered, &show.TMDbID); err != nil {
			return nil, err
		}
		shows = append(shows, show)
	}
	return shows, rows.Err()
}

func (s *Store) ListGenres(ctx context.Context, libraryID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT COALESCE(genres, '')
FROM media_items
WHERE (? = '' OR library_id = ?)
AND genres IS NOT NULL AND genres != ''
UNION ALL
SELECT COALESCE(genres, '')
FROM media_shows
WHERE (? = '' OR library_id = ?)
AND genres IS NOT NULL AND genres != ''`, libraryID, libraryID, libraryID, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]struct{}{}
	genres := []string{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		for _, genre := range splitGenreList(value) {
			key := strings.ToLower(genre)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			genres = append(genres, genre)
		}
	}
	sort.Slice(genres, func(i, j int) bool {
		return strings.ToLower(genres[i]) < strings.ToLower(genres[j])
	})
	return genres, rows.Err()
}

func (s *Store) ListSeasons(ctx context.Context, libraryID, showTitle string) ([]SeasonSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT mi.library_id,
	COALESCE(mi.show_title, ''),
	COALESCE(mi.season_number, 0),
	COUNT(*),
	COALESCE(SUM(mi.duration_ms), 0),
	COALESCE(MIN(mi.id), 0),
	COALESCE(ms.poster_path, ''),
	COALESCE(ms.poster_mtime_unix, 0),
	COALESCE(MIN(CASE WHEN mi.backdrop_path IS NOT NULL AND mi.backdrop_path != '' THEN mi.id END), 0),
	COALESCE(ms.title, ''),
	COALESCE(ms.overview, ''),
	COALESCE(ms.rating, MAX(mi.rating), 0),
	COALESCE(ms.premiered, '')
FROM media_items mi
LEFT JOIN media_seasons ms ON ms.library_id = mi.library_id AND ms.show_title = mi.show_title AND ms.season_number = COALESCE(mi.season_number, 0)
WHERE mi.kind = 'episode'
AND mi.library_id = ?
AND mi.show_title = ?
GROUP BY mi.library_id, mi.show_title, mi.season_number
ORDER BY mi.season_number`, libraryID, showTitle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seasons := []SeasonSummary{}
	for rows.Next() {
		var season SeasonSummary
		if err := rows.Scan(&season.LibraryID, &season.ShowTitle, &season.SeasonNumber, &season.EpisodeCount, &season.DurationMS, &season.PosterItemID, &season.PosterPath, &season.PosterMTimeUnix, &season.BackdropItemID, &season.Title, &season.Overview, &season.Rating, &season.Premiered); err != nil {
			return nil, err
		}
		if season.Title == "" && season.SeasonNumber > 0 {
			season.Title = "Season " + strconv.Itoa(season.SeasonNumber)
		}
		seasons = append(seasons, season)
	}
	return seasons, rows.Err()
}

func (s *Store) ListEpisodes(ctx context.Context, libraryID, showTitle string, seasonNumber int) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, itemSelect+`
FROM media_items
WHERE kind = 'episode'
AND library_id = ?
AND show_title = ?
AND (? < 0 OR COALESCE(season_number, 0) = ?)
ORDER BY season_number, episode_number, sort_title`, libraryID, showTitle, seasonNumber, seasonNumber)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	episodes := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		episodes = append(episodes, item)
	}
	return episodes, rows.Err()
}

func (s *Store) ListItemsByActor(ctx context.Context, actorName, libraryID, kind, sort string, limit, offset int) ([]Item, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx, itemSelectMI+`
FROM media_items mi
JOIN media_actors ma ON ma.scope = 'item' AND ma.item_id = mi.id
WHERE ma.name = ?
AND (? = '' OR mi.library_id = ?)
AND (? = '' OR mi.kind = ?)
GROUP BY mi.id
`+actorItemsOrderBy(normalizedSort(sort))+`
LIMIT ? OFFSET ?`, actorName, libraryID, libraryID, kind, kind, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Item{}
	ids := make([]int64, 0, limit)
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		ids = append(ids, item.ID)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	actors, err := s.ListActorsForItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Actors = actors[items[i].ID]
	}
	return items, nil
}

func actorItemsOrderBy(sortMode string) string {
	switch sortMode {
	case "recent", "mtime":
		return `ORDER BY mi.mtime_unix DESC, sort_title`
	case "rating":
		return `ORDER BY COALESCE(mi.rating, 0) DESC, sort_title`
	default:
		return `ORDER BY sort_title`
	}
}

func (s *Store) ListShowsByActor(ctx context.Context, actorName, libraryID, sort string, limit, offset int) ([]ShowSummary, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT
	COALESCE(NULLIF(ma.library_id, ''), mi.library_id) AS library_id,
	COALESCE(NULLIF(ma.show_title, ''), mi.show_title) AS show_title,
	COALESCE(ms.sort_title, LOWER(COALESCE(NULLIF(ma.show_title, ''), mi.show_title, ''))) AS sort_title,
	COALESCE(ms.rating, 0) AS rating,
	COALESCE(MAX(mi.mtime_unix), 0) AS mtime
FROM media_actors ma
LEFT JOIN media_items mi ON ma.scope = 'item' AND ma.item_id = mi.id
LEFT JOIN media_shows ms ON ms.library_id = COALESCE(NULLIF(ma.library_id, ''), mi.library_id) AND ms.show_title = COALESCE(NULLIF(ma.show_title, ''), mi.show_title)
WHERE ma.name = ?
AND (
	ma.scope = 'show'
	OR ma.scope = 'season'
	OR (ma.scope = 'item' AND mi.kind = 'episode')
)
AND (? = '' OR COALESCE(NULLIF(ma.library_id, ''), mi.library_id) = ?)
AND COALESCE(NULLIF(ma.show_title, ''), mi.show_title, '') != ''
GROUP BY 1, 2
`+actorShowsOrderBy(normalizedSort(sort))+`
LIMIT ? OFFSET ?`, actorName, libraryID, libraryID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct {
		libraryID string
		showTitle string
		sortTitle string
		rating    float64
		mtime     int64
	}
	keys := []key{}
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.libraryID, &k.showTitle, &k.sortTitle, &k.rating, &k.mtime); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	shows := make([]ShowSummary, 0, len(keys))
	for _, k := range keys {
		show, err := s.ShowByTitle(ctx, k.libraryID, k.showTitle)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		show.Actors, _ = s.ListShowActors(ctx, show.LibraryID, show.Title)
		shows = append(shows, show)
	}
	return shows, nil
}

func actorShowsOrderBy(sortMode string) string {
	switch sortMode {
	case "recent", "mtime":
		return `ORDER BY mtime DESC, sort_title`
	case "rating":
		return `ORDER BY rating DESC, sort_title`
	default:
		return `ORDER BY sort_title`
	}
}

func (s *Store) ActorCreditCounts(ctx context.Context, actorName string) (movies, series int, err error) {
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(DISTINCT mi.id)
FROM media_actors ma
JOIN media_items mi ON ma.scope = 'item' AND ma.item_id = mi.id
WHERE ma.name = ? AND mi.kind = 'movie'`, actorName).Scan(&movies); err != nil {
		return 0, 0, err
	}
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM (
	SELECT COALESCE(NULLIF(ma.library_id, ''), mi.library_id) AS library_id,
		COALESCE(NULLIF(ma.show_title, ''), mi.show_title) AS show_title
	FROM media_actors ma
	LEFT JOIN media_items mi ON ma.scope = 'item' AND ma.item_id = mi.id
	WHERE ma.name = ?
	AND (
		ma.scope = 'show'
		OR ma.scope = 'season'
		OR (ma.scope = 'item' AND mi.kind = 'episode')
	)
	AND COALESCE(NULLIF(ma.show_title, ''), mi.show_title, '') != ''
	GROUP BY 1, 2
)`, actorName).Scan(&series); err != nil {
		return 0, 0, err
	}
	return movies, series, nil
}

func (s *Store) ListItemActors(ctx context.Context, itemID int64) ([]Actor, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT name, COALESCE(role, ''), COALESCE(thumb, ''), sort_order
FROM media_actors
WHERE scope = 'item' AND item_id = ?
ORDER BY sort_order, name`, itemID)
	if err != nil {
		return nil, err
	}
	return scanActors(rows)
}

func (s *Store) ListActorsForItems(ctx context.Context, itemIDs []int64) (map[int64][]Actor, error) {
	out := make(map[int64][]Actor, len(itemIDs))
	if len(itemIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(itemIDs))
	args := make([]any, len(itemIDs))
	for i, id := range itemIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT item_id, name, COALESCE(role, ''), COALESCE(thumb, ''), sort_order
FROM media_actors
WHERE scope = 'item' AND item_id IN (`+strings.Join(placeholders, ",")+`)
ORDER BY item_id, sort_order, name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var itemID int64
		var actor Actor
		if err := rows.Scan(&itemID, &actor.Name, &actor.Role, &actor.Thumb, &actor.Order); err != nil {
			return nil, err
		}
		out[itemID] = append(out[itemID], actor)
	}
	return out, rows.Err()
}

func (s *Store) ListShowActors(ctx context.Context, libraryID, showTitle string) ([]Actor, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT name, COALESCE(role, ''), COALESCE(thumb, ''), sort_order
FROM media_actors
WHERE scope = 'show' AND library_id = ? AND show_title = ?
ORDER BY sort_order, name`, libraryID, showTitle)
	if err != nil {
		return nil, err
	}
	return scanActors(rows)
}

func (s *Store) ListSeasonActors(ctx context.Context, libraryID, showTitle string, seasonNumber int) ([]Actor, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT name, COALESCE(role, ''), COALESCE(thumb, ''), sort_order
FROM media_actors
WHERE scope = 'season' AND library_id = ? AND show_title = ? AND season_number = ?
ORDER BY sort_order, name`, libraryID, showTitle, seasonNumber)
	if err != nil {
		return nil, err
	}
	return scanActors(rows)
}

func (s *Store) ListActors(ctx context.Context, q string, limit, offset int) ([]Actor, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT name,
	'' AS role,
	COALESCE(MAX(NULLIF(thumb, '')), '') AS thumb,
	MIN(sort_order) AS sort_order
FROM media_actors
WHERE (? = '' OR name LIKE '%' || ? || '%')
GROUP BY name
ORDER BY name
LIMIT ? OFFSET ?`, q, q, limit, offset)
	if err != nil {
		return nil, err
	}
	return scanActors(rows)
}

func (s *Store) ActorByName(ctx context.Context, name string) (Actor, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT name, COALESCE(role, ''), COALESCE(thumb, ''), sort_order
FROM media_actors
WHERE name = ?
ORDER BY
	CASE
		WHEN TRIM(COALESCE(thumb, '')) != '' AND thumb NOT LIKE 'http://%' AND thumb NOT LIKE 'https://%' AND thumb NOT LIKE '/api/%' THEN 0
		WHEN TRIM(COALESCE(thumb, '')) != '' THEN 1
		ELSE 2
	END,
	sort_order,
	id
LIMIT 1`, name)
	var actor Actor
	if err := row.Scan(&actor.Name, &actor.Role, &actor.Thumb, &actor.Order); err != nil {
		return Actor{}, err
	}
	return actor, nil
}

func (s *Store) CachedActorInfo(ctx context.Context, name string) (ActorInfo, bool) {
	row := s.db.QueryRowContext(ctx, `
SELECT name, COALESCE(tmdb_id, ''), COALESCE(imdb_id, ''), COALESCE(biography, ''),
	COALESCE(birthday, ''), COALESCE(deathday, ''), COALESCE(place_of_birth, ''),
	COALESCE(known_for_department, ''), COALESCE(profile_path, ''), source, fetched_at
FROM actor_metadata_cache
WHERE name = ?`, name)
	var info ActorInfo
	if err := row.Scan(&info.Name, &info.TMDbID, &info.IMDbID, &info.Biography, &info.Birthday, &info.Deathday, &info.PlaceOfBirth, &info.KnownForDepartment, &info.ProfilePath, &info.Source, &info.FetchedAt); err != nil {
		return ActorInfo{}, false
	}
	return info, true
}

func (s *Store) SaveActorInfo(ctx context.Context, info ActorInfo) error {
	if strings.TrimSpace(info.Name) == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO actor_metadata_cache(name, tmdb_id, imdb_id, biography, birthday, deathday, place_of_birth, known_for_department, profile_path, source, fetched_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET
	tmdb_id=excluded.tmdb_id,
	imdb_id=excluded.imdb_id,
	biography=excluded.biography,
	birthday=excluded.birthday,
	deathday=excluded.deathday,
	place_of_birth=excluded.place_of_birth,
	known_for_department=excluded.known_for_department,
	profile_path=excluded.profile_path,
	source=excluded.source,
	fetched_at=excluded.fetched_at`,
		info.Name, nullString(info.TMDbID), nullString(info.IMDbID), nullString(info.Biography),
		nullString(info.Birthday), nullString(info.Deathday), nullString(info.PlaceOfBirth),
		nullString(info.KnownForDepartment), nullString(info.ProfilePath), info.Source, info.FetchedAt)
	return err
}

func scanActors(rows *sql.Rows) ([]Actor, error) {
	defer rows.Close()
	actors := []Actor{}
	for rows.Next() {
		var actor Actor
		if err := rows.Scan(&actor.Name, &actor.Role, &actor.Thumb, &actor.Order); err != nil {
			return nil, err
		}
		actors = append(actors, actor)
	}
	return actors, rows.Err()
}

func (s *Store) SetScanStatus(ctx context.Context, status ScanStatus) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO scan_state(library_id, started_at, finished_at, status, message, files_seen, media_found, items_imported, files_skipped, errors)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(library_id) DO UPDATE SET
	started_at=excluded.started_at,
	finished_at=excluded.finished_at,
	status=excluded.status,
	message=excluded.message,
	files_seen=excluded.files_seen,
	media_found=excluded.media_found,
	items_imported=excluded.items_imported,
	files_skipped=excluded.files_skipped,
	errors=excluded.errors`,
		status.LibraryID, nullString(status.StartedAt), nullString(status.FinishedAt), status.Status, status.Message,
		status.FilesSeen, status.MediaFound, status.ItemsImported, status.FilesSkipped, status.Errors)
	return err
}

func (s *Store) ResetStaleRunningScans(ctx context.Context, message string) (int64, error) {
	if strings.TrimSpace(message) == "" {
		message = "interrupted by server restart"
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE scan_state
SET status = 'failed',
    message = ?,
    finished_at = ?
WHERE status = 'running'`,
		message, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) ScanStatus(ctx context.Context) ([]ScanStatus, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT library_id, COALESCE(started_at, ''), COALESCE(finished_at, ''), status, message, files_seen, media_found, items_imported, files_skipped, errors FROM scan_state ORDER BY library_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScanStatus{}
	for rows.Next() {
		var st ScanStatus
		if err := rows.Scan(&st.LibraryID, &st.StartedAt, &st.FinishedAt, &st.Status, &st.Message, &st.FilesSeen, &st.MediaFound, &st.ItemsImported, &st.FilesSkipped, &st.Errors); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanItem(row rowScanner) (Item, error) {
	var item Item
	var streamsKnown bool
	err := row.Scan(&item.ID, &item.LibraryID, &item.Path, &item.Kind, &item.Title, &item.SortTitle,
		&item.OriginalTitle, &item.Year, &item.DurationMS, &item.Container, &item.VideoCodec, &item.AudioCodec,
		&item.IMDbID, &item.TMDbID, &item.TVDbID, &item.Width, &item.Height, &item.BitRate, &item.SizeBytes, &item.MTimeUnix, &item.NFOPath,
		&item.NFOMTimeUnix, &item.PosterPath, &item.PosterMTimeUnix, &item.BackdropPath, &item.BackdropMTimeUnix,
		&item.PosterThumbhash, &item.BackdropThumbhash,
		&item.Overview, &item.Tagline, &item.OfficialRating, &item.Genres, &item.Tags,
		&item.Studios, &item.Directors, &item.Writers, &item.Countries,
		&item.Rating, &item.Premiered, &item.ShowTitle, &item.SeasonNumber,
		&item.EpisodeNumber, &item.EpisodeTitle, &streamsKnown)
	item.StreamsKnown = streamsKnown
	return item, err
}

func (s *Store) SaveProgress(ctx context.Context, userID, itemID, positionMS, durationMS int64, completed bool) (PlaybackProgress, error) {
	return s.SavePlayback(ctx, userID, itemID, positionMS, durationMS, completed, "")
}

// SavePlayback records the last settled position and player state together.
// Pausing preserves the current session until an explicit stop.
func (s *Store) SavePlayback(ctx context.Context, userID, itemID, positionMS, durationMS int64, completed bool, state string) (PlaybackProgress, error) {
	if positionMS < 0 {
		positionMS = 0
	}
	if durationMS < 0 {
		durationMS = 0
	}
	if durationMS > 0 && positionMS > durationMS {
		positionMS = durationMS
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO playback_progress(user_id, item_id, position_ms, duration_ms, completed, updated_at, active)
VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP, ? = 'playing')
ON CONFLICT(user_id, item_id) DO UPDATE SET
	active=CASE WHEN ? IN ('playing','stopped') THEN excluded.active ELSE playback_progress.active END,
	position_ms=excluded.position_ms,
	duration_ms=excluded.duration_ms,
	completed=MAX(playback_progress.completed, excluded.completed),
	updated_at=CURRENT_TIMESTAMP`, userID, itemID, positionMS, durationMS, boolInt(completed), state, state)
	if err != nil {
		return PlaybackProgress{}, err
	}
	return s.Progress(ctx, userID, itemID)
}

func (s *Store) Progress(ctx context.Context, userID, itemID int64) (PlaybackProgress, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT item_id, position_ms, duration_ms, completed, updated_at
FROM playback_progress
WHERE user_id = ? AND item_id = ?`, userID, itemID)
	return scanProgress(row)
}

func (s *Store) ListProgress(ctx context.Context, userID int64, limit, offset int) ([]PlaybackProgress, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT item_id, position_ms, duration_ms, completed, updated_at
FROM playback_progress
WHERE user_id = ?
ORDER BY updated_at DESC
LIMIT ? OFFSET ?`, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlaybackProgress{}
	for rows.Next() {
		progress, err := scanProgress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, progress)
	}
	return out, rows.Err()
}

func (s *Store) ListShowProgress(ctx context.Context, userID int64) ([]ShowProgress, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT mi.library_id,
	COALESCE(mi.show_title, ''),
	COUNT(*),
	COALESCE(SUM(CASE WHEN p.completed = 1 THEN 1 ELSE 0 END), 0),
	COALESCE(MAX(p.updated_at), '')
FROM media_items mi
LEFT JOIN playback_progress p ON p.item_id = mi.id AND p.user_id = ?
WHERE mi.kind = 'episode'
AND mi.show_title IS NOT NULL AND mi.show_title != ''
GROUP BY mi.library_id, mi.show_title
ORDER BY MAX(p.updated_at) IS NULL, MAX(p.updated_at) DESC, mi.library_id, mi.show_title`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShowProgress{}
	for rows.Next() {
		var progress ShowProgress
		if err := rows.Scan(&progress.LibraryID, &progress.ShowTitle, &progress.EpisodeCount, &progress.CompletedCount, &progress.LastWatched); err != nil {
			return nil, err
		}
		progress.Completed = progress.EpisodeCount > 0 && progress.CompletedCount >= progress.EpisodeCount
		progress.HasAnyCompletion = progress.CompletedCount > 0
		out = append(out, progress)
	}
	return out, rows.Err()
}

// NewEpisodeCounts reports, per show the user has watched any episode of,
// how many unwatched episodes were added (created_at, i.e. first scanned)
// after their latest watch activity on that show. Both timestamps come from
// SQLite's CURRENT_TIMESTAMP, so they compare as text.
func (s *Store) NewEpisodeCounts(ctx context.Context, userID int64) ([]ShowNewEpisodes, error) {
	rows, err := s.db.QueryContext(ctx, `
WITH watched AS (
	SELECT mi.library_id, mi.show_title, MAX(pp.updated_at) AS last_watched
	FROM playback_progress pp
	JOIN media_items mi ON mi.id = pp.item_id
	WHERE pp.user_id = ? AND mi.kind = 'episode' AND COALESCE(mi.show_title, '') != ''
	GROUP BY mi.library_id, mi.show_title
)
SELECT w.library_id, w.show_title, COUNT(*)
FROM watched w
JOIN media_items mi ON mi.library_id = w.library_id AND mi.show_title = w.show_title AND mi.kind = 'episode'
LEFT JOIN playback_progress pp ON pp.user_id = ? AND pp.item_id = mi.id
WHERE mi.created_at > w.last_watched AND COALESCE(pp.completed, 0) = 0
GROUP BY w.library_id, w.show_title
ORDER BY w.library_id, w.show_title`, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShowNewEpisodes{}
	for rows.Next() {
		var entry ShowNewEpisodes
		if err := rows.Scan(&entry.LibraryID, &entry.ShowTitle, &entry.Count); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (s *Store) NextUnwatchedEpisodesForShows(ctx context.Context, userID int64, shows []ShowProgress, limit int) ([]Item, error) {
	if len(shows) == 0 || limit == 0 {
		return nil, nil
	}
	if limit < 0 {
		limit = len(shows)
	}
	if limit > len(shows) {
		limit = len(shows)
	}
	clauses := make([]string, 0, len(shows))
	args := []any{userID}
	wanted := map[string]bool{}
	showKeys := make([]string, 0, limit)
	for _, show := range shows {
		libraryID := strings.TrimSpace(show.LibraryID)
		showTitle := strings.TrimSpace(show.ShowTitle)
		if libraryID == "" || showTitle == "" {
			continue
		}
		key := showEpisodeKey(libraryID, showTitle)
		if wanted[key] {
			continue
		}
		wanted[key] = true
		showKeys = append(showKeys, key)
		clauses = append(clauses, "(mi.library_id = ? AND mi.show_title = ?)")
		args = append(args, libraryID, showTitle)
	}
	if len(clauses) == 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, itemSelectMI+`
FROM media_items mi
LEFT JOIN playback_progress pp ON pp.user_id = ? AND pp.item_id = mi.id
WHERE mi.kind = 'episode'
AND (`+strings.Join(clauses, " OR ")+`)
AND COALESCE(pp.completed, 0) = 0
ORDER BY mi.library_id, mi.show_title, COALESCE(mi.season_number, 0), COALESCE(mi.episode_number, 0), mi.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	firstByShow := map[string]Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		key := showEpisodeKey(item.LibraryID, item.ShowTitle)
		if !wanted[key] {
			continue
		}
		if _, ok := firstByShow[key]; ok {
			continue
		}
		firstByShow[key] = item
		if len(firstByShow) >= limit || len(firstByShow) >= len(wanted) {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(firstByShow))
	for _, key := range showKeys {
		if item, ok := firstByShow[key]; ok {
			out = append(out, item)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func showEpisodeKey(libraryID, showTitle string) string {
	return libraryID + "\n" + strings.ToLower(strings.TrimSpace(showTitle))
}

func (s *Store) DeleteProgress(ctx context.Context, userID, itemID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM playback_progress WHERE user_id = ? AND item_id = ?`, userID, itemID)
	return err
}

func (s *Store) SaveItemWatchlist(ctx context.Context, userID int64, item Item) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO user_watchlist(user_id, watch_key, kind, item_id, library_id, show_title, updated_at)
VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(user_id, watch_key) DO UPDATE SET
	kind=excluded.kind,
	item_id=excluded.item_id,
	library_id=excluded.library_id,
	show_title=excluded.show_title,
	updated_at=CURRENT_TIMESTAMP`,
		userID, itemWatchKey(item.ID), item.Kind, item.ID, item.LibraryID, nullString(item.ShowTitle))
	return err
}

func (s *Store) DeleteItemWatchlist(ctx context.Context, userID, itemID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_watchlist WHERE user_id = ? AND
 (watch_key = ? OR watch_key = (SELECT 'tmdb:movie/'||tmdb_id FROM media_items WHERE id=? AND kind='movie'))`, userID, itemWatchKey(itemID), itemID)
	return err
}

func (s *Store) SaveShowWatchlist(ctx context.Context, userID int64, libraryID, showTitle string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO user_watchlist(user_id, watch_key, kind, library_id, show_title, updated_at)
VALUES (?, ?, 'show', ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(user_id, watch_key) DO UPDATE SET
	kind=excluded.kind,
	library_id=excluded.library_id,
	show_title=excluded.show_title,
	updated_at=CURRENT_TIMESTAMP`, userID, showWatchKey(libraryID, showTitle), libraryID, showTitle)
	return err
}

func (s *Store) DeleteShowWatchlist(ctx context.Context, userID int64, libraryID, showTitle string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_watchlist WHERE user_id = ? AND
 (watch_key = ? OR watch_key = (SELECT 'tmdb:tv/'||tmdb_id FROM media_shows WHERE library_id=? AND show_title=?))`, userID, showWatchKey(libraryID, showTitle), libraryID, showTitle)
	return err
}

func (s *Store) SaveItemRating(ctx context.Context, userID int64, item Item, rating int) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO user_ratings(user_id, rate_key, kind, item_id, library_id, show_title, rating, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(user_id, rate_key) DO UPDATE SET
	kind=excluded.kind,
	item_id=excluded.item_id,
	library_id=excluded.library_id,
	show_title=excluded.show_title,
	rating=excluded.rating,
	updated_at=CURRENT_TIMESTAMP`,
		userID, itemWatchKey(item.ID), item.Kind, item.ID, item.LibraryID, nullString(item.ShowTitle), rating)
	return err
}

func (s *Store) DeleteItemRating(ctx context.Context, userID, itemID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_ratings WHERE user_id = ? AND rate_key = ?`, userID, itemWatchKey(itemID))
	return err
}

func (s *Store) SaveShowRating(ctx context.Context, userID int64, libraryID, showTitle string, rating int) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO user_ratings(user_id, rate_key, kind, library_id, show_title, rating, updated_at)
VALUES (?, ?, 'show', ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(user_id, rate_key) DO UPDATE SET
	kind=excluded.kind,
	library_id=excluded.library_id,
	show_title=excluded.show_title,
	rating=excluded.rating,
	updated_at=CURRENT_TIMESTAMP`, userID, showWatchKey(libraryID, showTitle), libraryID, showTitle, rating)
	return err
}

func (s *Store) DeleteShowRating(ctx context.Context, userID int64, libraryID, showTitle string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_ratings WHERE user_id = ? AND rate_key = ?`, userID, showWatchKey(libraryID, showTitle))
	return err
}

func (s *Store) SaveItemRecommendationExclusion(ctx context.Context, userID int64, item Item) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO recommendation_exclusions(user_id, exclusion_key, kind, item_id, library_id, show_title, updated_at)
VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(user_id, exclusion_key) DO UPDATE SET
	kind=excluded.kind,
	item_id=excluded.item_id,
	library_id=excluded.library_id,
	show_title=excluded.show_title,
	updated_at=CURRENT_TIMESTAMP`,
		userID, itemWatchKey(item.ID), item.Kind, item.ID, item.LibraryID, nullString(item.ShowTitle))
	return err
}

func (s *Store) DeleteItemRecommendationExclusion(ctx context.Context, userID, itemID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM recommendation_exclusions WHERE user_id = ? AND exclusion_key = ?`, userID, itemWatchKey(itemID))
	return err
}

func (s *Store) SaveShowRecommendationExclusion(ctx context.Context, userID int64, libraryID, showTitle string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO recommendation_exclusions(user_id, exclusion_key, kind, library_id, show_title, updated_at)
VALUES (?, ?, 'show', ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(user_id, exclusion_key) DO UPDATE SET
	kind=excluded.kind,
	library_id=excluded.library_id,
	show_title=excluded.show_title,
	updated_at=CURRENT_TIMESTAMP`, userID, showWatchKey(libraryID, showTitle), libraryID, showTitle)
	return err
}

func (s *Store) DeleteShowRecommendationExclusion(ctx context.Context, userID int64, libraryID, showTitle string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM recommendation_exclusions WHERE user_id = ? AND exclusion_key = ?`, userID, showWatchKey(libraryID, showTitle))
	return err
}

func (s *Store) ListRecommendationExclusionKeys(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT exclusion_key
FROM recommendation_exclusions
WHERE user_id = ?
ORDER BY updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, rows.Err()
}

func (s *Store) ListRecommendationExclusions(ctx context.Context, userID int64) ([]RecommendationExclusion, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT exclusion_key, kind, COALESCE(item_id, 0), COALESCE(library_id, ''),
	COALESCE(show_title, ''), created_at
FROM recommendation_exclusions
WHERE user_id = ?
ORDER BY updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	type storedExclusion struct {
		key, kind, libraryID, showTitle, createdAt string
		itemID                                     int64
	}
	stored := []storedExclusion{}
	for rows.Next() {
		var entry storedExclusion
		if err := rows.Scan(&entry.key, &entry.kind, &entry.itemID, &entry.libraryID, &entry.showTitle, &entry.createdAt); err != nil {
			rows.Close()
			return nil, err
		}
		stored = append(stored, entry)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make([]RecommendationExclusion, 0, len(stored))
	for _, saved := range stored {
		entry := RecommendationExclusion{
			Key:       saved.key,
			Kind:      saved.kind,
			CreatedAt: saved.createdAt,
		}
		if saved.itemID > 0 {
			item, err := s.GetItem(ctx, saved.itemID)
			if err != nil {
				return nil, err
			}
			entry.Item = &item
			entry.Path = item.Path
			entry.SizeBytes = item.SizeBytes
		} else {
			show, err := s.ShowByTitle(ctx, saved.libraryID, saved.showTitle)
			if err == nil {
				entry.Show = &show
			} else if !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			var samplePath string
			if err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(MIN(path), ''), COALESCE(SUM(size_bytes), 0)
FROM media_items
WHERE library_id = ? AND show_title = ? AND kind = 'episode'`,
				saved.libraryID, saved.showTitle).Scan(&samplePath, &entry.SizeBytes); err != nil {
				return nil, err
			}
			if samplePath != "" {
				entry.Path = filepath.Dir(samplePath)
			}
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (s *Store) ListUserRatings(ctx context.Context, userID int64) ([]UserRating, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT kind, COALESCE(item_id, 0), COALESCE(library_id, ''), COALESCE(show_title, ''), rating
FROM user_ratings
WHERE user_id = ?
ORDER BY updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserRating{}
	for rows.Next() {
		var rating UserRating
		if err := rows.Scan(&rating.Kind, &rating.ItemID, &rating.LibraryID, &rating.ShowTitle, &rating.Rating); err != nil {
			return nil, err
		}
		out = append(out, rating)
	}
	return out, rows.Err()
}

func (s *Store) ListWatchlist(ctx context.Context, userID int64, limit int) (Watchlist, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	items, err := s.listWatchlistItems(ctx, userID, limit)
	if err != nil {
		return Watchlist{}, err
	}
	shows, err := s.listWatchlistShows(ctx, userID, limit)
	if err != nil {
		return Watchlist{}, err
	}
	return Watchlist{Items: items, Shows: shows}, nil
}

func (s *Store) listWatchlistItems(ctx context.Context, userID int64, limit int) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, itemSelectMI+`
FROM library_watchlist w
JOIN media_items mi ON mi.id = w.item_id
WHERE w.user_id = ? AND w.item_id IS NOT NULL
ORDER BY w.updated_at DESC
LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) listWatchlistShows(ctx context.Context, userID int64, limit int) ([]ShowSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT mi.library_id,
	COALESCE(mi.show_title, '') AS show_title,
	COALESCE(ms.sort_title, LOWER(COALESCE(mi.show_title, ''))) AS sort_title,
	COALESCE(ms.original_title, CASE WHEN COUNT(DISTINCT NULLIF(mi.original_title, '')) = 1 THEN COALESCE(MAX(NULLIF(mi.original_title, '')), '') ELSE '' END, ''),
	COALESCE(ms.year, MIN(NULLIF(mi.year, 0)), 0),
	COALESCE(MAX(NULLIF(mi.year, 0)), 0),
	COUNT(*),
	COUNT(DISTINCT mi.season_number),
	COALESCE(MIN(CASE WHEN mi.poster_path IS NOT NULL AND mi.poster_path != '' THEN mi.id END), 0),
	COALESCE(MAX(mi.poster_mtime_unix), 0),
	COALESCE(MIN(CASE WHEN mi.backdrop_path IS NOT NULL AND mi.backdrop_path != '' THEN mi.id END), 0),
	COALESCE(MAX(mi.backdrop_mtime_unix), 0),
	-- Every episode of a show points at the same show artwork, so the one
	-- distinct non-null hash in the group is that artwork's. MAX just picks it.
	COALESCE(MAX(CASE WHEN mi.poster_path IS NOT NULL AND mi.poster_path != '' THEN mi.poster_thumbhash END), ''),
	COALESCE(MAX(CASE WHEN mi.backdrop_path IS NOT NULL AND mi.backdrop_path != '' THEN mi.backdrop_thumbhash END), ''),
	COALESCE(ms.overview, MAX(NULLIF(mi.overview, '')), ''),
	COALESCE(ms.genres, MAX(NULLIF(mi.genres, '')), ''),
	COALESCE(ms.rating, MAX(mi.rating), 0),
	COALESCE(ms.premiered, MAX(NULLIF(mi.premiered, '')), ''),
	COALESCE(ms.tmdb_id, ''),
	MAX(w.updated_at)
FROM library_watchlist w
JOIN media_items mi ON mi.library_id = w.library_id AND mi.show_title = w.show_title
LEFT JOIN media_shows ms ON ms.library_id = mi.library_id AND ms.show_title = mi.show_title
WHERE w.user_id = ? AND w.kind = 'show' AND mi.kind = 'episode'
GROUP BY mi.library_id, mi.show_title
ORDER BY MAX(w.updated_at) DESC
LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	shows := []ShowSummary{}
	for rows.Next() {
		var show ShowSummary
		var updatedAt string
		if err := rows.Scan(&show.LibraryID, &show.Title, &show.SortTitle, &show.OriginalTitle, &show.Year, &show.EndYear, &show.EpisodeCount, &show.SeasonCount, &show.PosterItemID, &show.PosterMTimeUnix, &show.BackdropItemID, &show.BackdropMTimeUnix, &show.PosterThumbhash, &show.BackdropThumbhash, &show.Overview, &show.Genres, &show.Rating, &show.Premiered, &show.TMDbID, &updatedAt); err != nil {
			return nil, err
		}
		shows = append(shows, show)
	}
	return shows, rows.Err()
}

func itemWatchKey(itemID int64) string {
	return "item:" + strconv.FormatInt(itemID, 10)
}

func showWatchKey(libraryID, showTitle string) string {
	return "show:" + strings.ToLower(strings.TrimSpace(libraryID)) + ":" + strings.ToLower(strings.TrimSpace(showTitle))
}

func (s *Store) SaveTraktAccount(ctx context.Context, account TraktAccount) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO trakt_accounts(user_id, access_token, refresh_token, expires_at, updated_at)
VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(user_id) DO UPDATE SET
	access_token=excluded.access_token,
	refresh_token=excluded.refresh_token,
	expires_at=excluded.expires_at,
	updated_at=CURRENT_TIMESTAMP`, account.UserID, account.AccessToken, account.RefreshToken, account.ExpiresAt)
	return err
}

func (s *Store) TraktAccount(ctx context.Context, userID int64) (TraktAccount, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT user_id, access_token, refresh_token, expires_at, created_at, updated_at
FROM trakt_accounts
WHERE user_id = ?`, userID)
	var account TraktAccount
	err := row.Scan(&account.UserID, &account.AccessToken, &account.RefreshToken, &account.ExpiresAt, &account.CreatedAt, &account.UpdatedAt)
	return account, err
}

// TraktLinkedUsers lists the users with a linked Trakt account, so background
// work has somewhere to start from — everything else here is driven by a
// request that already knows whose account it is.
func (s *Store) TraktLinkedUsers(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT user_id FROM trakt_accounts ORDER BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			return nil, err
		}
		out = append(out, userID)
	}
	return out, rows.Err()
}

func (s *Store) DeleteTraktAccount(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM trakt_accounts WHERE user_id = ?`, userID)
	return err
}

func scanProgress(row rowScanner) (PlaybackProgress, error) {
	var progress PlaybackProgress
	var completed int
	err := row.Scan(&progress.ItemID, &progress.PositionMS, &progress.DurationMS, &completed, &progress.UpdatedAt)
	progress.Completed = completed != 0
	return progress, err
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullableInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullableInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullableFloat(v float64) any {
	if v == 0 {
		return nil
	}
	return v
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func splitGenreList(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == '/' || r == '|' || r == ';'
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

// HomeLayout returns the stored home layout document for a user. The empty
// string means the user never customised it and should get the built-in
// default.
func (s *Store) HomeLayout(ctx context.Context, userID int64) (string, error) {
	var doc string
	err := s.db.QueryRowContext(ctx, `SELECT sections_json FROM home_layouts WHERE user_id = ?`, userID).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return doc, nil
}

func (s *Store) SaveHomeLayout(ctx context.Context, userID int64, doc string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO home_layouts(user_id, sections_json)
VALUES (?, ?)
ON CONFLICT(user_id) DO UPDATE SET
	sections_json = excluded.sections_json,
	updated_at = CURRENT_TIMESTAMP`, userID, doc)
	return err
}

func (s *Store) DeleteHomeLayout(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM home_layouts WHERE user_id = ?`, userID)
	return err
}

// RecentEpisodesForShows returns the newest unwatched episodes of the given
// shows, newest file first. The show set is passed in rather than derived with
// a correlated subquery — matching (library_id, show_title) per row is what
// made the seen filter quadratic.
func (s *Store) RecentEpisodesForShows(ctx context.Context, userID int64, shows []ShowProgress, limit int) ([]Item, error) {
	if len(shows) == 0 || limit <= 0 {
		return nil, nil
	}
	clauses := make([]string, 0, len(shows))
	args := []any{userID}
	seen := map[string]bool{}
	for _, show := range shows {
		libraryID := strings.TrimSpace(show.LibraryID)
		showTitle := strings.TrimSpace(show.ShowTitle)
		if libraryID == "" || showTitle == "" {
			continue
		}
		key := showEpisodeKey(libraryID, showTitle)
		if seen[key] {
			continue
		}
		seen[key] = true
		clauses = append(clauses, "(mi.library_id = ? AND mi.show_title = ?)")
		args = append(args, libraryID, showTitle)
	}
	if len(clauses) == 0 {
		return nil, nil
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, itemSelectMI+`
FROM media_items mi
LEFT JOIN playback_progress pp ON pp.user_id = ? AND pp.item_id = mi.id
WHERE mi.kind = 'episode'
AND (`+strings.Join(clauses, " OR ")+`)
AND COALESCE(pp.completed, 0) = 0
ORDER BY mi.mtime_unix DESC, mi.id DESC
LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListWatchlistItemsByAge returns watchlisted movies oldest first — what has
// been waiting longest rather than what was added last.
func (s *Store) ListWatchlistItemsByAge(ctx context.Context, userID int64, limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 24
	}
	rows, err := s.db.QueryContext(ctx, itemSelectMI+`
FROM library_watchlist w
JOIN media_items mi ON mi.id = w.item_id
LEFT JOIN playback_progress pp ON pp.user_id = ? AND pp.item_id = mi.id
WHERE w.user_id = ? AND w.item_id IS NOT NULL
AND COALESCE(pp.completed, 0) = 0
ORDER BY w.created_at, w.updated_at
LIMIT ?`, userID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListFacetValues returns the distinct values of one filterable column, most
// common first, so a picker can offer them instead of asking a remote control
// to spell "Vereinigtes Königreich". Multi-valued columns (studios, countries)
// are split the same way genres are.
func (s *Store) ListFacetValues(ctx context.Context, libraryID, facet string, limit int) ([]string, error) {
	column := ""
	split := true
	switch facet {
	case "studio":
		column = "studios"
	case "country":
		column = "countries"
	case "certificate":
		column = "official_rating"
		split = false
	default:
		return []string{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT COALESCE(`+column+`, '')
FROM media_items
WHERE (? = '' OR library_id = ?)
AND `+column+` IS NOT NULL AND `+column+` != ''`, libraryID, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		if !split {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				counts[trimmed]++
			}
			continue
		}
		for _, part := range splitGenreList(value) {
			counts[part]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(counts))
	for value := range counts {
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool {
		if counts[out[i]] != counts[out[j]] {
			return counts[out[i]] > counts[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// What popcorn has told Trakt is collected, so a later sync can take back its
// own entries — and only its own — when the file is gone.
func (s *Store) TraktCollectionEntries(ctx context.Context, userID int64) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT entry_key, payload_json FROM trakt_collection_entries WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, payload string
		if err := rows.Scan(&key, &payload); err != nil {
			return nil, err
		}
		out[key] = payload
	}
	return out, rows.Err()
}

func (s *Store) SaveTraktCollectionEntries(ctx context.Context, userID int64, entries map[string]string, kinds map[string]string) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO trakt_collection_entries(user_id, entry_key, kind, payload_json)
VALUES (?, ?, ?, ?)
ON CONFLICT(user_id, entry_key) DO UPDATE SET
	payload_json = excluded.payload_json,
	synced_at = CURRENT_TIMESTAMP`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for key, payload := range entries {
		if _, err := stmt.ExecContext(ctx, userID, key, kinds[key], payload); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteTraktCollectionEntries(ctx context.Context, userID int64, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `DELETE FROM trakt_collection_entries WHERE user_id = ? AND entry_key = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, key := range keys {
		if _, err := stmt.ExecContext(ctx, userID, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TMDbTitle is what a title looks like when popcorn does not have the file:
// enough to show a cover and say what it is about.
type TMDbTitle struct {
	Kind         string
	TMDbID       int
	Title        string
	Overview     string
	PosterPath   string
	BackdropPath string
	Rating       float64
	Runtime      int
	Genres       string
}

func (s *Store) TMDbTitles(ctx context.Context, kind string, ids []int) (map[int]TMDbTitle, error) {
	out := map[int]TMDbTitle{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+1)
	args = append(args, kind)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT kind, tmdb_id, COALESCE(title, ''), COALESCE(overview, ''), COALESCE(poster_path, ''), COALESCE(backdrop_path, ''), COALESCE(rating, 0), COALESCE(runtime, 0), COALESCE(genres, '')
FROM tmdb_titles
WHERE kind = ? AND tmdb_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var title TMDbTitle
		if err := rows.Scan(&title.Kind, &title.TMDbID, &title.Title, &title.Overview, &title.PosterPath, &title.BackdropPath, &title.Rating, &title.Runtime, &title.Genres); err != nil {
			return nil, err
		}
		out[title.TMDbID] = title
	}
	return out, rows.Err()
}

func (s *Store) SaveTMDbTitle(ctx context.Context, title TMDbTitle) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO tmdb_titles(kind, tmdb_id, title, overview, poster_path, backdrop_path, rating, runtime, genres)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(kind, tmdb_id) DO UPDATE SET
	title = excluded.title,
	overview = excluded.overview,
	poster_path = excluded.poster_path,
	backdrop_path = excluded.backdrop_path,
	rating = excluded.rating,
	runtime = excluded.runtime,
	genres = excluded.genres,
	fetched_at = CURRENT_TIMESTAMP`,
		title.Kind, title.TMDbID, title.Title, title.Overview, title.PosterPath, title.BackdropPath, title.Rating, title.Runtime, title.Genres)
	return err
}

// TMDbTitleTranslation stores localized title/overview/genres per (kind, tmdb_id, lang).
type TMDbTitleTranslation struct {
	Title    string
	Overview string
	Genres   string
}

func (s *Store) TMDbTitleTranslations(ctx context.Context, kind, lang string, ids []int) (map[int]TMDbTitleTranslation, error) {
	out := map[int]TMDbTitleTranslation{}
	if len(ids) == 0 || strings.TrimSpace(lang) == "" {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+2)
	args = append(args, kind, lang)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT tmdb_id, COALESCE(title, ''), COALESCE(overview, ''), COALESCE(genres, '')
FROM tmdb_title_translations
WHERE kind = ? AND lang = ? AND tmdb_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var tr TMDbTitleTranslation
		if err := rows.Scan(&id, &tr.Title, &tr.Overview, &tr.Genres); err != nil {
			return nil, err
		}
		out[id] = tr
	}
	return out, rows.Err()
}

func (s *Store) SaveTMDbTitleTranslation(ctx context.Context, kind string, tmdbID int, lang string, tr TMDbTitleTranslation) error {
	if strings.TrimSpace(lang) == "" || tmdbID <= 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO tmdb_title_translations(kind, tmdb_id, lang, title, overview, genres)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(kind, tmdb_id, lang) DO UPDATE SET
	title = excluded.title,
	overview = excluded.overview,
	genres = excluded.genres,
	fetched_at = CURRENT_TIMESTAMP`,
		kind, tmdbID, lang, tr.Title, tr.Overview, tr.Genres)
	return err
}

// OwnershipMovie is a slim movie projection used to check whether a title is
// already in the library without loading full media_items rows.
type OwnershipMovie struct {
	ID            int64
	Title         string
	OriginalTitle string
	Year          int
	TMDbID        string
	IMDbID        string
}

// OwnershipShowSeason is a slim (show, season) projection from episodes.
type OwnershipShowSeason struct {
	ShowTitle     string
	OriginalTitle string
	SeasonNumber  int
	TMDbID        string
}

// OwnershipShow is a slim show projection from media_shows.
type OwnershipShow struct {
	IMDbID, TMDbID, TVDbID string
	ShowTitle              string
	OriginalTitle          string
}

// LibraryOwnership holds lightweight DB projections for fast ownership checks
// (e.g. request reconciliation and TMDb search annotation).
type LibraryOwnership struct {
	Movies      []OwnershipMovie
	ShowSeasons []OwnershipShowSeason
	Shows       []OwnershipShow
}

// ItemsStamp returns a fast (count, maxID) fingerprint over media_items so
// in-memory ownership caches can detect any DB insertion or deletion in <0.1ms.
func (s *Store) ItemsStamp(ctx context.Context) (count int64, maxID int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(id), 0) FROM media_items`).Scan(&count, &maxID)
	return count, maxID, err
}

// LibraryOwnership loads slim movie and show/season projections directly from
// SQLite without scanning full media_items metadata or sorting.
func (s *Store) LibraryOwnership(ctx context.Context) (LibraryOwnership, error) {
	var out LibraryOwnership

	mRows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(title, ''), COALESCE(original_title, ''), COALESCE(year, 0),
		       COALESCE(tmdb_id, ''), COALESCE(imdb_id, '')
		FROM media_items
		WHERE kind = 'movie'`)
	if err != nil {
		return out, err
	}
	for mRows.Next() {
		var m OwnershipMovie
		if err := mRows.Scan(&m.ID, &m.Title, &m.OriginalTitle, &m.Year, &m.TMDbID, &m.IMDbID); err != nil {
			mRows.Close()
			return out, err
		}
		out.Movies = append(out.Movies, m)
	}
	if err := mRows.Err(); err != nil {
		mRows.Close()
		return out, err
	}
	mRows.Close()

	eRows, err := s.db.QueryContext(ctx, `
		SELECT i.show_title,COALESCE(s.original_title,''),COALESCE(i.season_number,0),COALESCE(s.tmdb_id,'')
 FROM media_items i LEFT JOIN media_shows s ON s.library_id=i.library_id AND s.show_title=i.show_title
 WHERE i.kind='episode' AND i.show_title IS NOT NULL GROUP BY i.library_id,i.show_title,i.season_number`)
	if err != nil {
		return out, err
	}
	for eRows.Next() {
		var ss OwnershipShowSeason
		if err := eRows.Scan(&ss.ShowTitle, &ss.OriginalTitle, &ss.SeasonNumber, &ss.TMDbID); err != nil {
			eRows.Close()
			return out, err
		}
		out.ShowSeasons = append(out.ShowSeasons, ss)
	}
	if err := eRows.Err(); err != nil {
		eRows.Close()
		return out, err
	}
	eRows.Close()

	out.Shows, err = s.OwnershipShows(ctx)
	return out, err
}

func (s *Store) OwnershipShows(ctx context.Context) ([]OwnershipShow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT show_title,COALESCE(original_title,''),imdb_id,COALESCE(tmdb_id,''),tvdb_id FROM media_shows`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var shows []OwnershipShow
	for rows.Next() {
		var sh OwnershipShow
		if err := rows.Scan(&sh.ShowTitle, &sh.OriginalTitle, &sh.IMDbID, &sh.TMDbID, &sh.TVDbID); err != nil {
			return nil, err
		}
		shows = append(shows, sh)
	}
	return shows, rows.Err()
}

// and, where the NFO has one, the original title. A German library files Fringe
// as "Fringe - Grenzfälle des FBI", so a source that says "Fringe" has to match
// on more than string equality.
func (s *Store) ShowTitleIndex(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT LOWER(TRIM(COALESCE(show_title, '')))
FROM media_items
WHERE kind = 'episode' AND COALESCE(show_title, '') != ''
UNION
SELECT DISTINCT LOWER(TRIM(COALESCE(original_title, '')))
FROM media_shows
WHERE COALESCE(original_title, '') != ''
UNION
SELECT DISTINCT LOWER(TRIM(COALESCE(show_title, '')))
FROM media_shows
WHERE COALESCE(show_title, '') != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, err
		}
		if title != "" {
			out[title] = true
		}
	}
	return out, rows.Err()
}

// A rendered Trakt list as popcorn last saw it. Kept on disk so a restart does
// not send everyone back to the network, and served while a refresh runs.
type TraktLiveCacheEntry struct {
	Payload   string
	FetchedAt time.Time
}

func (s *Store) TraktLiveCache(ctx context.Context, userID int64, name string) (TraktLiveCacheEntry, bool, error) {
	var payload, fetched string
	err := s.db.QueryRowContext(ctx, `
SELECT payload_json, fetched_at FROM trakt_live_cache WHERE user_id = ? AND name = ?`, userID, name).Scan(&payload, &fetched)
	if errors.Is(err, sql.ErrNoRows) {
		return TraktLiveCacheEntry{}, false, nil
	}
	if err != nil {
		return TraktLiveCacheEntry{}, false, err
	}
	at, parseErr := time.Parse("2006-01-02 15:04:05", fetched)
	if parseErr != nil {
		at, _ = time.Parse(time.RFC3339, fetched)
	}
	return TraktLiveCacheEntry{Payload: payload, FetchedAt: at.UTC()}, true, nil
}

func (s *Store) SaveTraktLiveCache(ctx context.Context, userID int64, name, payload string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO trakt_live_cache(user_id, name, payload_json)
VALUES (?, ?, ?)
ON CONFLICT(user_id, name) DO UPDATE SET
	payload_json = excluded.payload_json,
	fetched_at = CURRENT_TIMESTAMP`, userID, name, payload)
	return err
}

// TraktLiveCacheNames lists what has been cached for a user, so a refresh can
// renew exactly the lists that are actually looked at.
func (s *Store) TraktLiveCacheNames(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM trakt_live_cache WHERE user_id = ? ORDER BY name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// IMDbRating is what the outside world thinks of a title popcorn does not have
// a file for. Keyed by IMDb id, because that is the only handle such a title
// reliably carries.
type IMDbRating struct {
	IMDbID         string
	Rating         float64
	RottenTomatoes int
	Metacritic     int
}

func (s *Store) IMDbRatings(ctx context.Context, ids []string) (map[string]IMDbRating, error) {
	out := map[string]IMDbRating{}
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, strings.ToLower(id))
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT imdb_id, COALESCE(rating, 0), COALESCE(rotten_tomatoes, 0), COALESCE(metacritic, 0)
FROM imdb_ratings WHERE imdb_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rating IMDbRating
		if err := rows.Scan(&rating.IMDbID, &rating.Rating, &rating.RottenTomatoes, &rating.Metacritic); err != nil {
			return nil, err
		}
		out[rating.IMDbID] = rating
	}
	return out, rows.Err()
}

func (s *Store) SaveIMDbRating(ctx context.Context, rating IMDbRating) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO imdb_ratings(imdb_id, rating, rotten_tomatoes, metacritic)
VALUES (?, ?, ?, ?)
ON CONFLICT(imdb_id) DO UPDATE SET
	rating = excluded.rating,
	rotten_tomatoes = excluded.rotten_tomatoes,
	metacritic = excluded.metacritic,
	fetched_at = CURRENT_TIMESTAMP`,
		strings.ToLower(rating.IMDbID), rating.Rating, rating.RottenTomatoes, rating.Metacritic)
	return err
}

func (s *Store) ShowIDs(ctx context.Context, library, title string) (imdb, tmdb, tvdb string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT imdb_id,COALESCE(tmdb_id,''),tvdb_id FROM media_shows WHERE library_id=? AND show_title=?`, library, title).Scan(&imdb, &tmdb, &tvdb)
	return
}
func (s *Store) SourceRatings(ctx context.Context, id int64) (SourceRatings, error) {
	var result SourceRatings
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(source_ratings,'{}') FROM media_items WHERE id=?`, id).Scan(&raw); err != nil {
		return result, err
	}
	err := json.Unmarshal([]byte(raw), &result)
	return result, err
}

// RenameShowTx moves the title-based foreign keys together, preserving
// episode IDs, playback history and per-user references.
func RenameShowTx(ctx context.Context, tx *sql.Tx, library, oldTitle, newTitle string) error {
	var occupied bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM media_items WHERE library_id=? AND show_title=?)`, library, newTitle).Scan(&occupied); err != nil {
		return err
	}
	if occupied {
		return errors.New("a show with that title already exists in this library")
	}
	for _, table := range []string{"media_shows", "media_items", "media_seasons", "media_actors"} {
		if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET show_title=? WHERE library_id=? AND show_title=?", newTitle, library, oldTitle); err != nil {
			return err
		}
	}
	for table, key := range map[string]string{"user_watchlist": "watch_key", "user_ratings": "rate_key", "recommendation_exclusions": "exclusion_key"} {
		if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET show_title=?, "+key+"=? WHERE library_id=? AND "+key+"=?", newTitle, showWatchKey(library, newTitle), library, showWatchKey(library, oldTitle)); err != nil {
			return err
		}
	}
	return nil
}
