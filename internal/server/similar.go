package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"popcorn/internal/media"
)

type similarCacheEntry struct {
	items     []media.Item
	expiresAt time.Time
}

// itemSimilar returns library movies related to the given item, ranked by
// TMDb's recommendations/similar lists and intersected with what is actually in
// the library. Empty when nothing matches (the client hides the row).
func (a *App) itemSimilar(w http.ResponseWriter, r *http.Request) {
	item, ok := a.lookupItem(w, r)
	if !ok {
		return
	}
	user, _ := a.currentUser(r)
	a.writeCachedJSON(w, r, cacheKey(r, "similar", item.ID, user.ID), 12*time.Hour, func() (any, error) {
		return filterItemsForUser(user, a.cachedSimilarItems(r.Context(), item)), nil
	})
}

func (a *App) cachedSimilarItems(ctx context.Context, item media.Item) []media.Item {
	if items, ok := a.readySimilarItems(item.ID); ok {
		return items
	}
	items := a.similarItems(ctx, item)
	a.storeSimilarItems(item.ID, items)
	return items
}

func (a *App) readySimilarItems(itemID int64) ([]media.Item, bool) {
	now := time.Now()
	a.similarMu.Lock()
	defer a.similarMu.Unlock()
	cached, ok := a.similar[itemID]
	if !ok || !now.Before(cached.expiresAt) {
		if ok {
			delete(a.similar, itemID)
		}
		return nil, false
	}
	return append([]media.Item(nil), cached.items...), true
}

const maxSimilarCacheEntries = 2048

func (a *App) storeSimilarItems(itemID int64, items []media.Item) {
	now := time.Now()
	a.similarMu.Lock()
	defer a.similarMu.Unlock()
	if a.similar == nil {
		a.similar = map[int64]similarCacheEntry{}
	}
	if len(a.similar) >= maxSimilarCacheEntries {
		for id, entry := range a.similar {
			if !now.Before(entry.expiresAt) {
				delete(a.similar, id)
			}
		}
		if len(a.similar) >= maxSimilarCacheEntries {
			var oldestID int64
			var oldestExp time.Time
			for id, entry := range a.similar {
				if oldestID == 0 || entry.expiresAt.Before(oldestExp) {
					oldestID = id
					oldestExp = entry.expiresAt
				}
			}
			if oldestID != 0 {
				delete(a.similar, oldestID)
			}
		}
	}
	a.similar[itemID] = similarCacheEntry{
		items:     append([]media.Item(nil), items...),
		expiresAt: now.Add(12 * time.Hour),
	}
}

func (a *App) queueSimilarItems(item media.Item) {
	if item.ID <= 0 || item.Kind != "movie" || !a.tmdbConfigured() {
		return
	}
	if _, ok := a.readySimilarItems(item.ID); ok {
		return
	}
	a.similarMu.Lock()
	if a.similarWork == nil {
		a.similarWork = map[int64]bool{}
	}
	if a.similarWork[item.ID] {
		a.similarMu.Unlock()
		return
	}
	a.similarWork[item.ID] = true
	a.similarMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
		defer cancel()
		items := a.similarItems(ctx, item)
		if ctx.Err() == nil {
			a.storeSimilarItems(item.ID, items)
			// A compact home response may have been cached while this work ran.
			// Expire it so the next refresh can include the warmed TMDb entries.
			a.invalidateResponseCache()
		}
		a.similarMu.Lock()
		delete(a.similarWork, item.ID)
		a.similarMu.Unlock()
	}()
}

