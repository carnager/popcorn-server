package organizer

import (
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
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

// Episode metadata uses the same revision and export queue as a show, but
// never exposes show-wide operations such as rename or artwork deletion.
func (s *Service) editableEpisode(ctx context.Context, id string) (*upkeepTitle, StudioTitleDetail, string, error) {
	t, _, err := s.resolveDocument(ctx, id)
	if err != nil {
		return nil, StudioTitleDetail{}, "", err
	}
	it := t.item
	ep := episodeRef{it.SeasonNumber, it.EpisodeNumber, it.Path, it.ID}
	target, d, raw, err := s.episodeInput(ctx, t, ep)
	if err != nil {
		return nil, d, "", err
	}
	target.item = it
	parts, err := episodeParts(raw, ep)
	if err != nil {
		return nil, d, "", err
	}
	if parts[0].number != ep.episode {
		return nil, d, "", errors.New("episode number differs from index")
	}
	d.MultiEpisode = len(parts) > 1
	if strings.TrimSpace(raw) != "" {
		var ok bool
		d.NFO, ok = parseStudioNFO([]byte(raw), target.dir, nil)
		if !ok {
			return nil, d, "", errors.New("invalid episode metadata")
		}
	} else {
		d.NFO.Plot = it.Overview
		d.NFO.Premiered = it.Premiered
		d.NFO.Runtime = int((it.DurationMS + 30000) / 60000)
	}
	if d.NFO.Title == "" {
		d.NFO.Title = it.EpisodeTitle
	}
	if d.NFO.Title == "" {
		d.NFO.Title = it.Title
	}
	d.Title.Title = d.NFO.Title
	d.Title.Width, d.Title.Height, d.Title.VideoCodec, d.Title.AudioCodec, d.Title.SizeBytes = it.Width, it.Height, it.VideoCodec, it.AudioCodec, it.SizeBytes
	return target, d, raw, nil
}

func (s *Service) saveEpisode(ctx context.Context, id string, in StudioNFO, expected *int64) (StudioTitleDetail, error) {
	t, d, raw, err := s.editableEpisode(ctx, id)
	if err != nil {
		return d, err
	}
	if expected == nil || *expected != d.Revision {
		return d, ErrStaleMetadata
	}
	if d.MultiEpisode {
		return d, errors.New("editing multi-episode files is not supported")
	}
	if strings.TrimSpace(in.Title) == "" || in.Runtime < 0 {
		return d, errors.New("enter an episode title and a valid runtime")
	}
	if d.ExportState == "conflict" {
		return d, errors.New("review the episode NFO conflict before editing")
	}
	const root = "episodedetails"
	create := strings.TrimSpace(raw) == ""
	if create {
		raw = "<episodedetails>\n</episodedetails>\n"
		raw = patchXMLSingleTag(raw, root, "season", strconv.Itoa(t.item.SeasonNumber))
		raw = patchXMLSingleTag(raw, root, "episode", strconv.Itoa(t.item.EpisodeNumber))
		raw = patchXMLSingleTag(raw, root, "showtitle", t.item.ShowTitle)
	}
	if create || in.Title != d.NFO.Title {
		raw = patchXMLSingleTag(raw, root, "title", strings.TrimSpace(in.Title))
	}
	if create || in.Plot != d.NFO.Plot {
		raw = patchXMLSingleTag(raw, root, "plot", strings.TrimSpace(in.Plot))
	}
	if create || in.Premiered != d.NFO.Premiered || (in.Premiered != "" && !strings.Contains(raw, "<premiered>")) {
		raw = patchXMLSingleTag(raw, root, "aired", strings.TrimSpace(in.Premiered))
		raw = patchXMLSingleTag(raw, root, "premiered", strings.TrimSpace(in.Premiered))
	}
	if create || in.Runtime != d.NFO.Runtime {
		runtime := ""
		if in.Runtime > 0 {
			runtime = strconv.Itoa(in.Runtime)
		}
		raw = patchXMLSingleTag(raw, root, "runtime", runtime)
	}
	if !slices.Equal(in.Directors, d.NFO.Directors) {
		raw = patchXMLListTag(raw, root, "director", in.Directors)
	}
	if !slices.Equal(in.Writers, d.NFO.Writers) {
		raw = patchXMLListTag(raw, root, "credits", in.Writers)
	}
	return s.commitDocument(ctx, t, d, raw, nil, false)
}
