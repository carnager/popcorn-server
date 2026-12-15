package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type tvOption struct {
	Season     int    `json:"season"`
	Episode    int    `json:"episode,omitempty"`
	Resolution string `json:"resolution,omitempty"`
	InLibrary  bool   `json:"inLibrary,omitempty"`
}

func fetcherBase(cfg AcquisitionConfig, token string) string {
	u, err := url.Parse(cfg.WebhookURL)
	if !cfg.Providers.bridge() || err != nil || u.Host == "" || !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/webhook") || token == "" {
		return ""
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/webhook")
	u.RawPath, u.RawQuery, u.Fragment = "", "", ""
	return u.String()
}

type fetcherHealth struct {
	Service     string
	Indexers    int
	TVSelection bool
}

// An older bridge would ignore the episode and download a season instead.
func (a *App) supportsTVSelection(ctx context.Context) bool {
	cfg, token := a.loadAcquisitionSettings(ctx)
	base := fetcherBase(cfg, token)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var h fetcherHealth
	return base != "" && readFetcher(ctx, base+"/health", token, nil, &h) && h.Service == "popcorn-fetch" && h.TVSelection
}

// Only expose aggregate scores and identifiable TV coverage. Tracker responses can contain private
// identifiers, release names and credentials.
type Availability struct {
	TVOptions   []tvOption `json:"tvOptions,omitempty"`
	TVSelection bool       `json:"tvSelection,omitempty"`
	Message     string     `json:"message"`
	State       string     `json:"state"`
	Matches     int        `json:"matches"`
	Total       int        `json:"total"`
	Quality     string     `json:"quality,omitempty"`
	RetryAfter  int        `json:"retryAfter,omitempty"`

	Partial     bool `json:"partial,omitempty"`
	AutoApprove bool `json:"autoApprove"`
}

func (a *App) requestAvailability(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Kind            string
		TMDbID          int
		Season, Episode *int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body) != nil || (body.Kind != "movie" && body.Kind != "tv") || body.TMDbID <= 0 {
		http.Error(w, "invalid title", 400)
		return
	}
	ctx := r.Context()
	started := time.Now().Unix()
	w.Header().Set("Cache-Control", "private, no-store")
	var season, episode int
	if body.Season != nil || body.Episode != nil {
		if body.Kind != "tv" || body.Season == nil || body.Episode == nil || *body.Season <= 0 || *body.Episode < 0 {
			http.Error(w, "invalid TV selection", 400)
			return
		}
		season, episode = *body.Season, *body.Episode
	}
	respond := func(result Availability) {
		result.AutoApprove = a.userCanAutoApprove(r.Context(), user)
		result.Message = result.describe(body.Kind)
		writeJSON(w, 200, result)
	}
	if body.Kind == "tv" && season == 0 {
		respond(a.tvGuide(ctx, body.TMDbID, user.MetadataLanguage))
		return
	}
	cfg, token := a.loadAcquisitionSettings(ctx)
	base := fetcherBase(cfg, token)
	if base == "" {
		respond(Availability{State: "unsupported"})
		return
	}
	key := fmt.Sprintf("availability:%s:%s:%d:%s:%d:%d", base, body.Kind, body.TMDbID, user.MetadataLanguage, season, episode)
	var result Availability
	if raw, ok := a.cachedResponse(key); ok && json.Unmarshal(raw, &result) == nil {
		respond(result)
		return
	}
	select {
	case a.availabilitySlots <- struct{}{}:
		defer func() { <-a.availabilitySlots }()
	default:
		respond(Availability{State: "busy"})
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	var health fetcherHealth
	if !readFetcher(ctx, base+"/health", token, nil, &health) {
		respond(Availability{State: "unreachable"})
		return
	}
	if health.Service != "popcorn-fetch" || health.Indexers == 0 {
		respond(Availability{State: "unsupported"})
		return
	}
	title, year, imdb, tvdb, _, _, _ := a.fetchTMDbRequestMeta(ctx, body.Kind, body.TMDbID, user.MetadataLanguage)
	if title == "" {
		respond(Availability{State: "unreachable"})
		return
	}
	query := map[string]any{"kind": body.Kind, "tmdbId": body.TMDbID, "imdbId": imdb, "tvdbId": tvdb, "title": title, "year": year, "altTitles": a.tmdbAltTitles(ctx, body.Kind, body.TMDbID, title)}
	if season > 0 {
		if !health.TVSelection {
			respond(Availability{State: "unsupported"})
			return
		}
		query["season"], query["episode"] = season, episode
	}
	var search struct {
		RetryAfter int
		TVOptions  []tvOption
		Results    []struct {
			Accepted bool
			Release  struct {
				Seeders    int
				Deprecated bool
			}
			Parsed struct{ Resolution, Source, Codec string }
		}
		Errors []string
	}
	if !readFetcher(ctx, base+"/api/search", token, query, &search) || search.Results == nil {
		respond(Availability{State: "unreachable"})
		return
	}
	if season > 0 {
		result.TVSelection = true
		result.RetryAfter = max(0, search.RetryAfter)
		result.Partial = len(search.Errors) > 0 || result.RetryAfter > 0
		result.State = "missing"
		if result.Partial {
			result.State = "unreachable"
		}
		if result.RetryAfter > 0 {
			result.State = "busy"
		}
		for _, option := range search.TVOptions {
			if option.Season != season || option.Episode != episode {
				continue
			}
			switch option.Resolution {
			case "2160p", "1080p", "720p", "480p", "sd":
				result.Quality = option.Resolution
			}
			result.Matches, result.Total = 1, 1
			result.State = "available"
			break
		}
		// A missing target says nothing about other releases in Browse.
		if !result.Partial {
			raw, _ := json.Marshal(result)
			a.storeCachedResponse(key, raw, 3*time.Minute)
		}
		respond(result)
		return
	}
	result.Total = len(search.Results)
	result.RetryAfter = max(0, search.RetryAfter)
	result.Partial = len(search.Errors) > 0 || result.RetryAfter > 0
	live := false
	for _, item := range search.Results {
		if !item.Accepted {
			continue
		}
		if item.Release.Seeders > 0 && !item.Release.Deprecated {
			live = true
		}
		result.Matches++
		if result.Matches == 1 {
			for _, v := range []string{item.Parsed.Resolution, item.Parsed.Source, item.Parsed.Codec} {
				if v != "" && len(v) <= 20 {
					result.Quality = strings.TrimSpace(result.Quality + " " + v)
				}
			}
		}
	}
	switch {
	case result.RetryAfter > 0 && result.Matches == 0:
		result.State = "busy"
	case result.Matches > 0:
		result.State = "available"

	case result.Partial:
		result.State = "unreachable"
	case result.Total > 0:
		result.State = "filtered"
	default:
		result.State = "missing"
	}
	// A partial search can confirm a live release, but cannot rule one out.
	if live || !result.Partial {
		_, err := a.store.DB().ExecContext(ctx, `UPDATE recent_releases SET available=?,checked_at=?
			WHERE kind=? AND tmdb_id=? AND language=? AND added<=?`, live, time.Now().Unix(),
			body.Kind, body.TMDbID, recentLanguage(user.MetadataLanguage), started)
		if err != nil {
			a.log.Warn("cannot save recent release check", "err", err)
		}
	}
	if !result.Partial {
		raw, _ := json.Marshal(result)
		a.storeCachedResponse(key, raw, 3*time.Minute)
	}
	respond(result)
}

