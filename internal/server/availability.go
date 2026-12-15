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

// Only expose the aggregate decision. Tracker responses can contain private
// identifiers, release names and credentials.
type Availability struct {
	Message     string `json:"message"`
	State       string `json:"state"`
	Matches     int    `json:"matches"`
	Total       int    `json:"total"`
	Quality     string `json:"quality,omitempty"`
	Partial     bool   `json:"partial,omitempty"`
	AutoApprove bool   `json:"autoApprove"`
}

func (a *App) requestAvailability(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Kind   string
		TMDbID int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body) != nil || (body.Kind != "movie" && body.Kind != "tv") || body.TMDbID <= 0 {
		http.Error(w, "invalid title", 400)
		return
	}
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	cfg, token := a.loadAcquisitionSettings(ctx)
	respond := func(result Availability) {
		result.AutoApprove = a.userCanAutoApprove(r.Context(), user)
		result.Message = result.describe(body.Kind)
		writeJSON(w, 200, result)
	}
	u, err := url.Parse(cfg.WebhookURL)
	if !cfg.Providers.bridge() || err != nil || u.Host == "" || !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/webhook") || token == "" {
		respond(Availability{State: "unsupported"})
		return
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/webhook")
	u.RawPath, u.RawQuery, u.Fragment = "", "", ""
	base := u.String()
	key := fmt.Sprintf("availability:%s:%s:%d:%s", base, body.Kind, body.TMDbID, user.MetadataLanguage)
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
	var health struct {
		Service  string
		Indexers int
	}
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
	var search struct {
		Results []struct {
			Accepted bool
			Parsed   struct{ Resolution, Source, Codec string }
		}
		Errors []string
	}
	if !readFetcher(ctx, base+"/api/search", token, query, &search) || search.Results == nil {
		respond(Availability{State: "unreachable"})
		return
	}
	result.Total = len(search.Results)
	result.Partial = len(search.Errors) > 0
	for _, item := range search.Results {
		if !item.Accepted {
			continue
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
	case result.Matches > 0:
		result.State = "available"
	case result.Partial:
		result.State = "unreachable"
	case result.Total > 0:
		result.State = "filtered"
	default:
		result.State = "missing"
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
	switch r.State {
	case "available":
		text := "1 matching release"
		if r.Matches > 1 {
			text = fmt.Sprintf("%d matching releases", r.Matches)
		}
		if r.Quality != "" {
			text += " · " + r.Quality
		}
		if kind == "tv" {
			text += ". Series-wide results can include individual episodes."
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
