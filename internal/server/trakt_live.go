package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/media"
)

// What Trakt says, now — not a copy of it.
//
// Every Trakt client that keeps its own mirror eventually shows a watchlist
// that is empty because a sync failed months ago, or history that stops at the
// last successful refresh. These endpoints read through to Trakt on each call,
// cache the answer for a minute, and report a failure as a failure. An empty
// list here means Trakt returned an empty list.

// These lists change slowly — recommendations once a day at most, a calendar
// when something airs — so they are cached on disk and refreshed in the
// background. A tab switch never waits on Trakt, and a failed refresh keeps
// serving the last good answer rather than an empty list.
const (
	traktLiveFresh    = 6 * time.Hour
	traktLiveInterval = 6 * time.Hour
	traktLiveSettle   = 90 * time.Second
)

// traktLiveEntry is one row as Trakt has it, plus what popcorn can add: whether
// the title is in the library, and if so how to play it.
type traktLiveEntry struct {
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	ShowTitle string `json:"showTitle,omitempty"`
	Season    int    `json:"season,omitempty"`
	Episode   int    `json:"episode,omitempty"`
	IMDbID    string `json:"imdbId,omitempty"`
	TMDbID    int    `json:"tmdbId,omitempty"`
	// An episode's own id says nothing to an artwork lookup; the show's does.
	ShowTMDbID int    `json:"showTmdbId,omitempty"`
	TVDbID     int    `json:"tvdbId,omitempty"`
	ListedAt   string `json:"listedAt,omitempty"`
	WatchedAt  string `json:"watchedAt,omitempty"`
	AiredAt    string `json:"airedAt,omitempty"`
	Plays      int    `json:"plays,omitempty"`
	// InLibrary and Item are what no third-party client can offer: this one is
	// on the shelf, press play.
	InLibrary bool        `json:"inLibrary"`
	Item      *media.Item `json:"item,omitempty"`
	// Filled from TMDb for titles the library does not have, so a row can show
	// a cover and say what it is about.
	PosterURL string  `json:"posterUrl,omitempty"`
	Overview  string  `json:"overview,omitempty"`
	Rating    float64 `json:"rating,omitempty"`
	// What IMDb says, which is the number people actually recognise. Comes
	// from OMDb, cached by IMDb id.
	IMDbRating     float64 `json:"imdbRating,omitempty"`
	RottenTomatoes int     `json:"rottenTomatoes,omitempty"`
	Runtime        int     `json:"runtime,omitempty"`
	Genres         string  `json:"genres,omitempty"`
	// Upcoming recommendation metadata & live request status.
	ReleaseDate   string  `json:"releaseDate,omitempty"`
	ReleaseType   string  `json:"releaseType,omitempty"`
	Reason        string  `json:"reason,omitempty"`
	Score         float64 `json:"score,omitempty"`
	RequestStatus string  `json:"requestStatus,omitempty"`
	RequestID     int64   `json:"requestId,omitempty"`
}

// traktLiveScope is what a builder needs to say whether a row is on the shelf:
// the import matchers for movies and episodes, plus external IDs and localized/
// original titles from StudioCatalog (tvshow.nfo / movie NFOs).
type traktLiveScope struct {
	index       traktImportIndex
	shows       map[string]bool
	showTMDb    map[int]bool
	showIMDb    map[string]bool
	showTVDb    map[int]bool
	movieTMDb   map[int]int64
	movieIMDb       map[string]int64
	showTitleByTMDb map[int]string
	showTMDbByTitle map[string]map[int]bool
}

type cachedOwnershipScope struct {
	cacheGen           uint64
	itemCount          int64
	maxItemID          int64
	studioRev          int64
	hasStudio          bool
	scope              traktLiveScope
	showSeasonsByTitle map[string]map[int]bool
	showSeasonsByTMDb  map[int]map[int]bool
}

// fastOwnershipScope returns an in-memory ownership index built purely from
// slim SQLite projections (no full media_items hydration, no episode NFO reads,
// no cold NFS StudioCatalog scan). Cache validity is checked against cacheGen,
// a <0.1ms ItemsStamp query, and the current StudioCatalog revision.
func (a *App) fastOwnershipScope(ctx context.Context) *cachedOwnershipScope {
	if a.store == nil {
		return &cachedOwnershipScope{
			scope: traktLiveScope{
				index:           newTraktImportIndex(nil),
				shows:           map[string]bool{},
				showTMDb:        map[int]bool{},
				showIMDb:        map[string]bool{},
				showTVDb:        map[int]bool{},
				movieTMDb:       map[int]int64{},
				movieIMDb:       map[string]int64{},
				showTitleByTMDb: map[int]string{},
				showTMDbByTitle: map[string]map[int]bool{},
			},
			showSeasonsByTitle: map[string]map[int]bool{},
			showSeasonsByTMDb:  map[int]map[int]bool{},
		}
	}

	gen := a.cacheGen.Load()
	count, maxID, stampErr := a.store.ItemsStamp(ctx)
	var studioRev int64
	var hasStudio bool
	if a.organizer != nil {
		_, studioRev, hasStudio = a.organizer.StudioCatalogCached()
	}

	if stampErr == nil {
		a.ownershipMu.Lock()
		if c := a.ownershipCache; c != nil &&
			c.cacheGen == gen &&
			c.itemCount == count &&
			c.maxItemID == maxID &&
			c.studioRev == studioRev &&
			c.hasStudio == hasStudio {
			a.ownershipMu.Unlock()
			return c
		}
		a.ownershipMu.Unlock()
	}

	own, err := a.store.LibraryOwnership(ctx)
	if err != nil {
		return &cachedOwnershipScope{
			scope: traktLiveScope{
				index:           newTraktImportIndex(nil),
				shows:           map[string]bool{},
				showTMDb:        map[int]bool{},
				showIMDb:        map[string]bool{},
				showTVDb:        map[int]bool{},
				movieTMDb:       map[int]int64{},
				movieIMDb:       map[string]int64{},
				showTitleByTMDb: map[int]string{},
				showTMDbByTitle: map[string]map[int]bool{},
			},
			showSeasonsByTitle: map[string]map[int]bool{},
			showSeasonsByTMDb:  map[int]map[int]bool{},
		}
	}

	movieItems := make([]media.Item, 0, len(own.Movies))
	scope := traktLiveScope{
		shows:           map[string]bool{},
		showTMDb:        map[int]bool{},
		showIMDb:        map[string]bool{},
		showTVDb:        map[int]bool{},
		movieTMDb:       map[int]int64{},
		movieIMDb:       map[string]int64{},
		showTitleByTMDb: map[int]string{},
		showTMDbByTitle: map[string]map[int]bool{},
	}
	for _, m := range own.Movies {
		movieItems = append(movieItems, media.Item{
			ID:            m.ID,
			Kind:          "movie",
			Title:         m.Title,
			OriginalTitle: m.OriginalTitle,
			Year:          m.Year,
			TMDbID:        m.TMDbID,
			IMDbID:        m.IMDbID,
		})
		if tid, err := strconv.Atoi(strings.TrimSpace(m.TMDbID)); err == nil && tid > 0 {
			scope.movieTMDb[tid] = m.ID
		}
		if imdb := strings.ToLower(strings.TrimSpace(m.IMDbID)); imdb != "" {
			scope.movieIMDb[imdb] = m.ID
		}
	}
	scope.index = newTraktImportIndex(movieItems)

	showSeasonsByTitle := map[string]map[int]bool{}
	showSeasonsByTMDb := map[int]map[int]bool{}
	for _, ss := range own.ShowSeasons {
		if k := strings.ToLower(strings.TrimSpace(ss.ShowTitle)); k != "" {
			scope.shows[k] = true
			if showSeasonsByTitle[k] == nil {
				showSeasonsByTitle[k] = map[int]bool{}
			}
			showSeasonsByTitle[k][ss.SeasonNumber] = true
		}
		if orig := strings.ToLower(strings.TrimSpace(ss.OriginalTitle)); orig != "" {
			scope.shows[orig] = true
		}
		if tid, err := strconv.Atoi(strings.TrimSpace(ss.TMDbID)); err == nil && tid > 0 {
			if showSeasonsByTMDb[tid] == nil {
				showSeasonsByTMDb[tid] = map[int]bool{}
			}
			showSeasonsByTMDb[tid][ss.SeasonNumber] = true
		}
	}
	for _, sh := range own.Shows {
		if k := strings.ToLower(strings.TrimSpace(sh.ShowTitle)); k != "" {
			scope.shows[k] = true
		}
		if orig := strings.ToLower(strings.TrimSpace(sh.OriginalTitle)); orig != "" {
			scope.shows[orig] = true
		}
	}

	if a.organizer != nil {
		if cat, rev, ok := a.organizer.StudioCatalogCached(); ok {
			studioRev = rev
			hasStudio = true
			for _, t := range cat.Titles {
				if t.Kind == "tv" {
					if t.TMDbID > 0 {
						scope.showTMDb[t.TMDbID] = true
						if scope.showTitleByTMDb[t.TMDbID] == "" {
							scope.showTitleByTMDb[t.TMDbID] = t.Title
						}
					}
					if imdb := strings.ToLower(strings.TrimSpace(t.IMDbID)); imdb != "" {
						scope.showIMDb[imdb] = true
					}
					if t.TVDbID > 0 {
						scope.showTVDb[t.TVDbID] = true
					}
					if k := strings.ToLower(strings.TrimSpace(t.Title)); k != "" {
						scope.shows[k] = true
						if t.TMDbID > 0 {
							if scope.showTMDbByTitle[k] == nil {
								scope.showTMDbByTitle[k] = map[int]bool{}
							}
							scope.showTMDbByTitle[k][t.TMDbID] = true
						}
					}
					if k := strings.ToLower(strings.TrimSpace(t.OriginalTitle)); k != "" {
						scope.shows[k] = true
						if t.TMDbID > 0 {
							if scope.showTMDbByTitle[k] == nil {
								scope.showTMDbByTitle[k] = map[int]bool{}
							}
							scope.showTMDbByTitle[k][t.TMDbID] = true
						}
					}
				} else if t.Kind == "movie" {
					if t.TMDbID > 0 {
						scope.movieTMDb[t.TMDbID] = t.ItemID
					}
					if imdb := strings.ToLower(strings.TrimSpace(t.IMDbID)); imdb != "" {
						scope.movieIMDb[imdb] = t.ItemID
					}
				}
			}
			for tid, title := range scope.showTitleByTMDb {
				if seasons := showSeasonsByTitle[strings.ToLower(strings.TrimSpace(title))]; len(seasons) > 0 {
					if showSeasonsByTMDb[tid] == nil {
						showSeasonsByTMDb[tid] = map[int]bool{}
					}
					for s := range seasons {
						showSeasonsByTMDb[tid][s] = true
					}
				}
			}
		}
	}

	built := &cachedOwnershipScope{
		cacheGen:           gen,
		itemCount:          count,
		maxItemID:          maxID,
		studioRev:          studioRev,
		hasStudio:          hasStudio,
		scope:              scope,
		showSeasonsByTitle: showSeasonsByTitle,
		showSeasonsByTMDb:  showSeasonsByTMDb,
	}
	if stampErr == nil {
		a.ownershipMu.Lock()
		a.ownershipCache = built
		a.ownershipMu.Unlock()
	}
	return built
}

