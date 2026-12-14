package organizer

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"popcorn/internal/config"
	"popcorn/internal/media"
)

// StudioLib describes a configured media library for filter tabs.
type StudioLib struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
}

// StudioTitle is one row in Studio's virtualized library table.
type StudioTitle struct {
	ID             string        `json:"id"`
	Kind           string        `json:"kind"` // "movie" or "tv"
	LibraryID      string        `json:"libraryId"`
	ItemID         int64         `json:"itemId"`
	Title          string        `json:"title"`
	SortTitle      string        `json:"sortTitle,omitempty"`
	OriginalTitle  string        `json:"originalTitle,omitempty"`
	Year           int           `json:"year,omitempty"`
	Rating         float64       `json:"rating,omitempty"`
	OfficialRating string        `json:"officialRating,omitempty"`
	Genres         []string      `json:"genres,omitempty"`
	TMDbID         int           `json:"tmdbId,omitempty"`
	IMDbID         string        `json:"imdbId,omitempty"`
	TVDbID         int           `json:"tvdbId,omitempty"`
	Width          int           `json:"width,omitempty"`
	Height         int           `json:"height,omitempty"`
	VideoCodec     string        `json:"videoCodec,omitempty"`
	AudioCodec     string        `json:"audioCodec,omitempty"`
	Container      string        `json:"container,omitempty"`
	SizeBytes      int64         `json:"sizeBytes"`
	EpisodeCount   int           `json:"episodeCount,omitempty"`
	SeasonCount    int           `json:"seasonCount,omitempty"`
	Dir            string        `json:"dir"`
	RelDir         string        `json:"relDir"`
	Flat           bool          `json:"flat,omitempty"`
	HasNFO         bool          `json:"hasNfo"`
	HasPoster      bool          `json:"hasPoster"`
	HasFanart      bool          `json:"hasFanart"`
	HasLogo        bool          `json:"hasLogo"`
	HasTheme       bool          `json:"hasTheme"`
	HasTrailer     bool          `json:"hasTrailer"`
	MissingActors  int           `json:"missingActors,omitempty"`
	MissingSeasons int           `json:"missingSeasons,omitempty"`
	MissingStills  int           `json:"missingStills,omitempty"`
	Missing        MissingCounts `json:"missing"`
	Unavailable    MissingCounts `json:"unavailable"`
	Unmatched      bool          `json:"unmatched,omitempty"`
	PosterV        int64         `json:"posterV,omitempty"`
	BackdropV      int64         `json:"backdropV,omitempty"`
	MTime          int64         `json:"mtime,omitempty"`
}

// StudioCatalog is returned by GET /api/studio/titles.
type StudioCatalog struct {
	Titles    []StudioTitle `json:"titles"`
	Libraries []StudioLib   `json:"libraries"`
	TMDb      bool          `json:"tmdb"`
	Fanart    bool          `json:"fanart"`
	Audited   bool          `json:"audited"`
	Probing   bool          `json:"probing,omitempty"`
}

// StudioFile is one file inside a title's folder.
type StudioFile struct {
	Name    string `json:"name"`
	RelPath string `json:"relPath"`
	Size    int64  `json:"size"`
	Kind    string `json:"kind"` // video, nfo, image, subtitle, audio, other
	MTime   int64  `json:"mtime"`
}

// StudioEpisode is one episode row inside a show's Files & Episodes tab.
type StudioEpisode struct {
	ExportState string `json:"exportState,omitempty"`
	ExportError string `json:"exportError,omitempty"`
	ID          int64  `json:"id"`
	Season      int    `json:"season"`
	Episode     int    `json:"episode"`
	Title       string `json:"title"`
	File        string `json:"file"`
	RelPath     string `json:"relPath"`
	HasNFO      bool   `json:"hasNfo"`
	HasThumb    bool   `json:"hasThumb"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	VideoCodec  string `json:"videoCodec,omitempty"`
	SizeBytes   int64  `json:"sizeBytes"`
}

// StudioSeason groups episodes for a TV show.
type StudioSeason struct {
	Number    int             `json:"number"`
	Folder    string          `json:"folder"`
	HasPoster bool            `json:"hasPoster"`
	PosterV   int64           `json:"posterV,omitempty"`
	Episodes  []StudioEpisode `json:"episodes"`
}

// StudioAssetStatus summarizes one local artwork/extra slot on disk.
type StudioAssetStatus struct {
	Present bool   `json:"present"`
	File    string `json:"file,omitempty"`
	Size    int64  `json:"size,omitempty"`
	MTime   int64  `json:"mtime,omitempty"`
}

// StudioTitleDetail is returned by GET /api/studio/titles/{id}.
type StudioTitleDetail struct {
	Revision    int64                        `json:"revision"`
	ExportState string                       `json:"exportState,omitempty"`
	ExportError string                       `json:"exportError,omitempty"`
	Title       StudioTitle                  `json:"title"`
	NFOPath     string                       `json:"nfoPath"`
	HasNFO      bool                         `json:"hasNfo"`
	NFO         StudioNFO                    `json:"nfo"`
	Assets      map[string]StudioAssetStatus `json:"assets"`
	Files       []StudioFile                 `json:"files"`
	Seasons     []StudioSeason               `json:"seasons,omitempty"`
	Missing     MissingCounts                `json:"missing"`
	Unavail     MissingCounts                `json:"unavailable"`
}

// StudioArtworkCandidate is one selectable artwork image from TMDb or Fanart.tv.
type StudioArtworkCandidate struct {
	ID         string  `json:"id"`
	Source     string  `json:"source"` // "tmdb" or "fanart"
	PreviewURL string  `json:"previewUrl"`
	FullURL    string  `json:"fullUrl"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	Language   string  `json:"language"`
	Vote       float64 `json:"vote,omitempty"`
	Votes      int     `json:"votes,omitempty"`
}

// StudioArtworkResponse is returned by GET /api/studio/titles/{id}/artwork.
type StudioArtworkResponse struct {
	Kind       string                   `json:"kind"`
	Season     int                      `json:"season,omitempty"`
	Current    StudioAssetStatus        `json:"current"`
	Candidates []StudioArtworkCandidate `json:"candidates"`
	TMDbID     int                      `json:"tmdbId,omitempty"`
	Warning    string                   `json:"warning,omitempty"`
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	return cleanStrings(parts)
}

func fileKindOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".mkv", ".mp4", ".m4v", ".avi", ".mov", ".ts", ".m2ts", ".webm":
		return "video"
	case ".nfo":
		return "nfo"
	case ".jpg", ".jpeg", ".png", ".webp", ".tbn":
		return "image"
	case ".srt", ".ass", ".ssa", ".vtt", ".sub", ".idx", ".sup":
		return "subtitle"
	case ".mp3", ".flac", ".m4a", ".ogg", ".opus", ".wav":
		return "audio"
	default:
		return "other"
	}
}

func statImageBase(dir string, bases ...string) StudioAssetStatus {
	for _, b := range bases {
		for _, e := range imageExts {
			p := filepath.Join(dir, b+e)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return StudioAssetStatus{Present: true, File: b + e, Size: st.Size(), MTime: st.ModTime().Unix()}
			}
		}
	}
	return StudioAssetStatus{}
}

func statExactFile(dir, name string) StudioAssetStatus {
	p := filepath.Join(dir, name)
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return StudioAssetStatus{Present: true, File: name, Size: st.Size(), MTime: st.ModTime().Unix()}
	}
	return StudioAssetStatus{}
}

const studioCatalogTTL = 15 * time.Minute

// readNFOYearAndIDs reads an NFO file once and extracts year/premiered and
// external IDs (IMDb, TMDb, TVDb) without parsing cast or ratings subtrees.
func readNFOYearAndIDs(path string) (year int, imdb, tmdb, tvdb string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, "", "", ""
	}
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	depth := 0
	var premiered, fallbackID string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth != 2 {
				continue
			}
			switch strings.ToLower(t.Name.Local) {
			case "year":
				var v string
				if dec.DecodeElement(&v, &t) == nil {
					if y, _ := strconv.Atoi(strings.TrimSpace(v)); y > 1800 && y < 2200 {
						year = y
					}
				}
				depth--
			case "premiered", "aired", "releasedate":
				var v string
				if dec.DecodeElement(&v, &t) == nil && premiered == "" {
					premiered = strings.TrimSpace(v)
				}
				depth--
			case "imdbid", "imdb_id":
				var v string
				if dec.DecodeElement(&v, &t) == nil && imdb == "" {
					imdb = strings.TrimSpace(v)
				}
				depth--
			case "tmdbid", "tmdb_id":
				var v string
				if dec.DecodeElement(&v, &t) == nil && tmdb == "" {
					tmdb = strings.TrimSpace(v)
				}
				depth--
			case "tvdbid", "tvdb_id":
				var v string
				if dec.DecodeElement(&v, &t) == nil && tvdb == "" {
					tvdb = strings.TrimSpace(v)
				}
				depth--
			case "id":
				var v string
				if dec.DecodeElement(&v, &t) == nil && fallbackID == "" {
					fallbackID = strings.TrimSpace(v)
				}
				depth--
			case "uniqueid":
				var typ string
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, "type") {
						typ = strings.ToLower(strings.TrimSpace(a.Value))
					}
				}
				var v string
				if dec.DecodeElement(&v, &t) == nil {
					v = strings.TrimSpace(v)
					switch typ {
					case "imdb":
						if imdb == "" {
							imdb = v
						}
					case "tmdb", "themoviedb":
						if tmdb == "" {
							tmdb = v
						}
					case "tvdb", "thetvdb":
						if tvdb == "" {
							tvdb = v
						}
					}
				}
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
	if year == 0 && premiered != "" {
		year = yearOf(premiered)
	}
	if imdb == "" && strings.HasPrefix(strings.ToLower(fallbackID), "tt") {
		imdb = fallbackID
	}
	return year, imdb, tmdb, tvdb
}

