package organizer

import (
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"io"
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

// A multi-episode file has consecutive XML roots. Keep offsets so comments,
// unknown attributes and any unrecognized episodes survive the edit.
type episodePart struct{ number, start, end int }

func episodeParts(raw string, ep episodeRef) ([]episodePart, error) {
	if strings.TrimSpace(raw) == "" {
		end := ep.episode
		if season, first, last, _, ok := ParseEpisode(filepath.Base(ep.video)); ok && season == ep.season && first == ep.episode && last > first {
			end = last
		}
		var parts []episodePart
		for i := ep.episode; i <= end; i++ {
			parts = append(parts, episodePart{number: i})
		}
		return parts, nil
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	var parts []episodePart
	for {
		start := int(dec.InputOffset())
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if text, ok := tok.(xml.CharData); ok && strings.TrimSpace(string(text)) != "" {
			return nil, errors.New("unexpected text outside episode XML")
		}
		elem, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if elem.Name.Local != "episodedetails" {
			return nil, errors.New("unexpected episode document")
		}
		var identity struct {
			Season *int `xml:"season"`
			Number *int `xml:"episode"`
		}
		if err := dec.DecodeElement(&identity, &elem); err != nil {
			return nil, err
		}
		if identity.Season != nil && *identity.Season != ep.season {
			return nil, errors.New("episode season differs from index")
		}
		number := -1
		if identity.Number != nil {
			number = *identity.Number
		}
		parts = append(parts, episodePart{number, start, int(dec.InputOffset())})
	}
	if len(parts) == 0 {
		return nil, errors.New("missing episode document")
	}
	if len(parts) == 1 && parts[0].number < 0 {
		parts[0].number = ep.episode
	}
	seen := map[int]bool{}
	for _, p := range parts {
		if p.number < 0 || seen[p.number] {
			return nil, errors.New("ambiguous multi-episode NFO")
		}
		seen[p.number] = true
	}
	return parts, nil
}

func patchEpisode(doc string, epData tmdbEpisode, showTitle string) string {
	if strings.TrimSpace(epData.Name) != "" {
		doc = patchXMLSingleTag(doc, "episodedetails", "title", epData.Name)
	}
	if showTitle != "" {
		doc = patchXMLSingleTag(doc, "episodedetails", "showtitle", showTitle)
	}
	if strings.TrimSpace(epData.Overview) != "" {
		doc = patchXMLSingleTag(doc, "episodedetails", "plot", epData.Overview)
	}
	if epData.AirDate != "" {
		doc = patchXMLSingleTag(doc, "episodedetails", "aired", epData.AirDate)
		doc = patchXMLSingleTag(doc, "episodedetails", "premiered", epData.AirDate)
	}
	if epData.Runtime > 0 {
		doc = patchXMLSingleTag(doc, "episodedetails", "runtime", strconv.Itoa(epData.Runtime))
	}
	directors, writers := crewNames(epData.Crew)
	if len(directors) > 0 {
		doc = patchXMLListTag(doc, "episodedetails", "director", directors)
	}
	if len(writers) > 0 {
		doc = patchXMLListTag(doc, "episodedetails", "credits", writers)
	}
	if epData.ID > 0 {
		doc = patchXMLSingleTag(doc, "episodedetails", "tmdbid", strconv.Itoa(epData.ID))
		doc = patchXMLUniqueID(doc, "episodedetails", "tmdb", strconv.Itoa(epData.ID))
	}
	if epData.TVDbID > 0 {
		doc = patchXMLUniqueID(doc, "episodedetails", "tvdb", strconv.Itoa(epData.TVDbID))
	}
	if epData.VoteCount > 0 {
		doc, _ = setRating(doc, reTMDbBlock, "themoviedb", &ratingValue{Value: epData.VoteAverage, Votes: epData.VoteCount})
	}
	return doc
}
