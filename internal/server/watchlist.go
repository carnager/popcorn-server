package server

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/media"
)

func (a *App) watchlistGet(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	load := func() (any, error) {
		entries, err := a.store.ListWatchlist(r.Context(), user.ID, limit)
		if err != nil {
			return nil, err
		}
		entries = filterWatchlistForUser(user, entries)
		if a.caramel && r.URL.Query().Get("catalogue") == "1" {
			return a.catalogueWatchlist(r.Context(), user, entries)
		}
		return entries, nil
	}
	// Discovery saves and Trakt imports can change the list outside these handlers.
	if a.caramel {
		list, err := load()
		if err != nil {
			http.Error(w, "watchlist unavailable", 500)
			return
		}
		writeJSON(w, http.StatusOK, list)
		return
	}
	a.writeCachedJSON(w, r, cacheKey(r, "watchlist", user.ID), 15*time.Second, load)
}

func (a *App) watchlistItemSave(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	item, ok := a.lookupItem(w, r)
	if !ok {
		return
	}
	if err := a.store.SaveItemWatchlist(r.Context(), user.ID, item); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.invalidateResponseCache()
	go a.traktSyncWatchlistItems(user.ID, []media.Item{item}, false)
	writeJSON(w, http.StatusOK, map[string]any{"itemId": item.ID, "watchlisted": true})
}

func (a *App) watchlistItemDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	item, ok := a.lookupItem(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteItemWatchlist(r.Context(), user.ID, item.ID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.invalidateResponseCache()
	go a.traktSyncWatchlistItems(user.ID, []media.Item{item}, true)
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) watchlistShowSave(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	show, ok := a.lookupShowFromQuery(w, r)
	if !ok {
		return
	}
	if err := a.store.SaveShowWatchlist(r.Context(), user.ID, show.LibraryID, show.Title); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.invalidateResponseCache()
	go a.traktSyncWatchlistShows(user.ID, []media.ShowSummary{show}, false)
	writeJSON(w, http.StatusOK, map[string]any{"libraryId": show.LibraryID, "showTitle": show.Title, "watchlisted": true})
}

func (a *App) watchlistShowDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	show, ok := a.lookupShowFromQuery(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteShowWatchlist(r.Context(), user.ID, show.LibraryID, show.Title); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.invalidateResponseCache()
	go a.traktSyncWatchlistShows(user.ID, []media.ShowSummary{show}, true)
	writeJSON(w, http.StatusOK, map[string]any{"libraryId": show.LibraryID, "showTitle": show.Title, "watchlisted": false})
}

func (a *App) lookupShowFromQuery(w http.ResponseWriter, r *http.Request) (media.ShowSummary, bool) {
	libraryID := r.URL.Query().Get("libraryId")
	showTitle := r.URL.Query().Get("showTitle")
	if libraryID == "" || showTitle == "" {
		http.Error(w, "libraryId and showTitle are required", http.StatusBadRequest)
		return media.ShowSummary{}, false
	}
	shows, err := a.store.ListShows(r.Context(), libraryID, showTitle, "", "", 0, 20, 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return media.ShowSummary{}, false
	}
	for _, show := range shows {
		if show.LibraryID == libraryID && show.Title == showTitle {
			return show, true
		}
	}
	http.NotFound(w, r)
	return media.ShowSummary{}, false
}

type savedTitle struct {
	Target string `json:"target"`
	Name   string `json:"name"`
	Year   string `json:"year"`
	Poster string `json:"poster"`
}

type combinedWatchlist struct {
	media.Watchlist
	Missing  []savedTitle        `json:"missing"`
	Episodes []watchHistoryEntry `json:"episodes"`
}

// Only the full watchlist page needs catalogue summaries and episode saves.
// Keep the library response used by playback and poster badges lightweight.
func (a *App) catalogueWatchlist(ctx context.Context, user auth.User, library media.Watchlist) (combinedWatchlist, error) {
	out := combinedWatchlist{Watchlist: library}
	local := make(map[string]bool)
	for _, i := range library.Items {
		local["movie/"+i.TMDbID] = true
	}
	for _, s := range library.Shows {
		local["tv/"+s.TMDbID] = true
	}
	rows, err := a.store.DB().QueryContext(ctx, `
        SELECT w.title,coalesce(s.name,''),coalesce(s.year,''),coalesce(s.poster,'')
        FROM wishlist w LEFT JOIN summaries s ON s.user=w.user AND s.title=w.title
        WHERE w.user=? ORDER BY w.rowid DESC`, user.ID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v savedTitle
		if err := rows.Scan(&v.Target, &v.Name, &v.Year, &v.Poster); err != nil {
			return out, err
		}
		if !local[v.Target] {
			out.Missing = append(out.Missing, v)
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows, err = a.store.DB().QueryContext(ctx, "SELECT target,name FROM episode_saves WHERE user=? ORDER BY rowid DESC", user.ID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var episode watchHistoryEntry
		if err := rows.Scan(&episode.Target, &episode.Title); err != nil {
			return out, err
		}
		out.Episodes = append(out.Episodes, episode)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, a.matchHistoryItems(ctx, user, out.Episodes)
}