// probeDirAssets checks a single title folder for NFO, logo, trailer, and theme
// files with ONE os.ReadDir call instead of 25-30 sequential os.Stat calls.
func probeDirAssets(dir, videoPath string, isTV bool) (hasNFO, hasLogo, hasTrailer, hasTheme bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, false, false, false
	}
	files := make(map[string]struct{}, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			files[e.Name()] = struct{}{}
		}
	}
	if isTV {
		_, hasNFO = files["tvshow.nfo"]
		_, hasTheme = files["theme.mp3"]
	} else {
		if videoPath != "" {
			if _, ok := files[stem(videoPath)+".nfo"]; ok {
				hasNFO = true
			}
		}
		if !hasNFO {
			_, hasNFO = files["movie.nfo"]
		}
		base := ""
		if videoPath != "" {
			base = stem(videoPath)
		}
		for _, ext := range trailerExts {
			if _, ok := files["trailer"+ext]; ok {
				hasTrailer = true
				break
			}
			if base != "" {
				if _, ok := files[base+"-trailer"+ext]; ok {
					hasTrailer = true
					break
				}
				if _, ok := files[base+".trailer"+ext]; ok {
					hasTrailer = true
					break
				}
			}
		}
	}
	for _, b := range []string{"clearlogoart", "clearlogo", "logo", "clearart"} {
		for _, ext := range imageExts {
			if _, ok := files[b+ext]; ok {
				hasLogo = true
				return hasNFO, hasLogo, hasTrailer, hasTheme
			}
		}
	}
	return hasNFO, hasLogo, hasTrailer, hasTheme
}

// StudioCatalog returns a cached snapshot of every movie and TV show in Popcorn.
func (s *Service) StudioCatalog(ctx context.Context) (StudioCatalog, error) {
	return s.StudioCatalogFresh(ctx, false)
}

// StudioCatalogCached returns the in-memory StudioCatalog snapshot if already
// built and up-to-date, without performing any DB or filesystem I/O.
func (s *Service) StudioCatalogCached() (StudioCatalog, int64, bool) {
	rev := s.revision.Load()
	s.studioCacheMu.Lock()
	defer s.studioCacheMu.Unlock()
	if s.studioCache != nil && s.studioCacheRev == rev {
		return *s.studioCache, rev, true
	}
	return StudioCatalog{}, rev, false
}

type studioDiskJob struct {
	titleIdx  int
	videoPath string
	nfoPath   string
	isTV      bool
	flat      bool
	needProbe bool
	readIDs   bool
	needYear  bool
	hasDBNFO  bool
}

func sortStudioTitles(titles []StudioTitle) {
	sort.Slice(titles, func(i, j int) bool {
		return strings.ToLower(titles[i].Title) < strings.ToLower(titles[j].Title)
	})
}

// StudioCatalogFast uses only indexed metadata. Live inspection is explicit.
func (s *Service) StudioCatalogFast(ctx context.Context) (StudioCatalog, error) {
	rev := s.revision.Load()
	s.studioCacheMu.Lock()
	if s.studioCache != nil && s.studioCacheRev == rev && time.Since(s.studioCacheAt) < studioCatalogTTL {
		cat := *s.studioCache
		s.studioCacheMu.Unlock()
		return cat, nil
	}
	s.studioCacheMu.Unlock()
	cat, _, builtRev, err := s.buildStudioCatalogIndexed(ctx)
	if err != nil {
		return StudioCatalog{}, err
	}
	if err = s.applyInventory(ctx, cat.Titles); err != nil {
		return StudioCatalog{}, err
	}
	sortStudioTitles(cat.Titles)
	s.studioCacheMu.Lock()
	if builtRev == s.revision.Load() {
		s.studioCache = &cat
		s.studioCacheAt = time.Now()
		s.studioCacheRev = builtRev
	}
	s.studioCacheMu.Unlock()
	return cat, nil
}

// StudioCatalogFresh returns a snapshot of every movie and TV show in Popcorn,
// optionally bypassing the in-memory cache when fresh is true.
func (s *Service) StudioCatalogFresh(ctx context.Context, fresh bool) (StudioCatalog, error) {
	rev := s.revision.Load()
	if !fresh {
		s.studioCacheMu.Lock()
		if s.studioCache != nil && s.studioCacheRev == rev && time.Since(s.studioCacheAt) < studioCatalogTTL {
			cached := *s.studioCache
			s.studioCacheMu.Unlock()
			return cached, nil
		}
		s.studioCacheMu.Unlock()
	}

	cat, jobs, builtRev, err := s.buildStudioCatalogIndexed(ctx)
	if err != nil {
		return StudioCatalog{}, err
	}
	if len(jobs) > 0 {
		runStudioDiskJobs(ctx, cat.Titles, jobs)
	}
	sortStudioTitles(cat.Titles)
	if ctx.Err() == nil {
		s.studioCacheMu.Lock()
		s.studioCache = &cat
		s.studioCacheAt = time.Now()
		s.studioCacheRev = builtRev
		s.studioCacheMu.Unlock()
	}
	return cat, nil
}

