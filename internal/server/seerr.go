package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/auth"
)

const tmdbImageBase = "https://image.tmdb.org/t/p/"

func tmdbImage(path, size string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	return tmdbImageBase + size + "/" + strings.TrimPrefix(path, "/")
}

func (a *App) seerrConfigured() bool { return a.config().Seerr.Enabled() }

var seerrHTTP = &http.Client{
	Timeout: 20 * time.Second,
	// A redirect could forward the API key to another host.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (a *App) seerrDo(ctx context.Context, method, path string, query url.Values, body, dest any) error {
	cfg := a.config().Seerr
	if !cfg.Enabled() {
		return errors.New("seerr is not configured")
	}
	u := strings.TrimRight(cfg.URL, "/") + "/api/v1/" + strings.TrimPrefix(path, "/")
	if len(query) > 0 {
		// Seerr rejects '+' for spaces in the query string.
		u += "?" + strings.ReplaceAll(query.Encode(), "+", "%20")
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := seerrHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &msg)
		return fmt.Errorf("seerr %s: HTTP %d %s", path, resp.StatusCode, msg.Message)
	}
	if dest == nil {
		return nil
	}
	return json.Unmarshal(data, dest)
}

type seerrResult struct {
	TMDbID     int                `json:"tmdbId"`
	MediaType  string             `json:"mediaType"`
	Title      string             `json:"title"`
	Year       int                `json:"year,omitempty"`
	PosterURL  string             `json:"posterUrl,omitempty"`
	Overview   string             `json:"overview,omitempty"`
	Rating     float64            `json:"rating,omitempty"`
	Status     int                `json:"status,omitempty"`
	Department string             `json:"department,omitempty"`
	Library    *seerrLibraryMatch `json:"library,omitempty"`
}

func (a *App) seerrSearch(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" || !a.seerrConfigured() {
		writeJSON(w, http.StatusOK, map[string]any{"results": []seerrResult{}, "configured": a.seerrConfigured()})
		return
	}
	var resp struct {
		Results []seerrListItem `json:"results"`
	}
	if err := a.seerrDo(r.Context(), http.MethodGet, "search", url.Values{"query": {query}, "page": {"1"}}, nil, &resp); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	out := make([]seerrDiscoverItem, 0, len(resp.Results))
	for _, it := range resp.Results {
		item := discoverItemFrom(it, "")
		if it.MediaType == "person" {
			item.PosterURL = tmdbImage(it.ProfilePath, "w185")
			item.Department = it.Department
		}
		out = append(out, item)
	}
	a.matchSeerrLibrary(r.Context(), user, out)
	writeJSON(w, http.StatusOK, map[string]any{"results": out, "configured": true})
}

func (a *App) seerrRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if !a.seerrConfigured() {
		http.Error(w, "Seerr is not configured", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		MediaType string `json:"mediaType"`
		TMDbID    int    `json:"tmdbId"`
		Seasons   []int  `json:"seasons"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil ||
		(req.MediaType != "movie" && req.MediaType != "tv") || req.TMDbID <= 0 {
		http.Error(w, "mediaType movie|tv and tmdbId required", http.StatusBadRequest)
		return
	}
	body := map[string]any{"mediaType": req.MediaType, "mediaId": req.TMDbID}
	if req.MediaType == "tv" {
		for _, n := range req.Seasons {
			if n <= 0 {
				http.Error(w, "invalid season", http.StatusBadRequest)
				return
			}
		}
		if len(req.Seasons) > 0 {
			body["seasons"] = req.Seasons
		} else {
			body["seasons"] = "all"
		}
	}
	id, err := a.seerrUserID(r.Context(), user.Username)
	if err != nil {
		http.Error(w, "Seerr user lookup failed", http.StatusBadGateway)
		return
	}
	if id > 0 {
		body["userId"] = id
	}
	var created struct {
		ID    int `json:"id"`
		Media struct {
			Status int `json:"status"`
		} `json:"media"`
	}
	if err := a.seerrDo(r.Context(), http.MethodPost, "request", nil, body, &created); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	writeJSON(w, http.StatusOK, map[string]int{"requestId": created.ID, "status": created.Media.Status})
}

// Only a completed lookup may fall back to the API key owner. Never retry
// a rejected request without its userId.
func (a *App) seerrUserID(ctx context.Context, username string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	const take = 50
	for skip, number := 0, 1; ; number++ {
		var page struct {
			PageInfo struct {
				Pages   int
				Results int
			}
			Results []struct {
				ID       int
				Username string
			}
		}
		q := url.Values{"take": {strconv.Itoa(take)}, "skip": {strconv.Itoa(skip)}}
		if err := a.seerrDo(ctx, http.MethodGet, "user", q, nil, &page); err != nil {
			return 0, err
		}
		if page.Results == nil {
			return 0, errors.New("missing Seerr user list")
		}
		for _, u := range page.Results {
			if u.Username != "" && strings.EqualFold(u.Username, username) {
				if u.ID <= 0 {
					return 0, errors.New("invalid Seerr user ID")
				}
				return u.ID, nil
			}
		}
		skip += len(page.Results)
		if skip >= page.PageInfo.Results && number >= page.PageInfo.Pages {
			return 0, nil
		}
		if len(page.Results) == 0 {
			return 0, errors.New("incomplete Seerr user list")
		}
	}
}

type seerrLibraryMatch struct {
	LibraryID string `json:"libraryId"`
	ItemID    int64  `json:"itemId,omitempty"`
	ShowTitle string `json:"showTitle,omitempty"`
}

func (a *App) matchSeerrLibrary(ctx context.Context, user auth.User, items []seerrDiscoverItem) {
	for _, kind := range []string{"movie", "tv"} {
		var ids []int
		for _, item := range items {
			if item.MediaType == kind {
				ids = append(ids, item.TMDbID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		matches, err := a.matchLibraryTitles(ctx, user, kind, ids)
		if err != nil {
			continue
		}
		for i, item := range items {
			if m, ok := matches[strconv.Itoa(item.TMDbID)]; ok && item.MediaType == kind {
				items[i].Library = &seerrLibraryMatch{m.Library, m.Item, m.Show}
			}
		}
	}
}
