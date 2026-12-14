package organizer

import (
	"bufio"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// IMDb's own daily export of every rating. Free for personal use, no key.
var imdbRatingsURL = "https://datasets.imdbws.com/title.ratings.tsv.gz"

type ratingValue struct {
	Value float64
	Votes int
}

func downloadIMDbRatings(ctx context.Context) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imdbRatingsURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("IMDb: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// parseIMDbRatings keeps only the ids the library uses.
func parseIMDbRatings(r io.Reader, wanted map[string]bool) (map[string]ratingValue, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("IMDb file: %w", err)
	}
	defer gz.Close()
	out := make(map[string]ratingValue, len(wanted))
	sc := bufio.NewScanner(gz)
	lines := 0
	for sc.Scan() {
		lines++
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 3 || !wanted[f[0]] {
			continue
		}
		v, err1 := strconv.ParseFloat(f[1], 64)
		n, err2 := strconv.Atoi(f[2])
		if err1 == nil && err2 == nil {
			out[f[0]] = ratingValue{v, n}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("IMDb file: %w", err)
	}
	if lines < 2 {
		return nil, fmt.Errorf("IMDb file is empty")
	}
	return out, nil
}

var (
	reNFODoc    = regexp.MustCompile(`(?s)<episodedetails\b.*?</episodedetails>`)
	reIMDbID    = regexp.MustCompile(`(?i)<uniqueid\b[^>]*\btype="imdb"[^>]*>\s*(tt\d+)|<imdbid>\s*(tt\d+)|<id>\s*(tt\d+)`)
	reNFOSeason = regexp.MustCompile(`<season>\s*(\d+)`)
	reNFOEp     = regexp.MustCompile(`<episode>\s*(\d+)`)
	reValue     = regexp.MustCompile(`<value>\s*([^<]*?)\s*</value>`)
	reVotes     = regexp.MustCompile(`<votes>\s*[^<]*?\s*</votes>`)
	reIMDbBlock = regexp.MustCompile(`(?s)<rating\b[^>]*\bname="imdb"[^>]*>.*?</rating>`)
	reTMDbBlock = regexp.MustCompile(`(?s)<rating\b[^>]*\bname="(?:themoviedb|tmdb)"[^>]*>.*?</rating>`)
)

func docIMDb(doc string) string {
	m := reIMDbID.FindStringSubmatch(doc)
	for _, v := range m[min(1, len(m)):] {
		if v != "" {
			return v
		}
	}
	return ""
}

// setRating changes one source's value and votes and nothing else. Votes alone
// moving is not worth rewriting a file: the shown rating is what matters.
func setRating(doc string, block *regexp.Regexp, name string, v *ratingValue) (string, bool) {
	if v == nil || v.Value <= 0 || v.Votes <= 0 {
		return doc, false
	}
	value := strconv.FormatFloat(math.Round(v.Value*10)/10, 'f', 1, 64)
	if loc := block.FindStringIndex(doc); loc != nil {
		old := doc[loc[0]:loc[1]]
		m := reValue.FindStringSubmatchIndex(old)
		if m == nil {
			return doc, false
		}
		if cur, err := strconv.ParseFloat(old[m[2]:m[3]], 64); err == nil && math.Abs(cur-v.Value) < 0.05 {
			return doc, false
		}
		next := old[:m[2]] + value + old[m[3]:]
		next = reVotes.ReplaceAllLiteralString(next, "<votes>"+strconv.Itoa(v.Votes)+"</votes>")
		return doc[:loc[0]] + next + doc[loc[1]:], true
	}
	entry := fmt.Sprintf("<rating default=\"false\" max=\"10\" name=\"%s\">\n      <value>%s</value>\n      <votes>%d</votes>\n    </rating>", name, value, v.Votes)
	if i := strings.LastIndex(doc, "</ratings>"); i >= 0 {
		line := strings.LastIndexByte(doc[:i], '\n') + 1
		if strings.TrimSpace(doc[line:i]) == "" {
			return doc[:line] + "    " + entry + "\n" + doc[line:], true
		}
		return doc[:i] + entry + doc[i:], true
	}
	if i := strings.Index(doc, "<plot>"); i >= 0 {
		return doc[:i] + "<ratings>\n    " + entry + "\n  </ratings>\n  " + doc[i:], true
	}
	return doc, false
}

// rewriteRatings applies new ratings to each document of an NFO.
func rewriteRatings(text string, lookup func(doc string) (imdb, tmdb *ratingValue)) (string, bool) {
	apply := func(doc string) (string, bool) {
		imdb, tmdb := lookup(doc)
		a, c1 := setRating(doc, reIMDbBlock, "imdb", imdb)
		b, c2 := setRating(a, reTMDbBlock, "themoviedb", tmdb)
		return b, c1 || c2
	}
	locs := reNFODoc.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return apply(text)
	}
	var b strings.Builder
	last, changed := 0, false
	for _, l := range locs {
		b.WriteString(text[last:l[0]])
		doc, c := apply(text[l[0]:l[1]])
		b.WriteString(doc)
		changed = changed || c
		last = l[1]
	}
	b.WriteString(text[last:])
	return b.String(), changed
}

func wellFormedXML(s string) bool {
	dec := xml.NewDecoder(strings.NewReader(s))
	for {
		if _, err := dec.Token(); err != nil {
			return err == io.EOF
		}
	}
}

// maintenanceInput always patches the current saved revision, including
// edits waiting for storage. Import a legacy title once if still unindexed.
func (s *Service) maintenanceInput(ctx context.Context, t *upkeepTitle, ep *episodeRef) (*upkeepTitle, StudioTitleDetail, string, error) {
	if ep != nil {
		return s.episodeInput(ctx, t, *ep)
	}
	d, raw, err := s.savedDetail(ctx, t.ID)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err = s.studioTitleDetail(ctx, t.ID, false); err != nil {
			return t, d, "", err
		}
		d, raw, err = s.savedDetail(ctx, t.ID)
	}
	if err != nil {
		return t, d, "", err
	}
	if t.lib.ID != d.Title.LibraryID || d.Title.Dir != t.dir || d.ExportState == "conflict" {
		return t, d, "", ErrStaleMetadata
	}
	t.nfo = d.NFOPath
	if d.Title.TMDbID > 0 {
		t.tmdb = d.Title.TMDbID
	}
	if d.Title.TVDbID > 0 {
		t.tvdb = d.Title.TVDbID
	}
	if d.Title.IMDbID != "" {
		t.imdb = d.Title.IMDbID
	}
	return t, d, raw, nil
}