func (s *Service) buildStudioCatalogIndexed(ctx context.Context) (StudioCatalog, []studioDiskJob, int64, error) {
	rev := s.revision.Load()
	items, err := s.items(ctx)
	if err != nil {
		return StudioCatalog{}, nil, rev, err
	}
	s.mu.RLock()
	cfgLibs := append([]config.Library(nil), s.libs...)
	hasTMDb := s.tmdb != nil
	hasFanart := s.fetchFanart != nil
	s.mu.RUnlock()

	libs := make(map[string]config.Library, len(cfgLibs))
	outLibs := make([]StudioLib, 0, len(cfgLibs))
	for _, l := range cfgLibs {
		libs[l.ID] = l
		outLibs = append(outLibs, StudioLib{ID: l.ID, Name: l.Name, Type: l.Type, Path: l.Path})
	}

	type upkeepMeta struct {
		UpkeepTitle
		hasIDs bool
		tmdb   int
		imdb   string
		tvdb   int
	}
	s.upkeep.mu.Lock()
	audited := s.upkeep.audit.At != ""
	upkeepMap := make(map[string]upkeepMeta, len(s.upkeep.titles)+len(s.upkeep.audit.List))
	for _, v := range s.upkeep.audit.List {
		upkeepMap[v.ID] = upkeepMeta{UpkeepTitle: v}
	}
	for k, v := range s.upkeep.titles {
		upkeepMap[k] = upkeepMeta{
			UpkeepTitle: v.UpkeepTitle,
			hasIDs:      true,
			tmdb:        v.tmdb,
			imdb:        v.imdb,
			tvdb:        v.tvdb,
		}
	}
	s.upkeep.mu.Unlock()

	type showAgg struct {
		row     StudioTitle
		seasons map[int]bool
		nfoPath string
	}
	shows := map[string]*showAgg{}
	titles := make([]StudioTitle, 0)
	var jobs []studioDiskJob

	for _, it := range items {
		lib, ok := libs[it.LibraryID]
		if !ok {
			continue
		}
		switch it.Kind {
		case "movie":
			dir := filepath.Dir(it.Path)
			flat := filepath.Clean(dir) == filepath.Clean(lib.Path)
			relDir, _ := filepath.Rel(lib.Path, dir)
			if relDir == "." {
				relDir = filepath.Base(it.Path)
			}
			id := "m:" + strconv.FormatInt(it.ID, 10)
			tmdb, _ := strconv.Atoi(it.TMDbID)
			tvdb, _ := strconv.Atoi(it.TVDbID)
			year := it.Year
			if year == 0 {
				if !flat {
					year = ParseName(filepath.Base(dir)).Year
				}
				if year == 0 {
					year = ParseName(filepath.Base(it.Path)).Year
				}
			}
			hasDBNFO := it.NFOPath != ""
			hasPoster := it.PosterPath != ""
			hasFanart := it.BackdropPath != ""
			row := StudioTitle{
				ID:             id,
				Kind:           "movie",
				LibraryID:      it.LibraryID,
				ItemID:         it.ID,
				Title:          it.Title,
				SortTitle:      it.SortTitle,
				OriginalTitle:  it.OriginalTitle,
				Year:           year,
				Rating:         it.Rating,
				OfficialRating: it.OfficialRating,
				Genres:         splitCSV(it.Genres),
				TMDbID:         tmdb,
				IMDbID:         it.IMDbID,
				TVDbID:         tvdb,
				Width:          it.Width,
				Height:         it.Height,
				VideoCodec:     it.VideoCodec,
				AudioCodec:     it.AudioCodec,
				Container:      it.Container,
				SizeBytes:      it.SizeBytes,
				Dir:            dir,
				RelDir:         filepath.ToSlash(relDir),
				Flat:           flat,
				HasNFO:         hasDBNFO,
				HasPoster:      hasPoster,
				HasFanart:      hasFanart,
				Unmatched:      tmdb == 0 && it.IMDbID == "" && tvdb == 0,
				PosterV:        it.PosterMTimeUnix,
				BackdropV:      it.BackdropMTimeUnix,
				MTime:          it.MTimeUnix,
			}
			idx := len(titles)
			if ut, ok := upkeepMap[id]; ok {
				row.HasNFO = ut.Missing.NFO == 0
				row.HasPoster = ut.Missing.Poster == 0 && ut.Unavailable.Poster == 0
				row.HasFanart = ut.Missing.Fanart == 0 && ut.Unavailable.Fanart == 0
				row.HasLogo = ut.Missing.Logo == 0 && ut.Unavailable.Logo == 0
				row.HasTrailer = ut.Missing.Trailer == 0 && ut.Unavailable.Trailer == 0
				row.MissingActors = ut.Missing.Actors
				row.Missing = ut.Missing
				row.Unavailable = ut.Unavailable
				row.Unmatched = ut.Unmatched
			} else if flat && hasDBNFO {
				// Flat movie already known to have an NFO in DB — no folder logo/trailer to probe.
				if !hasPoster {
					row.Missing.Poster = 1
				}
				if !hasFanart {
					row.Missing.Fanart = 1
				}
			} else {
				jobs = append(jobs, studioDiskJob{
					titleIdx:  idx,
					videoPath: it.Path,
					flat:      flat,
					needProbe: true,
					hasDBNFO:  hasDBNFO,
				})
			}
			titles = append(titles, row)

		case "episode":
			rel, err := filepath.Rel(lib.Path, it.Path)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) < 2 {
				continue
			}
			dir := filepath.Join(lib.Path, parts[0])
			agg := shows[dir]
			if agg == nil {
				id := "s:" + dir
				year := 0
				if m := reFolderYear.FindStringSubmatch(parts[0]); m != nil {
					year, _ = strconv.Atoi(m[1])
				} else {
					year = ParseName(parts[0]).Year
				}
				title := it.ShowTitle
				if title == "" {
					title = parts[0]
				}
				nfoPath := filepath.Join(dir, "tvshow.nfo")
				agg = &showAgg{
					seasons: map[int]bool{},
					nfoPath: nfoPath,
					row: StudioTitle{
						ID:             id,
						Kind:           "tv",
						LibraryID:      it.LibraryID,
						ItemID:         it.ID,
						Title:          title,
						SortTitle:      title,
						Year:           year,
						Rating:         it.Rating,
						OfficialRating: it.OfficialRating,
						Genres:         splitCSV(it.Genres),
						Dir:            dir,
						RelDir:         parts[0],
						HasNFO:         true,
						HasPoster:      it.PosterPath != "",
						HasFanart:      it.BackdropPath != "",
						HasLogo:        true,
						HasTheme:       true,
						PosterV:        it.PosterMTimeUnix,
						BackdropV:      it.BackdropMTimeUnix,
						MTime:          it.MTimeUnix,
					},
				}
				shows[dir] = agg
			}
			agg.row.EpisodeCount++
			agg.row.SizeBytes += it.SizeBytes
			agg.seasons[it.SeasonNumber] = true
			if it.Height > agg.row.Height {
				agg.row.Width = it.Width
				agg.row.Height = it.Height
				agg.row.VideoCodec = it.VideoCodec
				agg.row.AudioCodec = it.AudioCodec
				agg.row.Container = it.Container
			}
			if it.MTimeUnix > agg.row.MTime {
				agg.row.MTime = it.MTimeUnix
			}
			if agg.row.PosterV == 0 && it.PosterMTimeUnix > 0 {
				agg.row.HasPoster = true
				agg.row.PosterV = it.PosterMTimeUnix
				agg.row.ItemID = it.ID
			}
			if agg.row.BackdropV == 0 && it.BackdropMTimeUnix > 0 {
				agg.row.HasFanart = true
				agg.row.BackdropV = it.BackdropMTimeUnix
			}
		}
	}

	for _, agg := range shows {
		agg.row.SeasonCount = len(agg.seasons)
		idx := len(titles)
		if ut, ok := upkeepMap[agg.row.ID]; ok {
			agg.row.HasNFO = ut.Missing.NFO == 0
			agg.row.HasPoster = ut.Missing.Poster == 0 && ut.Unavailable.Poster == 0
			agg.row.HasFanart = ut.Missing.Fanart == 0 && ut.Unavailable.Fanart == 0
			agg.row.HasLogo = ut.Missing.Logo == 0 && ut.Unavailable.Logo == 0
			agg.row.HasTheme = ut.Missing.Theme == 0 && ut.Unavailable.Theme == 0
			agg.row.MissingActors = ut.Missing.Actors
			agg.row.MissingSeasons = ut.Missing.Seasons
			agg.row.MissingStills = ut.Missing.Stills
			agg.row.Missing = ut.Missing
			agg.row.Unavailable = ut.Unavailable
			agg.row.Unmatched = ut.Unmatched
			if agg.row.Year == 0 && ut.Year > 0 {
				agg.row.Year = ut.Year
			}
			if ut.hasIDs {
				agg.row.TMDbID = ut.tmdb
				agg.row.IMDbID = ut.imdb
				agg.row.TVDbID = ut.tvdb
			}
			needIDs := !ut.hasIDs
			needYear := agg.row.Year == 0
			if agg.row.HasNFO && (needIDs || needYear) {
				jobs = append(jobs, studioDiskJob{
					titleIdx: idx,
					nfoPath:  agg.nfoPath,
					isTV:     true,
					readIDs:  needIDs,
					needYear: needYear,
				})
			}
		} else {
			jobs = append(jobs, studioDiskJob{
				titleIdx:  idx,
				nfoPath:   agg.nfoPath,
				isTV:      true,
				needProbe: true,
				readIDs:   true,
				needYear:  agg.row.Year == 0,
			})
		}
		titles = append(titles, agg.row)
	}

	return StudioCatalog{
		Titles:    titles,
		Libraries: outLibs,
		TMDb:      hasTMDb,
		Fanart:    hasFanart,
		Audited:   audited,
	}, jobs, rev, nil
}

func runStudioDiskJobs(ctx context.Context, titles []StudioTitle, jobs []studioDiskJob) {
	if len(jobs) == 0 {
		return
	}
	workers := 24
	if len(jobs) < workers {
		workers = len(jobs)
	}
	ch := make(chan studioDiskJob, len(jobs))
	for _, j := range jobs {
		ch <- j
	}
	close(ch)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for j := range ch {
				if ctx.Err() != nil {
					return
				}
				row := &titles[j.titleIdx]
				if j.needProbe {
					if j.isTV {
						hasNFO, hasLogo, _, hasTheme := probeDirAssets(row.Dir, "", true)
						row.HasNFO = hasNFO
						row.HasLogo = hasLogo
						row.HasTheme = hasTheme
						if !hasNFO {
							row.Missing.NFO = 1
						}
						if !row.HasPoster {
							row.Missing.Poster = 1
						}
						if !row.HasFanart {
							row.Missing.Fanart = 1
						}
						if !hasLogo {
							row.Missing.Logo = 1
						}
						if !hasTheme {
							row.Missing.Theme = 1
						}
					} else if j.flat {
						hasNFO := j.hasDBNFO || fileExists(strings.TrimSuffix(j.videoPath, filepath.Ext(j.videoPath))+".nfo")
						row.HasNFO = hasNFO
						if !hasNFO {
							row.Missing.NFO = 1
						}
						if !row.HasPoster {
							row.Missing.Poster = 1
						}
						if !row.HasFanart {
							row.Missing.Fanart = 1
						}
					} else {
						dirNFO, hasLogo, hasTrailer, _ := probeDirAssets(row.Dir, j.videoPath, false)
						hasNFO := j.hasDBNFO || dirNFO
						row.HasNFO = hasNFO
						row.HasLogo = hasLogo
						row.HasTrailer = hasTrailer
						if !hasNFO {
							row.Missing.NFO = 1
						}
						if !row.HasPoster {
							row.Missing.Poster = 1
						}
						if !row.HasFanart {
							row.Missing.Fanart = 1
						}
						if !hasLogo {
							row.Missing.Logo = 1
						}
						if !hasTrailer {
							row.Missing.Trailer = 1
						}
					}
				}
				if (j.readIDs || j.needYear) && row.HasNFO {
					year, imdb, tmdb, tvdb := readNFOYearAndIDs(j.nfoPath)
					if j.needYear && row.Year == 0 && year > 0 {
						row.Year = year
					}
					if j.readIDs {
						row.IMDbID = imdb
						row.TMDbID, _ = strconv.Atoi(tmdb)
						row.TVDbID, _ = strconv.Atoi(tvdb)
						if row.TMDbID == 0 && row.IMDbID == "" && row.TVDbID == 0 {
							row.Unmatched = true
						}
					}
				}
			}
		}()
	}
	wg.Wait()
}

// resolveStudioTitleLite resolves a title from SQLite without scanning disk
// folders or refreshing upkeep missing counts.
func (s *Service) resolveStudioTitleLite(ctx context.Context, id string) (*upkeepTitle, []media.Item, error) {
	if strings.HasPrefix(id, "e:") {
		return nil, nil, os.ErrNotExist
	}
	return s.resolveDocument(ctx, id)
}