// buildTraktLiveScopeDBOnly builds an ownership scope purely from SQLite
// (zero NFS/disk NFO scans) so hot endpoints like GET /api/requests stay <5ms.
func (a *App) buildTraktLiveScopeDBOnly(ctx context.Context, items []media.Item) traktLiveScope {
	shows, _ := a.store.ShowTitleIndex(ctx)
	if shows == nil {
		shows = map[string]bool{}
	}
	scope := traktLiveScope{
		index:           newTraktImportIndex(items),
		shows:           shows,
		showTMDb:        map[int]bool{},
		showIMDb:        map[string]bool{},
		showTVDb:        map[int]bool{},
		movieTMDb:       map[int]int64{},
		movieIMDb:       map[string]int64{},
		showTitleByTMDb: map[int]string{},
		showTMDbByTitle: map[string]map[int]bool{},
	}
	for _, it := range items {
		if it.Kind == "movie" {
			if tid, err := strconv.Atoi(strings.TrimSpace(it.TMDbID)); err == nil && tid > 0 {
				scope.movieTMDb[tid] = it.ID
			}
			if imdb := strings.ToLower(strings.TrimSpace(it.IMDbID)); imdb != "" {
				scope.movieIMDb[imdb] = it.ID
			}
		} else if it.Kind == "episode" {
			if orig := strings.ToLower(strings.TrimSpace(it.OriginalTitle)); orig != "" {
				scope.shows[orig] = true
			}
		}
	}
	return scope
}

func (a *App) buildTraktLiveScope(ctx context.Context, items []media.Item) traktLiveScope {
	scope := a.buildTraktLiveScopeDBOnly(ctx, items)
	if a.organizer != nil {
		if cat, err := a.organizer.StudioCatalog(ctx); err == nil {
			for _, t := range cat.Titles {
				if t.Kind == "tv" {
					if t.TMDbID > 0 {
						scope.showTMDb[t.TMDbID] = true
						if scope.showTitleByTMDb[t.TMDbID] == "" {
							scope.showTitleByTMDb[t.TMDbID] = t.Title
						}
					}
					if imdb := strings.ToLower(strings.TrimSpace(t.IMDbID)); imdb != "" {
						scope.showIMDb[imdb] = true
					}
					if t.TVDbID > 0 {
						scope.showTVDb[t.TVDbID] = true
					}
					if k := strings.ToLower(strings.TrimSpace(t.Title)); k != "" {
						scope.shows[k] = true
						if t.TMDbID > 0 {
							if scope.showTMDbByTitle[k] == nil {
								scope.showTMDbByTitle[k] = map[int]bool{}
							}
							scope.showTMDbByTitle[k][t.TMDbID] = true
						}
					}
					if k := strings.ToLower(strings.TrimSpace(t.OriginalTitle)); k != "" {
						scope.shows[k] = true
						if t.TMDbID > 0 {
							if scope.showTMDbByTitle[k] == nil {
								scope.showTMDbByTitle[k] = map[int]bool{}
							}
							scope.showTMDbByTitle[k][t.TMDbID] = true
						}
					}
				} else if t.Kind == "movie" {
					if t.TMDbID > 0 {
						scope.movieTMDb[t.TMDbID] = t.ItemID
					}
					if imdb := strings.ToLower(strings.TrimSpace(t.IMDbID)); imdb != "" {
						scope.movieIMDb[imdb] = t.ItemID
					}
				}
			}
		}
	}
	return scope
}

func (s traktLiveScope) ownsShowByID(tmdbID int, imdbID string, tvdbID int) bool {
	if tmdbID > 0 && s.showTMDb[tmdbID] {
		return true
	}
	if imdb := strings.ToLower(strings.TrimSpace(imdbID)); imdb != "" && s.showIMDb[imdb] {
		return true
	}
	if tvdbID > 0 && s.showTVDb[tvdbID] {
		return true
	}
	return false
}

// ownsShowForTMDb checks whether a specific TMDb TV show is in the library,
// refusing title-only fallback if our owned show with that title is known to
// have a different TMDb ID (e.g. remakes or same-named series).
func (s traktLiveScope) ownsShowForTMDb(tmdbID int, titles ...string) bool {
	if s.ownsShowByID(tmdbID, "", 0) {
		return true
	}
	for _, title := range titles {
		norm := strings.ToLower(strings.TrimSpace(title))
		if norm == "" || !s.ownsShow(norm) {
			continue
		}
		if tmdbID > 0 {
			if knownIDs := s.showTMDbByTitle[norm]; len(knownIDs) > 0 && !knownIDs[tmdbID] {
				continue
			}
		}
		return true
	}
	return false
}

