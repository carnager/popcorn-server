package organizer

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const tmdbImageBase = "https://image.tmdb.org/t/p/"

type tmdbName struct {
	Name string `json:"name"`
}

type tmdbCredits struct {
	Cast []struct {
		ID        int    `json:"id"`
		Name      string `json:"name"`
		Character string `json:"character"`
		Profile   string `json:"profile_path"`
		Order     int    `json:"order"`
	} `json:"cast"`
	Crew []struct {
		Name string `json:"name"`
		Job  string `json:"job"`
	} `json:"crew"`
}

type tmdbExternal struct {
	IMDb string `json:"imdb_id"`
	TVDb int    `json:"tvdb_id"`
}

type tmdbMovie struct {
	ID            int          `json:"id"`
	Title         string       `json:"title"`
	OriginalTitle string       `json:"original_title"`
	OriginalLang  string       `json:"original_language"`
	Overview      string       `json:"overview"`
	Tagline       string       `json:"tagline"`
	ReleaseDate   string       `json:"release_date"`
	Runtime       int          `json:"runtime"`
	VoteAverage   float64      `json:"vote_average"`
	VoteCount     int          `json:"vote_count"`
	IMDb          string       `json:"imdb_id"`
	Genres        []tmdbName   `json:"genres"`
	Companies     []tmdbName   `json:"production_companies"`
	Countries     []tmdbName   `json:"production_countries"`
	Credits       tmdbCredits  `json:"credits"`
	External      tmdbExternal `json:"external_ids"`
	ReleaseDates  struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Dates   []struct {
				Certification string `json:"certification"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
}

type tmdbShow struct {
	ID            int          `json:"id"`
	Name          string       `json:"name"`
	OriginalName  string       `json:"original_name"`
	OriginalLang  string       `json:"original_language"`
	Overview      string       `json:"overview"`
	Tagline       string       `json:"tagline"`
	FirstAir      string       `json:"first_air_date"`
	Status        string       `json:"status"`
	RunTimes      []int        `json:"episode_run_time"`
	VoteAverage   float64      `json:"vote_average"`
	VoteCount     int          `json:"vote_count"`
	Genres        []tmdbName   `json:"genres"`
	Networks      []tmdbName   `json:"networks"`
	Countries     []tmdbName   `json:"production_countries"`
	Credits       tmdbCredits  `json:"credits"`
	External      tmdbExternal `json:"external_ids"`
	ContentRating struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Rating  string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`
}

type tmdbEpisode struct {
	ID          int     `json:"id"`
	TVDbID      int     `json:"tvdb_id,omitempty"`
	Number      int     `json:"episode_number"`
	Season      int     `json:"season_number"`
	Name        string  `json:"name"`
	Overview    string  `json:"overview"`
	AirDate     string  `json:"air_date"`
	Runtime     int     `json:"runtime"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
	Still       string  `json:"still_path"`
	Crew        []struct {
		Name string `json:"name"`
		Job  string `json:"job"`
	} `json:"crew"`
}

type tmdbImage struct {
	Path     string  `json:"file_path"`
	Language string  `json:"iso_639_1"`
	Vote     float64 `json:"vote_average"`
	Votes    int     `json:"vote_count"`
	Width    int     `json:"width"`
}

type tmdbImages struct {
	Posters   []tmdbImage `json:"posters"`
	Backdrops []tmdbImage `json:"backdrops"`
	Logos     []tmdbImage `json:"logos"`
}

func langCountry(tag string) string {
	parts := strings.Split(strings.TrimSpace(tag), "-")
	if len(parts) >= 2 && len(parts[1]) == 2 {
		return strings.ToUpper(parts[1])
	}
	return ""
}

func pickMovieCert(m tmdbMovie, countries ...string) string {
	for _, want := range countries {
		if want == "" {
			continue
		}
		for _, r := range m.ReleaseDates.Results {
			if !strings.EqualFold(r.Country, want) {
				continue
			}
			for _, d := range r.Dates {
				if c := strings.TrimSpace(d.Certification); c != "" {
					return c
				}
			}
		}
	}
	return ""
}

func pickShowCert(m tmdbShow, countries ...string) string {
	for _, want := range countries {
		if want == "" {
			continue
		}
		for _, r := range m.ContentRating.Results {
			if strings.EqualFold(r.Country, want) {
				if c := strings.TrimSpace(r.Rating); c != "" {
					return c
				}
			}
		}
	}
	return ""
}

// fetchMovieMeta fetches movie metadata in the configured primary NFO language
// and fills any missing localized fields (title, overview, tagline, genres)
// from the configured fallback language.
func (s *Service) fetchMovieMeta(ctx context.Context, id int) (tmdbMovie, error) {
	primary, fallback := s.nfoLanguages()
	var m tmdbMovie
	if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/movie/%d", id), url.Values{"language": {primary}, "append_to_response": {"credits,release_dates,external_ids"}}, &m); err != nil {
		return tmdbMovie{}, err
	}
	needFallback := strings.TrimSpace(m.Title) == "" ||
		strings.TrimSpace(m.Overview) == "" ||
		strings.TrimSpace(m.Tagline) == "" ||
		len(m.Genres) == 0
	if fallback != "" && needFallback {
		var fb tmdbMovie
		if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/movie/%d", id), url.Values{"language": {fallback}}, &fb); err == nil {
			if strings.TrimSpace(m.Title) == "" {
				m.Title = fb.Title
			}
			if strings.TrimSpace(m.Overview) == "" {
				m.Overview = fb.Overview
			}
			if strings.TrimSpace(m.Tagline) == "" {
				m.Tagline = fb.Tagline
			}
			if len(m.Genres) == 0 && len(fb.Genres) > 0 {
				m.Genres = fb.Genres
			}
		}
	}
	return m, nil
}

// fetchShowMeta fetches TV show metadata in the configured primary NFO language
// and fills any missing localized fields (name, overview, tagline, genres) from
// the configured fallback language.
func (s *Service) fetchShowMeta(ctx context.Context, id int) (tmdbShow, error) {
	primary, fallback := s.nfoLanguages()
	var m tmdbShow
	if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d", id), url.Values{"language": {primary}, "append_to_response": {"credits,content_ratings,external_ids"}}, &m); err != nil {
		return tmdbShow{}, err
	}
	needFallback := strings.TrimSpace(m.Name) == "" ||
		strings.TrimSpace(m.Overview) == "" ||
		strings.TrimSpace(m.Tagline) == "" ||
		len(m.Genres) == 0
	if fallback != "" && needFallback {
		var fb tmdbShow
		if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d", id), url.Values{"language": {fallback}}, &fb); err == nil {
			if strings.TrimSpace(m.Name) == "" {
				m.Name = fb.Name
			}
			if strings.TrimSpace(m.Overview) == "" {
				m.Overview = fb.Overview
			}
			if strings.TrimSpace(m.Tagline) == "" {
				m.Tagline = fb.Tagline
			}
			if len(m.Genres) == 0 && len(fb.Genres) > 0 {
				m.Genres = fb.Genres
			}
		}
	}
	return m, nil
}

func (s *Service) movieFull(ctx context.Context, id int) (tmdbMovie, error) {
	primary, fallback := s.nfoLanguages()
	var out tmdbMovie
	err := s.cached(ctx, fmt.Sprintf("full:movie:%s:%s:%d", primary, fallback, id), &out, func() (any, error) {
		return s.fetchMovieMeta(ctx, id)
	})
	return out, err
}

func (s *Service) showFull(ctx context.Context, id int) (tmdbShow, error) {
	primary, fallback := s.nfoLanguages()
	var out tmdbShow
	err := s.cached(ctx, fmt.Sprintf("full:tv:%s:%s:%d", primary, fallback, id), &out, func() (any, error) {
		return s.fetchShowMeta(ctx, id)
	})
	return out, err
}

var reGenericEpisodeName = regexp.MustCompile(`(?i)^(?:episode|folge|épisode|episodio|episódio|aflevering|odcinek)\s*0*\d+$`)

func isGenericEpisodeName(name string) bool {
	s := strings.TrimSpace(name)
	return s == "" || reGenericEpisodeName.MatchString(s)
}

// fetchSeasonEpisodes loads a TV season from TMDb in the configured primary NFO
// language, falling back to the configured fallback language per episode when a
// title is empty/generic ("Episode 1"/"Folge 1") or the plot overview is empty.
func (s *Service) fetchSeasonEpisodes(ctx context.Context, showID, season int) (map[int]tmdbEpisode, error) {
	primary, fallback := s.nfoLanguages()
	var res struct {
		Episodes []tmdbEpisode `json:"episodes"`
	}
	if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d/season/%d", showID, season), url.Values{"language": {primary}}, &res); err != nil {
		return nil, err
	}
	m := make(map[int]tmdbEpisode, len(res.Episodes))
	needFallback := false
	for _, e := range res.Episodes {
		m[e.Number] = e
		if isGenericEpisodeName(e.Name) || strings.TrimSpace(e.Overview) == "" {
			needFallback = true
		}
	}
	if fallback != "" && needFallback {
		var fbRes struct {
			Episodes []tmdbEpisode `json:"episodes"`
		}
		if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d/season/%d", showID, season), url.Values{"language": {fallback}}, &fbRes); err == nil {
			for _, fb := range fbRes.Episodes {
				cur, ok := m[fb.Number]
				if !ok {
					m[fb.Number] = fb
					continue
				}
				if strings.TrimSpace(cur.Name) == "" || (isGenericEpisodeName(cur.Name) && !isGenericEpisodeName(fb.Name)) {
					cur.Name = fb.Name
				}
				if strings.TrimSpace(cur.Overview) == "" && strings.TrimSpace(fb.Overview) != "" {
					cur.Overview = fb.Overview
				}
				if cur.Still == "" {
					cur.Still = fb.Still
				}
				if cur.AirDate == "" {
					cur.AirDate = fb.AirDate
				}
				m[fb.Number] = cur
			}
		}
	}
	return m, nil
}

func (s *Service) seasonFull(ctx context.Context, showID, season int) (map[int]tmdbEpisode, error) {
	primary, fallback := s.nfoLanguages()
	out := map[int]tmdbEpisode{}
	err := s.cached(ctx, fmt.Sprintf("full:season:v3:%s:%s:%d:%d", primary, fallback, showID, season), &out, func() (any, error) {
		return s.fetchSeasonEpisodes(ctx, showID, season)
	})
	return out, err
}

func (s *Service) episodeExternal(ctx context.Context, showID, season, episode int) tmdbExternal {
	var out tmdbExternal
	_ = s.cached(ctx, fmt.Sprintf("external:%d:%d:%d", showID, season, episode), &out, func() (any, error) {
		var e tmdbExternal
		err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d/season/%d/episode/%d/external_ids", showID, season, episode), nil, &e)
		return e, err
	})
	return out
}

// imageLanguages asks for English, German and textless art, plus the title's
// own language: a Norwegian show may have its logo in Norwegian only.
func imageLanguages(original string) string {
	if original == "" || original == "en" || original == "de" {
		return "en,de,null"
	}
	return "en,de,null," + original
}

func (s *Service) images(ctx context.Context, kind string, id int, original string) (tmdbImages, error) {
	var out tmdbImages
	err := s.cached(ctx, fmt.Sprintf("images:%s:%d:%s", kind, id, original), &out, func() (any, error) {
		var m tmdbImages
		err := s.tmdb.Get(ctx, fmt.Sprintf("/3/%s/%d/images", kind, id), url.Values{"include_image_language": {imageLanguages(original)}}, &m)
		return m, err
	})
	return out, err
}

// pickImage applies the library's preference order for languages, then votes.
// An image in any other language is never chosen.
func pickImage(list []tmdbImage, languages ...string) string {
	rank := func(lang string) int {
		for i, l := range languages {
			if l == lang {
				return i
			}
		}
		return len(languages)
	}
	var sorted []tmdbImage
	for _, img := range list {
		if rank(img.Language) < len(languages) {
			sorted = append(sorted, img)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if ra, rb := rank(a.Language), rank(b.Language); ra != rb {
			return ra < rb
		}
		if a.Vote != b.Vote {
			return a.Vote > b.Vote
		}
		return a.Votes > b.Votes
	})
	if len(sorted) == 0 {
		return ""
	}
	return sorted[0].Path
}

// downloadImage fetches artwork and refuses anything that is not an image. A
// path is "/x.jpg" for the original or "h632/x.jpg" for a given size.
func downloadImage(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	link := path
	if strings.HasPrefix(path, "/") {
		link = tmdbImageBase + "original" + path
	} else if !strings.HasPrefix(path, "https://") && !strings.HasPrefix(path, "http://") {
		link = tmdbImageBase + path
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 40<<20))
	if err != nil {
		return nil, err
	}
	if !isImage(data) {
		return nil, fmt.Errorf("image: not a JPEG or PNG")
	}
	return data, nil
}

func isImage(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}) || bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
}

// ---- NFO ---------------------------------------------------------------------

type nfoUniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr"`
	Value   string `xml:",chardata"`
}

type nfoRatingValue struct {
	Default bool    `xml:"default,attr"`
	Max     int     `xml:"max,attr"`
	Name    string  `xml:"name,attr"`
	Value   float64 `xml:"value"`
	Votes   int     `xml:"votes"`
}

type nfoPerson struct {
	Name  string `xml:"name"`
	Role  string `xml:"role,omitempty"`
	Thumb string `xml:"thumb,omitempty"`
	Order int    `xml:"order"`
}

type nfoCommon struct {
	Title         string           `xml:"title"`
	OriginalTitle string           `xml:"originaltitle"`
	ShowTitle     string           `xml:"showtitle,omitempty"`
	Season        *int             `xml:"season,omitempty"`
	Episode       *int             `xml:"episode,omitempty"`
	Year          int              `xml:"year,omitempty"`
	Ratings       []nfoRatingValue `xml:"ratings>rating,omitempty"`
	UserRating    int              `xml:"userrating"`
	Plot          string           `xml:"plot"`
	Outline       string           `xml:"outline,omitempty"`
	Tagline       string           `xml:"tagline,omitempty"`
	Runtime       int              `xml:"runtime,omitempty"`
	MPAA          string           `xml:"mpaa,omitempty"`
	Certification string           `xml:"certification,omitempty"`
	ID            string           `xml:"id,omitempty"`
	UniqueIDs     []nfoUniqueID    `xml:"uniqueid"`
	Premiered     string           `xml:"premiered,omitempty"`
	Aired         string           `xml:"aired,omitempty"`
	Status        string           `xml:"status,omitempty"`
	Genres        []string         `xml:"genre"`
	Studios       []string         `xml:"studio"`
	Countries     []string         `xml:"country"`
	Credits       []string         `xml:"credits"`
	Directors     []string         `xml:"director"`
	Actors        []nfoPerson      `xml:"actor"`
	DateAdded     string           `xml:"dateadded,omitempty"`
	OriginalFile  string           `xml:"original_filename,omitempty"`
}

type nfoMovie struct {
	XMLName xml.Name `xml:"movie"`
	nfoCommon
}

type nfoShow struct {
	XMLName xml.Name `xml:"tvshow"`
	nfoCommon
}

type nfoEpisode struct {
	XMLName xml.Name `xml:"episodedetails"`
	nfoCommon
}

func renderNFO(docs ...any) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	b.WriteString("<!--created by popcornd-->\n")
	for _, doc := range docs {
		data, err := xml.MarshalIndent(doc, "", "  ")
		if err != nil {
			return nil, err
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

func names(list []tmdbName) []string {
	out := make([]string, 0, len(list))
	for _, n := range list {
		if n.Name != "" {
			out = append(out, n.Name)
		}
	}
	return out
}

func people(c tmdbCredits) (actors []nfoPerson, directors, writers []string) {
	for i, a := range c.Cast {
		if i >= 40 {
			break
		}
		p := nfoPerson{Name: a.Name, Role: a.Character, Order: i}
		if a.Profile != "" {
			if strings.HasPrefix(a.Profile, "https://") || strings.HasPrefix(a.Profile, "http://") {
				p.Thumb = a.Profile
			} else {
				p.Thumb = tmdbImageBase + "h632" + a.Profile
			}
		}
		actors = append(actors, p)
	}
	directors, writers = crewNames(c.Crew)
	return actors, directors, writers
}

func crewNames[T ~[]struct {
	Name string `json:"name"`
	Job  string `json:"job"`
}](crew T) (directors, writers []string) {
	seen := map[string]bool{}
	for _, m := range crew {
		key := m.Job + "\x00" + m.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		switch m.Job {
		case "Director":
			directors = append(directors, m.Name)
		case "Writer", "Screenplay", "Teleplay", "Story":
			if !contains(writers, m.Name) {
				writers = append(writers, m.Name)
			}
		}
	}
	return directors, writers
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func (s *Service) nfoRatings(ctx context.Context, id string, value float64, votes int) []nfoRatingValue {
	var ratings []nfoRatingValue
	if score, count := s.IMDbScore(ctx, id); score > 0 {
		ratings = append(ratings, nfoRatingValue{Default: true, Max: 10, Name: "imdb", Value: score, Votes: count})
	}
	if votes > 0 {
		ratings = append(ratings, nfoRatingValue{Default: len(ratings) == 0, Max: 10, Name: "themoviedb", Value: value, Votes: votes})
	}
	return ratings
}

func (svc *Service) movieNFO(ctx context.Context, m tmdbMovie, originalFile string, certCountries ...string) ([]byte, error) {
	if len(certCountries) == 0 {
		certCountries = []string{"DE", "US"}
	}
	cert := pickMovieCert(m, certCountries...)
	imdb := m.IMDb
	if imdb == "" {
		imdb = m.External.IMDb
	}
	ids := []nfoUniqueID{{Type: "tmdb", Default: imdb == "", Value: strconv.Itoa(m.ID)}}
	id := strconv.Itoa(m.ID)
	if imdb != "" {
		ids = append([]nfoUniqueID{{Type: "imdb", Default: true, Value: imdb}}, ids...)
		id = imdb
	}
	actors, directors, writers := people(m.Credits)
	return renderNFO(nfoMovie{nfoCommon: nfoCommon{
		Title: m.Title, OriginalTitle: m.OriginalTitle, Year: yearOf(m.ReleaseDate), Ratings: svc.nfoRatings(ctx, imdb, m.VoteAverage, m.VoteCount),
		Plot: m.Overview, Outline: m.Overview, Tagline: m.Tagline, Runtime: m.Runtime, MPAA: cert, Certification: cert,
		ID: id, UniqueIDs: ids, Premiered: m.ReleaseDate, Genres: names(m.Genres), Studios: names(m.Companies), Countries: names(m.Countries),
		Credits: writers, Directors: directors, Actors: actors, DateAdded: time.Now().Format("2006-01-02 15:04:05"), OriginalFile: originalFile,
	}})
}

func (svc *Service) showNFO(ctx context.Context, m tmdbShow, certCountries ...string) ([]byte, error) {
	if len(certCountries) == 0 {
		certCountries = []string{"DE", "US"}
	}
	cert := pickShowCert(m, certCountries...)
	var ids []nfoUniqueID
	id := ""
	if m.ID > 0 {
		id = strconv.Itoa(m.ID)
		ids = append(ids, nfoUniqueID{Type: "tmdb", Default: true, Value: id})
	}
	if m.External.TVDb > 0 {
		tvdbStr := strconv.Itoa(m.External.TVDb)
		ids = append(ids, nfoUniqueID{Type: "tvdb", Default: id == "", Value: tvdbStr})
		if id == "" {
			id = tvdbStr
		}
	}
	if m.External.IMDb != "" {
		ids = append(ids, nfoUniqueID{Type: "imdb", Default: id == "", Value: m.External.IMDb})
		if id == "" {
			id = m.External.IMDb
		}
	}
	runtime := 0
	if len(m.RunTimes) > 0 {
		runtime = m.RunTimes[0]
	}
	actors, _, _ := people(m.Credits)
	return renderNFO(nfoShow{nfoCommon: nfoCommon{
		Title: m.Name, OriginalTitle: m.OriginalName, ShowTitle: m.Name, Year: yearOf(m.FirstAir), Ratings: svc.nfoRatings(ctx, m.External.IMDb, m.VoteAverage, m.VoteCount),
		Plot: m.Overview, Outline: m.Overview, Tagline: m.Tagline, Runtime: runtime, MPAA: cert, Certification: cert, ID: id,
		UniqueIDs: ids, Premiered: m.FirstAir, Status: m.Status, Genres: names(m.Genres), Studios: names(m.Networks), Countries: names(m.Countries),
		Actors: actors, DateAdded: time.Now().Format("2006-01-02 15:04:05"),
	}})
}

// episodeDoc is one <episodedetails>; a file with several episodes has several.
func (svc *Service) episodeDoc(ctx context.Context, show string, e tmdbEpisode, season, number int, ext tmdbExternal, originalFile string) nfoEpisode {
	s, n := season, number
	var ids []nfoUniqueID
	if e.ID > 0 {
		ids = append(ids, nfoUniqueID{Type: "tmdb", Default: ext.TVDb == 0, Value: strconv.Itoa(e.ID)})
	}
	id := ""
	if ext.TVDb > 0 {
		id = strconv.Itoa(ext.TVDb)
		ids = append(ids, nfoUniqueID{Type: "tvdb", Default: true, Value: id})
	} else if e.ID > 0 {
		id = strconv.Itoa(e.ID)
	}
	if ext.IMDb != "" {
		ids = append(ids, nfoUniqueID{Type: "imdb", Value: ext.IMDb})
	}
	directors, writers := crewNames(e.Crew)
	return nfoEpisode{nfoCommon: nfoCommon{
		Title: e.Name, ShowTitle: show, Season: &s, Episode: &n, Ratings: svc.nfoRatings(ctx, ext.IMDb, e.VoteAverage, e.VoteCount), Plot: e.Overview,
		Runtime: e.Runtime, ID: id, UniqueIDs: ids, Premiered: e.AirDate, Aired: e.AirDate, Credits: writers, Directors: directors,
		DateAdded: time.Now().Format("2006-01-02 15:04:05"), OriginalFile: originalFile,
	}}
}
