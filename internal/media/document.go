package media

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
)

// UpdateDocumentTx indexes the ratings and cast from a staged XML document
// in the same transaction as the editable fields. It performs no file I/O.
func UpdateDocumentTx(ctx context.Context, tx *sql.Tx, item Item, raw string, cast bool) error {
	var doc nfoMovie
	if err := xml.Unmarshal([]byte(raw), &doc); err != nil {
		return err
	}
	rating := bestRating(doc.Rating, doc.Ratings)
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