func (s *Service) resolveDocument(ctx context.Context, id string) (*upkeepTitle, []media.Item, error) {
	s.mu.RLock()
	cfgLibs := append([]config.Library(nil), s.libs...)
	s.mu.RUnlock()
	libs := map[string]config.Library{}
	for _, l := range cfgLibs {
		libs[l.ID] = l
	}
	if strings.HasPrefix(id, "m:") || strings.HasPrefix(id, "e:") {
		kind := "movie"
		if strings.HasPrefix(id, "e:") {
			kind = "episode"
		}
		num, err := strconv.ParseInt(id[2:], 10, 64)
		if err != nil {
			return nil, nil, os.ErrNotExist
		}
		var matched media.Item
		found := false
		if s.itemByID != nil {
			if it, err := s.itemByID(ctx, num); err == nil && it.Kind == kind {
				matched = it
				found = true
			}
		} else {
			items, err := s.items(ctx)
			if err != nil {
				return nil, nil, err
			}
			for _, it := range items {
				if it.Kind == kind && it.ID == num {
					matched = it
					found = true
					break
				}
			}
		}
		if !found {
			return nil, nil, os.ErrNotExist
		}
		lib, ok := libs[matched.LibraryID]
		if !ok {
			return nil, nil, os.ErrNotExist
		}
		dir := filepath.Dir(matched.Path)
		flat := filepath.Clean(dir) == filepath.Clean(lib.Path)
		t := &upkeepTitle{lib: lib, item: matched, dir: dir, flat: flat}
		t.ID, t.Kind, t.Title, t.Year = id, kind, matched.Title, matched.Year
		if t.Year == 0 {
			if !flat {
				t.Year = ParseName(filepath.Base(dir)).Year
			}
			if t.Year == 0 {
				t.Year = ParseName(filepath.Base(matched.Path)).Year
			}
		}
		t.tmdb, _ = strconv.Atoi(matched.TMDbID)
		t.imdb = matched.IMDbID
		t.nfo = strings.TrimSuffix(matched.Path, filepath.Ext(matched.Path)) + ".nfo"
		if matched.NFOPath != "" && filepath.Dir(matched.NFOPath) == dir {
			t.nfo = matched.NFOPath
		}
		return t, []media.Item{matched}, nil
	}
	if strings.HasPrefix(id, "s:") {
		dir := strings.TrimPrefix(id, "s:")
		var items []media.Item
		var err error
		if s.episodesByDir != nil {
			items, err = s.episodesByDir(ctx, dir)
		} else {
			items, err = s.items(ctx)
		}
		if err != nil {
			return nil, nil, err
		}
		var t *upkeepTitle
		var eps []media.Item
		for _, it := range items {
			if it.Kind != "episode" {
				continue
			}
			lib, ok := libs[it.LibraryID]
			if !ok {
				continue
			}
			rel, err := filepath.Rel(lib.Path, it.Path)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) < 2 {
				continue
			}
			showDir := filepath.Join(lib.Path, parts[0])
			if filepath.Clean(showDir) != filepath.Clean(dir) {
				continue
			}
			if t == nil {
				t = &upkeepTitle{lib: lib, item: it, dir: showDir, nfo: filepath.Join(showDir, "tvshow.nfo"), seasonOf: map[int]string{}}
				t.ID, t.Kind, t.Title = "s:"+showDir, "tv", it.ShowTitle
				if t.Title == "" {
					t.Title = parts[0]
				}
				if m := reFolderYear.FindStringSubmatch(parts[0]); m != nil {
					t.Year, _ = strconv.Atoi(m[1])
				} else {
					t.Year = ParseName(parts[0]).Year
				}
			}
			eps = append(eps, it)
			t.episodes = append(t.episodes, episodeRef{it.SeasonNumber, it.EpisodeNumber, it.Path, it.ID})
			if seasonDir := filepath.Dir(it.Path); seasonDir != showDir {
				if _, ok := t.seasonOf[it.SeasonNumber]; !ok {
					t.seasonOf[it.SeasonNumber] = seasonDir
				}
			}
		}
		if t == nil {
			return nil, nil, os.ErrNotExist
		}
		return t, eps, nil
	}
	return nil, nil, os.ErrNotExist
}

// resolveStudioTitle finds a title by its Studio/Upkeep ID ("m:<id>" or "s:<dir>"),
// using targeted single-title DB lookups instead of scanning the entire library.
func (s *Service) resolveStudioTitle(ctx context.Context, id string) (*upkeepTitle, []media.Item, error) {
	t, items, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if t.Kind == "movie" && !t.flat && !fileExists(t.nfo) {
		if movieNFOPath := filepath.Join(t.dir, "movie.nfo"); fileExists(movieNFOPath) {
			t.nfo = movieNFOPath
		}
	}
	s.refreshUpkeepTitle(t, s.loadUnavailable(ctx))
	return t, items, nil
}

// StudioTitleDetail returns full NFO metadata, asset statuses, folder files, and
// (for TV shows) seasons and episodes for a single title.
func (s *Service) StudioTitleDetail(ctx context.Context, id string) (StudioTitleDetail, error) {
	if d, _, err := s.savedDetail(ctx, id); err == nil {
		t, _, err := s.resolveStudioTitleLite(ctx, id)
		if err != nil {
			return StudioTitleDetail{}, err
		}
		if d.Title.LibraryID != t.lib.ID || d.Title.Dir != t.dir {
			if err := s.dropSyncedSnapshot(ctx, id); err != nil {
				return d, err
			}
			return s.studioTitleDetail(ctx, id, false)
		}
		if err := s.overlayEpisodes(ctx, &d); err != nil {
			return d, err
		}
		return d, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return StudioTitleDetail{}, err
	}
	return s.studioTitleDetail(ctx, id, false)
}