func (s traktLiveScope) ownsMovieByID(tmdbID int, imdbID string) (int64, bool) {
	if tmdbID > 0 {
		if id, ok := s.movieTMDb[tmdbID]; ok {
			return id, true
		}
	}
	if imdb := strings.ToLower(strings.TrimSpace(imdbID)); imdb != "" {
		if id, ok := s.movieIMDb[imdb]; ok {
			return id, true
		}
	}
	return 0, false
}

// A library title often carries a local subtitle the source does not have —
// "Fringe" against "Fringe - Grenzfälle des FBI" — so a prefix up to a
// separator counts as the same show. Bare prefixes do not, or "Dark" would
// swallow "Dark Matter".
func (s traktLiveScope) ownsShow(title string) bool {
	wanted := strings.ToLower(strings.TrimSpace(title))
	if wanted == "" {
		return false
	}
	if s.shows[wanted] {
		return true
	}
	for known := range s.shows {
		if len(known) <= len(wanted) || !strings.HasPrefix(known, wanted) {
			continue
		}
		switch known[len(wanted)] {
		case ' ', '-', ':', '(', ',':
			return true
		}
	}
	return false
}

type traktLiveList struct {
	Entries   []traktLiveEntry `json:"entries"`
	FetchedAt string           `json:"fetchedAt"`
	Source    string           `json:"source"`
	// Stale says the copy is older than it should be and a refresh is running;
	// the client shows it rather than nothing.
	Stale bool `json:"stale,omitempty"`
}

func (a *App) traktLiveWatchlist(w http.ResponseWriter, r *http.Request) {
	a.serveTraktLive(w, r, "watchlist", func(ctx context.Context, bearer string, scope traktLiveScope) ([]traktLiveEntry, error) {
		source, err := a.traktWatchlist(ctx, bearer)
		if err != nil {
			return nil, err
		}
		entries := make([]traktLiveEntry, 0, len(source.Movies)+len(source.Shows)+len(source.Episodes))
		for _, row := range source.Movies {
			entry := traktLiveEntry{
				Kind: "movie", Title: row.Movie.Title, Year: row.Movie.Year, ListedAt: row.ListedAt,
			}
			applyTraktIDs(&entry, row.Movie.IDs)
			matchTraktMovie(&entry, scope.index)
			entries = append(entries, entry)
		}
		for _, row := range source.Shows {
			entry := traktLiveEntry{
				Kind: "show", Title: row.Show.Title, Year: row.Show.Year, ListedAt: row.ListedAt,
			}
			applyTraktIDs(&entry, row.Show.IDs)
			matchTraktShow(&entry, scope)
			entries = append(entries, entry)
		}
		for _, row := range source.Episodes {
			entry := traktLiveEntry{
				Kind: "episode", Title: row.Episode.Title, ShowTitle: row.Show.Title,
				Season: row.Episode.Season, Episode: row.Episode.Number, ListedAt: row.ListedAt,
			}
			applyTraktIDs(&entry, row.Episode.IDs)
			matchTraktEpisode(&entry, scope.index)
			entries = append(entries, entry)
		}
		return entries, nil
	})
}

func (a *App) traktLiveHistory(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if value, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && value > 0 && value <= 500 {
		limit = value
	}
	a.serveTraktLive(w, r, fmt.Sprintf("history:%d", limit), func(ctx context.Context, bearer string, scope traktLiveScope) ([]traktLiveEntry, error) {
		var rows []struct {
			WatchedAt string `json:"watched_at"`
			Type      string `json:"type"`
			Movie     struct {
				Title string          `json:"title"`
				Year  int             `json:"year"`
				IDs   traktIDsPayload `json:"ids"`
			} `json:"movie"`
			Show struct {
				Title string          `json:"title"`
				Year  int             `json:"year"`
				IDs   traktIDsPayload `json:"ids"`
			} `json:"show"`
			Episode struct {
				Title  string          `json:"title"`
				Season int             `json:"season"`
				Number int             `json:"number"`
				IDs    traktIDsPayload `json:"ids"`
			} `json:"episode"`
		}
		if err := a.traktGetInto(ctx, bearer, fmt.Sprintf("/sync/history?limit=%d", limit), &rows); err != nil {
			return nil, err
		}
		entries := make([]traktLiveEntry, 0, len(rows))
		for _, row := range rows {
			entry := traktLiveEntry{WatchedAt: row.WatchedAt}
			switch row.Type {
			case "episode":
				entry.Kind = "episode"
				entry.Title = row.Episode.Title
				entry.ShowTitle = row.Show.Title
				entry.Season = row.Episode.Season
				entry.Episode = row.Episode.Number
				applyTraktIDs(&entry, row.Episode.IDs)
				matchTraktEpisode(&entry, scope.index)
			default:
				entry.Kind = "movie"
				entry.Title = row.Movie.Title
				entry.Year = row.Movie.Year
				applyTraktIDs(&entry, row.Movie.IDs)
				matchTraktMovie(&entry, scope.index)
			}
			entries = append(entries, entry)
		}
		return entries, nil
	})
}

// traktLiveRecommendations is what the collection sync bought: Trakt's own
// suggestions with everything on the shelf already filtered out.
func (a *App) traktLiveRecommendations(w http.ResponseWriter, r *http.Request) {
	kind := "movies"
	if strings.EqualFold(r.URL.Query().Get("kind"), "shows") {
		kind = "shows"
	}
	a.serveTraktLive(w, r, "recommendations:"+kind, func(ctx context.Context, bearer string, scope traktLiveScope) ([]traktLiveEntry, error) {
		var rows []struct {
			Title string          `json:"title"`
			Year  int             `json:"year"`
			IDs   traktIDsPayload `json:"ids"`
		}
		path := fmt.Sprintf("/recommendations/%s?ignore_collected=true&ignore_watchlisted=true&limit=40", kind)
		if err := a.traktGetInto(ctx, bearer, path, &rows); err != nil {
			return nil, err
		}
		// ignore_collected is asked for, but Trakt builds its recommendation
		// set periodically and still offered sixteen titles it had recorded as
		// collected minutes earlier. A shelf of "things you do not have" has to
		// be true, so anything matching the library by an external id is
		// dropped here. Title-only matches are kept but flagged: those are
		// guesses, and dropping a real recommendation over a title collision is
		// the worse mistake.
		entries := make([]traktLiveEntry, 0, len(rows))
		for _, row := range rows {
			entry := traktLiveEntry{Kind: strings.TrimSuffix(kind, "s"), Title: row.Title, Year: row.Year}
			applyTraktIDs(&entry, row.IDs)
			var reason string
			if entry.Kind == "movie" {
				reason = matchTraktMovie(&entry, scope.index)
			} else {
				reason = matchTraktShow(&entry, scope)
			}
			// A movie is dropped on an id match; a show on an id or title match.
			if matchedByID(reason) || reason == "show-title" || entry.InLibrary {
				continue
			}
			if entry.Kind == "movie" {
				if _, owned := scope.ownsMovieByID(entry.TMDbID, entry.IMDbID); owned {
					continue
				}
			}
			entries = append(entries, entry)
		}
		return entries, nil
	})
}

