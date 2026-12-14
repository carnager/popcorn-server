package organizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

var tvdbBaseURL = "https://api4.thetvdb.com/v4"

const tvdbArtworksBase = "https://artworks.thetvdb.com"

type tvdbClient struct {
	apiKey string
	http   *http.Client

	mu       sync.Mutex
	token    string
	tokenExp time.Time
}

func newTVDbClient(apiKey string) *tvdbClient {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil
	}
	return &tvdbClient{
		apiKey: key,
		http:   &http.Client{Timeout: 25 * time.Second},
	}
}

// TestTVDbKey verifies a TheTVDB v4 API key by performing a /login exchange.
func TestTVDbKey(ctx context.Context, apiKey string) error {
	c := newTVDbClient(apiKey)
	if c == nil {
		return errors.New("TVDb API key is empty")
	}
	return c.login(ctx)
}

func (c *tvdbClient) login(ctx context.Context) error {
	payload, _ := json.Marshal(map[string]string{"apikey": c.apiKey})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(tvdbBaseURL, "/")+"/login", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", organizerUA)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("tvdb login: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("tvdb login: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var errDoc struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &errDoc)
		if msg := strings.TrimSpace(errDoc.Message); msg != "" {
			return fmt.Errorf("tvdb login: HTTP %d (%s)", resp.StatusCode, msg)
		}
		return fmt.Errorf("tvdb login: HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return fmt.Errorf("tvdb login: invalid response: %w", err)
	}
	tok := strings.TrimSpace(doc.Data.Token)
	if tok == "" {
		return errors.New("tvdb login: empty token returned")
	}
	c.mu.Lock()
	c.token = tok
	c.tokenExp = time.Now().Add(20 * 24 * time.Hour)
	c.mu.Unlock()
	return nil
}

func (c *tvdbClient) bearerToken(ctx context.Context, forceRefresh bool) (string, error) {
	c.mu.Lock()
	tok := c.token
	exp := c.tokenExp
	c.mu.Unlock()
	if !forceRefresh && tok != "" && time.Now().Before(exp) {
		return tok, nil
	}
	if err := c.login(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	tok = c.token
	c.mu.Unlock()
	return tok, nil
}

func (c *tvdbClient) get(ctx context.Context, path string, dest any) error {
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := c.bearerToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		link := strings.TrimRight(tvdbBaseURL, "/") + path
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", organizerUA)

		resp, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("tvdb %s: %w", path, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("tvdb %s: %w", path, readErr)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("tvdb 404 (%w): %s", os.ErrNotExist, path)
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("tvdb HTTP %d: %s", resp.StatusCode, path)
		}
		if err := json.Unmarshal(body, dest); err != nil {
			return fmt.Errorf("tvdb JSON %s: %w", path, err)
		}
		return nil
	}
	return fmt.Errorf("tvdb %s: unauthorized", path)
}

func bcp47ToTVDbLang(tag string) string {
	base := strings.ToLower(strings.TrimSpace(strings.Split(tag, "-")[0]))
	switch base {
	case "de":
		return "deu"
	case "en":
		return "eng"
	case "fr":
		return "fra"
	case "es":
		return "spa"
	case "it":
		return "ita"
	case "pt":
		return "por"
	case "nl":
		return "nld"
	case "pl":
		return "pol"
	case "ja":
		return "jpn"
	case "ko":
		return "kor"
	case "tr":
		return "tur"
	case "ru":
		return "rus"
	case "sv":
		return "swe"
	case "no", "nb", "nn":
		return "nor"
	case "da":
		return "dan"
	case "fi":
		return "fin"
	case "cs":
		return "ces"
	case "zh":
		return "zho"
	default:
		return ""
	}
}

func tvdbLangToISO639_1(lang3 string) string {
	switch strings.ToLower(strings.TrimSpace(lang3)) {
	case "", "none":
		return ""
	case "deu", "ger", "de":
		return "de"
	case "eng", "en":
		return "en"
	case "fra", "fre", "fr":
		return "fr"
	case "spa", "es":
		return "es"
	case "ita", "it":
		return "it"
	case "por", "pt":
		return "pt"
	case "nld", "dut", "nl":
		return "nl"
	case "pol", "pl":
		return "pl"
	case "jpn", "ja":
		return "ja"
	case "kor", "ko":
		return "ko"
	case "tur", "tr":
		return "tr"
	case "rus", "ru":
		return "ru"
	case "swe", "sv":
		return "sv"
	case "nor", "no":
		return "no"
	case "dan", "da":
		return "da"
	case "fin", "fi":
		return "fi"
	case "ces", "cze", "cs":
		return "cs"
	case "zho", "chi", "zh":
		return "zh"
	default:
		s := strings.ToLower(strings.TrimSpace(lang3))
		if len(s) == 2 {
			return s
		}
		return s
	}
}

func tvdbCountryToISO2(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "":
		return ""
	case "usa", "us":
		return "US"
	case "deu", "ger", "de":
		return "DE"
	case "gbr", "uk", "gb":
		return "GB"
	case "can", "ca":
		return "CA"
	case "aus", "au":
		return "AU"
	case "fra", "fre", "fr":
		return "FR"
	case "esp", "es":
		return "ES"
	case "ita", "it":
		return "IT"
	case "jpn", "jp":
		return "JP"
	case "kor", "kr":
		return "KR"
	case "aut", "at":
		return "AT"
	case "che", "ch":
		return "CH"
	default:
		s := strings.ToUpper(strings.TrimSpace(c))
		if len(s) == 2 {
			return s
		}
		return s
	}
}

func tvdbImageURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return s
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return tvdbArtworksBase + s
}

type tvdbArtwork struct {
	ID        int     `json:"id"`
	Image     string  `json:"image"`
	Thumbnail string  `json:"thumbnail"`
	Language  string  `json:"language"`
	Type      int     `json:"type"`
	Score     float64 `json:"score"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	SeasonID  int     `json:"seasonId"`
}

type tvdbSeriesExtended struct {
	ID               int     `json:"id"`
	Name             string  `json:"name"`
	Overview         string  `json:"overview"`
	FirstAired       string  `json:"firstAired"`
	AverageRuntime   int     `json:"averageRuntime"`
	OriginalCountry  string  `json:"originalCountry"`
	OriginalLanguage string  `json:"originalLanguage"`
	Score            float64 `json:"score"`
	Status           struct {
		Name string `json:"name"`
	} `json:"status"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
	OriginalNetwork struct {
		Name string `json:"name"`
	} `json:"originalNetwork"`
	LatestNetwork struct {
		Name string `json:"name"`
	} `json:"latestNetwork"`
	RemoteIDs []struct {
		ID         string `json:"id"`
		Type       int    `json:"type"`
		SourceName string `json:"sourceName"`
	} `json:"remoteIds"`
	ContentRatings []struct {
		Name    string `json:"name"`
		Country string `json:"country"`
	} `json:"contentRatings"`
	Characters []struct {
		ID         int    `json:"id"`
		Name       string `json:"name"`
		PersonName string `json:"personName"`
		PeopleType string `json:"peopleType"`
		Image      string `json:"image"`
		URL        string `json:"url"`
		Sort       int    `json:"sort"`
	} `json:"characters"`
	Artworks []tvdbArtwork `json:"artworks"`
	Seasons  []struct {
		ID     int `json:"id"`
		Number int `json:"number"`
		Type   struct {
			ID   int    `json:"id"`
			Type string `json:"type"`
		} `json:"type"`
	} `json:"seasons"`
	NameTranslations     []string `json:"nameTranslations"`
	OverviewTranslations []string `json:"overviewTranslations"`
}

type tvdbTranslation struct {
	Name     string `json:"name"`
	Overview string `json:"overview"`
	Tagline  string `json:"tagline"`
	Language string `json:"language"`
}

type tvdbEpisode struct {
	ID           int    `json:"id"`
	SeasonNumber int    `json:"seasonNumber"`
	Number       int    `json:"number"`
	Name         string `json:"name"`
	Overview     string `json:"overview"`
	Aired        string `json:"aired"`
	Runtime      int    `json:"runtime"`
	Image        string `json:"image"`
}

