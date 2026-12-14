package server

import (
	"encoding/json"
	"net/http"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/media"
)

// currentUser returns the authenticated user for r when auth is configured.
// When a handler is invoked directly in unit tests without an auth store, it
// returns (zero, false) so unrestricted test fixtures keep working.
func (a *App) currentUser(r *http.Request) (auth.User, bool) {
	if user, ok := r.Context().Value(authUserContextKey{}).(auth.User); ok && user.ID > 0 {
		return user, true
	}
	if a.auth == nil {
		return auth.User{}, false
	}
	token := bearerToken(r)
	if token == "" {
		if cookie, err := r.Cookie("popcorn_token"); err == nil {
			token = cookie.Value
		}
	}
	if token == "" {
		return auth.User{}, false
	}
	user, err := a.auth.UserByToken(r.Context(), token)
	if err != nil {
		return auth.User{}, false
	}
	return user, true
}

func (a *App) librariesForUser(user auth.User) []config.Library {
	all := a.config().Libraries
	if len(all) == 0 {
		return []config.Library{}
	}
	if user.IsAdmin || !user.RestrictLibraries {
		return all
	}
	out := make([]config.Library, 0, len(all))
	for _, lib := range all {
		if user.CanAccessLibrary(lib.ID) {
			out = append(out, lib)
		}
	}
	return out
}

func (a *App) checkLibraryAccess(w http.ResponseWriter, r *http.Request, libraryID string) (auth.User, bool) {
	user, hasUser := a.currentUser(r)
	if !hasUser {
		return auth.User{}, true
	}
	if libraryID != "" && !user.CanAccessLibrary(libraryID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return auth.User{}, false
	}
	return user, true
}

func libraryScope(user auth.User) []string {
	if user.IsAdmin || !user.RestrictLibraries {
		return nil
	}
	if user.AllowedLibraries == nil {
		return []string{}
	}
	return user.AllowedLibraries
}

func libraryScopeKey(user auth.User) string {
	data, _ := json.Marshal(libraryScope(user))
	return string(data)
}

func filterItemsForUser(user auth.User, items []media.Item) []media.Item {
	if len(items) == 0 {
		return []media.Item{}
	}
	if user.IsAdmin || !user.RestrictLibraries {
		return items
	}
	out := make([]media.Item, 0, len(items))
	for _, it := range items {
		if user.CanAccessLibrary(it.LibraryID) {
			out = append(out, it)
		}
	}
	return out
}

func filterShowsForUser(user auth.User, shows []media.ShowSummary) []media.ShowSummary {
	if len(shows) == 0 {
		return []media.ShowSummary{}
	}
	if user.IsAdmin || !user.RestrictLibraries {
		return shows
	}
	out := make([]media.ShowSummary, 0, len(shows))
	for _, s := range shows {
		if user.CanAccessLibrary(s.LibraryID) {
			out = append(out, s)
		}
	}
	return out
}

func filterWatchlistForUser(user auth.User, wl media.Watchlist) media.Watchlist {
	if user.IsAdmin || !user.RestrictLibraries {
		return wl
	}
	wl.Items = filterItemsForUser(user, wl.Items)
	wl.Shows = filterShowsForUser(user, wl.Shows)
	return wl
}

func filterShowProgressForUser(user auth.User, entries []media.ShowProgress) []media.ShowProgress {
	if user.IsAdmin || !user.RestrictLibraries {
		return entries
	}
	out := make([]media.ShowProgress, 0, len(entries))
	for _, e := range entries {
		if user.CanAccessLibrary(e.LibraryID) {
			out = append(out, e)
		}
	}
	return out
}

func filterNewEpisodesForUser(user auth.User, entries []media.ShowNewEpisodes) []media.ShowNewEpisodes {
	if user.IsAdmin || !user.RestrictLibraries {
		return entries
	}
	out := make([]media.ShowNewEpisodes, 0, len(entries))
	for _, e := range entries {
		if user.CanAccessLibrary(e.LibraryID) {
			out = append(out, e)
		}
	}
	return out
}

func filterRecommendationsForUser(user auth.User, recs []media.Recommendation) []media.Recommendation {
	if user.IsAdmin || !user.RestrictLibraries {
		return recs
	}
	out := make([]media.Recommendation, 0, len(recs))
	for _, rec := range recs {
		libID := ""
		if rec.Item != nil {
			libID = rec.Item.LibraryID
		} else if rec.Show != nil {
			libID = rec.Show.LibraryID
		}
		if libID == "" || user.CanAccessLibrary(libID) {
			out = append(out, rec)
		}
	}
	return out
}

func filterHistoryForUser(user auth.User, resp watchHistoryResponse) watchHistoryResponse {
	if user.IsAdmin || !user.RestrictLibraries {
		return resp
	}
	filtered := make([]watchHistoryEntry, 0, len(resp.Items))
	for _, e := range resp.Items {
		if e.Item != nil && !user.CanAccessLibrary(e.Item.LibraryID) {
			continue
		}
		filtered = append(filtered, e)
	}
	resp.Items = filtered
	return resp
}