func (s *Service) studioTitleDetail(ctx context.Context, id string, readEpNFOs bool) (StudioTitleDetail, error) {
	t, items, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return StudioTitleDetail{}, err
	}

	// A scan may spend minutes reading a remote folder. Never install an
	// inventory captured before a newer Studio edit, even after it exports.
	var observed int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT revision FROM studio_metadata WHERE title_id=?),-1)", id).Scan(&observed); err != nil {
		return StudioTitleDetail{}, err
	}

	// Read title folder ONCE and share it across NFO resolution, asset status,
	// file listing, and upkeep missing counts (zero redundant SMB stat storms).
	files := []StudioFile{}
	dirFiles := map[string]StudioFile{}
	dirFilesLower := map[string]StudioFile{}
	dirNameSet := map[string]bool{}
	dirLowerSet := map[string]bool{}
	hasActorsDir := false
	if t.flat {
		if st, err := os.Stat(t.item.Path); err == nil {
			sf := StudioFile{
				Name:    filepath.Base(t.item.Path),
				RelPath: filepath.Base(t.item.Path),
				Size:    st.Size(),
				Kind:    fileKindOf(t.item.Path),
				MTime:   st.ModTime().Unix(),
			}
			files = append(files, sf)
			dirFiles[sf.Name] = sf
			dirFilesLower[strings.ToLower(sf.Name)] = sf
		}
	} else if entries, err := os.ReadDir(t.dir); err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				if name == ".actors" {
					hasActorsDir = true
				}
				continue
			}
			dirNameSet[name] = true
			dirLowerSet[strings.ToLower(name)] = true
			if strings.HasPrefix(name, ".") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			sf := StudioFile{
				Name:    name,
				RelPath: name,
				Size:    info.Size(),
				Kind:    fileKindOf(name),
				MTime:   info.ModTime().Unix(),
			}
			files = append(files, sf)
			dirFiles[sf.Name] = sf
			dirFilesLower[strings.ToLower(sf.Name)] = sf
		}
		sort.Slice(files, func(i, j int) bool { return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name) })
		if t.Kind == "movie" && !dirNameSet[filepath.Base(t.nfo)] {
			if dirNameSet["movie.nfo"] {
				t.nfo = filepath.Join(t.dir, "movie.nfo")
			}
		}
	} else if errors.Is(err, os.ErrNotExist) {
		// Stale title during a rename. Do not persist an empty snapshot.
		return StudioTitleDetail{Title: StudioTitle{ID: id, LibraryID: t.lib.ID, Kind: t.Kind, Title: t.Title}, Files: files, Assets: map[string]StudioAssetStatus{}, NFOPath: t.nfo}, nil
	} else {
		return StudioTitleDetail{}, err
	}

	// Read title NFO at most ONCE and reuse bytes for both StudioNFO and upkeep.
	var nfoBytes []byte
	if t.flat || dirNameSet[filepath.Base(t.nfo)] {
		if b, rerr := os.ReadFile(t.nfo); rerr == nil {
			nfoBytes = b
		} else if !t.flat || !errors.Is(rerr, os.ErrNotExist) {
			return StudioTitleDetail{}, rerr
		}
	}
	if t.flat && len(nfoBytes) > 0 {
		if st, err := os.Stat(t.nfo); err == nil {
			sf := StudioFile{
				Name:    filepath.Base(t.nfo),
				RelPath: filepath.Base(t.nfo),
				Size:    st.Size(),
				Kind:    "nfo",
				MTime:   st.ModTime().Unix(),
			}
			files = append(files, sf)
			dirFiles[sf.Name] = sf
			dirFilesLower[strings.ToLower(sf.Name)] = sf
		}
	}

	// For TV shows, read all unique season/episode folders ONCE in parallel and
	// reuse the listings for both upkeep counts and the Seasons & Episodes view.
	seasonDirEntries := map[string]map[string]os.DirEntry{}
	seasonDirNames := map[string]map[string]bool{}
	if t.Kind == "tv" {
		seasonDirNames[filepath.Clean(t.dir)] = dirNameSet
		var dirsToRead []string
		seenDir := map[string]bool{filepath.Clean(t.dir): true}
		addDir := func(d string) {
			if d == "" {
				return
			}
			c := filepath.Clean(d)
			if seenDir[c] {
				return
			}
			seenDir[c] = true
			dirsToRead = append(dirsToRead, c)
		}
		for _, sdir := range t.seasonOf {
			addDir(sdir)
		}
		for _, ep := range items {
			addDir(filepath.Dir(ep.Path))
		}
		readOne := func(d string) (map[string]os.DirEntry, map[string]bool) {
			deMap := map[string]os.DirEntry{}
			nmMap := map[string]bool{}
			if entries, err := os.ReadDir(d); err == nil {
				for _, e := range entries {
					if !e.IsDir() {
						deMap[e.Name()] = e
						nmMap[e.Name()] = true
					}
				}
			}
			return deMap, nmMap
		}
		if len(dirsToRead) == 1 {
			de, nm := readOne(dirsToRead[0])
			seasonDirEntries[dirsToRead[0]] = de
			seasonDirNames[dirsToRead[0]] = nm
		} else if len(dirsToRead) > 1 {
			var mu sync.Mutex
			var wg sync.WaitGroup
			sem := make(chan struct{}, 8)
			for _, d := range dirsToRead {
				wg.Add(1)
				sem <- struct{}{}
				go func(dir string) {
					defer wg.Done()
					defer func() { <-sem }()
					de, nm := readOne(dir)
					mu.Lock()
					seasonDirEntries[dir] = de
					seasonDirNames[dir] = nm
					mu.Unlock()
				}(d)
			}
			wg.Wait()
		}
	}

	if !t.flat {
		s.refreshUpkeepTitleWithSnap(t, s.loadUnavailable(ctx), dirNameSet, dirLowerSet, hasActorsDir, nfoBytes, seasonDirNames)
	} else {
		s.refreshUpkeepTitleWithSnap(t, s.loadUnavailable(ctx), nil, nil, false, nfoBytes, nil)
	}

	var actorDirs []string
	if shared := s.sharedActorsDir(); shared != "" {
		actorDirs = append(actorDirs, shared)
	}
	if hasActorsDir && t.dir != "" {
		actorDirs = append(actorDirs, filepath.Join(t.dir, ".actors"))
	}
	actorFinder := media.NewActorThumbFinder(actorDirs...)
	nfo, hasNFO := parseStudioNFO(nfoBytes, t.dir, func(name, _ string) string { return actorFinder.Find(name) })
	if !hasNFO {
		nfo = StudioNFO{
			Title:          t.Title,
			SortTitle:      t.item.SortTitle,
			OriginalTitle:  t.item.OriginalTitle,
			Year:           t.Year,
			Plot:           t.item.Overview,
			Tagline:        t.item.Tagline,
			OfficialRating: t.item.OfficialRating,
			Premiered:      t.item.Premiered,
			Genres:         splitCSV(t.item.Genres),
			Studios:        splitCSV(t.item.Studios),
			Countries:      splitCSV(t.item.Countries),
			Directors:      splitCSV(t.item.Directors),
			Writers:        splitCSV(t.item.Writers),
		}
		if t.tmdb > 0 {
			nfo.TMDbID = strconv.Itoa(t.tmdb)
		}
		if t.imdb != "" {
			nfo.IMDbID = t.imdb
		}
		if t.tvdb > 0 {
			nfo.TVDbID = strconv.Itoa(t.tvdb)
		}
	} else {
		if nfo.TMDbID == "" && t.tmdb > 0 {
			nfo.TMDbID = strconv.Itoa(t.tmdb)
		}
		if nfo.IMDbID == "" && t.imdb != "" {
			nfo.IMDbID = t.imdb
		}
		if nfo.TVDbID == "" && t.tvdb > 0 {
			nfo.TVDbID = strconv.Itoa(t.tvdb)
		}
	}

	assetFromDir := func(bases ...string) StudioAssetStatus {
		for _, b := range bases {
			for _, e := range imageExts {
				if sf, ok := dirFiles[b+e]; ok {
					return StudioAssetStatus{Present: true, File: sf.Name, Size: sf.Size, MTime: sf.MTime}
				}
			}
		}
		return StudioAssetStatus{}
	}
	exactFromDir := func(name string) StudioAssetStatus {
		if sf, ok := dirFiles[name]; ok {
			return StudioAssetStatus{Present: true, File: sf.Name, Size: sf.Size, MTime: sf.MTime}
		}
		return StudioAssetStatus{}
	}
	trailerFromDir := func(videoPath string) StudioAssetStatus {
		st := strings.ToLower(stem(videoPath))
		candidates := []string{"trailer", "movie-trailer", st + "-trailer", st + ".trailer"}
		for _, base := range candidates {
			for _, ext := range trailerExts {
				if sf, ok := dirFilesLower[base+ext]; ok {
					return StudioAssetStatus{Present: true, File: sf.Name, Size: sf.Size, MTime: sf.MTime}
				}
			}
		}
		return StudioAssetStatus{}
	}

	assets := map[string]StudioAssetStatus{}
	if t.Kind == "movie" {
		st := stem(t.item.Path)
		if t.flat {
			assets["poster"] = statImageBase(t.dir, st+"-poster", st)
			assets["fanart"] = statImageBase(t.dir, st+"-fanart")
		} else {
			assets["poster"] = assetFromDir("poster", "folder", "cover", st+"-poster", st)
			assets["fanart"] = assetFromDir("fanart", "backdrop", st+"-fanart")
			assets["logo"] = assetFromDir("clearlogo", "clearlogoart", "logo", "clearart")
			assets["trailer"] = trailerFromDir(t.item.Path)
		}
	} else {
		assets["poster"] = assetFromDir("poster", "folder", "cover")
		assets["fanart"] = assetFromDir("fanart", "backdrop")
		assets["logo"] = assetFromDir("clearlogo", "clearlogoart", "logo", "clearart")
		assets["theme"] = exactFromDir("theme.mp3")
	}

	var seasons []StudioSeason
	if t.Kind == "tv" {
		seasonPosterFromCache := func(sdir string, season int) StudioAssetStatus {
			var names []string
			if season == 0 {
				names = []string{"season-specials-poster"}
			} else {
				names = []string{fmt.Sprintf("season%02d-poster", season), fmt.Sprintf("season%d-poster", season)}
			}
			if sdir != "" {
				sEntries := seasonDirEntries[filepath.Clean(sdir)]
				for _, b := range append([]string{"poster", "folder"}, names...) {
					for _, e := range imageExts {
						if de, ok := sEntries[b+e]; ok {
							st := StudioAssetStatus{Present: true, File: b + e}
							if info, ierr := de.Info(); ierr == nil {
								st.Size = info.Size()
								st.MTime = info.ModTime().Unix()
							}
							return st
						}
					}
				}
			}
			return assetFromDir(names...)
		}
		hasImageIn := func(names map[string]bool, bases ...string) bool {
			for _, b := range bases {
				for _, ext := range imageExts {
					if names[b+ext] {
						return true
					}
				}
			}
			return false
		}
		bySeason := map[int]*StudioSeason{}
		for _, ep := range items {
			sec := bySeason[ep.SeasonNumber]
			if sec == nil {
				sdir := t.seasonOf[ep.SeasonNumber]
				folder := ""
				if sdir != "" {
					folder, _ = filepath.Rel(t.dir, sdir)
				}
				posterSt := seasonPosterFromCache(sdir, ep.SeasonNumber)
				sec = &StudioSeason{
					Number:    ep.SeasonNumber,
					Folder:    filepath.ToSlash(folder),
					HasPoster: posterSt.Present,
					PosterV:   posterSt.MTime,
					Episodes:  []StudioEpisode{},
				}
				bySeason[ep.SeasonNumber] = sec
			}
			rel, _ := filepath.Rel(t.dir, ep.Path)
			epStem := stem(ep.Path)
			epDir := filepath.Clean(filepath.Dir(ep.Path))
			epNames := seasonDirNames[epDir]
			epNFO := nfoFor(ep.Path)
			hasEpNFO := epNames[filepath.Base(epNFO)]
			epTitle := ep.EpisodeTitle
			if (readEpNFOs || epTitle == "") && hasEpNFO {
				if nfoTitle := readEpisodeNFOTitle(epNFO); nfoTitle != "" {
					epTitle = nfoTitle
				}
			}
			sec.Episodes = append(sec.Episodes, StudioEpisode{
				ID:         ep.ID,
				Season:     ep.SeasonNumber,
				Episode:    ep.EpisodeNumber,
				Title:      epTitle,
				File:       filepath.Base(ep.Path),
				RelPath:    filepath.ToSlash(rel),
				HasNFO:     hasEpNFO,
				HasThumb:   hasImageIn(epNames, epStem+"-thumb", epStem),
				Width:      ep.Width,
				Height:     ep.Height,
				VideoCodec: ep.VideoCodec,
				SizeBytes:  ep.SizeBytes,
			})
		}
		for _, sec := range bySeason {
			sort.Slice(sec.Episodes, func(i, j int) bool { return sec.Episodes[i].Episode < sec.Episodes[j].Episode })
			seasons = append(seasons, *sec)
		}
		sort.Slice(seasons, func(i, j int) bool { return seasons[i].Number < seasons[j].Number })
	}

	relDir, _ := filepath.Rel(t.lib.Path, t.dir)
	if relDir == "." {
		relDir = filepath.Base(t.item.Path)
	}
	var totalSize int64
	var maxMTime int64
	for _, it := range items {
		totalSize += it.SizeBytes
		if it.MTimeUnix > maxMTime {
			maxMTime = it.MTimeUnix
		}
	}
	summaryTitle := t.Title
	if strings.TrimSpace(nfo.Title) != "" {
		summaryTitle = strings.TrimSpace(nfo.Title)
	}
	titleSummary := StudioTitle{
		ID:             t.ID,
		Kind:           t.Kind,
		LibraryID:      t.lib.ID,
		ItemID:         t.item.ID,
		Title:          summaryTitle,
		SortTitle:      nfo.SortTitle,
		OriginalTitle:  nfo.OriginalTitle,
		Year:           t.Year,
		Rating:         t.item.Rating,
		OfficialRating: nfo.OfficialRating,
		Genres:         nfo.Genres,
		TMDbID:         t.tmdb,
		IMDbID:         t.imdb,
		TVDbID:         t.tvdb,
		Width:          t.item.Width,
		Height:         t.item.Height,
		VideoCodec:     t.item.VideoCodec,
		AudioCodec:     t.item.AudioCodec,
		Container:      t.item.Container,
		SizeBytes:      totalSize,
		EpisodeCount:   len(t.episodes),
		SeasonCount:    len(seasons),
		Dir:            t.dir,
		RelDir:         filepath.ToSlash(relDir),
		Flat:           t.flat,
		HasNFO:         hasNFO,
		HasPoster:      assets["poster"].Present,
		HasFanart:      assets["fanart"].Present,
		HasLogo:        assets["logo"].Present,
		HasTrailer:     assets["trailer"].Present,
		HasTheme:       assets["theme"].Present,
		MissingActors:  t.Missing.Actors,
		MissingSeasons: t.Missing.Seasons,
		MissingStills:  t.Missing.Stills,
		Missing:        t.Missing,
		Unavailable:    t.Unavailable,
		Unmatched:      t.Unmatched,
		PosterV:        assets["poster"].MTime,
		BackdropV:      assets["fanart"].MTime,
		MTime:          maxMTime,
	}

	d := StudioTitleDetail{
		Title:   titleSummary,
		NFOPath: t.nfo,
		HasNFO:  hasNFO,
		NFO:     nfo,
		Assets:  assets,
		Files:   files,
		Seasons: seasons,
		Missing: t.Missing,
		Unavail: t.Unavailable,
	}
	if hasNFO || len(nfoBytes) == 0 {
		if err := s.rememberDetail(ctx, t, d, string(nfoBytes), observed); err != nil {
			return StudioTitleDetail{}, err
		}
		saved, _, err := s.savedDetail(ctx, id)
		return saved, err
	}
	return d, nil
}