func (c *tvdbClient) fetchSeriesExtended(ctx context.Context, tvdbID int) (tvdbSeriesExtended, error) {
	var resp struct {
		Data tvdbSeriesExtended `json:"data"`
	}
	if err := c.get(ctx, fmt.Sprintf("/series/%d/extended?meta=translations&short=false", tvdbID), &resp); err != nil {
		return tvdbSeriesExtended{}, err
	}
	if resp.Data.ID == 0 && strings.TrimSpace(resp.Data.Name) == "" {
		return tvdbSeriesExtended{}, fmt.Errorf("tvdb 404 (%w): series %d empty", os.ErrNotExist, tvdbID)
	}
	return resp.Data, nil
}

func (c *tvdbClient) fetchTranslation(ctx context.Context, tvdbID int, lang3 string) (tvdbTranslation, error) {
	var resp struct {
		Data tvdbTranslation `json:"data"`
	}
	if err := c.get(ctx, fmt.Sprintf("/series/%d/translations/%s", tvdbID, lang3), &resp); err != nil {
		return tvdbTranslation{}, err
	}
	return resp.Data, nil
}

func hasLang(list []string, lang string) bool {
	if len(list) == 0 {
		return true
	}
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), lang) {
			return true
		}
	}
	return false
}

func (c *tvdbClient) fetchShow(ctx context.Context, tvdbID int, primaryLang, fallbackLang string) (tmdbShow, error) {
	ext, err := c.fetchSeriesExtended(ctx, tvdbID)
	if err != nil {
		return tmdbShow{}, err
	}
	out := tmdbShow{
		ID:           0,
		Name:         strings.TrimSpace(ext.Name),
		OriginalName: strings.TrimSpace(ext.Name),
		OriginalLang: tvdbLangToISO639_1(ext.OriginalLanguage),
		Overview:     strings.TrimSpace(ext.Overview),
		FirstAir:     strings.TrimSpace(ext.FirstAired),
		Status:       strings.TrimSpace(ext.Status.Name),
		External: tmdbExternal{
			TVDb: tvdbID,
		},
	}
	if ext.AverageRuntime > 0 {
		out.RunTimes = []int{ext.AverageRuntime}
	}
	for _, g := range ext.Genres {
		if name := strings.TrimSpace(g.Name); name != "" {
			out.Genres = append(out.Genres, tmdbName{Name: name})
		}
	}
	if n := strings.TrimSpace(ext.OriginalNetwork.Name); n != "" {
		out.Networks = append(out.Networks, tmdbName{Name: n})
	}
	if n := strings.TrimSpace(ext.LatestNetwork.Name); n != "" && (len(out.Networks) == 0 || !strings.EqualFold(out.Networks[0].Name, n)) {
		out.Networks = append(out.Networks, tmdbName{Name: n})
	}
	if country := tvdbCountryToISO2(ext.OriginalCountry); country != "" {
		out.Countries = append(out.Countries, tmdbName{Name: country})
	}
	for _, r := range ext.RemoteIDs {
		rid := strings.TrimSpace(r.ID)
		if rid == "" {
			continue
		}
		if strings.EqualFold(r.SourceName, "IMDB") || strings.HasPrefix(rid, "tt") {
			out.External.IMDb = rid
			break
		}
	}
	for _, cr := range ext.ContentRatings {
		if name := strings.TrimSpace(cr.Name); name != "" {
			out.ContentRating.Results = append(out.ContentRating.Results, struct {
				Country string `json:"iso_3166_1"`
				Rating  string `json:"rating"`
			}{
				Country: tvdbCountryToISO2(cr.Country),
				Rating:  name,
			})
		}
	}

	chars := append([]struct {
		ID         int    `json:"id"`
		Name       string `json:"name"`
		PersonName string `json:"personName"`
		PeopleType string `json:"peopleType"`
		Image      string `json:"image"`
		URL        string `json:"url"`
		Sort       int    `json:"sort"`
	}(nil), ext.Characters...)
	sort.SliceStable(chars, func(i, j int) bool { return chars[i].Sort < chars[j].Sort })
	seenActor := map[string]bool{}
	for _, ch := range chars {
		if ch.PeopleType != "" && !strings.EqualFold(ch.PeopleType, "Actor") {
			continue
		}
		person := strings.TrimSpace(ch.PersonName)
		if person == "" {
			continue
		}
		key := strings.ToLower(person)
		if seenActor[key] {
			continue
		}
		seenActor[key] = true
		img := tvdbImageURL(ch.Image)
		if img == "" {
			img = tvdbImageURL(ch.URL)
		}
		out.Credits.Cast = append(out.Credits.Cast, struct {
			ID        int    `json:"id"`
			Name      string `json:"name"`
			Character string `json:"character"`
			Profile   string `json:"profile_path"`
			Order     int    `json:"order"`
		}{
			Name:      person,
			Character: strings.TrimSpace(ch.Name),
			Profile:   img,
			Order:     len(out.Credits.Cast),
		})
	}

	// Apply localized translations (primary, then fallback for still-empty fields).
	pLang := bcp47ToTVDbLang(primaryLang)
	fLang := bcp47ToTVDbLang(fallbackLang)
	var localizedName, localizedOverview, localizedTagline string
	if pLang != "" && (hasLang(ext.NameTranslations, pLang) || hasLang(ext.OverviewTranslations, pLang)) {
		if tr, err := c.fetchTranslation(ctx, tvdbID, pLang); err == nil {
			localizedName = strings.TrimSpace(tr.Name)
			localizedOverview = strings.TrimSpace(tr.Overview)
			localizedTagline = strings.TrimSpace(tr.Tagline)
		}
	}
	if fLang != "" && fLang != pLang && (localizedName == "" || localizedOverview == "" || localizedTagline == "") {
		if hasLang(ext.NameTranslations, fLang) || hasLang(ext.OverviewTranslations, fLang) {
			if tr, err := c.fetchTranslation(ctx, tvdbID, fLang); err == nil {
				if localizedName == "" {
					localizedName = strings.TrimSpace(tr.Name)
				}
				if localizedOverview == "" {
					localizedOverview = strings.TrimSpace(tr.Overview)
				}
				if localizedTagline == "" {
					localizedTagline = strings.TrimSpace(tr.Tagline)
				}
			}
		}
	}
	if localizedName != "" {
		out.Name = localizedName
	}
	if localizedOverview != "" {
		out.Overview = localizedOverview
	}
	if localizedTagline != "" {
		out.Tagline = localizedTagline
	}
	return out, nil
}

