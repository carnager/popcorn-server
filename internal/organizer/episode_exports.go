package organizer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"popcorn/internal/media"
)

func episodeKey(id int64) string { return "e:" + strconv.FormatInt(id, 10) }

// Older libraries may not yet have an indexed episode document. Import it
// once, distinguishing an absent sidecar from an inaccessible media root.
func (s *Service) episodeInput(ctx context.Context, show *upkeepTitle, ep episodeRef) (*upkeepTitle, StudioTitleDetail, string, error) {
	id := episodeKey(ep.itemID)
	t := &upkeepTitle{lib: show.lib, dir: filepath.Dir(ep.video), nfo: nfoFor(ep.video), item: media.Item{ID: ep.itemID, LibraryID: show.lib.ID, Kind: "episode", Path: ep.video}}
	t.ID, t.Kind = id, "episode"
	d, raw, err := s.savedDetail(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err = os.Stat(ep.video); err != nil {
			return t, d, "", err
		}
		var b []byte
		b, err = os.ReadFile(t.nfo)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return t, d, "", err
		}
		d.Title = StudioTitle{ID: id, ItemID: ep.itemID, LibraryID: show.lib.ID, Dir: t.dir, Kind: "episode"}
		d.NFOPath = t.nfo
		d.HasNFO = len(b) > 0
		if err = s.rememberDetail(ctx, t, d, string(b), -1); err != nil {
			return t, d, "", err
		}
		d, raw, err = s.savedDetail(ctx, id)
	}
	if err != nil {
		return t, d, "", err
	}
	if d.Title.LibraryID != show.lib.ID || d.Title.ItemID != ep.itemID || !strings.EqualFold(d.NFOPath, t.nfo) {
		return t, d, "", ErrStaleMetadata
	}
	t.nfo = d.NFOPath
	return t, d, raw, nil
}

// Overlay only changed episode documents. Do not fetch the complete XML or
// reserialize an entire show every time an individual episode is exported.
func (s *Service) overlayEpisodes(ctx context.Context, d *StudioTitleDetail) error {
	if d.Title.Kind != "tv" || len(d.Seasons) == 0 {
		return nil
	}
	prefix := d.Title.Dir + string(filepath.Separator)
	rows, err := s.db.QueryContext(ctx, `SELECT title_id,state,message,json_extract(CAST(detail AS TEXT),'$.title.title'),xml<>''
 FROM studio_metadata WHERE library_id=? AND media_path>=? AND media_path<? AND title_id LIKE 'e:%' AND revision>0`, d.Title.LibraryID, prefix, d.Title.Dir+string(filepath.Separator+1))
	if err != nil {
		return err
	}
	defer rows.Close()
	eps := map[string]*StudioEpisode{}
	for _, season := range d.Seasons {
		for i := range season.Episodes {
			e := &season.Episodes[i]
			eps[episodeKey(e.ID)] = e
		}
	}
	for rows.Next() {
		var id, state, msg string
		var title sql.NullString
		var present bool
		if err := rows.Scan(&id, &state, &msg, &title, &present); err != nil {
			return err
		}
		if e := eps[id]; e != nil {
			if title.String != "" {
				e.Title = title.String
			}
			e.ExportState, e.ExportError = s.visibleExportState(d.Title.LibraryID, state), msg
			if state == "synced" {
				e.HasNFO = present
			}
		}
	}
	return rows.Err()
}