// StartRatings refreshes IMDb and TMDb ratings in the NFOs. With dry set it
// only counts what would change.
func (s *Service) StartRatings(dry bool) error {
	ctx, err := s.startTask(TaskRatings, dry)
	if err != nil {
		return err
	}
	go s.runRatings(ctx, dry)
	return nil
}

func nfoFor(video string) string {
	return strings.TrimSuffix(video, filepath.Ext(video)) + ".nfo"
}

func (s *Service) runRatings(ctx context.Context, dry bool) {
	var runErr error
	defer func() { s.endTask(ctx, runErr) }()
	s.bump(func(t *UpkeepTask) { t.Stage = "Reading the library" })
	titles, err := s.indexedUpkeepTitles(ctx)
	if err != nil {
		runErr = err
		return
	}
	wanted := map[string]bool{}
	for i, t := range titles {
		if ctx.Err() != nil {
			return
		}
		s.bump(func(k *UpkeepTask) { k.Done = i; k.Total = len(titles); k.Current = t.Title })
		if t.imdb != "" {
			wanted[t.imdb] = true
		}
		// Load the series identity before provider lookup. Never confuse it
		// with a representative episode's own external IDs.
		_, _, raw, err := s.maintenanceInput(ctx, t, nil)
		if err == nil {
			if id := docIMDb(raw); id != "" {
				wanted[id] = true
			}
		}
	}
	// A single projection covers all episode IDs, including secondary
	// documents in multi-episode files, without decoding Studio details.
	rows, err := s.db.QueryContext(ctx, `SELECT i.imdb_id,CASE WHEN i.imdb_id IS NULL OR i.imdb_id='' OR m.xml LIKE '%</episodedetails>%<episodedetails%' THEN m.xml END
 FROM media_items i LEFT JOIN studio_metadata m ON m.title_id='e:'||i.id WHERE i.kind='episode'`)
	if err != nil {
		runErr = err
		return
	}
	for rows.Next() {
		var id, raw sql.NullString
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			runErr = err
			return
		}
		if id.String != "" {
			wanted[id.String] = true
		}
		for _, m := range reIMDbID.FindAllStringSubmatch(raw.String, -1) {
			for _, v := range m[1:] {
				if v != "" {
					wanted[v] = true
				}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		runErr = err
		return
	}
	s.bump(func(t *UpkeepTask) { t.Stage = "Downloading IMDb ratings" })
	body, err := s.fetchIMDb(ctx)
	if err != nil {
		runErr = fmt.Errorf("IMDb ratings: %w", err)
		return
	}
	imdb, err := parseIMDbRatings(body, wanted)
	body.Close()
	if err != nil {
		runErr = err
		return
	}
	sort.Slice(titles, func(i, j int) bool { return strings.ToLower(titles[i].Title) < strings.ToLower(titles[j].Title) })
	s.bump(func(t *UpkeepTask) {
		t.Stage = "Updating"
		if dry {
			t.Stage = "Checking"
		}
		t.Done = 0
		t.Total = len(titles)
	})
	queue := make(chan *upkeepTitle)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range queue {
				s.bump(func(k *UpkeepTask) { k.Current = t.Title })
				c, same, failed := s.ratingsForTitle(ctx, t, imdb, dry)
				s.bump(func(k *UpkeepTask) {
					k.Done++
					k.Changed += c
					k.Unchanged += same
					k.Failed += failed
				})

			}
		}()
	}