func (c *tvdbClient) fetchAllEpisodes(ctx context.Context, tvdbID int, lang3 string) ([]tvdbEpisode, error) {
	var all []tvdbEpisode
	for page := 0; page < 20; page++ {
		var path string
		if lang3 != "" {
			path = fmt.Sprintf("/series/%d/episodes/default/%s?page=%d", tvdbID, lang3, page)
		} else {
			path = fmt.Sprintf("/series/%d/episodes/default?page=%d", tvdbID, page)
		}
		var resp struct {
			Data struct {
				Episodes []tvdbEpisode `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next string `json:"next"`
			} `json:"links"`
		}
		if err := c.get(ctx, path, &resp); err != nil {
			if page == 0 {
				return nil, err
			}
			break
		}
		if len(resp.Data.Episodes) == 0 {
			break
		}
		all = append(all, resp.Data.Episodes...)
		if strings.TrimSpace(resp.Links.Next) == "" {
			break
		}
	}
	return all, nil
}

func (c *tvdbClient) fetchSeasonEpisodes(ctx context.Context, tvdbID, season int, primaryLang, fallbackLang string) (map[int]tmdbEpisode, error) {
	pLang := bcp47ToTVDbLang(primaryLang)
	fLang := bcp47ToTVDbLang(fallbackLang)

	eps, err := c.fetchAllEpisodes(ctx, tvdbID, pLang)
	if err != nil && pLang != "" {
		eps, err = c.fetchAllEpisodes(ctx, tvdbID, "")
	}
	if err != nil {
		return nil, err
	}
	m := make(map[int]tmdbEpisode)
	needFallback := false
	for _, e := range eps {
		if e.SeasonNumber != season || e.Number <= 0 {
			continue
		}
		te := tmdbEpisode{
			TVDbID:   e.ID,
			Number:   e.Number,
			Season:   e.SeasonNumber,
			Name:     strings.TrimSpace(e.Name),
			Overview: strings.TrimSpace(e.Overview),
			AirDate:  strings.TrimSpace(e.Aired),
			Runtime:  e.Runtime,
			Still:    tvdbImageURL(e.Image),
		}
		m[e.Number] = te
		if isGenericEpisodeName(te.Name) || te.Overview == "" || te.Still == "" {
			needFallback = true
		}
	}
	if fLang != "" && fLang != pLang && (needFallback || len(m) == 0) {
		if fbEps, ferr := c.fetchAllEpisodes(ctx, tvdbID, fLang); ferr == nil {
			for _, e := range fbEps {
				if e.SeasonNumber != season || e.Number <= 0 {
					continue
				}
				fb := tmdbEpisode{
					TVDbID:   e.ID,
					Number:   e.Number,
					Season:   e.SeasonNumber,
					Name:     strings.TrimSpace(e.Name),
					Overview: strings.TrimSpace(e.Overview),
					AirDate:  strings.TrimSpace(e.Aired),
					Runtime:  e.Runtime,
					Still:    tvdbImageURL(e.Image),
				}
				cur, ok := m[e.Number]
				if !ok {
					m[e.Number] = fb
					continue
				}
				if strings.TrimSpace(cur.Name) == "" || (isGenericEpisodeName(cur.Name) && !isGenericEpisodeName(fb.Name)) {
					cur.Name = fb.Name
				}
				if strings.TrimSpace(cur.Overview) == "" && fb.Overview != "" {
					cur.Overview = fb.Overview
				}
				if cur.Still == "" {
					cur.Still = fb.Still
				}
				if cur.AirDate == "" {
					cur.AirDate = fb.AirDate
				}
				if cur.Runtime == 0 {
					cur.Runtime = fb.Runtime
				}
				if cur.TVDbID == 0 {
					cur.TVDbID = fb.TVDbID
				}
				m[e.Number] = cur
			}
		}
	}
	return m, nil
}

type tvdbShowArtwork struct {
	Show    tmdbImagesRich            `json:"show"`
	Seasons map[int][]tmdbImageRich   `json:"seasons"`
}

func (c *tvdbClient) fetchArtwork(ctx context.Context, tvdbID int) (tvdbShowArtwork, error) {
	ext, err := c.fetchSeriesExtended(ctx, tvdbID)
	if err != nil {
		return tvdbShowArtwork{}, err
	}
	seasonNumByID := map[int]int{}
	// First pass: map all seasons; second pass: prefer official/default ordering.
	for _, se := range ext.Seasons {
		if se.ID > 0 {
			seasonNumByID[se.ID] = se.Number
		}
	}
	for _, se := range ext.Seasons {
		if se.ID > 0 && (se.Type.ID == 1 || strings.EqualFold(se.Type.Type, "official")) {
			seasonNumByID[se.ID] = se.Number
		}
	}

	out := tvdbShowArtwork{Seasons: map[int][]tmdbImageRich{}}
	for _, a := range ext.Artworks {
		link := tvdbImageURL(a.Image)
		if link == "" {
			continue
		}
		item := tmdbImageRich{
			Path:     link,
			Language: tvdbLangToISO639_1(a.Language),
			Vote:     a.Score,
			Votes:    1,
			Width:    a.Width,
			Height:   a.Height,
		}
		switch a.Type {
		case 2: // Series poster
			out.Show.Posters = append(out.Show.Posters, item)
		case 3: // Series background / fanart
			out.Show.Backdrops = append(out.Show.Backdrops, item)
		case 23: // Clearlogo
			out.Show.Logos = append(out.Show.Logos, item)
		case 7: // Season poster
			if snum, ok := seasonNumByID[a.SeasonID]; ok {
				out.Seasons[snum] = append(out.Seasons[snum], item)
			}
		}
	}
	return out, nil
}

func richToBasicList(in []tmdbImageRich) []tmdbImage {
	out := make([]tmdbImage, 0, len(in))
	for _, r := range in {
		out = append(out, tmdbImage{
			Path:     r.Path,
			Language: r.Language,
			Vote:     r.Vote,
			Votes:    r.Votes,
			Width:    r.Width,
		})
	}
	return out
}

func richToBasicImages(r tmdbImagesRich) tmdbImages {
	return tmdbImages{
		Posters:   richToBasicList(r.Posters),
		Backdrops: richToBasicList(r.Backdrops),
		Logos:     richToBasicList(r.Logos),
	}
}

// isNotFoundErr reports whether an upstream metadata lookup returned HTTP 404.
func isNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "404") || strings.Contains(msg, "could not be found")
}

func (s *Service) tvdbShowFull(ctx context.Context, tvdbID int) (tmdbShow, error) {
	tc := s.tvdbClient()
	if tc == nil || tvdbID <= 0 {
		return tmdbShow{}, errors.New("TVDb is not configured")
	}
	primary, fallback := s.nfoLanguages()
	var out tmdbShow
	err := s.cached(ctx, fmt.Sprintf("tvdb:show:%s:%s:%d", primary, fallback, tvdbID), &out, func() (any, error) {
		return tc.fetchShow(ctx, tvdbID, primary, fallback)
	})
	return out, err
}

func (s *Service) tvdbSeasonFull(ctx context.Context, tvdbID, season int) (map[int]tmdbEpisode, error) {
	tc := s.tvdbClient()
	if tc == nil || tvdbID <= 0 {
		return nil, errors.New("TVDb is not configured")
	}
	primary, fallback := s.nfoLanguages()
	out := map[int]tmdbEpisode{}
	err := s.cached(ctx, fmt.Sprintf("tvdb:season:%s:%s:%d:%d", primary, fallback, tvdbID, season), &out, func() (any, error) {
		return tc.fetchSeasonEpisodes(ctx, tvdbID, season, primary, fallback)
	})
	return out, err
}

func (s *Service) tvdbArtwork(ctx context.Context, tvdbID int) (tvdbShowArtwork, error) {
	tc := s.tvdbClient()
	if tc == nil || tvdbID <= 0 {
		return tvdbShowArtwork{}, errors.New("TVDb is not configured")
	}
	var out tvdbShowArtwork
	err := s.cached(ctx, fmt.Sprintf("tvdb:art:%d", tvdbID), &out, func() (any, error) {
		return tc.fetchArtwork(ctx, tvdbID)
	})
	return out, err
}

// fetchShowMetaWithFallback fetches TV show metadata from TMDb when available,
// falling back to TheTVDB v4 when TMDb has no entry (404) or no TMDb ID is known.
func (s *Service) fetchShowMetaWithFallback(ctx context.Context, tmdbID, tvdbID int) (tmdbShow, bool, error) {
	var tmdbErr error
	if tmdbID > 0 && s.tmdb != nil {
		m, err := s.fetchShowMeta(ctx, tmdbID)
		if err == nil {
			return m, false, nil
		}
		tmdbErr = err
		if !isNotFoundErr(err) {
			return tmdbShow{}, false, err
		}
	}
	if tvdbID > 0 {
		if tc := s.tvdbClient(); tc != nil {
			primary, fallback := s.nfoLanguages()
			m, err := tc.fetchShow(ctx, tvdbID, primary, fallback)
			if err == nil {
				return m, true, nil
			}
			if tmdbErr == nil {
				return tmdbShow{}, false, err
			}
		}
	}
	if tmdbErr != nil {
		return tmdbShow{}, false, tmdbErr
	}
	return tmdbShow{}, false, errors.New("could not resolve TMDb or TVDb ID")
}

func (s *Service) fetchSeasonEpisodesWithFallback(ctx context.Context, tmdbID, tvdbID, season int, preferTVDb bool) (map[int]tmdbEpisode, error) {
	var tmdbErr error
	if !preferTVDb && tmdbID > 0 && s.tmdb != nil {
		eps, err := s.fetchSeasonEpisodes(ctx, tmdbID, season)
		if err == nil {
			return eps, nil
		}
		tmdbErr = err
		if !isNotFoundErr(err) {
			return nil, err
		}
	}
	if tvdbID > 0 {
		if tc := s.tvdbClient(); tc != nil {
			primary, fallback := s.nfoLanguages()
			eps, err := tc.fetchSeasonEpisodes(ctx, tvdbID, season, primary, fallback)
			if err == nil {
				return eps, nil
			}
			if tmdbErr == nil {
				return nil, err
			}
		}
	}
	if tmdbErr != nil {
		return nil, tmdbErr
	}
	return nil, errors.New("no episode metadata source available")
}