func seasonPosterStatus(showDir, seasonDir string, season int) StudioAssetStatus {
	var names []string
	if season == 0 {
		names = []string{"season-specials-poster"}
	} else {
		names = []string{fmt.Sprintf("season%02d-poster", season), fmt.Sprintf("season%d-poster", season)}
	}
	if seasonDir != "" {
		if st := statImageBase(seasonDir, append([]string{"poster", "folder"}, names...)...); st.Present {
			return st
		}
	}
	return statImageBase(showDir, names...)
}

// StudioSeasonPosterPath finds the on-disk poster file for a TV show's season.
func (s *Service) StudioSeasonPosterPath(ctx context.Context, id string, season int) (string, error) {
	t, _, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return "", err
	}
	sdir := t.seasonOf[season]
	var names []string
	if season == 0 {
		names = []string{"season-specials-poster"}
	} else {
		names = []string{fmt.Sprintf("season%02d-poster", season), fmt.Sprintf("season%d-poster", season)}
	}
	if sdir != "" {
		if files, _, _ := readDirNameSet(sdir); files != nil {
			for _, b := range append([]string{"poster", "folder"}, names...) {
				for _, e := range imageExts {
					if files[b+e] {
						return filepath.Join(sdir, b+e), nil
					}
				}
			}
		}
	}
	if files, _, _ := readDirNameSet(t.dir); files != nil {
		for _, b := range names {
			for _, e := range imageExts {
				if files[b+e] {
					return filepath.Join(t.dir, b+e), nil
				}
			}
		}
	}
	return "", os.ErrNotExist
}

func (s *Service) refreshSingleUpkeepTitleKeepCache(ctx context.Context, id string) {
	s.upkeep.mu.Lock()
	existing := s.upkeep.titles[id]
	s.upkeep.mu.Unlock()
	if existing != nil {
		s.refreshAuditTitles(ctx, []*upkeepTitle{existing})
	} else {
		s.revision.Add(1)
	}
}

func (s *Service) refreshSingleUpkeepTitle(ctx context.Context, id string) {
	s.InvalidateStudioCatalog()
	s.refreshSingleUpkeepTitleKeepCache(ctx, id)
}

// StartBatchRescrape re-scrapes a batch of titles in the background as a
// tracked upkeep task so it survives tab/view switches, reports live progress
// in Studio Activity, and supports cancellation.
func (s *Service) StartBatchRescrape(ids, sections []string) error {
	if s.tmdb == nil && s.tvdbClient() == nil {
		return errors.New("TMDb is not configured")
	}
	if len(ids) == 0 {
		return errors.New("no titles selected")
	}
	ctx, err := s.startTask(TaskRescrape, false)
	if err != nil {
		return err
	}
	stage := "Re-scraping titles"
	if len(sections) == 1 && strings.EqualFold(strings.TrimSpace(sections[0]), "cast") {
		stage = "Refreshing cast"
	}
	idsCopy := append([]string(nil), ids...)
	secCopy := append([]string(nil), sections...)
	s.bump(func(t *UpkeepTask) {
		t.Stage = stage
		t.Total = len(idsCopy)
	})
	go func() {
		var runErr error
		defer func() {
			s.InvalidateStudioCatalog()
			s.endTask(ctx, runErr)
		}()
		for i, id := range idsCopy {
			if ctx.Err() != nil {
				return
			}
			label := id
			if t, _, rerr := s.resolveStudioTitleLite(ctx, id); rerr == nil && t != nil && t.Title != "" {
				label = t.Title
			}
			s.bump(func(t *UpkeepTask) {
				t.Current = label
				t.Done = i
			})
			if _, err := s.StudioRescrape(ctx, id, 0, secCopy); err != nil {
				if ctx.Err() != nil {
					return
				}
				s.bump(func(t *UpkeepTask) {
					t.Failed++
					if len(t.Issues) < 40 {
						t.Issues = append(t.Issues, UpkeepIssue{Title: label, Message: err.Error()})
					}
				})
			} else {
				s.bump(func(t *UpkeepTask) {
					t.Changed++
				})
			}
			s.bump(func(t *UpkeepTask) {
				t.Done = i + 1
			})
		}
	}()
	return nil
}

// StudioRescrape selectively refreshes chosen sections ("metadata", "cast",
// "ratings", "ids") from TMDb without clobbering untouched fields.
func (s *Service) StudioRescrape(ctx context.Context, id string, overrideTMDbID int, sections []string) (StudioTitleDetail, error) {
	if s.tmdb == nil && s.tvdbClient() == nil {
		return StudioTitleDetail{}, errors.New("TMDb is not configured")
	}
	t, detail, existing, err := s.rescrapeInput(ctx, id)
	if err != nil {
		return StudioTitleDetail{}, err
	}
	tmdbID := overrideTMDbID
	if tmdbID <= 0 {
		var reason string
		tmdbID, reason = s.resolveTMDb(ctx, t)
		if tmdbID <= 0 && !(t.Kind == "tv" && t.tvdb > 0 && s.tvdbClient() != nil) {
			if reason == "" {
				reason = "could not resolve TMDb ID"
			}
			return StudioTitleDetail{}, errors.New(reason)
		}
	}
	sec := map[string]bool{}
	for _, x := range sections {
		sec[strings.ToLower(strings.TrimSpace(x))] = true
	}
	if len(sec) == 0 {
		sec["metadata"], sec["cast"], sec["ratings"], sec["ids"], sec["episodes"] = true, true, true, true, true
	}

	updated := existing
	rootTag := "movie"
	if t.Kind == "tv" {
		rootTag = "tvshow"
	}

	if t.Kind == "movie" {
		m, err := s.fetchMovieMeta(ctx, tmdbID)
		if err != nil {
			return StudioTitleDetail{}, err
		}
		if strings.TrimSpace(existing) == "" {
			data, err := movieNFO(m, filepath.Base(t.item.Path), s.nfoCertCountries()...)
			if err != nil {
				return StudioTitleDetail{}, err
			}
			updated = string(data)
		} else {
			doc := existing
			if sec["metadata"] {
				cert := pickMovieCert(m, s.nfoCertCountries()...)
				_, directors, writers := people(m.Credits)
				doc = patchXMLSingleTag(doc, rootTag, "title", m.Title)
				doc = patchXMLSingleTag(doc, rootTag, "originaltitle", m.OriginalTitle)
				if y := yearOf(m.ReleaseDate); y > 0 {
					doc = patchXMLSingleTag(doc, rootTag, "year", strconv.Itoa(y))
				}
				doc = patchXMLSingleTag(doc, rootTag, "premiered", m.ReleaseDate)
				if m.Runtime > 0 {
					doc = patchXMLSingleTag(doc, rootTag, "runtime", strconv.Itoa(m.Runtime))
				}
				doc = patchXMLSingleTag(doc, rootTag, "tagline", m.Tagline)
				doc = patchXMLSingleTag(doc, rootTag, "plot", m.Overview)
				if cert != "" {
					doc = patchXMLSingleTag(doc, rootTag, "mpaa", cert)
					doc = patchXMLSingleTag(doc, rootTag, "certification", cert)
				}
				doc = patchXMLListTag(doc, rootTag, "genre", names(m.Genres))
				doc = patchXMLListTag(doc, rootTag, "studio", names(m.Companies))
				doc = patchXMLListTag(doc, rootTag, "country", names(m.Countries))
				doc = patchXMLListTag(doc, rootTag, "director", directors)
				doc = patchXMLListTag(doc, rootTag, "credits", writers)
			}
			if sec["ids"] {
				imdb := m.IMDb
				if imdb == "" {
					imdb = m.External.IMDb
				}
				doc = patchXMLSingleTag(doc, rootTag, "tmdbid", strconv.Itoa(m.ID))
				doc = patchXMLUniqueID(doc, rootTag, "tmdb", strconv.Itoa(m.ID))
				if imdb != "" {
					doc = patchXMLUniqueID(doc, rootTag, "imdb", imdb)
				}
			}
			if sec["ratings"] && m.VoteCount > 0 {
				doc, _ = setRating(doc, reTMDbBlock, "themoviedb", &ratingValue{Value: m.VoteAverage, Votes: m.VoteCount})
			}
			if sec["cast"] {
				actors, _, _ := people(m.Credits)
				doc = patchXMLActors(doc, rootTag, actors)
			}
			if !wellFormedXML(doc) {
				return StudioTitleDetail{}, fmt.Errorf("rescraped NFO XML is not well-formed")
			}
			updated = doc
		}
		if sec["cast"] && !t.flat {
			var w []string
			s.saveActors(ctx, t.dir, m.Credits, &w)
		}
	} else {
		m, usedTVDb, err := s.fetchShowMetaWithFallback(ctx, tmdbID, t.tvdb)
		if err != nil {
			return StudioTitleDetail{}, err
		}
		tvdbID := t.tvdb
		if tvdbID <= 0 {
			tvdbID = m.External.TVDb
		}
		if strings.TrimSpace(existing) == "" {
			data, err := showNFO(m, s.nfoCertCountries()...)
			if err != nil {
				return StudioTitleDetail{}, err
			}
			updated = string(data)
		} else if sec["metadata"] || sec["ids"] || sec["ratings"] || sec["cast"] {
			doc := existing
			if sec["metadata"] {
				cert := pickShowCert(m, s.nfoCertCountries()...)
				doc = patchXMLSingleTag(doc, rootTag, "title", m.Name)
				doc = patchXMLSingleTag(doc, rootTag, "originaltitle", m.OriginalName)
				if y := yearOf(m.FirstAir); y > 0 {
					doc = patchXMLSingleTag(doc, rootTag, "year", strconv.Itoa(y))
				}
				doc = patchXMLSingleTag(doc, rootTag, "premiered", m.FirstAir)
				if len(m.RunTimes) > 0 && m.RunTimes[0] > 0 {
					doc = patchXMLSingleTag(doc, rootTag, "runtime", strconv.Itoa(m.RunTimes[0]))
				}
				doc = patchXMLSingleTag(doc, rootTag, "tagline", m.Tagline)
				doc = patchXMLSingleTag(doc, rootTag, "plot", m.Overview)
				if m.Status != "" {
					doc = patchXMLSingleTag(doc, rootTag, "status", m.Status)
				}
				if cert != "" {
					doc = patchXMLSingleTag(doc, rootTag, "mpaa", cert)
					doc = patchXMLSingleTag(doc, rootTag, "certification", cert)
				}
				doc = patchXMLListTag(doc, rootTag, "genre", names(m.Genres))
				doc = patchXMLListTag(doc, rootTag, "studio", names(m.Networks))
				doc = patchXMLListTag(doc, rootTag, "country", names(m.Countries))
			}
			if sec["ids"] {
				if m.ID > 0 {
					doc = patchXMLSingleTag(doc, rootTag, "tmdbid", strconv.Itoa(m.ID))
					doc = patchXMLUniqueID(doc, rootTag, "tmdb", strconv.Itoa(m.ID))
				}
				if m.External.IMDb != "" {
					doc = patchXMLUniqueID(doc, rootTag, "imdb", m.External.IMDb)
				}
				if m.External.TVDb > 0 {
					doc = patchXMLUniqueID(doc, rootTag, "tvdb", strconv.Itoa(m.External.TVDb))
				}
			}
			if sec["ratings"] && m.VoteCount > 0 {
				doc, _ = setRating(doc, reTMDbBlock, "themoviedb", &ratingValue{Value: m.VoteAverage, Votes: m.VoteCount})
			}
			if sec["cast"] {
				actors, _, _ := people(m.Credits)
				doc = patchXMLActors(doc, rootTag, actors)
			}
			if !wellFormedXML(doc) {
				return StudioTitleDetail{}, fmt.Errorf("rescraped NFO XML is not well-formed")
			}
			updated = doc
		}
		if sec["cast"] && !t.flat {
			var w []string
			s.saveActors(ctx, t.dir, m.Credits, &w)
		}
		if sec["episodes"] && len(t.episodes) > 0 {
			showTitle := strings.TrimSpace(m.Name)
			if showTitle == "" {
				showTitle = t.Title
			}
			if err := s.rescrapeShowEpisodes(ctx, t, tmdbID, tvdbID, usedTVDb, showTitle); err != nil {
				return StudioTitleDetail{}, err
			}
		}
	}

	if sec["episodes"] && t.Kind == "tv" {
		if err := s.overlayEpisodes(ctx, &detail); err != nil {
			return detail, err
		}
	}
	if updated == existing {
		return detail, nil
	}
	result, err := s.commitDocument(ctx, t, detail, updated, nil, sec["cast"] || existing == "")
	if err == nil {
		s.clearUnavailable(ctx, t.ID, "")
	}
	return result, err
}