// traktLiveUpcoming is the payoff from the collection sync: Trakt's calendar of
// what is next for the shows you actually have, rather than everything airing.
// An episode already on the shelf says so, which turns the list into "what has
// landed and what is still coming".
func (a *App) upcomingShowsBuilder(days int) func(context.Context, string, traktLiveScope) ([]traktLiveEntry, error) {
	return func(ctx context.Context, bearer string, scope traktLiveScope) ([]traktLiveEntry, error) {
		start := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
		var rows []struct {
			FirstAired string `json:"first_aired"`
			Episode    struct {
				Title  string          `json:"title"`
				Season int             `json:"season"`
				Number int             `json:"number"`
				IDs    traktIDsPayload `json:"ids"`
			} `json:"episode"`
			Show struct {
				Title string          `json:"title"`
				Year  int             `json:"year"`
				IDs   traktIDsPayload `json:"ids"`
			} `json:"show"`
		}
		path := fmt.Sprintf("/calendars/my/shows/%s/%d", start, days)
		if err := a.traktGetInto(ctx, bearer, path, &rows); err != nil {
			return nil, err
		}
		entries := make([]traktLiveEntry, 0, len(rows))
		for _, row := range rows {
			// Skip Season 0 specials so they don't clutter "Airing soon".
			if row.Episode.Season <= 0 {
				continue
			}
			entry := traktLiveEntry{
				Kind:       "episode",
				Title:      row.Episode.Title,
				ShowTitle:  row.Show.Title,
				Year:       row.Show.Year,
				Season:     row.Episode.Season,
				Episode:    row.Episode.Number,
				AiredAt:    row.FirstAired,
				ShowTMDbID: row.Show.IDs.TMDb,
			}
			applyTraktIDs(&entry, row.Episode.IDs)
			// Trakt's calendar covers everything you watch; this list is for
			// the shows actually on the shelf.
			if !scope.ownsShowByID(row.Show.IDs.TMDb, row.Show.IDs.IMDb, row.Show.IDs.TVDb) && !scope.ownsShow(row.Show.Title) {
				continue
			}
			matchTraktEpisode(&entry, scope.index)
			entries = append(entries, entry)
		}
		return entries, nil
	}
}

func (a *App) traktLiveUpcoming(w http.ResponseWriter, r *http.Request) {
	days := 14
	if value, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && value > 0 && value <= 33 {
		days = value
	}
	a.serveTraktLive(w, r, fmt.Sprintf("upcoming:%d", days), a.upcomingShowsBuilder(days))
}

type userTaste struct {
	genreWeights map[string]float64
	topGenres    []string
}

func (a *App) loadUserTaste(ctx context.Context, userID int64) userTaste {
	out := userTaste{genreWeights: map[string]float64{}}
	if a.store == nil || userID <= 0 {
		return out
	}
	counts := map[string]float64{}
	// Combine completed watches and explicit positive ratings (rating >= 7) into genre affinity.
	rows, err := a.store.DB().QueryContext(ctx, `
		SELECT m.genres, 1.0 AS w
		FROM playback_progress p
		JOIN media_items m ON m.id = p.item_id
		WHERE p.user_id = ? AND p.completed = 1 AND m.genres IS NOT NULL AND m.genres != ''
		UNION ALL
		SELECT m.genres, CASE WHEN r.rating >= 9 THEN 3.0 WHEN r.rating >= 7 THEN 2.0 ELSE 0.0 END AS w
		FROM user_ratings r
		JOIN media_items m ON m.id = r.item_id
		WHERE r.user_id = ? AND r.rating >= 7 AND m.genres IS NOT NULL AND m.genres != ''
	`, userID, userID)
	if err != nil {
		return out
	}
	defer rows.Close()
	var maxW float64
	for rows.Next() {
		var genres string
		var w float64
		if rows.Scan(&genres, &w) != nil || w <= 0 {
			continue
		}
		for _, g := range strings.Split(genres, ",") {
			norm := strings.ToLower(strings.TrimSpace(g))
			if norm == "" {
				continue
			}
			counts[norm] += w
			if counts[norm] > maxW {
				maxW = counts[norm]
			}
		}
	}
	if maxW <= 0 {
		return out
	}
	type kv struct {
		k string
		v float64
	}
	ranked := make([]kv, 0, len(counts))
	for k, v := range counts {
		out.genreWeights[k] = v / maxW
		ranked = append(ranked, kv{k: k, v: v})
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].v > ranked[j].v })
	for i := 0; i < len(ranked) && i < 6; i++ {
		out.topGenres = append(out.topGenres, ranked[i].k)
	}
	return out
}