send:
	for _, t := range titles {
		select {
		case queue <- t:
		case <-ctx.Done():
			break send
		}
	}
	close(queue)
	wg.Wait()
}

func (s *Service) freshRating(ctx context.Context, kind string, id int) *ratingValue {
	var res struct {
		Value float64 `json:"vote_average"`
		Votes int     `json:"vote_count"`
	}
	if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/%s/%d", kind, id), url.Values{}, &res); err != nil {
		return nil
	}
	return &ratingValue{res.Value, res.Votes}
}

func (s *Service) freshSeason(ctx context.Context, show, season int) map[int]ratingValue {
	var res struct {
		Episodes []struct {
			Number int     `json:"episode_number"`
			Value  float64 `json:"vote_average"`
			Votes  int     `json:"vote_count"`
		} `json:"episodes"`
	}
	out := map[int]ratingValue{}
	if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d/season/%d", show, season), url.Values{}, &res); err != nil {
		return out
	}
	for _, e := range res.Episodes {
		out[e.Number] = ratingValue{e.Value, e.Votes}
	}
	return out
}

func (s *Service) ratingsForTitle(ctx context.Context, t *upkeepTitle, imdb map[string]ratingValue, dry bool) (changed, same, failed int) {
	id, _ := s.resolveTMDb(ctx, t)
	imdbOf := func(doc string) *ratingValue {
		if v, ok := imdb[docIMDb(doc)]; ok {
			return &v
		}
		return nil
	}
	update := func(ep *episodeRef, tmdbOf func(doc string) *ratingValue) {
		if ctx.Err() != nil {
			return
		}
		target, d, text, err := s.maintenanceInput(ctx, t, ep)
		if err != nil || d.ExportState == "conflict" {
			failed++
			return
		}
		if text == "" {
			return
		}
		next, did := rewriteRatings(text, func(doc string) (*ratingValue, *ratingValue) { return imdbOf(doc), tmdbOf(doc) })
		if !did || next == text {
			same++
			return
		}
		if !wellFormedXML(next) {
			failed++
			return
		}
		if !dry {
			// Bulk work must not copy and sort the full grid per changed title.
			s.InvalidateStudioCatalog()
			if _, err := s.commitDocument(ctx, target, d, next, nil, false); err != nil {
				failed++
				s.log.Warn("library upkeep: could not update ratings", "file", target.nfo, "error", err)
				return
			}
		}
		changed++
	}
	kind := "movie"
	if t.Kind == "tv" {
		kind = "tv"
	}
	var own *ratingValue
	if id > 0 {
		own = s.freshRating(ctx, kind, id)
	}
	update(nil, func(string) *ratingValue { return own })
	if t.Kind != "tv" {
		return changed, same, failed
	}
	seasons := map[int]map[int]ratingValue{}
	for _, ep := range t.episodes {
		ep := ep
		update(&ep, func(doc string) *ratingValue {
			if id == 0 {
				return nil
			}
			season, number := ep.season, ep.episode
			if m := reNFOSeason.FindStringSubmatch(doc); m != nil {
				season, _ = strconv.Atoi(m[1])
			}
			if m := reNFOEp.FindStringSubmatch(doc); m != nil {
				number, _ = strconv.Atoi(m[1])
			}
			if _, ok := seasons[season]; !ok {
				seasons[season] = s.freshSeason(ctx, id, season)
			}
			if v, ok := seasons[season][number]; ok {
				return &v
			}
			return nil
		})
	}
	return changed, same, failed
}