func (a *App) similarItems(ctx context.Context, item media.Item) []media.Item {
	if item.Kind != "movie" || !a.tmdbConfigured() {
		return []media.Item{}
	}
	tmdbID := strings.TrimSpace(item.TMDbID)
	if tmdbID == "" {
		tmdbID = a.tmdbMovieIDFromIMDb(ctx, item.IMDbID)
	}
	if tmdbID == "" {
		return []media.Item{}
	}
	// Prefer TMDb's curated /recommendations list — that is what the TMDb movie
	// page actually shows. Only fall back to the looser, genre-based /similar
	// list when none of the recommendations are in the library, otherwise the
	// row gets padded with unrelated same-genre blockbusters (e.g. Harry Potter
	// showing up under a Ghibli film).
	out := a.libraryItemsForTMDbMovieIDs(ctx, item.ID, a.fetchTMDbMovieList(ctx, "/3/movie/"+tmdbID+"/recommendations"))
	if len(out) == 0 {
		out = a.libraryItemsForTMDbMovieIDs(ctx, item.ID, a.fetchTMDbMovieList(ctx, "/3/movie/"+tmdbID+"/similar"))
	}
	return out
}

// fetchTMDbMovieList returns the de-duplicated TMDb movie ids from a list
// endpoint (recommendations or similar), kept in ranked order. It walks several
// pages (page 2..maxPages concurrently) because owned titles can sit past the
// first page of 20 results.
func (a *App) fetchTMDbMovieList(ctx context.Context, path string) []string {
	const maxPages = 5
	type pageResult struct {
		Page       int `json:"page"`
		TotalPages int `json:"total_pages"`
		Results    []struct {
			ID int `json:"id"`
		} `json:"results"`
	}
	var first pageResult
	if err := a.tmdbGet(ctx, path, url.Values{"page": {"1"}}, &first); err != nil {
		return nil
	}
	pages := make([]pageResult, 1, maxPages)
	pages[0] = first
	lastPage := first.TotalPages
	if lastPage > maxPages {
		lastPage = maxPages
	}
	if len(first.Results) > 0 && lastPage > 1 {
		rest := make([]pageResult, lastPage-1)
		var wg sync.WaitGroup
		for p := 2; p <= lastPage; p++ {
			wg.Add(1)
			go func(pageNum int) {
				defer wg.Done()
				var res pageResult
				if err := a.tmdbGet(ctx, path, url.Values{"page": {strconv.Itoa(pageNum)}}, &res); err == nil {
					rest[pageNum-2] = res
				}
			}(p)
		}
		wg.Wait()
		pages = append(pages, rest...)
	}
	var ids []string
	seen := map[int]bool{}
	for _, res := range pages {
		for _, item := range res.Results {
			if item.ID > 0 && !seen[item.ID] {
				seen[item.ID] = true
				ids = append(ids, strconv.Itoa(item.ID))
			}
		}
	}
	return ids
}

// libraryItemsForTMDbMovieIDs intersects ranked TMDb ids with library movies,
// preserving rank order and excluding the source item. Capped at 24.
func (a *App) libraryItemsForTMDbMovieIDs(ctx context.Context, excludeID int64, ranked []string) []media.Item {
	out := []media.Item{}
	if len(ranked) == 0 {
		return out
	}
	libItems, err := a.store.ItemsByExternalIDs(ctx, "movie", ranked, nil)
	if err != nil {
		return out
	}
	byTMDb := make(map[string]media.Item, len(libItems))
	for _, it := range libItems {
		if id := strings.TrimSpace(it.TMDbID); id != "" {
			byTMDb[id] = it
		}
	}
	seen := map[int64]bool{excludeID: true}
	for _, id := range ranked {
		it, ok := byTMDb[id]
		if !ok || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		out = append(out, it)
		if len(out) >= 24 {
			break
		}
	}
	return out
}

// tmdbMovieIDFromIMDb resolves a TMDb movie id from an IMDb id for the rare
// library item that has no tmdb_id of its own.
func (a *App) tmdbMovieIDFromIMDb(ctx context.Context, imdbID string) string {
	imdbID = strings.TrimSpace(imdbID)
	if imdbID == "" {
		return ""
	}
	var res struct {
		MovieResults []struct {
			ID int `json:"id"`
		} `json:"movie_results"`
	}
	if err := a.tmdbGet(ctx, "/3/find/"+imdbID, url.Values{"external_source": {"imdb_id"}}, &res); err != nil {
		return ""
	}
	if len(res.MovieResults) > 0 && res.MovieResults[0].ID > 0 {
		return strconv.Itoa(res.MovieResults[0].ID)
	}
	return ""
}