// traktLiveUpcomingRecommendations combines Trakt's upcoming digital movie drops,
// new show premieres, anticipated titles, and the user's Trakt watchlist, then
// personalizes and ranks them against the user's Popcorn watch/rating taste.
func (a *App) traktLiveUpcomingRecommendations(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	if kind != "movies" && kind != "shows" {
		kind = "all"
	}
	days := 45
	if v, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && v >= 7 && v <= 90 {
		days = v
	}
	listName := fmt.Sprintf("upcoming-recs-v3:%s:%d", kind, days)
	a.serveTraktLive(w, r, listName, func(ctx context.Context, bearer string, scope traktLiveScope) ([]traktLiveEntry, error) {
		now := time.Now().UTC()
		curYear := now.Year()
		type candidate struct {
			entry       traktLiveEntry
			listCount   int
			watchlisted bool
			fromCal     bool
		}
		byKey := map[string]*candidate{}
		isOwned := func(e *traktLiveEntry) bool {
			if e.Kind == "movie" {
				if _, owned := scope.ownsMovieByID(e.TMDbID, e.IMDbID); owned {
					return true
				}
				reason := matchTraktMovie(e, scope.index)
				return matchedByID(reason) || e.InLibrary
			}
			if scope.ownsShowByID(e.TMDbID, e.IMDbID, e.TVDbID) {
				return true
			}
			return matchTraktShow(e, scope) != "" || e.InLibrary
		}
		upsert := func(e traktLiveEntry, listCount int, watchlisted, fromCal bool) {
			if e.TMDbID <= 0 {
				return
			}
			if isOwned(&e) {
				return
			}
			key := fmt.Sprintf("%s:%d", e.Kind, e.TMDbID)
			cur, exists := byKey[key]
			if !exists {
				c := &candidate{entry: e, listCount: listCount, watchlisted: watchlisted, fromCal: fromCal}
				byKey[key] = c
				return
			}
			if listCount > cur.listCount {
				cur.listCount = listCount
			}
			if watchlisted {
				cur.watchlisted = true
			}
			if fromCal {
				cur.fromCal = true
			}
			if cur.entry.ReleaseDate == "" && e.ReleaseDate != "" {
				cur.entry.ReleaseDate = e.ReleaseDate
				cur.entry.ReleaseType = e.ReleaseType
			} else if fromCal && e.ReleaseDate != "" && (cur.entry.ReleaseType == "" || cur.entry.ReleaseType == "anticipated" || cur.entry.ReleaseType == "watchlist") {
				cur.entry.ReleaseDate = e.ReleaseDate
				cur.entry.ReleaseType = e.ReleaseType
			}
			if cur.entry.IMDbID == "" && e.IMDbID != "" {
				cur.entry.IMDbID = e.IMDbID
			}
			if cur.entry.TVDbID == 0 && e.TVDbID > 0 {
				cur.entry.TVDbID = e.TVDbID
			}
		}

		start := now.Format("2006-01-02")
		calDays := days
		if calDays > 33 {
			calDays = 33
		}
		var anyOK bool
		var lastErr error

		type dvdRow struct {
			Released string `json:"released"`
			Movie    struct {
				Title string          `json:"title"`
				Year  int             `json:"year"`
				IDs   traktIDsPayload `json:"ids"`
			} `json:"movie"`
		}
		type antMovieRow struct {
			ListCount int `json:"list_count"`
			Movie     struct {
				Title    string          `json:"title"`
				Year     int             `json:"year"`
				Released string          `json:"released"`
				IDs      traktIDsPayload `json:"ids"`
			} `json:"movie"`
		}
		type showCalRow struct {
			FirstAired string `json:"first_aired"`
			Show       struct {
				Title string          `json:"title"`
				Year  int             `json:"year"`
				IDs   traktIDsPayload `json:"ids"`
			} `json:"show"`
		}
		type antShowRow struct {
			ListCount int `json:"list_count"`
			Show      struct {
				Title      string          `json:"title"`
				Year       int             `json:"year"`
				FirstAired string          `json:"first_aired"`
				IDs        traktIDsPayload `json:"ids"`
			} `json:"show"`
		}

		var (
			dvdRows   []dvdRow
			dvdErr    error
			antMovies []antMovieRow
			antMovErr error
			showCal   []showCalRow
			showCalEr error
			antShows  []antShowRow
			antShwErr error
			wl        traktWatchlistSource
			wlErr     error
		)

		// Fetch all Trakt sources in parallel so cold builds finish in one RTT instead of five.
		var wg sync.WaitGroup
		if kind == "all" || kind == "movies" {
			wg.Add(2)
			go func() {
				defer wg.Done()
				dvdErr = a.traktGetInto(ctx, bearer, fmt.Sprintf("/calendars/all/dvd/%s/%d", start, calDays), &dvdRows)
			}()
			go func() {
				defer wg.Done()
				antMovErr = a.traktGetInto(ctx, bearer, "/movies/anticipated?limit=40&extended=full", &antMovies)
			}()
		}
		if kind == "all" || kind == "shows" {
			wg.Add(2)
			go func() {
				defer wg.Done()
				showCalEr = a.traktGetInto(ctx, bearer, fmt.Sprintf("/calendars/all/shows/new/%s/%d", start, calDays), &showCal)
			}()
			go func() {
				defer wg.Done()
				antShwErr = a.traktGetInto(ctx, bearer, "/shows/anticipated?limit=40&extended=full", &antShows)
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			wl, wlErr = a.traktWatchlist(ctx, bearer)
		}()
		wg.Wait()

		// 1. Upcoming Digital / Blu-ray movie drops + Anticipated movies.
		if kind == "all" || kind == "movies" {
			if dvdErr == nil {
				anyOK = true
				for _, row := range dvdRows {
					// Skip catalog/4K steelbook re-releases of older movies.
					if row.Movie.Year > 0 && row.Movie.Year < curYear-1 {
						continue
					}
					e := traktLiveEntry{
						Kind:        "movie",
						Title:       row.Movie.Title,
						Year:        row.Movie.Year,
						ReleaseDate: row.Released,
						ReleaseType: "digital",
					}
					applyTraktIDs(&e, row.Movie.IDs)
					upsert(e, 0, false, true)
				}
			} else {
				lastErr = dvdErr
			}

			if antMovErr == nil {
				anyOK = true
				for _, row := range antMovies {
					if row.Movie.Year > 0 && row.Movie.Year < curYear {
						continue
					}
					relDate := strings.TrimSpace(row.Movie.Released)
					if len(relDate) >= 10 {
						relDate = relDate[:10]
					}
					e := traktLiveEntry{
						Kind:        "movie",
						Title:       row.Movie.Title,
						Year:        row.Movie.Year,
						ReleaseDate: relDate,
						ReleaseType: "anticipated",
					}
					applyTraktIDs(&e, row.Movie.IDs)
					upsert(e, row.ListCount, false, false)
				}
			} else {
				lastErr = antMovErr
			}
		}

		// 2. Upcoming new TV series & Anticipated shows.
		if kind == "all" || kind == "shows" {
			if showCalEr == nil {
				anyOK = true
				for _, row := range showCal {
					if row.Show.Year > 0 && row.Show.Year < curYear-1 {
						continue
					}
					relDate := row.FirstAired
					if len(relDate) >= 10 {
						relDate = relDate[:10]
					}
					e := traktLiveEntry{
						Kind:        "show",
						Title:       row.Show.Title,
						Year:        row.Show.Year,
						ReleaseDate: relDate,
						ReleaseType: "new_series",
					}
					applyTraktIDs(&e, row.Show.IDs)
					upsert(e, 0, false, true)
				}
			} else {
				lastErr = showCalEr
			}

			if antShwErr == nil {
				anyOK = true
				for _, row := range antShows {
					if row.Show.Year > 0 && row.Show.Year < curYear {
						continue
					}
					relDate := strings.TrimSpace(row.Show.FirstAired)
					if len(relDate) >= 10 {
						relDate = relDate[:10]
					}
					e := traktLiveEntry{
						Kind:        "show",
						Title:       row.Show.Title,
						Year:        row.Show.Year,
						ReleaseDate: relDate,
						ReleaseType: "anticipated",
					}
					applyTraktIDs(&e, row.Show.IDs)
					upsert(e, row.ListCount, false, false)
				}
			} else {
				lastErr = antShwErr
			}
		}

		// 3. User's Trakt watchlist: ONLY boost existing upcoming candidates or
		// include genuinely upcoming titles (year >= currentYear). Never pull
		// already-released back-catalog titles (like 2013 movies) into Upcoming.
		if wlErr == nil {
			anyOK = true
			if kind == "all" || kind == "movies" {
				for _, row := range wl.Movies {
					key := fmt.Sprintf("movie:%d", row.Movie.IDs.TMDb)
					_, alreadyUpcoming := byKey[key]
					if !alreadyUpcoming && (row.Movie.Year == 0 || row.Movie.Year < curYear) {
						continue
					}
					e := traktLiveEntry{
						Kind:        "movie",
						Title:       row.Movie.Title,
						Year:        row.Movie.Year,
						ListedAt:    row.ListedAt,
						ReleaseType: "watchlist",
					}
					applyTraktIDs(&e, row.Movie.IDs)
					upsert(e, 0, true, false)
				}
			}
			if kind == "all" || kind == "shows" {
				for _, row := range wl.Shows {
					key := fmt.Sprintf("show:%d", row.Show.IDs.TMDb)
					_, alreadyUpcoming := byKey[key]
					if !alreadyUpcoming && (row.Show.Year == 0 || row.Show.Year < curYear) {
						continue
					}
					e := traktLiveEntry{
						Kind:        "show",
						Title:       row.Show.Title,
						Year:        row.Show.Year,
						ListedAt:    row.ListedAt,
						ReleaseType: "watchlist",
					}
					applyTraktIDs(&e, row.Show.IDs)
					upsert(e, 0, true, false)
				}
			}
		}

		if !anyOK && lastErr != nil {
			return nil, lastErr
		}

		// Pre-rank to keep TMDb enrichment fast (top 55 candidates).
		cands := make([]*candidate, 0, len(byKey))
		for _, c := range byKey {
			cands = append(cands, c)
		}
		preScore := func(c *candidate) float64 {
			s := 0.0
			if c.watchlisted {
				s += 100
			}
			if c.listCount > 0 {
				s += math.Log10(float64(c.listCount)+1) * 18
			}
			if c.fromCal {
				s += 15
			}
			return s
		}
		sort.Slice(cands, func(i, j int) bool { return preScore(cands[i]) > preScore(cands[j]) })
		if len(cands) > 55 {
			cands = cands[:55]
		}

		entries := make([]traktLiveEntry, len(cands))
		for i, c := range cands {
			entries[i] = c.entry
		}
		// Enrich with TMDb genres/posters/ratings now so we can personalize by genre affinity.
		a.fillTMDbDetails(ctx, entries, a.userMetadataLanguage(ctx, user.ID))
		taste := a.loadUserTaste(ctx, user.ID)

		for i := range entries {
			c := cands[i]
			e := &entries[i]
			score := 0.0
			if c.watchlisted {
				score += 90
			}
			if c.listCount > 0 {
				score += math.Log10(float64(c.listCount)+1) * 16
			}
			if e.Rating > 0 {
				score += e.Rating * 2.5
			}
			var matchedGenres []string
			if e.Genres != "" && len(taste.genreWeights) > 0 {
				var gSum float64
				for _, g := range strings.Split(e.Genres, ",") {
					trimmed := strings.TrimSpace(g)
					if w := taste.genreWeights[strings.ToLower(trimmed)]; w > 0.25 {
						gSum += w * 18
						if len(matchedGenres) < 2 {
							matchedGenres = append(matchedGenres, trimmed)
						}
					}
				}
				if gSum > 45 {
					gSum = 45
				}
				score += gSum
			}
			if e.ReleaseDate != "" {
				if dt, err := time.Parse("2006-01-02", e.ReleaseDate); err == nil {
					diffDays := dt.Sub(now).Hours() / 24
					if diffDays >= -2 && diffDays <= float64(days) {
						score += 14 * (1 - math.Max(0, diffDays)/float64(days+1))
					}
				}
			}
			e.Score = math.Round(score*10) / 10
			switch {
			case c.watchlisted:
				e.Reason = "On your Trakt Watchlist"
			case len(matchedGenres) > 0:
				e.Reason = "Matches " + strings.Join(matchedGenres, " & ")
			case c.listCount >= 1000:
				e.Reason = fmt.Sprintf("Anticipated · %.1fk watchlisted", float64(c.listCount)/1000)
			case c.listCount > 0:
				e.Reason = fmt.Sprintf("Anticipated · %d watchlisted", c.listCount)
			case e.ReleaseType == "digital":
				e.Reason = "Upcoming digital release"
			case e.ReleaseType == "new_series":
				e.Reason = "New series premiere"
			default:
				e.Reason = "Upcoming release"
			}
		}

		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Score > entries[j].Score })
		if len(entries) > 36 {
			entries = entries[:36]
		}
		return entries, nil
	})
}

