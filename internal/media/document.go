package media

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"path/filepath"
	"strconv"
	"strings"
)

// Document decodes scanner fields before the SQLite writer lock is held.
type Document struct{ nfoMovie }

func ParseDocument(raw string) (Document, error) {
	var doc nfoMovie
	if err := xml.Unmarshal([]byte(raw), &doc); err != nil {
		return Document{}, err
	}
	doc.Rating = bestRating(doc.Rating, doc.Ratings)
	return Document{doc}, nil
}

// IndexTitleTx indexes ratings and cast from a movie or series document.
// A series is identified by its representative episode.
func (doc Document) IndexTitleTx(ctx context.Context, tx *sql.Tx, item Item, cast bool) error {
	rating := doc.Rating
	if item.Kind == "episode" {
		if _, err := tx.ExecContext(ctx, "UPDATE media_shows SET rating=? WHERE library_id=? AND show_title=?", nullableFloat(rating), item.LibraryID, item.ShowTitle); err != nil {
			return err
		}
		if cast {
			return replaceActorsTx(ctx, tx, "show", 0, item.LibraryID, item.ShowTitle, 0, actorsFromNFO(doc.Actors))
		}
		return nil
	}
	ratings, err := json.Marshal(doc.sourceRatings())
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE media_items SET rating=?,source_ratings=? WHERE id=? AND path=?", nullableFloat(rating), string(ratings), item.ID, item.Path)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return nil
	}
	if cast {
		return replaceActorsTx(ctx, tx, "item", item.ID, item.LibraryID, "", 0, actorsFromNFO(doc.Actors))
	}
	return nil
}

// RememberEpisodeTx keeps the original document for lossless offline patching.
// The scanner never replaces a pending or conflicted revision.
func RememberEpisodeTx(ctx context.Context, tx *sql.Tx, id int64, library, video, path, raw string) error {
	key := "e:" + strconv.FormatInt(id, 10)
	_, err := tx.ExecContext(ctx, `INSERT INTO studio_metadata(title_id,library_id,media_path,path,detail,xml,base_xml)
 VALUES(?,?,?,?,json_object('title',json_object('id',?,'itemId',?,'libraryId',?,'kind','episode','dir',?),'nfoPath',?,'hasNfo',json(?)),?,?)
 ON CONFLICT(title_id) DO UPDATE SET library_id=excluded.library_id,media_path=excluded.media_path,path=excluded.path,
 detail=excluded.detail,xml=excluded.xml,base_xml=excluded.xml,revision=revision+1
 WHERE state='synced' AND (xml<>excluded.xml OR path<>excluded.path OR library_id<>excluded.library_id OR media_path<>excluded.media_path)`,
		key, library, video, path, key, id, library, filepath.Dir(video), path, strconv.FormatBool(raw != ""), raw, raw)
	return err
}

// IndexEpisodeTx indexes the first document of a multi-episode file just as the scanner does.
func (doc Document) IndexEpisodeTx(ctx context.Context, tx *sql.Tx, it Item) error {
	ratings, err := json.Marshal(doc.sourceRatings())
	if err != nil {
		return err
	}
	title := firstNonEmpty(doc.Title, it.EpisodeTitle, it.Title)
	_, err = tx.ExecContext(ctx, `UPDATE media_items SET title=?,episode_title=?,sort_title=?,overview=?,premiered=?,directors=?,writers=?,imdb_id=?,tmdb_id=?,tvdb_id=?,rating=?,source_ratings=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND library_id=? AND path=? AND kind='episode'`,
		title, title, sortKey(title), firstNonEmpty(doc.Plot, doc.Outline), firstNonEmpty(doc.Premiered, doc.Released), strings.Join(cleanNFOText(doc.Directors), ", "), strings.Join(cleanNFOText(doc.Credits), ", "), doc.imdbID(), doc.tmdbID(), doc.tvdbID(), nullableFloat(doc.Rating), string(ratings), it.ID, it.LibraryID, it.Path)
	return err
}