func (s *Service) rescrapeInput(ctx context.Context, id string) (*upkeepTitle, StudioTitleDetail, string, error) {
	t, _, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return nil, StudioTitleDetail{}, "", err
	}
	if _, err = s.StudioTitleDetail(ctx, id); err != nil {
		return nil, StudioTitleDetail{}, "", err
	}
	d, raw, err := s.savedDetail(ctx, id)
	if err != nil {
		return nil, d, "", err
	}
	t.nfo = d.NFOPath
	t.imdb = d.NFO.IMDbID
	t.tmdb, _ = strconv.Atoi(d.NFO.TMDbID)
	t.tvdb, _ = strconv.Atoi(d.NFO.TVDbID)
	return t, d, raw, nil
}

func (s *Service) rescrapeShowEpisodes(ctx context.Context, t *upkeepTitle, tmdbID, tvdbID int, preferTVDb bool, showTitle string) error {
	seasonData := map[int]map[int]tmdbEpisode{}
	for _, ep := range t.episodes {
		if _, loaded := seasonData[ep.season]; loaded {
			continue
		}
		eps, err := s.fetchSeasonEpisodesWithFallback(ctx, tmdbID, tvdbID, ep.season, preferTVDb)
		if err != nil {
			seasonData[ep.season] = map[int]tmdbEpisode{}
			continue
		}
		seasonData[ep.season] = eps
	}
	for _, ep := range t.episodes {
		epData, ok := seasonData[ep.season][ep.episode]
		if !ok {
			continue
		}
		target, detail, raw, err := s.episodeInput(ctx, t, ep)
		if err != nil {
			return err
		}
		if detail.ExportState == "conflict" {
			return ErrStaleMetadata
		}
		extFor := func() tmdbExternal {
			if preferTVDb || tmdbID <= 0 || s.tmdb == nil {
				return tmdbExternal{TVDb: epData.TVDbID}
			}
			return s.episodeExternal(ctx, tmdbID, ep.season, ep.episode)
		}
		doc := raw
		if strings.TrimSpace(raw) == "" {
			data, err := renderNFO(episodeDoc(showTitle, epData, ep.season, ep.episode, extFor(), filepath.Base(ep.video)))
			if err != nil {
				return err
			}
			doc = string(data)
		} else {
			if !wellFormedXML(raw) || len(reNFODoc.FindAllStringIndex(raw, 2)) != 1 {
				return fmt.Errorf("cannot safely rescrape malformed or multi-episode file %s", target.nfo)
			}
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
		}
		if doc != raw {
			if !wellFormedXML(doc) {
				return fmt.Errorf("invalid episode XML for %s", target.nfo)
			}
			if _, err := s.commitDocument(ctx, target, detail, doc, nil, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func readEpisodeNFOTitle(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "title" {
			var v string
			if err := dec.DecodeElement(&v, &se); err == nil {
				return strings.TrimSpace(v)
			}
			return ""
		}
	}
}

type tmdbImageRich struct {
	Path     string  `json:"file_path"`
	Language string  `json:"iso_639_1"`
	Vote     float64 `json:"vote_average"`
	Votes    int     `json:"vote_count"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
}

type tmdbImagesRich struct {
	Posters   []tmdbImageRich `json:"posters"`
	Backdrops []tmdbImageRich `json:"backdrops"`
	Logos     []tmdbImageRich `json:"logos"`
}

// StudioArtworkOptions lists all selectable artwork candidates from TMDb and
// Fanart.tv for a title's poster, fanart, logo, or season poster slot.
func (s *Service) StudioArtworkOptions(ctx context.Context, id, kind string, season int) (StudioArtworkResponse, error) {
	t, _, err := s.resolveStudioTitle(ctx, id)
	if err != nil {
		return StudioArtworkResponse{}, err
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = "poster"
	}
	res := StudioArtworkResponse{Kind: kind, Season: season, Candidates: []StudioArtworkCandidate{}}

	switch kind {
	case "poster":
		if t.Kind == "movie" && t.flat {
			st := stem(t.item.Path)
			res.Current = statImageBase(t.dir, st+"-poster", st)
		} else if t.Kind == "movie" {
			st := stem(t.item.Path)
			res.Current = statImageBase(t.dir, "poster", "folder", "cover", st+"-poster", st)
		} else {
			res.Current = statImageBase(t.dir, "poster", "folder", "cover")
		}
	case "fanart":
		if t.Kind == "movie" && t.flat {
			res.Current = statImageBase(t.dir, stem(t.item.Path)+"-fanart")
		} else if t.Kind == "movie" {
			res.Current = statImageBase(t.dir, "fanart", "backdrop", stem(t.item.Path)+"-fanart")
		} else {
			res.Current = statImageBase(t.dir, "fanart", "backdrop")
		}
	case "logo":
		res.Current = statImageBase(t.dir, "clearlogo", "clearlogoart", "logo", "clearart")
	case "season":
		res.Current = seasonPosterStatus(t.dir, t.seasonOf[season], season)
	default:
		return res, fmt.Errorf("unknown artwork kind %q", kind)
	}

	hasTVDb := t.Kind == "tv" && t.tvdb > 0 && s.tvdbClient() != nil
	hasFanartTV := t.Kind == "tv" && t.tvdb > 0 && s.fetchFanart != nil && kind != "season"
	if s.tmdb == nil && !hasTVDb && !hasFanartTV {
		res.Warning = "TMDb is not configured"
		return res, nil
	}
	var tmdbID int
	var reason string
	if s.tmdb != nil {
		tmdbID, reason = s.resolveTMDb(ctx, t)
	}
	res.TMDbID = tmdbID
	if tmdbID <= 0 && !hasTVDb && !hasFanartTV {
		res.Warning = reason
		if res.Warning == "" {
			res.Warning = "No TMDb ID linked — identify the title first"
		}
		return res, nil
	}

	var raw tmdbImagesRich
	if tmdbID > 0 && s.tmdb != nil {
		var tmdbPath string
		if kind == "season" && t.Kind == "tv" {
			tmdbPath = fmt.Sprintf("/3/tv/%d/season/%d/images", tmdbID, season)
		} else {
			tmdbPath = fmt.Sprintf("/3/%s/%d/images", t.Kind, tmdbID)
		}
		if err := s.tmdb.Get(ctx, tmdbPath, nil, &raw); err != nil {
			res.Warning = "TMDb images: " + err.Error()
		}
	}

	var list []tmdbImageRich
	previewSize := "w500"
	switch kind {
	case "poster", "season":
		list = raw.Posters
		previewSize = "w342"
	case "fanart":
		list = raw.Backdrops
		previewSize = "w780"
	case "logo":
		list = raw.Logos
		previewSize = "w500"
	}

	langRank := func(lang string) int {
		switch lang {
		case "":
			if kind == "fanart" {
				return 0
			}
			return 2
		case "en":
			if kind == "fanart" {
				return 1
			}
			return 0
		case "de":
			if kind == "fanart" {
				return 2
			}
			return 1
		default:
			return 3
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := langRank(list[i].Language), langRank(list[j].Language)
		if ri != rj {
			return ri < rj
		}
		if list[i].Vote != list[j].Vote {
			return list[i].Vote > list[j].Vote
		}
		return list[i].Votes > list[j].Votes
	})

	for _, img := range list {
		if img.Path == "" {
			continue
		}
		res.Candidates = append(res.Candidates, StudioArtworkCandidate{
			ID:         "tmdb:" + img.Path,
			Source:     "tmdb",
			PreviewURL: tmdbImageBase + previewSize + img.Path,
			FullURL:    tmdbImageBase + "original" + img.Path,
			Width:      img.Width,
			Height:     img.Height,
			Language:   img.Language,
			Vote:       img.Vote,
			Votes:      img.Votes,
		})
	}

	// Include TheTVDB v4 artwork candidates for TV shows when configured.
	if hasTVDb {
		if art, err := s.tvdbArtwork(ctx, t.tvdb); err == nil {
			var tvList []tmdbImageRich
			switch kind {
			case "poster":
				tvList = art.Show.Posters
			case "fanart":
				tvList = art.Show.Backdrops
			case "logo":
				tvList = art.Show.Logos
			case "season":
				tvList = art.Seasons[season]
			}
			sort.SliceStable(tvList, func(i, j int) bool {
				ri, rj := langRank(tvList[i].Language), langRank(tvList[j].Language)
				if ri != rj {
					return ri < rj
				}
				return tvList[i].Vote > tvList[j].Vote
			})
			for _, img := range tvList {
				if img.Path == "" {
					continue
				}
				res.Candidates = append(res.Candidates, StudioArtworkCandidate{
					ID:         "tvdb:" + img.Path,
					Source:     "tvdb",
					PreviewURL: img.Path,
					FullURL:    img.Path,
					Width:      img.Width,
					Height:     img.Height,
					Language:   img.Language,
					Vote:       img.Vote,
					Votes:      img.Votes,
				})
			}
			if len(tvList) > 0 && strings.HasPrefix(res.Warning, "TMDb images:") {
				res.Warning = ""
			}
		}
	}

	// Also include Fanart.tv candidates when configured
	if s.fetchFanart != nil && kind != "season" {
		fanartKind, fanartID := "movies", tmdbID
		if t.Kind == "tv" {
			fanartKind, fanartID = "tv", t.tvdb
			if fanartID <= 0 && tmdbID > 0 && s.tmdb != nil {
				if full, err := s.showFull(ctx, tmdbID); err == nil {
					fanartID = full.External.TVDb
				}
			}
		}
		if fanartID > 0 {
			var art fanartArt
			if err := s.cached(ctx, fmt.Sprintf("fanart:%s:%d", fanartKind, fanartID), &art, func() (any, error) {
				return s.fetchFanart(ctx, fanartKind, fanartID)
			}); err == nil {
				addFanart := func(imgs []fanartImage) {
					for _, fi := range imgs {
						u, err := url.Parse(fi.URL)
						if err != nil || !(u.Hostname() == "fanart.tv" || strings.HasSuffix(u.Hostname(), ".fanart.tv")) {
							continue
						}
						u.Scheme = "https"
						likes, _ := strconv.Atoi(fi.Likes)
						lang := fi.Lang
						if lang == "00" {
							lang = ""
						}
						res.Candidates = append(res.Candidates, StudioArtworkCandidate{
							ID:         "fanart:" + u.String(),
							Source:     "fanart",
							PreviewURL: u.String(),
							FullURL:    u.String(),
							Language:   lang,
							Votes:      likes,
						})
					}
				}
				switch kind {
				case "logo":
					if t.Kind == "movie" {
						addFanart(art.HDMovieLogo)
						addFanart(art.MovieLogo)
					} else {
						addFanart(art.HDTVLogo)
						addFanart(art.TVLogo)
					}
				case "poster":
					if t.Kind == "movie" {
						addFanart(art.MoviePoster)
					} else {
						addFanart(art.TVPoster)
					}
				case "fanart":
					if t.Kind == "movie" {
						addFanart(art.MovieBackground)
					} else {
						addFanart(art.ShowBackground)
					}
				}
			}
		}
	}

	if len(res.Candidates) > 120 {
		res.Candidates = res.Candidates[:120]
	}
	return res, nil
}

func allowedArtworkURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("invalid image URL")
	}
	host := strings.ToLower(u.Hostname())
	if host == "image.tmdb.org" || host == "fanart.tv" || strings.HasSuffix(host, ".fanart.tv") || host == "thetvdb.com" || strings.HasSuffix(host, ".thetvdb.com") {
		u.Scheme = "https"
		return u.String(), nil
	}
	return "", fmt.Errorf("artwork host %q is not allowed", host)
}

// StudioApplyArtwork downloads the selected artwork URL and atomically replaces
// the canonical image file on disk, then triggers a scoped library rescan.
func (s *Service) StudioApplyArtwork(ctx context.Context, id, kind string, season int, rawURL string) (StudioAssetStatus, error) {
	t, _, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return StudioAssetStatus{}, err
	}
	link, err := allowedArtworkURL(rawURL)
	if err != nil {
		return StudioAssetStatus{}, err
	}
	data, err := s.fetchImage(ctx, link)
	if err != nil {
		return StudioAssetStatus{}, err
	}
	ext := ".jpg"
	if strings.HasPrefix(string(data), "\x89PNG") {
		ext = ".png"
	}

	var targetDir, baseName string
	var replaceBases []string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "poster":
		targetDir = t.dir
		if t.Kind == "movie" && t.flat {
			baseName = stem(t.item.Path) + "-poster"
			replaceBases = []string{baseName}
		} else {
			baseName = "poster"
			replaceBases = []string{"poster"}
		}
	case "fanart":
		targetDir = t.dir
		if t.Kind == "movie" && t.flat {
			baseName = stem(t.item.Path) + "-fanart"
			replaceBases = []string{baseName}
		} else {
			baseName = "fanart"
			replaceBases = []string{"fanart", "backdrop"}
		}
	case "logo":
		if t.Kind == "movie" && t.flat {
			return StudioAssetStatus{}, fmt.Errorf("flat movie folders do not support clearlogos")
		}
		targetDir = t.dir
		baseName = "clearlogo"
		replaceBases = []string{"clearlogo", "clearlogoart", "logo"}
	case "season":
		if t.Kind != "tv" {
			return StudioAssetStatus{}, fmt.Errorf("season posters are only for TV shows")
		}
		if sdir := t.seasonOf[season]; sdir != "" {
			targetDir = sdir
		} else {
			targetDir = t.dir
		}
		if season == 0 {
			baseName = "season-specials-poster"
		} else {
			baseName = fmt.Sprintf("season%02d-poster", season)
		}
		replaceBases = []string{baseName, "poster", "folder"}
		if targetDir == t.dir {
			replaceBases = []string{baseName}
		}
	default:
		return StudioAssetStatus{}, fmt.Errorf("unknown artwork kind %q", kind)
	}

	targetPath := filepath.Join(targetDir, baseName+ext)
	if err := writeAtomicFile(targetPath, data); err != nil {
		return StudioAssetStatus{}, err
	}
	// Remove stale alternate-extension files for the same slot so scanner picks up the new file.
	for _, b := range replaceBases {
		for _, e := range imageExts {
			cand := filepath.Join(targetDir, b+e)
			if filepath.Clean(cand) == filepath.Clean(targetPath) {
				continue
			}
			_ = os.Remove(cand)
		}
	}

	_, _ = s.db.ExecContext(ctx, `DELETE FROM studio_metadata WHERE title_id=? AND state='synced'`, id)
	s.clearUnavailable(ctx, t.ID, kind)
	s.rescan(map[string]map[string]bool{t.lib.ID: {t.dir: true}})
	s.refreshSingleUpkeepTitle(ctx, t.ID)

	st, err := os.Stat(targetPath)
	if err != nil {
		return StudioAssetStatus{Present: true, File: filepath.Base(targetPath)}, nil
	}
	return StudioAssetStatus{
		Present: true,
		File:    filepath.Base(targetPath),
		Size:    st.Size(),
		MTime:   st.ModTime().Unix(),
	}, nil
}

// ensure json import stays used when needed
var _ = json.Marshal