func (a *App) serveTraktLive(w http.ResponseWriter, r *http.Request, name string, build func(context.Context, string, traktLiveScope) ([]traktLiveEntry, error)) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if _, err := a.traktAccountForRequest(r.Context(), user.ID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "trakt account is not linked", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.rememberTraktLiveBuilder(name, build)

	force := r.URL.Query().Get("refresh") == "1"
	cached, found, err := a.store.TraktLiveCache(r.Context(), user.ID, name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if found && !force {
		stale := time.Since(cached.FetchedAt) > traktLiveFresh
		if stale {
			// Serve what we have and renew behind it: waiting on Trakt to look
			// at a list you already have is the wrong trade.
			go a.refreshTraktLive(user.ID, name)
		}
		out := a.annotateTraktLivePayload(r.Context(), traktLiveWithStale(cached.Payload, stale))
		writeJSONBytes(w, http.StatusOK, out)
		return
	}

	list, err := a.buildTraktLive(r.Context(), user.ID, name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	a.annotateTraktLiveEntries(r.Context(), list.Entries)
	payload, err := json.Marshal(list)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSONBytes(w, http.StatusOK, payload)
}

func (a *App) annotateTraktLiveEntries(ctx context.Context, entries []traktLiveEntry) {
	if len(entries) == 0 {
		return
	}
	reqIdx := a.currentRequestIndex(ctx)
	if len(reqIdx) == 0 {
		return
	}
	for i := range entries {
		e := &entries[i]
		rk := normalizeRequestKind(e.Kind)
		tid := e.TMDbID
		if e.Kind == "episode" && e.ShowTMDbID > 0 {
			rk = "tv"
			tid = e.ShowTMDbID
		}
		if rk == "" || tid <= 0 {
			continue
		}
		if req, ok := reqIdx[fmt.Sprintf("%s:%d", rk, tid)]; ok {
			e.RequestStatus = req.Status
			e.RequestID = req.ID
		}
	}
}

func (a *App) annotateTraktLivePayload(ctx context.Context, payload string) []byte {
	reqIdx := a.currentRequestIndex(ctx)
	if len(reqIdx) == 0 {
		return []byte(payload)
	}
	var list traktLiveList
	if err := json.Unmarshal([]byte(payload), &list); err != nil {
		return []byte(payload)
	}
	a.annotateTraktLiveEntries(ctx, list.Entries)
	out, err := json.Marshal(list)
	if err != nil {
		return []byte(payload)
	}
	return out
}

// The builders are registered as they are used, so the refresher renews exactly
// the lists a client has actually asked for — including the query variants,
// which are part of the name.
func (a *App) rememberTraktLiveBuilder(name string, build func(context.Context, string, traktLiveScope) ([]traktLiveEntry, error)) {
	a.traktLiveMu.Lock()
	defer a.traktLiveMu.Unlock()
	if a.traktLiveBuilders == nil {
		a.traktLiveBuilders = map[string]func(context.Context, string, traktLiveScope) ([]traktLiveEntry, error){}
	}
	a.traktLiveBuilders[name] = build
}

func (a *App) buildTraktLive(ctx context.Context, userID int64, name string) (traktLiveList, error) {
	a.traktLiveMu.Lock()
	build := a.traktLiveBuilders[name]
	a.traktLiveMu.Unlock()
	if build == nil {
		return traktLiveList{}, fmt.Errorf("no builder for %s", name)
	}
	account, err := a.traktAccountForRequest(ctx, userID)
	if err != nil {
		return traktLiveList{}, err
	}
	items, err := a.store.AllItems(ctx)
	if err != nil {
		return traktLiveList{}, err
	}
	scope := a.buildTraktLiveScope(ctx, items)
	entries, err := build(ctx, account.AccessToken, scope)
	if err != nil {
		return traktLiveList{}, err
	}
	a.fillTMDbDetails(ctx, entries, a.userMetadataLanguage(ctx, userID))
	a.fillIMDbRatings(ctx, entries)
	list := traktLiveList{
		Entries:   entries,
		FetchedAt: time.Now().UTC().Format(time.RFC3339),
		Source:    "trakt",
	}
	if payload, err := json.Marshal(list); err == nil {
		_ = a.store.SaveTraktLiveCache(ctx, userID, name, string(payload))
	}
	return list, nil
}

// refreshTraktLive renews one list in the background. A failure leaves the
// cached copy alone — an old answer beats no answer.
func (a *App) refreshTraktLive(userID int64, name string) {
	key := fmt.Sprintf("%d:%s", userID, name)
	a.traktLiveMu.Lock()
	if a.traktLiveRunning == nil {
		a.traktLiveRunning = map[string]bool{}
	}
	if a.traktLiveRunning[key] {
		a.traktLiveMu.Unlock()
		return
	}
	a.traktLiveRunning[key] = true
	a.traktLiveMu.Unlock()

	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	if _, err := a.buildTraktLive(ctx, userID, name); err != nil && a.log != nil {
		a.log.Debug("trakt list refresh failed", "user", userID, "list", name, "error", err)
	}

	a.traktLiveMu.Lock()
	delete(a.traktLiveRunning, key)
	a.traktLiveMu.Unlock()
}

// traktLiveWorker keeps the cached lists warm so the tab is instant even on the
// first look of the day.
func (a *App) traktLiveWorker() {
	if err := sleepContext(a.ctx, traktLiveSettle); err != nil {
		return
	}
	for {
		a.refreshTraktLiveAll()
		select {
		case <-time.After(traktLiveInterval):
		case <-a.ctx.Done():
			return
		}
	}
}

func (a *App) refreshTraktLiveAll() {
	if !a.traktConfigured() || a.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	users, err := a.store.TraktLinkedUsers(ctx)
	if err != nil {
		return
	}
	for _, userID := range users {
		names, err := a.store.TraktLiveCacheNames(ctx, userID)
		if err != nil {
			continue
		}
		for _, name := range names {
			a.refreshTraktLive(userID, name)
		}
	}
}

// Marking the copy stale without re-encoding the whole list.
func traktLiveWithStale(payload string, stale bool) string {
	if !stale {
		return payload
	}
	trimmed := strings.TrimSpace(payload)
	if !strings.HasPrefix(trimmed, "{") {
		return payload
	}
	return "{\"stale\":true," + trimmed[1:]
}

func (a *App) traktGetInto(ctx context.Context, bearer, path string, dest any) error {
	resp, err := a.traktRequest(ctx, bearer, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		message := strings.TrimSpace(string(body))
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		return fmt.Errorf("trakt %s failed (%d): %s", path, resp.StatusCode, message)
	}
	return json.Unmarshal(body, dest)
}

func applyTraktIDs(entry *traktLiveEntry, ids traktIDsPayload) {
	entry.IMDbID = ids.IMDb
	entry.TMDbID = ids.TMDb
	entry.TVDbID = ids.TVDb
}

// The same matchers the Trakt import uses, so "in your library" means the same
// thing on every surface.
func matchTraktMovie(entry *traktLiveEntry, index traktImportIndex) string {
	item, reason := index.matchMovie(entry.Title, entry.Year, traktIDsPayload{IMDb: entry.IMDbID, TMDb: entry.TMDbID, TVDb: entry.TVDbID})
	if item != nil {
		entry.InLibrary = true
		entry.Item = item
	}
	return reason
}

// An id match is a fact; a title match is a guess.
func matchedByID(reason string) bool {
	switch reason {
	case "imdb", "tmdb", "show-id", "episode-imdb", "episode-tmdb", "episode-tvdb":
		return true
	}
	return false
}

// A show is in the library if its external ID (from tvshow.nfo / StudioCatalog)
// or its title/original title matches a show on the shelf.
func matchTraktShow(entry *traktLiveEntry, scope traktLiveScope) string {
	if scope.ownsShowByID(entry.TMDbID, entry.IMDbID, entry.TVDbID) {
		entry.InLibrary = true
		lookupTitle := scope.showTitleByTMDb[entry.TMDbID]
		if lookupTitle == "" {
			lookupTitle = entry.Title
		}
		if item, _ := scope.index.matchEpisode(lookupTitle, entry.Year, traktIDsPayload{}, traktIDsPayload{}, 1, 1); item != nil {
			entry.Item = item
		}
		return "show-id"
	}
	if !scope.ownsShow(entry.Title) {
		return ""
	}
	entry.InLibrary = true
	if item, _ := scope.index.matchEpisode(entry.Title, entry.Year, traktIDsPayload{}, traktIDsPayload{}, 1, 1); item != nil {
		entry.Item = item
	}
	return "show-title"
}

func matchTraktEpisode(entry *traktLiveEntry, index traktImportIndex) string {
	ids := traktIDsPayload{IMDb: entry.IMDbID, TMDb: entry.TMDbID, TVDb: entry.TVDbID}
	item, reason := index.matchEpisode(entry.ShowTitle, entry.Year, traktIDsPayload{}, ids, entry.Season, entry.Episode)
	if item != nil {
		entry.InLibrary = true
		entry.Item = item
	}
	return reason
}

// ── Acting on something you do not have ──
//
// The library watchlist is a row in popcorn's own table; a title that is not in
// the library has no row to point at, so these write straight to Trakt. The
// phone shows one button either way.

type traktLiveActionRequest struct {
	Kind   string `json:"kind"`
	IMDbID string `json:"imdbId"`
	TMDbID int    `json:"tmdbId"`
	Title  string `json:"title"`
	Year   int    `json:"year"`
}

func (a *App) traktLiveWatchlistAdd(w http.ResponseWriter, r *http.Request) {
	a.traktLiveWatchlistWrite(w, r, false)
}

func (a *App) traktLiveWatchlistRemove(w http.ResponseWriter, r *http.Request) {
	a.traktLiveWatchlistWrite(w, r, true)
}

func (a *App) traktLiveWatchlistWrite(w http.ResponseWriter, r *http.Request, remove bool) {
	account, user, in, ok := a.traktLiveAction(w, r)
	if !ok {
		return
	}
	entry := map[string]any{}
	if ids := traktLiveIDs(in); len(ids) > 0 {
		entry["ids"] = ids
	} else if strings.TrimSpace(in.Title) != "" {
		entry["title"] = in.Title
		if in.Year > 0 {
			entry["year"] = in.Year
		}
	} else {
		http.Error(w, "need an id or a title", http.StatusBadRequest)
		return
	}
	body := map[string]any{traktLiveCollectionKey(in.Kind): []map[string]any{entry}}
	path := "/sync/watchlist"
	if remove {
		path = "/sync/watchlist/remove"
	}
	if err := a.traktCollectionWrite(r.Context(), account.AccessToken, path, body); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	a.invalidateResponseCache()
	a.refreshTraktLiveMatching(user.ID, "watchlist")
	w.WriteHeader(http.StatusNoContent)
}

// Hiding tells Trakt to stop suggesting it, which is the same intent as "not
// interested" on a library title.
func (a *App) traktLiveHide(w http.ResponseWriter, r *http.Request) {
	account, user, in, ok := a.traktLiveAction(w, r)
	if !ok {
		return
	}
	ids := traktLiveIDs(in)
	if len(ids) == 0 {
		http.Error(w, "need an id", http.StatusBadRequest)
		return
	}
	body := map[string]any{traktLiveCollectionKey(in.Kind): []map[string]any{{"ids": ids}}}
	if err := a.traktCollectionWrite(r.Context(), account.AccessToken, "/users/hidden/recommendations", body); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	a.invalidateResponseCache()
	a.refreshTraktLiveMatching(user.ID, "recommendations")
	w.WriteHeader(http.StatusNoContent)
}

// A list this user has just changed is wrong now, whatever its age.
func (a *App) refreshTraktLiveMatching(userID int64, prefix string) {
	names, err := a.store.TraktLiveCacheNames(a.ctx, userID)
	if err != nil {
		return
	}
	for _, name := range names {
		if strings.HasPrefix(name, prefix) {
			go a.refreshTraktLive(userID, name)
		}
	}
}

func (a *App) traktLiveAction(w http.ResponseWriter, r *http.Request) (media.TraktAccount, auth.User, traktLiveActionRequest, bool) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return media.TraktAccount{}, auth.User{}, traktLiveActionRequest{}, false
	}
	account, err := a.traktAccountForRequest(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "trakt account is not linked", http.StatusConflict)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return media.TraktAccount{}, auth.User{}, traktLiveActionRequest{}, false
	}
	var in traktLiveActionRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return media.TraktAccount{}, auth.User{}, traktLiveActionRequest{}, false
	}
	return account, user, in, true
}