func readFetcher(ctx context.Context, endpoint, token string, query any, out any) bool {
	method := http.MethodGet
	var reader io.Reader
	if query != nil {
		method = http.MethodPost
		data, _ := json.Marshal(query)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if query != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out) == nil
}

func (r Availability) describe(kind string) string {
	if r.State == "guide" {
		if len(r.TVOptions) == 0 {
			return "No regular seasons listed on TMDb yet."
		}
		return "Choose a season pack or episode to check availability."
	}
	if r.State == "guide_error" {
		return "Couldn’t load seasons from TMDb."
	}
	if kind == "tv" && r.State == "missing" {
		return "No matching release available. You can request it for later."
	}
	if r.State == "busy" && r.RetryAfter > 0 {
		message := "Tracker rate limit reached."
		if len(r.TVOptions) > 0 {
			message += " Some seasons may be missing."
		}
		if r.RetryAfter <= 60 {
			return message + " Try again in a minute."
		}
		return fmt.Sprintf("%s Try again in %d minutes.", message, 1+(r.RetryAfter-1)/60)
	}
	switch r.State {
	case "available":
		if kind == "tv" && r.TVSelection {
			if r.Quality != "" {
				return "Available · " + r.Quality
			}
			return "Available"
		}
		text := "1 matching release"
		if r.Matches > 1 {
			text = fmt.Sprintf("%d matching releases", r.Matches)
		}
		if r.Quality != "" {
			text += " · " + r.Quality
		}

		if r.Partial {
			text += " Some indexers did not respond."
		}
		return text
	case "filtered":
		return "Releases found, but none meet the server’s quality settings. You can request a future match."
	case "missing":
		return "No releases found yet. You can request this title for later."
	case "unsupported":
		return "This provider does not offer availability checks. You can still request this title."
	case "busy":
		return "Other checks are in progress. Try again shortly or send a request."
	default:
		return "Couldn’t verify availability. Try again or send a request."
	}
}

// tvGuide uses one TMDb series summary for regular season and episode numbers.
// Cache metadata only. Library ownership can change between sheet openings.
func (a *App) tvGuide(ctx context.Context, id int, lang string) Availability {
	var show struct {
		Name    string `json:"name"`
		Seasons []struct {
			Number int `json:"season_number"`
			Count  int `json:"episode_count"`
		} `json:"seasons"`
	}
	key := fmt.Sprintf("tv-guide:%d:%s", id, lang)
	if raw, ok := a.cachedResponse(key); !ok || json.Unmarshal(raw, &show) != nil {
		if !a.tmdbConfigured() || a.tmdbGet(ctx, fmt.Sprintf("/3/tv/%d", id), url.Values{"language": {lang}}, &show) != nil {
			return Availability{State: "guide_error"}
		}
		raw, _ := json.Marshal(show)
		a.storeCachedResponse(key, raw, time.Hour)
	}
	owned := a.requestEpisodes(ctx, id, show.Name)
	result := Availability{State: "guide", TVSelection: true}
	for _, season := range show.Seasons {
		if season.Number <= 0 {
			continue
		}
		pack := len(result.TVOptions)
		result.TVOptions = append(result.TVOptions, tvOption{Season: season.Number, InLibrary: season.Count > 0})
		for ep := 1; ep <= season.Count; ep++ {
			have := owned[[2]int{season.Number, ep}]
			if !have {
				result.TVOptions[pack].InLibrary = false
			}
			result.TVOptions = append(result.TVOptions, tvOption{Season: season.Number, Episode: ep, InLibrary: have})
		}
	}
	return result
}
