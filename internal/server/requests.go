package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/media"
	"popcorn/internal/organizer"
)

const (
	reqStatusPending     = "pending"
	reqStatusUpcoming    = "upcoming"
	reqStatusApproved    = "approved"
	reqStatusSearching   = "searching"
	reqStatusDownloading = "downloading"
	reqStatusCopying     = "copying"
	reqStatusImporting   = "importing"
	reqStatusAvailable   = "available"
	reqStatusDeclined    = "declined"
	reqStatusFailed      = "failed"
)

// MediaRequest represents a user-requested movie or TV show tracked through
// approval, external acquisition, and import into Popcorn's library.
type MediaRequest struct {
	ID            int64    `json:"id"`
	UserID        int64    `json:"userId"`
	Username      string   `json:"username,omitempty"`
	Kind          string   `json:"kind"` // "movie" or "tv"
	TMDbID        int      `json:"tmdbId"`
	IMDbID        string   `json:"imdbId,omitempty"`
	TVDbID        int      `json:"tvdbId,omitempty"`
	Title         string   `json:"title"`
	AltTitles     []string `json:"altTitles,omitempty"`
	Year          int      `json:"year,omitempty"`
	ReleaseDate   string   `json:"releaseDate,omitempty"` // YYYY-MM-DD when known
	PosterURL     string   `json:"posterUrl,omitempty"`
	Overview      string   `json:"overview,omitempty"`
	Seasons       []int    `json:"seasons,omitempty"`
	Episode       int      `json:"episode,omitempty"`
	Status        string   `json:"status"`
	Progress      float64  `json:"progress,omitempty"`
	StatusMessage string   `json:"statusMessage,omitempty"`
	ExternalID    string   `json:"externalId,omitempty"`
	Note          string   `json:"note,omitempty"`
	ApprovedBy    int64    `json:"approvedBy,omitempty"`
	ApprovedAt    string   `json:"approvedAt,omitempty"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
}

// MonitoredShow is an ongoing TV show in the library that the external
// acquisition service should watch for new episodes.
type MonitoredShow struct {
	TMDbID       int           `json:"tmdbId"`
	IMDbID       string        `json:"imdbId,omitempty"`
	TVDbID       int           `json:"tvdbId,omitempty"`
	Title        string        `json:"title"`
	AltTitles    []string      `json:"altTitles,omitempty"`
	Year         int           `json:"year,omitempty"`
	LibraryID    string        `json:"libraryId,omitempty"`
	Enabled      bool          `json:"enabled"`
	HaveEpisodes map[int][]int `json:"haveEpisodes,omitempty"`
	CreatedAt    string        `json:"createdAt,omitempty"`
	UpdatedAt    string        `json:"updatedAt,omitempty"`
}

// RequestSearchHit is one TMDb search result annotated with library and request state.
type RequestSearchHit struct {
	Kind           string  `json:"kind"` // "movie" or "tv"
	TMDbID         int     `json:"tmdbId"`
	Title          string  `json:"title"`
	OriginalTitle  string  `json:"originalTitle,omitempty"`
	Year           int     `json:"year,omitempty"`
	ReleaseDate    string  `json:"releaseDate,omitempty"`
	PosterURL      string  `json:"posterUrl,omitempty"`
	Overview       string  `json:"overview,omitempty"`
	Rating         float64 `json:"rating,omitempty"`
	InLibrary      bool    `json:"inLibrary"`
	LibraryItemID  int64   `json:"libraryItemId,omitempty"`
	LibrarySeasons []int   `json:"librarySeasons,omitempty"`
	RequestStatus  string  `json:"requestStatus,omitempty"`
	RequestID      int64   `json:"requestId,omitempty"`
}

// AcquisitionConfig holds runtime settings for external acquisition integration.
type AcquisitionConfig struct {
	Providers        acquisitionProviders `json:"providers"`
	WebhookURL       string               `json:"webhookUrl"`
	APITokenSet      bool                 `json:"apiTokenSet"`
	APITokenPreview  string               `json:"apiTokenPreview,omitempty"`
	APIToken         string               `json:"apiToken,omitempty"` // populated only when freshly generated
	AutoApproveMode  string               `json:"autoApproveMode"`    // "admin" (default), "all", or "users"
	AutoApproveUsers []int64              `json:"autoApproveUsers"`
}

func normalizeRequestKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "movie", "movies":
		return "movie"
	case "tv", "show", "shows", "series":
		return "tv"
	default:
		return ""
	}
}

func isValidExternalStatus(status string) bool {
	switch status {
	case reqStatusUpcoming, reqStatusApproved, reqStatusSearching, reqStatusDownloading, reqStatusCopying, reqStatusImporting, reqStatusAvailable, reqStatusFailed:
		return true
	default:
		return false
	}
}

// isUpcomingReleaseDate reports whether a YYYY-MM-DD release date is more than
// 1 day in the future (so grabbers should wait instead of searching trackers).
func isUpcomingReleaseDate(dateStr string) bool {
	dateStr = strings.TrimSpace(dateStr)
	if len(dateStr) < 10 {
		return false
	}
	d, err := time.Parse("2006-01-02", dateStr[:10])
	if err != nil {
		return false
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return d.After(today.AddDate(0, 0, 1))
}

func (a *App) userMetadataLanguage(ctx context.Context, userID int64) string {
	if a.auth != nil && userID > 0 {
		if u, err := a.auth.User(ctx, userID); err == nil {
			if lang := auth.NormalizeMetadataLanguage(u.MetadataLanguage); lang != "" {
				return lang
			}
		}
	}
	return "en-US"
}

func normalizeSQLiteTimestamp(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return s
}

func maskSecretToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return ""
	}
	if len(tok) <= 8 {
		return "••••"
	}
	return tok[:4] + "••••" + tok[len(tok)-4:]
}

func (a *App) loadAcquisitionSettings(ctx context.Context) (cfg AcquisitionConfig, rawToken string) {
	cfg.AutoApproveMode = "admin"
	cfg.AutoApproveUsers = []int64{}
	if a.store == nil {
		return cfg, ""
	}
	all, err := a.readAllAppSettings(ctx)
	if err != nil {
		return cfg, ""
	}
	cfg.Providers = storedProviders(all).public()
	cfg.WebhookURL = strings.TrimSpace(all["acquisition.webhookUrl"])
	rawToken = strings.TrimSpace(all["acquisition.apiToken"])
	if rawToken != "" {
		cfg.APITokenSet = true
		cfg.APITokenPreview = maskSecretToken(rawToken)
	}
	if m := strings.TrimSpace(all["requests.autoApproveMode"]); m == "admin" || m == "all" || m == "users" {
		cfg.AutoApproveMode = m
	}
	if rawUsers := strings.TrimSpace(all["requests.autoApproveUsers"]); rawUsers != "" {
		var ids []int64
		if json.Unmarshal([]byte(rawUsers), &ids) == nil && ids != nil {
			cfg.AutoApproveUsers = ids
		}
	}
	return cfg, rawToken
}

func (a *App) userCanAutoApprove(ctx context.Context, user auth.User) bool {
	if user.IsAdmin {
		return true
	}
	cfg, _ := a.loadAcquisitionSettings(ctx)
	switch cfg.AutoApproveMode {
	case "all":
		return true
	case "users":
		for _, id := range cfg.AutoApproveUsers {
			if id == user.ID {
				return true
			}
		}
	}
	return false
}

// requireAcquisitionAuth authorizes external acquisition bridge requests using
// either the configured shared bearer token or an authenticated admin session.
func (a *App) requireAcquisitionAuth(w http.ResponseWriter, r *http.Request) bool {
	cfg, rawToken := a.loadAcquisitionSettings(r.Context())
	if !cfg.Providers.bridge() {
		rawToken = ""
	}
	if rawToken != "" {
		if header := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(header), "bearer ") {
			got := strings.TrimSpace(header[7:])
			if len(got) == len(rawToken) && subtle.ConstantTimeCompare([]byte(got), []byte(rawToken)) == 1 {
				return true
			}
		}
		if got := strings.TrimSpace(r.Header.Get("X-Api-Key")); got != "" {
			if len(got) == len(rawToken) && subtle.ConstantTimeCompare([]byte(got), []byte(rawToken)) == 1 {
				return true
			}
		}
	}
	// Fall back to admin session so Studio/curl with admin cookie can also inspect.
	if user, ok := a.currentUser(r); ok && user.IsAdmin {
		return true
	}
	http.Error(w, "unauthorized", http.StatusUnauthorized)
	return false
}

// currentRequestIndex returns a map of "movie:<tmdbId>" / "tv:<tmdbId>" to the
// current MediaRequest so discovery/search endpoints can annotate hits.
func (a *App) currentRequestIndex(ctx context.Context) map[string]MediaRequest {
	out := map[string]MediaRequest{}
	if a.store == nil {
		return out
	}
	reqs, err := a.listMediaRequests(ctx, "", 0)
	if err != nil {
		return out
	}
	// A finished episode must not hide another episode still in the queue.
	active := func(status string) bool {
		return status != reqStatusAvailable && status != reqStatusDeclined && status != reqStatusFailed
	}
	for _, req := range reqs {
		key := fmt.Sprintf("%s:%d", req.Kind, req.TMDbID)
		if previous, exists := out[key]; !exists || !active(previous.Status) && active(req.Status) {
			out[key] = req
		}
	}
	return out
}

func (a *App) listMediaRequests(ctx context.Context, statusFilter string, userID int64) ([]MediaRequest, error) {
	return a.queryMediaRequests(ctx, statusFilter, userID, 200)
}

func (a *App) queryMediaRequests(ctx context.Context, statusFilter string, userID int64, limit int) ([]MediaRequest, error) {
	if a.store == nil {
		return []MediaRequest{}, nil
	}
	var args []any
	var where []string
	if s := strings.TrimSpace(statusFilter); s != "" && s != "all" {
		if s == "active" {
			where = append(where, `r.status IN ('upcoming','approved','searching','downloading','copying','importing')`)
		} else {
			where = append(where, `r.status = ?`)
			args = append(args, s)
		}
	}
	if userID > 0 {
		where = append(where, `r.user_id = ?`)
		args = append(args, userID)
	}
	q := `SELECT r.id, r.user_id, COALESCE(u.username, ''), r.kind, r.tmdb_id, r.imdb_id, r.tvdb_id,
		r.title, r.year, COALESCE(r.release_date, ''), r.poster_url, r.overview, r.seasons_json, COALESCE(r.episode,0), r.status, r.progress,
		r.status_message, r.external_id, r.note, COALESCE(r.approved_by, 0), COALESCE(r.approved_at, ''),
		r.created_at, r.updated_at
		FROM media_requests r
		LEFT JOIN users u ON u.id = r.user_id`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY r.updated_at DESC, r.id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := a.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MediaRequest, 0)
	for rows.Next() {
		var mr MediaRequest
		var seasonsJSON, approvedAt, createdAt, updatedAt string
		if err := rows.Scan(
			&mr.ID, &mr.UserID, &mr.Username, &mr.Kind, &mr.TMDbID, &mr.IMDbID, &mr.TVDbID,
			&mr.Title, &mr.Year, &mr.ReleaseDate, &mr.PosterURL, &mr.Overview, &seasonsJSON, &mr.Episode, &mr.Status, &mr.Progress,
			&mr.StatusMessage, &mr.ExternalID, &mr.Note, &mr.ApprovedBy, &approvedAt,
			&createdAt, &updatedAt,
		); err != nil {
			return nil, err
		}
		if seasonsJSON != "" {
			_ = json.Unmarshal([]byte(seasonsJSON), &mr.Seasons)
		}
		mr.ApprovedAt = normalizeSQLiteTimestamp(approvedAt)
		mr.CreatedAt = normalizeSQLiteTimestamp(createdAt)
		mr.UpdatedAt = normalizeSQLiteTimestamp(updatedAt)
		out = append(out, mr)
	}
	return out, rows.Err()
}

func (a *App) getMediaRequest(ctx context.Context, id int64) (MediaRequest, error) {
	var mr MediaRequest
	var seasonsJSON, approvedAt, createdAt, updatedAt string
	err := a.store.DB().QueryRowContext(ctx, `
		SELECT r.id, r.user_id, COALESCE(u.username, ''), r.kind, r.tmdb_id, r.imdb_id, r.tvdb_id,
		       r.title, r.year, COALESCE(r.release_date, ''), r.poster_url, r.overview, r.seasons_json, COALESCE(r.episode,0), r.status, r.progress,
		       r.status_message, r.external_id, r.note, COALESCE(r.approved_by, 0), COALESCE(r.approved_at, ''),
		       r.created_at, r.updated_at
		FROM media_requests r
		LEFT JOIN users u ON u.id = r.user_id
		WHERE r.id = ?`, id).Scan(
		&mr.ID, &mr.UserID, &mr.Username, &mr.Kind, &mr.TMDbID, &mr.IMDbID, &mr.TVDbID,
		&mr.Title, &mr.Year, &mr.ReleaseDate, &mr.PosterURL, &mr.Overview, &seasonsJSON, &mr.Episode, &mr.Status, &mr.Progress,
		&mr.StatusMessage, &mr.ExternalID, &mr.Note, &mr.ApprovedBy, &approvedAt,
		&createdAt, &updatedAt,
	)
	if err != nil {
		return MediaRequest{}, err
	}
	if seasonsJSON != "" {
		_ = json.Unmarshal([]byte(seasonsJSON), &mr.Seasons)
	}
	mr.ApprovedAt = normalizeSQLiteTimestamp(approvedAt)
	mr.CreatedAt = normalizeSQLiteTimestamp(createdAt)
	mr.UpdatedAt = normalizeSQLiteTimestamp(updatedAt)
	return mr, nil
}

// reconcileFulfilledRequests marks active requests as "available" once the
// requested movie (or requested TV seasons) appear in Popcorn's library.
func (a *App) reconcileFulfilledRequests(ctx context.Context) {
	if a.store == nil {
		return
	}
	// The user-facing list is capped at 200. Only load matching fields
	// for outstanding requests, regardless of how much history exists.
	rows, err := a.store.DB().QueryContext(ctx, `SELECT id,user_id,kind,tmdb_id,imdb_id,tvdb_id,title,year,
 coalesce(release_date,''),seasons_json,COALESCE(episode,-1),status FROM media_requests
 WHERE status IN ('pending','upcoming','approved','searching','downloading','copying','importing')`)
	if err != nil {
		return
	}
	var reqs []MediaRequest
	for rows.Next() {
		var r MediaRequest
		var seasons string
		if err := rows.Scan(&r.ID, &r.UserID, &r.Kind, &r.TMDbID, &r.IMDbID, &r.TVDbID, &r.Title, &r.Year, &r.ReleaseDate, &seasons, &r.Episode, &r.Status); err != nil {
			rows.Close()
			return
		}
		if seasons != "" && json.Unmarshal([]byte(seasons), &r.Seasons) != nil {
			continue
		}
		reqs = append(reqs, r)
	}
	rows.Close()
	if rows.Err() != nil || len(reqs) == 0 {
		return
	}
	own := a.fastOwnershipScope(ctx)
	scope := own.scope
	showSeasonsByTitle := own.showSeasonsByTitle
	showSeasonsByTMDb := own.showSeasonsByTMDb

	for _, r := range reqs {
		fulfilled := false
		if r.Kind == "movie" {
			if _, owned := scope.ownsMovieByID(r.TMDbID, r.IMDbID); owned {
				fulfilled = true
			} else {
				probe := traktLiveEntry{Kind: "movie", Title: r.Title, Year: r.Year, TMDbID: r.TMDbID, IMDbID: r.IMDbID}
				reason := matchTraktMovie(&probe, scope.index)
				fulfilled = matchedByID(reason) || probe.InLibrary
			}
		} else if r.Kind == "tv" {
			haveSeasons := showSeasonsByTMDb[r.TMDbID]
			if len(haveSeasons) == 0 {
				haveSeasons = showSeasonsByTitle[strings.ToLower(strings.TrimSpace(r.Title))]
			}
			if r.Episode > 0 {
				fulfilled = len(r.Seasons) == 1 && a.requestEpisodes(ctx, r.TMDbID, r.Title)[[2]int{r.Seasons[0], r.Episode}]
			} else if r.Episode == 0 && len(r.Seasons) == 1 {
				// Explicit pack requests can start with a partially owned season.
				// A pre-existing episode must not immediately fulfill a new request.
				if r.Status == reqStatusImporting {
					_ = a.store.DB().QueryRowContext(ctx, `SELECT EXISTS(
						SELECT 1 FROM media_items i
						LEFT JOIN media_shows s ON s.library_id=i.library_id AND s.show_title=i.show_title
						WHERE i.kind='episode' AND i.season_number=? AND
						(s.tmdb_id=? OR (COALESCE(s.tmdb_id,'')='' AND i.show_title=? COLLATE NOCASE))
						AND i.created_at >= (SELECT updated_at FROM media_requests WHERE id=?))`,
						r.Seasons[0], strconv.Itoa(r.TMDbID), r.Title, r.ID).Scan(&fulfilled)
				}
			} else if len(r.Seasons) > 0 {
				allHave := len(haveSeasons) > 0
				for _, s := range r.Seasons {
					if !haveSeasons[s] {
						allHave = false
						break
					}
				}
				fulfilled = allHave
			} else if len(haveSeasons) > 0 || scope.ownsShowByID(r.TMDbID, r.IMDbID, r.TVDbID) || scope.ownsShow(r.Title) {
				fulfilled = true
			}
		}
		if fulfilled {
			_, _ = a.store.DB().ExecContext(ctx, `
				UPDATE media_requests
				SET status = ?, progress = 100, status_message = 'Available in library', updated_at = CURRENT_TIMESTAMP
				WHERE id = ? AND status = ?`, reqStatusAvailable, r.ID, r.Status)
			continue
		}
		// Promote upcoming requests to approved once release day is within 1 day.
		if r.Status == reqStatusUpcoming && !isUpcomingReleaseDate(r.ReleaseDate) {
			result, err := a.store.DB().ExecContext(ctx, `
				UPDATE media_requests
				SET status = ?, status_message = '', updated_at = CURRENT_TIMESTAMP
				WHERE id = ? AND status = ?`, reqStatusApproved, r.ID, reqStatusUpcoming)
			if err != nil {
				continue
			}
			if changed, _ := result.RowsAffected(); changed == 0 {
				continue
			}
			if updated, err := a.getMediaRequest(ctx, r.ID); err == nil {
				go a.dispatchAcquisitionWebhook("request.approved", updated)
			}
			continue
		}
		// Backfill missing release dates asynchronously so GET /api/requests never blocks on TMDb HTTP calls.
		if (r.Status == reqStatusApproved || r.Status == reqStatusSearching) && r.ReleaseDate == "" && r.Year >= time.Now().UTC().Year() && a.tmdbConfigured() {
			if _, running := a.releaseWork.LoadOrStore(r.ID, struct{}{}); running {
				continue
			}
			select {
			case a.releaseSlots <- struct{}{}:
			default:
				a.releaseWork.Delete(r.ID)
				continue
			}
			reqCopy := r
			go func() {
				defer func() { <-a.releaseSlots; a.releaseWork.Delete(reqCopy.ID) }()
				bctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
				defer cancel()
				_, _, _, _, _, _, rd := a.fetchTMDbRequestMeta(bctx, reqCopy.Kind, reqCopy.TMDbID, a.userMetadataLanguage(bctx, reqCopy.UserID))
				if rd == "" {
					return
				}
				if isUpcomingReleaseDate(rd) {
					_, _ = a.store.DB().ExecContext(bctx, `
						UPDATE media_requests
						SET release_date = ?, status = ?, status_message = ?, updated_at = CURRENT_TIMESTAMP
						WHERE id = ? AND status IN ('approved', 'searching')`, rd, reqStatusUpcoming, "Releases "+rd, reqCopy.ID)
				} else {
					_, _ = a.store.DB().ExecContext(bctx, `
						UPDATE media_requests SET release_date = ? WHERE id = ?`, rd, reqCopy.ID)
				}
			}()
		}
	}
}

func (a *App) fetchTMDbRequestMeta(ctx context.Context, kind string, tmdbID int, lang string) (title string, year int, imdbID string, tvdbID int, posterURL string, overview string, releaseDate string) {
	if !a.tmdbConfigured() || tmdbID <= 0 {
		return
	}
	lang = auth.NormalizeMetadataLanguage(lang)
	if lang == "" {
		lang = "en-US"
	}
	path := fmt.Sprintf("/3/movie/%d", tmdbID)
	if kind == "tv" {
		path = fmt.Sprintf("/3/tv/%d", tmdbID)
	}
	var res struct {
		Title       string `json:"title"`
		Name        string `json:"name"`
		ReleaseDate string `json:"release_date"`
		FirstAir    string `json:"first_air_date"`
		PosterPath  string `json:"poster_path"`
		Overview    string `json:"overview"`
		IMDbID      string `json:"imdb_id"`
		ExternalIDs struct {
			IMDbID string `json:"imdb_id"`
			TVDbID int    `json:"tvdb_id"`
		} `json:"external_ids"`
	}
	vals := url.Values{"append_to_response": {"external_ids"}, "language": {lang}}
	if err := a.tmdbGet(ctx, path, vals, &res); err != nil {
		return
	}
	title = firstNonEmpty(res.Title, res.Name)
	dateStr := firstNonEmpty(res.ReleaseDate, res.FirstAir)
	if len(dateStr) >= 10 {
		releaseDate = dateStr[:10]
	}
	if len(dateStr) >= 4 {
		year, _ = strconv.Atoi(dateStr[:4])
	}
	imdbID = firstNonEmpty(res.IMDbID, res.ExternalIDs.IMDbID)
	tvdbID = res.ExternalIDs.TVDbID
	if res.PosterPath != "" {
		posterURL = tmdbPosterBase + res.PosterPath
	}
	overview = strings.TrimSpace(res.Overview)
	if overview == "" && lang != "en-US" {
		var enRes struct {
			Overview string `json:"overview"`
		}
		if err := a.tmdbGet(ctx, path, url.Values{"language": {"en-US"}}, &enRes); err == nil {
			overview = strings.TrimSpace(enRes.Overview)
		}
	}
	return
}

// tmdbAltTitles returns localized/original alternate titles (German & English)
// distinct from primaryTitle, cached in tmdb_title_translations, so external
// acquisition daemons can match German tracker releases (e.g. "Parallelwelten"
// for a request titled "Mirage").
func (a *App) tmdbAltTitles(ctx context.Context, kind string, tmdbID int, primaryTitle string) []string {
	if a.store == nil || tmdbID <= 0 {
		return nil
	}
	normKind := "movie"
	if normalizeRequestKind(kind) == "tv" {
		normKind = "tv"
	}
	seen := map[string]bool{}
	if p := strings.ToLower(strings.TrimSpace(primaryTitle)); p != "" {
		seen[p] = true
	}
	var out []string
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" {
			return
		}
		k := strings.ToLower(t)
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, t)
	}

	for _, lang := range []string{"de-DE", "en-US"} {
		cached, _ := a.store.TMDbTitleTranslations(ctx, normKind, lang, []int{tmdbID})
		if tr, ok := cached[tmdbID]; ok && strings.TrimSpace(tr.Title) != "" {
			add(tr.Title)
			continue
		}
		if !a.tmdbConfigured() {
			continue
		}
		var path string
		if normKind == "tv" {
			path = fmt.Sprintf("/3/tv/%d", tmdbID)
		} else {
			path = fmt.Sprintf("/3/movie/%d", tmdbID)
		}
		var raw struct {
			Title         string `json:"title"`
			Name          string `json:"name"`
			OriginalTitle string `json:"original_title"`
			OriginalName  string `json:"original_name"`
			Overview      string `json:"overview"`
			Genres        []struct {
				Name string `json:"name"`
			} `json:"genres"`
		}
		if err := a.tmdbGet(ctx, path, url.Values{"language": {lang}}, &raw); err == nil {
			localized := firstNonEmpty(raw.Title, raw.Name)
			if localized != "" {
				var gnames []string
				for _, g := range raw.Genres {
					if g.Name != "" {
						gnames = append(gnames, g.Name)
					}
				}
				_ = a.store.SaveTMDbTitleTranslation(ctx, normKind, tmdbID, lang, media.TMDbTitleTranslation{
					Title:    localized,
					Overview: raw.Overview,
					Genres:   strings.Join(gnames, ", "),
				})
				add(localized)
			}
			add(firstNonEmpty(raw.OriginalTitle, raw.OriginalName))
		}
	}
	return out
}

func (a *App) dispatchAcquisitionWebhook(event string, payload any) {
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	cfg, rawToken := a.loadAcquisitionSettings(ctx)
	if cfg.Providers.Provider == "arr" {
		select {
		case a.arrWake <- struct{}{}:
		default:
		}
		return
	}
	if !cfg.Providers.bridge() || cfg.WebhookURL == "" {
		return
	}
	switch p := payload.(type) {
	case MediaRequest:
		if len(p.AltTitles) == 0 && p.TMDbID > 0 {
			p.AltTitles = a.tmdbAltTitles(ctx, p.Kind, p.TMDbID, p.Title)
			payload = p
		}
	case *MediaRequest:
		if p != nil && len(p.AltTitles) == 0 && p.TMDbID > 0 {
			cp := *p
			cp.AltTitles = a.tmdbAltTitles(ctx, cp.Kind, cp.TMDbID, cp.Title)
			payload = cp
		}
	}
	body, err := json.Marshal(map[string]any{
		"event":     event,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"data":      payload,
	})
	if err != nil {
		return
	}
	if err := sendWebhook(ctx, cfg.WebhookURL, event, rawToken, body); err != nil && a.log != nil {
		a.log.Warn("acquisition webhook failed", "event", event, "error", err)
	}
}

// --- Client Request Handlers ---

func (a *App) requestsSearch(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, []RequestSearchHit{})
		return
	}
	if !a.tmdbConfigured() {
		http.Error(w, "TMDb is not configured", http.StatusServiceUnavailable)
		return
	}
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	if kind == "" {
		kind = "all"
	}

	own := a.fastOwnershipScope(r.Context())
	scope := own.scope
	showSeasonsByTitle := own.showSeasonsByTitle
	reqIdx := a.currentRequestIndex(r.Context())

	var raw struct {
		Results []struct {
			ID            int     `json:"id"`
			MediaType     string  `json:"media_type"`
			Title         string  `json:"title"`
			Name          string  `json:"name"`
			OriginalTitle string  `json:"original_title"`
			OriginalName  string  `json:"original_name"`
			ReleaseDate   string  `json:"release_date"`
			FirstAirDate  string  `json:"first_air_date"`
			PosterPath    string  `json:"poster_path"`
			Overview      string  `json:"overview"`
			VoteAverage   float64 `json:"vote_average"`
		} `json:"results"`
	}
	path := "/3/search/multi"
	switch kind {
	case "movie":
		path = "/3/search/movie"
	case "tv", "show", "shows":
		path = "/3/search/tv"
	}
	lang := auth.NormalizeMetadataLanguage(user.MetadataLanguage)
	if lang == "" {
		lang = "en-US"
	}
	vals := url.Values{"query": {q}, "language": {lang}, "include_adult": {"false"}}
	if err := a.tmdbGet(r.Context(), path, vals, &raw); err != nil {
		http.Error(w, "TMDb search failed: "+err.Error(), http.StatusBadGateway)
		return
	}

	hits := make([]RequestSearchHit, 0, len(raw.Results))
	for _, row := range raw.Results {
		rk := row.MediaType
		if rk == "" {
			if kind == "movie" {
				rk = "movie"
			} else {
				rk = "tv"
			}
		}
		if rk != "movie" && rk != "tv" {
			continue
		}
		title := firstNonEmpty(row.Title, row.Name)
		if title == "" {
			continue
		}
		dateStr := firstNonEmpty(row.ReleaseDate, row.FirstAirDate)
		year := 0
		if len(dateStr) >= 4 {
			year, _ = strconv.Atoi(dateStr[:4])
		}
		releaseDate := ""
		if len(dateStr) >= 10 {
			releaseDate = dateStr[:10]
		}
		hit := RequestSearchHit{
			Kind:          rk,
			TMDbID:        row.ID,
			Title:         title,
			OriginalTitle: firstNonEmpty(row.OriginalTitle, row.OriginalName),
			Year:          year,
			ReleaseDate:   releaseDate,
			Overview:      row.Overview,
			Rating:        row.VoteAverage,
		}
		if row.PosterPath != "" {
			hit.PosterURL = tmdbPosterBase + row.PosterPath
		}
		if rk == "movie" {
			if itemID, owned := scope.ownsMovieByID(row.ID, ""); owned {
				hit.InLibrary = true
				hit.LibraryItemID = itemID
			} else {
				probe := traktLiveEntry{Kind: "movie", Title: title, Year: year, TMDbID: row.ID}
				matchTraktMovie(&probe, scope.index)
				if probe.InLibrary && probe.Item != nil {
					hit.InLibrary = true
					hit.LibraryItemID = probe.Item.ID
				}
			}
		} else {
			if scope.ownsShowForTMDb(row.ID, title, hit.OriginalTitle) {
				hit.InLibrary = true
				var seasonSet map[int]bool
				if mapped := scope.showTitleByTMDb[row.ID]; mapped != "" {
					seasonSet = showSeasonsByTitle[strings.ToLower(strings.TrimSpace(mapped))]
				}
				if len(seasonSet) == 0 {
					seasonSet = showSeasonsByTitle[strings.ToLower(title)]
				}
				if len(seasonSet) == 0 && hit.OriginalTitle != "" {
					seasonSet = showSeasonsByTitle[strings.ToLower(hit.OriginalTitle)]
				}
				for s := range seasonSet {
					hit.LibrarySeasons = append(hit.LibrarySeasons, s)
				}
				sort.Ints(hit.LibrarySeasons)
			}
		}
		if existing, ok := reqIdx[fmt.Sprintf("%s:%d", rk, row.ID)]; ok {
			hit.RequestStatus = existing.Status
			hit.RequestID = existing.ID
		}
		hits = append(hits, hit)
		if len(hits) >= 24 {
			break
		}
	}
	writeJSON(w, http.StatusOK, hits)
}

func (a *App) requestsList(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	a.reconcileFulfilledRequests(r.Context())
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	var filterUser int64
	if r.URL.Query().Get("mine") == "1" {
		filterUser = user.ID
	}
	list, err := a.listMediaRequests(r.Context(), statusFilter, filterUser)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *App) requestsCreate(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Kind        string `json:"kind"`
		TMDbID      int    `json:"tmdbId"`
		IMDbID      string `json:"imdbId"`
		TVDbID      int    `json:"tvdbId"`
		Title       string `json:"title"`
		Year        int    `json:"year"`
		ReleaseDate string `json:"releaseDate"`
		PosterURL   string `json:"posterUrl"`
		Overview    string `json:"overview"`
		Seasons     []int  `json:"seasons"`
		Episode     *int   `json:"episode"`
		Note        string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	kind := normalizeRequestKind(body.Kind)
	if kind == "" || body.TMDbID <= 0 {
		http.Error(w, "kind (movie|tv) and tmdbId are required", http.StatusBadRequest)
		return
	}

	season, episode := 0, 0
	if body.Episode != nil {
		episode = *body.Episode
		if kind != "tv" || len(body.Seasons) != 1 || body.Seasons[0] <= 0 || episode < 0 {
			http.Error(w, "Choose one season and an optional episode", 400)
			return
		}
		if !a.supportsTVSelection(r.Context()) {
			http.Error(w, "The acquisition service cannot honor this TV selection", http.StatusServiceUnavailable)
			return
		}
		season = body.Seasons[0]
	}

	// A premiere can have several active episodes. Prefer the exact target
	// over returning a conflict for a different episode in the same batch.
	var existingID int64
	err := a.store.DB().QueryRowContext(r.Context(), `
		SELECT id FROM media_requests
		WHERE kind = ? AND tmdb_id = ? AND status IN ('pending','upcoming','approved','searching','downloading','copying','importing')
		ORDER BY (episode = ? AND seasons_json = json_array(?)) DESC, id DESC LIMIT 1`,
		kind, body.TMDbID, episode, season).Scan(&existingID)
	if err == nil && existingID > 0 {
		existing, gerr := a.getMediaRequest(r.Context(), existingID)
		if gerr == nil {
			if kind == "tv" && (existing.Episode != episode || (body.Episode != nil && !slices.Equal(existing.Seasons, body.Seasons))) {
				http.Error(w, "A different request for this show is already active", http.StatusConflict)
				return
			}
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}

	title := strings.TrimSpace(body.Title)
	year := body.Year
	releaseDate := strings.TrimSpace(body.ReleaseDate)
	if len(releaseDate) > 10 {
		releaseDate = releaseDate[:10]
	}
	imdbID := strings.TrimSpace(body.IMDbID)
	tvdbID := body.TVDbID
	posterURL := strings.TrimSpace(body.PosterURL)
	overview := strings.TrimSpace(body.Overview)
	if title == "" || imdbID == "" || posterURL == "" || releaseDate == "" || (kind == "tv" && tvdbID == 0) {
		mt, my, mi, mv, mp, mo, mrd := a.fetchTMDbRequestMeta(r.Context(), kind, body.TMDbID, user.MetadataLanguage)
		if title == "" {
			title = mt
		}
		if year == 0 {
			year = my
		}
		if releaseDate == "" {
			releaseDate = mrd
		}
		if imdbID == "" {
			imdbID = mi
		}
		if tvdbID == 0 {
			tvdbID = mv
		}
		if posterURL == "" {
			posterURL = mp
		}
		if overview == "" {
			overview = mo
		}
	}
	if title == "" {
		title = fmt.Sprintf("TMDb #%d", body.TMDbID)
	}

	seasonsJSON := ""
	if kind == "tv" && len(body.Seasons) > 0 {
		dedup := map[int]bool{}
		clean := make([]int, 0, len(body.Seasons))
		for _, s := range body.Seasons {
			if s >= 0 && !dedup[s] {
				dedup[s] = true
				clean = append(clean, s)
			}
		}
		sort.Ints(clean)
		if raw, err := json.Marshal(clean); err == nil {
			seasonsJSON = string(raw)
		}
	}

	autoApprove := a.userCanAutoApprove(r.Context(), user)
	status := reqStatusPending
	statusMessage := ""
	var approvedBy any
	var approvedAt any
	if autoApprove {
		if isUpcomingReleaseDate(releaseDate) {
			status = reqStatusUpcoming
			statusMessage = "Releases " + releaseDate
		} else {
			status = reqStatusApproved
		}
		approvedBy = user.ID
		approvedAt = time.Now().UTC().Format("2006-01-02 15:04:05")
	}

	res, err := a.store.DB().ExecContext(r.Context(), `
		INSERT INTO media_requests(
			user_id, kind, tmdb_id, imdb_id, tvdb_id, title, year, release_date, poster_url, overview,
			seasons_json, episode, status, status_message, note, approved_by, approved_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		user.ID, kind, body.TMDbID, imdbID, tvdbID, title, year, releaseDate, posterURL, overview,
		seasonsJSON, body.Episode, status, statusMessage, strings.TrimSpace(body.Note), approvedBy, approvedAt,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	id, _ := res.LastInsertId()
	created, err := a.getMediaRequest(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if status == reqStatusApproved {
		go a.dispatchAcquisitionWebhook("request.approved", created)
	}
	writeJSON(w, http.StatusCreated, created)
}

func (a *App) requestsDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid request id", http.StatusBadRequest)
		return
	}
	req, err := a.getMediaRequest(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "request not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !user.IsAdmin {
		if req.UserID != user.ID {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if req.Status != reqStatusPending {
			http.Error(w, "only pending requests can be cancelled", http.StatusConflict)
			return
		}
	}
	if _, err := a.store.DB().ExecContext(r.Context(), `DELETE FROM media_requests WHERE id = ?`, id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) requestsApprove(w http.ResponseWriter, r *http.Request) {
	admin, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid request id", http.StatusBadRequest)
		return
	}
	existing, err := a.getMediaRequest(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "request not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// A repeated approval must not trigger a second provider search.
	if existing.Status != reqStatusPending && existing.Status != reqStatusFailed && existing.Status != reqStatusDeclined {
		writeJSON(w, http.StatusOK, existing)
		return
	}
	nextStatus := reqStatusApproved
	nextMsg := ""
	if isUpcomingReleaseDate(existing.ReleaseDate) {
		nextStatus = reqStatusUpcoming
		nextMsg = "Releases " + existing.ReleaseDate
	}
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	result, err := a.store.DB().ExecContext(r.Context(), `
		UPDATE media_requests
		SET status = ?, status_message = ?, progress = 0, approved_by = ?, approved_at = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND status = ?`, nextStatus, nextMsg, admin.ID, now, id, existing.Status)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	updated, err := a.getMediaRequest(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if count, _ := result.RowsAffected(); count == 1 && updated.Status == reqStatusApproved {
		go a.dispatchAcquisitionWebhook("request.approved", updated)
	}
	writeJSON(w, http.StatusOK, updated)
}

func (a *App) requestsDecline(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid request id", http.StatusBadRequest)
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := a.store.DB().ExecContext(r.Context(), `
		UPDATE media_requests
		SET status = ?, status_message = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`, reqStatusDeclined, strings.TrimSpace(body.Message), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "request not found", http.StatusNotFound)
		return
	}
	updated, err := a.getMediaRequest(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// --- Monitored Shows (Admin) ---

func (a *App) listMonitoredShows(ctx context.Context, enabledOnly bool) ([]MonitoredShow, error) {
	q := `SELECT tmdb_id, imdb_id, tvdb_id, title, year, library_id, enabled, created_at, updated_at FROM monitored_shows`
	if enabledOnly {
		q += ` WHERE enabled = 1`
	}
	q += ` ORDER BY LOWER(title) ASC`
	rows, err := a.store.DB().QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MonitoredShow, 0)
	for rows.Next() {
		var m MonitoredShow
		var enabled int
		var createdAt, updatedAt string
		if err := rows.Scan(&m.TMDbID, &m.IMDbID, &m.TVDbID, &m.Title, &m.Year, &m.LibraryID, &enabled, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		m.Enabled = enabled != 0
		m.CreatedAt = normalizeSQLiteTimestamp(createdAt)
		m.UpdatedAt = normalizeSQLiteTimestamp(updatedAt)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *App) requestsMonitoredList(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	list, err := a.listMonitoredShows(r.Context(), false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *App) requestsMonitoredUpsert(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	var body struct {
		TMDbID    int    `json:"tmdbId"`
		IMDbID    string `json:"imdbId"`
		TVDbID    int    `json:"tvdbId"`
		Title     string `json:"title"`
		Year      int    `json:"year"`
		LibraryID string `json:"libraryId"`
		Enabled   *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if body.TMDbID <= 0 {
		http.Error(w, "tmdbId is required", http.StatusBadRequest)
		return
	}
	title := strings.TrimSpace(body.Title)
	year := body.Year
	imdbID := strings.TrimSpace(body.IMDbID)
	tvdbID := body.TVDbID
	if title == "" || imdbID == "" || tvdbID == 0 {
		mt, my, mi, mv, _, _, _ := a.fetchTMDbRequestMeta(r.Context(), "tv", body.TMDbID, "")
		if title == "" {
			title = mt
		}
		if year == 0 {
			year = my
		}
		if imdbID == "" {
			imdbID = mi
		}
		if tvdbID == 0 {
			tvdbID = mv
		}
	}
	if title == "" {
		title = fmt.Sprintf("TMDb #%d", body.TMDbID)
	}
	enabled := 1
	if body.Enabled != nil && !*body.Enabled {
		enabled = 0
	}
	_, err := a.store.DB().ExecContext(r.Context(), `
		INSERT INTO monitored_shows(tmdb_id, imdb_id, tvdb_id, title, year, library_id, enabled)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(tmdb_id) DO UPDATE SET
			imdb_id = CASE WHEN excluded.imdb_id != '' THEN excluded.imdb_id ELSE monitored_shows.imdb_id END,
			tvdb_id = CASE WHEN excluded.tvdb_id > 0 THEN excluded.tvdb_id ELSE monitored_shows.tvdb_id END,
			title = excluded.title,
			year = CASE WHEN excluded.year > 0 THEN excluded.year ELSE monitored_shows.year END,
			library_id = CASE WHEN excluded.library_id != '' THEN excluded.library_id ELSE monitored_shows.library_id END,
			enabled = excluded.enabled,
			updated_at = CURRENT_TIMESTAMP`,
		body.TMDbID, imdbID, tvdbID, title, year, strings.TrimSpace(body.LibraryID), enabled,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := MonitoredShow{
		TMDbID:    body.TMDbID,
		IMDbID:    imdbID,
		TVDbID:    tvdbID,
		Title:     title,
		Year:      year,
		LibraryID: strings.TrimSpace(body.LibraryID),
		Enabled:   enabled != 0,
	}
	go a.dispatchAcquisitionWebhook("show.monitored", out)
	writeJSON(w, http.StatusOK, out)
}

func (a *App) requestsMonitoredDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	tmdbID, err := strconv.Atoi(r.PathValue("tmdbId"))
	if err != nil || tmdbID <= 0 {
		http.Error(w, "invalid tmdbId", http.StatusBadRequest)
		return
	}
	if _, err := a.store.DB().ExecContext(r.Context(), `DELETE FROM monitored_shows WHERE tmdb_id = ?`, tmdbID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Client Calendar Endpoint ---

// clientCalendar returns upcoming episodes (via Trakt calendar when linked)
// plus active media requests so clients have a single endpoint for "What's coming".
func (a *App) clientCalendar(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	days := 14
	if value, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && value > 0 && value <= 33 {
		days = value
	}
	w.Header().Set("Cache-Control", "no-store")
	a.reconcileFulfilledRequests(r.Context())

	resp := struct {
		TraktLinked bool             `json:"traktLinked"`
		Days        int              `json:"days"`
		Episodes    []traktLiveEntry `json:"episodes"`
		Requests    []MediaRequest   `json:"requests"`
	}{
		Days:     days,
		Episodes: []traktLiveEntry{},
		Requests: []MediaRequest{},
	}

	if reqs, err := a.listMediaRequests(r.Context(), "active", 0); err == nil {
		resp.Requests = reqs
	}

	if _, err := a.traktAccountForRequest(r.Context(), user.ID); err == nil {
		resp.TraktLinked = true
		listName := fmt.Sprintf("upcoming:%d", days)
		a.rememberTraktLiveBuilder(listName, a.upcomingShowsBuilder(days))
		force := r.URL.Query().Get("refresh") == "1"
		if !force {
			if cached, found, err := a.store.TraktLiveCache(r.Context(), user.ID, listName); err == nil && found {
				stale := time.Since(cached.FetchedAt) > traktLiveFresh
				if stale {
					// If cached calendar is more than 24h old (e.g. from an earlier month),
					// rebuild synchronously so the user doesn't see months-old episodes.
					if time.Since(cached.FetchedAt) > 24*time.Hour {
						force = true
					} else {
						go a.refreshTraktLive(user.ID, listName)
					}
				}
				if !force {
					var parsed traktLiveList
					if json.Unmarshal([]byte(cached.Payload), &parsed) == nil && parsed.Entries != nil {
						resp.Episodes = parsed.Entries
					}
				}
			} else {
				force = true
			}
		}
		if force {
			if built, err := a.buildTraktLive(r.Context(), user.ID, listName); err == nil && built.Entries != nil {
				resp.Episodes = built.Entries
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- Admin Acquisition Settings ---

func (a *App) adminAcquisitionGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	cfg, _ := a.loadAcquisitionSettings(r.Context())
	writeJSON(w, http.StatusOK, cfg)
}

func (a *App) adminAcquisitionSave(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	var body struct {
		Providers        *acquisitionProviders `json:"providers"`
		WebhookURL       *string               `json:"webhookUrl"`
		APIToken         *string               `json:"apiToken"`
		GenerateToken    bool                  `json:"generateToken"`
		ClearToken       bool                  `json:"clearToken"`
		AutoApproveMode  *string               `json:"autoApproveMode"`
		AutoApproveUsers []int64               `json:"autoApproveUsers"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	changes := map[string]string{}
	if body.Providers != nil {
		all, err := a.readAllAppSettings(r.Context())
		if err != nil {
			http.Error(w, "cannot read provider settings", 500)
			return
		}
		if err := body.Providers.prepare(storedProviders(all)); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		data, _ := json.Marshal(body.Providers)
		changes["acquisition.providers"] = string(data)
	}
	if body.WebhookURL != nil {
		raw := strings.TrimSpace(*body.WebhookURL)
		u, err := url.Parse(raw)
		if raw != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
			http.Error(w, "webhookUrl must be a valid http(s) URL", 400)
			return
		}
		changes["acquisition.webhookUrl"] = raw
	}
	var generatedToken string
	if body.ClearToken {
		changes["acquisition.apiToken"] = ""
	} else if body.GenerateToken {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			http.Error(w, "could not generate token", 500)
			return
		}
		generatedToken = "pop_" + hex.EncodeToString(buf)
		changes["acquisition.apiToken"] = generatedToken
	} else if body.APIToken != nil && strings.TrimSpace(*body.APIToken) != "" {
		changes["acquisition.apiToken"] = strings.TrimSpace(*body.APIToken)
	}
	if body.AutoApproveMode != nil {
		m := strings.TrimSpace(*body.AutoApproveMode)
		if m != "admin" && m != "all" && m != "users" {
			http.Error(w, "autoApproveMode must be admin, all, or users", 400)
			return
		}
		changes["requests.autoApproveMode"] = m
	}
	if body.AutoApproveUsers != nil {
		data, _ := json.Marshal(body.AutoApproveUsers)
		changes["requests.autoApproveUsers"] = string(data)
	}
	tx, err := a.store.DB().BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "cannot save settings", 500)
		return
	}
	defer tx.Rollback()
	for key, value := range changes {
		if _, err = tx.ExecContext(r.Context(), `INSERT INTO app_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value); err != nil {
			http.Error(w, "cannot save settings", 500)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "cannot save settings", 500)
		return
	}
	if body.Providers != nil {
		a.restartArr()
	}
	cfg, _ := a.loadAcquisitionSettings(r.Context())
	if generatedToken != "" {
		cfg.APIToken = generatedToken
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (a *App) adminAcquisitionTestWebhook(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	cfg, rawToken := a.loadAcquisitionSettings(r.Context())
	if !cfg.Providers.bridge() || cfg.WebhookURL == "" {
		http.Error(w, "webhookUrl is not configured", http.StatusBadRequest)
		return
	}
	payload, _ := json.Marshal(map[string]any{
		"event":     "ping",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"data":      map[string]any{"message": "Popcorn acquisition webhook test"},
	})
	start := time.Now()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, cfg.WebhookURL, bytes.NewReader(payload))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Popcorn-Event", "ping")
	signWebhook(req, payload, rand.Text())
	if rawToken != "" {
		req.Header.Set("Authorization", "Bearer "+rawToken)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        false,
			"error":     err.Error(),
			"latencyMs": time.Since(start).Milliseconds(),
		})
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        resp.StatusCode >= 200 && resp.StatusCode < 300,
		"status":    resp.StatusCode,
		"latencyMs": time.Since(start).Milliseconds(),
	})
}

// --- External Acquisition Bridge API ---

// acquisitionWanted returns all approved/active requests and enabled monitored
// shows (with the episodes already present in Popcorn) so an external service
// can search trackers and pull missing releases into Popcorn's Inbox.
func (a *App) acquisitionWanted(w http.ResponseWriter, r *http.Request) {
	if !a.requireAcquisitionAuth(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	a.reconcileFulfilledRequests(r.Context())

	reqs, err := a.queryMediaRequests(r.Context(), "active", 0, -1)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	monitored, err := a.listMonitoredShows(r.Context(), true)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := a.populateWanted(r.Context(), reqs, monitored); err != nil {
		http.Error(w, "wanted inventory unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"recentReleases": a.tmdbConfigured(),
		"requests":       reqs,
		"monitoredShows": monitored,
		"generatedAt":    time.Now().UTC().Format(time.RFC3339),
	})
	a.checkPremieres()
}

// acquisitionStatus lets the external service push live progress updates
// (searching, downloading, copying, importing, available, failed) for a request.
func (a *App) acquisitionStatus(w http.ResponseWriter, r *http.Request) {
	if !a.requireAcquisitionAuth(w, r) {
		return
	}
	var body struct {
		RequestID  int64   `json:"requestId"`
		Kind       string  `json:"kind"`
		TMDbID     int     `json:"tmdbId"`
		Status     string  `json:"status"`
		Progress   float64 `json:"progress"`
		Message    string  `json:"message"`
		ExternalID string  `json:"externalId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	status := strings.ToLower(strings.TrimSpace(body.Status))
	if !isValidExternalStatus(status) {
		http.Error(w, "invalid status", http.StatusBadRequest)
		return
	}
	progress := body.Progress
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}

	targetID := body.RequestID
	if targetID <= 0 {
		kind := normalizeRequestKind(body.Kind)
		if kind == "" || body.TMDbID <= 0 {
			http.Error(w, "requestId or (kind + tmdbId) is required", http.StatusBadRequest)
			return
		}
		_ = a.store.DB().QueryRowContext(r.Context(), `
			SELECT id FROM media_requests
			WHERE kind = ? AND tmdb_id = ?
			ORDER BY id DESC LIMIT 1`, kind, body.TMDbID).Scan(&targetID)
		if targetID <= 0 {
			http.Error(w, "request not found", http.StatusNotFound)
			return
		}
	}

	res, err := a.store.DB().ExecContext(r.Context(), `
		UPDATE media_requests
		SET status = ?,
		    progress = ?,
		    status_message = ?,
		    external_id = CASE WHEN ? != '' THEN ? ELSE external_id END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		status, progress, strings.TrimSpace(body.Message),
		strings.TrimSpace(body.ExternalID), strings.TrimSpace(body.ExternalID), targetID,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "request not found", http.StatusNotFound)
		return
	}
	updated, err := a.getMediaRequest(r.Context(), targetID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// acquisitionArrived notifies Popcorn that the external service finished
// copying a release into the Inbox folder (or a specified path), optionally
// triggering an immediate Inbox scan and auto-import using the known TMDb ID.
func (a *App) acquisitionArrived(w http.ResponseWriter, r *http.Request) {
	if !a.requireAcquisitionAuth(w, r) {
		return
	}
	if a.organizer == nil {
		http.Error(w, "inbox unavailable", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		DeliveryID string `json:"deliveryId"`
		Path       string `json:"path"`
		RequestID  int64  `json:"requestId"`
		Kind       string `json:"kind"`
		TMDbID     int    `json:"tmdbId"`
		LibraryID  string `json:"libraryId"`
		AutoImport bool   `json:"autoImport"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}

	if body.DeliveryID != "" && strings.TrimSpace(body.Path) == "" {
		http.Error(w, "delivery requires a release path", http.StatusBadRequest)
		return
	}
	var releaseID string
	var jobID int64
	if p := strings.TrimSpace(body.Path); p != "" {
		var choice *organizer.Choice
		if kind := normalizeRequestKind(body.Kind); body.TMDbID > 0 && kind != "" {
			choice = &organizer.Choice{Kind: kind, TMDbID: body.TMDbID, LibraryID: strings.TrimSpace(body.LibraryID)}
		}
		var err error
		releaseID, jobID, err = a.organizer.AcceptDelivery(r.Context(), p, body.DeliveryID, choice, body.AutoImport)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
	} else {
		a.organizer.Refresh(a.ctx)
	}
	if body.RequestID > 0 {
		if _, err := a.store.DB().ExecContext(r.Context(), `UPDATE media_requests SET status=?,status_message='Arrived in inbox',updated_at=CURRENT_TIMESTAMP WHERE id=? AND status IN ('approved','searching','downloading','copying')`, reqStatusImporting, body.RequestID); err != nil {
			http.Error(w, "updating request", 503)
			return
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":        true,
		"releaseId": releaseID,
		"jobId":     jobID,
	})
}

// Episode IDs are not series IDs. Only fall back to a title for untagged shows.
func (a *App) requestEpisodes(ctx context.Context, id int, title string) map[[2]int]bool {
	rows, err := a.store.DB().QueryContext(ctx, `
		SELECT i.season_number,i.episode_number FROM media_items i
		LEFT JOIN media_shows s ON s.library_id=i.library_id AND s.show_title=i.show_title
		WHERE i.kind='episode' AND (s.tmdb_id=? OR
		(COALESCE(s.tmdb_id,'')='' AND i.show_title=? COLLATE NOCASE))`, strconv.Itoa(id), title)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[[2]int]bool{}
	for rows.Next() {
		var key [2]int
		if rows.Scan(&key[0], &key[1]) == nil {
			out[key] = true
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}