func traktLiveIDs(in traktLiveActionRequest) map[string]any {
	ids := map[string]any{}
	if strings.TrimSpace(in.IMDbID) != "" {
		ids["imdb"] = strings.TrimSpace(in.IMDbID)
	}
	if in.TMDbID > 0 {
		ids["tmdb"] = in.TMDbID
	}
	return ids
}

func traktLiveCollectionKey(kind string) string {
	if strings.EqualFold(kind, "show") || strings.EqualFold(kind, "shows") {
		return "shows"
	}
	return "movies"
}

// ── Covers and synopses for what the library does not have ──
//
// A library title has artwork on disk; a suggestion has nothing but ids. TMDb
// fills that in, cached in tmdb_titles so a second look costs no requests, and
// fetched a few at a time so a list of forty does not open forty connections.

const (
	tmdbPosterBase   = "https://image.tmdb.org/t/p/w342"
	tmdbDetailWorker = 6
)

func (a *App) fillTMDbDetails(ctx context.Context, entries []traktLiveEntry, lang string) {
	if !a.tmdbConfigured() {
		return
	}
	lang = auth.NormalizeMetadataLanguage(lang)
	if lang == "" {
		lang = "en-US"
	}
	wanted := map[string][]int{}
	for _, entry := range entries {
		id := artworkTMDbID(entry)
		if entry.InLibrary || id <= 0 {
			continue
		}
		wanted[tmdbKindFor(entry.Kind)] = append(wanted[tmdbKindFor(entry.Kind)], id)
	}
	if len(wanted) == 0 {
		return
	}

	known := map[string]media.TMDbTitle{}
	for kind, ids := range wanted {
		cached, err := a.store.TMDbTitles(ctx, kind, ids)
		if err != nil {
			continue
		}
		for id, title := range cached {
			known[tmdbCacheKey(kind, id)] = title
		}
	}

	missing := []struct {
		kind string
		id   int
	}{}
	seen := map[string]bool{}
	for kind, ids := range wanted {
		for _, id := range ids {
			key := tmdbCacheKey(kind, id)
			if seen[key] || known[key].TMDbID > 0 {
				continue
			}
			seen[key] = true
			missing = append(missing, struct {
				kind string
				id   int
			}{kind, id})
		}
	}

	if len(missing) > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		work := make(chan struct {
			kind string
			id   int
		})
		for worker := 0; worker < tmdbDetailWorker; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range work {
					title, err := a.fetchTMDbTitle(ctx, job.kind, job.id, "")
					if err != nil {
						continue
					}
					_ = a.store.SaveTMDbTitle(ctx, title)
					mu.Lock()
					known[tmdbCacheKey(job.kind, job.id)] = title
					mu.Unlock()
				}
			}()
		}
		for _, job := range missing {
			select {
			case work <- job:
			case <-ctx.Done():
			}
		}
		close(work)
		wg.Wait()
	}

	// Fetch localized overview/genres when the user picked a non-English language.
	translations := map[string]media.TMDbTitleTranslation{}
	if lang != "en-US" {
		for kind, ids := range wanted {
			cached, err := a.store.TMDbTitleTranslations(ctx, kind, lang, ids)
			if err != nil {
				continue
			}
			for id, tr := range cached {
				translations[tmdbCacheKey(kind, id)] = tr
			}
		}
		missingTr := []struct {
			kind string
			id   int
		}{}
		seenTr := map[string]bool{}
		for kind, ids := range wanted {
			for _, id := range ids {
				key := tmdbCacheKey(kind, id)
				if seenTr[key] {
					continue
				}
				if _, ok := translations[key]; ok {
					continue
				}
				seenTr[key] = true
				missingTr = append(missingTr, struct {
					kind string
					id   int
				}{kind, id})
			}
		}
		if len(missingTr) > 0 {
			var mu sync.Mutex
			var wg sync.WaitGroup
			work := make(chan struct {
				kind string
				id   int
			})
			for worker := 0; worker < tmdbDetailWorker; worker++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for job := range work {
						loc, err := a.fetchTMDbTitle(ctx, job.kind, job.id, lang)
						if err != nil {
							continue
						}
						tr := media.TMDbTitleTranslation{
							Title:    loc.Title,
							Overview: strings.TrimSpace(loc.Overview),
							Genres:   loc.Genres,
						}
						_ = a.store.SaveTMDbTitleTranslation(ctx, job.kind, job.id, lang, tr)
						mu.Lock()
						translations[tmdbCacheKey(job.kind, job.id)] = tr
						mu.Unlock()
					}
				}()
			}
			for _, job := range missingTr {
				select {
				case work <- job:
				case <-ctx.Done():
				}
			}
			close(work)
			wg.Wait()
		}
	}

	for i := range entries {
		entry := &entries[i]
		id := artworkTMDbID(*entry)
		if entry.InLibrary || id <= 0 {
			continue
		}
		key := tmdbCacheKey(tmdbKindFor(entry.Kind), id)
		title, ok := known[key]
		if !ok {
			continue
		}
		if title.PosterPath != "" {
			entry.PosterURL = tmdbPosterBase + title.PosterPath
		}
		entry.Overview = title.Overview
		entry.Rating = title.Rating
		entry.Runtime = title.Runtime
		entry.Genres = title.Genres
		if tr, hasTr := translations[key]; hasTr {
			if tr.Overview != "" {
				entry.Overview = tr.Overview
			}
			if tr.Genres != "" {
				entry.Genres = tr.Genres
			}
		}
	}
}

func (a *App) fetchTMDbTitle(ctx context.Context, kind string, id int, lang string) (media.TMDbTitle, error) {
	path := "/3/movie/" + strconv.Itoa(id)
	if kind == "show" {
		path = "/3/tv/" + strconv.Itoa(id)
	}
	var params url.Values
	if strings.TrimSpace(lang) != "" {
		params = url.Values{"language": {lang}}
	}
	var res struct {
		Title        string  `json:"title"`
		Name         string  `json:"name"`
		Overview     string  `json:"overview"`
		PosterPath   string  `json:"poster_path"`
		BackdropPath string  `json:"backdrop_path"`
		VoteAverage  float64 `json:"vote_average"`
		Runtime      int     `json:"runtime"`
		EpisodeTimes []int   `json:"episode_run_time"`
		Genres       []struct {
			Name string `json:"name"`
		} `json:"genres"`
	}
	if err := a.tmdbGet(ctx, path, params, &res); err != nil {
		return media.TMDbTitle{}, err
	}
	runtime := res.Runtime
	if runtime == 0 && len(res.EpisodeTimes) > 0 {
		runtime = res.EpisodeTimes[0]
	}
	names := make([]string, 0, len(res.Genres))
	for _, genre := range res.Genres {
		names = append(names, genre.Name)
	}
	return media.TMDbTitle{
		Kind:         kind,
		TMDbID:       id,
		Title:        firstNonEmpty(res.Title, res.Name),
		Overview:     res.Overview,
		PosterPath:   res.PosterPath,
		BackdropPath: res.BackdropPath,
		Rating:       res.VoteAverage,
		Runtime:      runtime,
		Genres:       strings.Join(names, ", "),
	}, nil
}

// An episode borrows its show's artwork and synopsis: the poster of a single
// episode is not what a row wants to show, and often does not exist.
func artworkTMDbID(entry traktLiveEntry) int {
	if entry.Kind == "episode" {
		return entry.ShowTMDbID
	}
	return entry.TMDbID
}

// fillIMDbRatings adds the score people recognise. OMDb is one request per
// title, so it is cached permanently by id — a film's IMDb score moves in the
// third decimal, not in a day.
func (a *App) fillIMDbRatings(ctx context.Context, entries []traktLiveEntry) {
	if strings.TrimSpace(a.config().OMDbAPIKey) == "" {
		return
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.InLibrary || strings.TrimSpace(entry.IMDbID) == "" {
			continue
		}
		ids = append(ids, entry.IMDbID)
	}
	if len(ids) == 0 {
		return
	}
	known, err := a.store.IMDbRatings(ctx, ids)
	if err != nil {
		return
	}

	missing := []string{}
	seen := map[string]bool{}
	for _, id := range ids {
		key := strings.ToLower(id)
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, ok := known[key]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		work := make(chan string)
		for worker := 0; worker < tmdbDetailWorker; worker++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for id := range work {
					ratings := externalRatings{}
					a.fillRatingsFromOMDb(ctx, id, &ratings)
					if ratings.IMDbRating == 0 && ratings.RottenTomatoesRating == 0 && ratings.MetacriticRating == 0 {
						continue
					}
					stored := media.IMDbRating{
						IMDbID:         id,
						Rating:         ratings.IMDbRating,
						RottenTomatoes: ratings.RottenTomatoesRating,
						Metacritic:     ratings.MetacriticRating,
					}
					_ = a.store.SaveIMDbRating(ctx, stored)
					mu.Lock()
					known[strings.ToLower(id)] = stored
					mu.Unlock()
				}
			}()
		}
		for _, id := range missing {
			select {
			case work <- id:
			case <-ctx.Done():
			}
		}
		close(work)
		wg.Wait()
	}

	for i := range entries {
		entry := &entries[i]
		rating, ok := known[strings.ToLower(entry.IMDbID)]
		if !ok {
			continue
		}
		entry.IMDbRating = rating.Rating
		entry.RottenTomatoes = rating.RottenTomatoes
	}
}

func tmdbKindFor(kind string) string {
	if kind == "movie" {
		return "movie"
	}
	return "show"
}

func tmdbCacheKey(kind string, id int) string {
	return kind + ":" + strconv.Itoa(id)
}
