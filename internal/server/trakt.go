package server

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"popcorn/internal/media"
)

func (a *App) traktStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	account, err := a.store.TraktAccount(r.Context(), user.ID)
	connected := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": a.traktConfigured(),
		"connected":  connected,
		"expiresAt":  account.ExpiresAt,
	})
}

func (a *App) traktDeviceCode(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireUser(w, r); !ok {
		return
	}
	if !a.traktConfigured() {
		http.Error(w, "trakt is not configured", http.StatusServiceUnavailable)
		return
	}
	resp, err := a.traktRequest(r.Context(), "", http.MethodPost, "/oauth/device/code", map[string]any{
		"client_id": a.config().TraktClientID,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		http.Error(w, string(body), resp.StatusCode)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func (a *App) traktDeviceToken(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if !a.traktConfigured() {
		http.Error(w, "trakt is not configured", http.StatusServiceUnavailable)
		return
	}
	var in struct {
		DeviceCode string `json:"deviceCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	token, status, err := a.traktExchangeDeviceCode(r.Context(), strings.TrimSpace(in.DeviceCode))
	if err != nil {
		if status == http.StatusAccepted {
			writeJSON(w, http.StatusAccepted, map[string]any{"connected": false, "pending": true, "message": err.Error()})
			return
		}
		http.Error(w, err.Error(), status)
		return
	}
	if err := a.store.SaveTraktAccount(r.Context(), media.TraktAccount{
		UserID:       user.ID,
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(token.ExpiresIn) * time.Second).UTC().Format(time.RFC3339),
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	go a.traktSyncAllRecommendationExclusions(user.ID)
	writeJSON(w, http.StatusOK, map[string]any{"connected": true})
}

func (a *App) traktDisconnect(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteTraktAccount(r.Context(), user.ID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) traktImportRecommendationExclusions(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	account, err := a.traktAccountForRequest(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "trakt account is not linked", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	localItems, err := a.store.AllItems(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	index := newTraktImportIndex(localItems)
	type localShow struct {
		libraryID string
		title     string
	}
	localShows := map[string]localShow{}
	for _, item := range localItems {
		if item.Kind != "episode" || strings.TrimSpace(item.ShowTitle) == "" {
			continue
		}
		key := normalizeMatch(item.ShowTitle)
		if _, exists := localShows[key]; !exists {
			localShows[key] = localShow{libraryID: item.LibraryID, title: item.ShowTitle}
		}
	}

	type hiddenRow struct {
		Type  string `json:"type"`
		Movie struct {
			Title string          `json:"title"`
			Year  int             `json:"year"`
			IDs   traktIDsPayload `json:"ids"`
		} `json:"movie"`
		Show struct {
			Title string          `json:"title"`
			Year  int             `json:"year"`
			IDs   traktIDsPayload `json:"ids"`
		} `json:"show"`
	}
	rows := []hiddenRow{}
	const pageSize = 100
	for page := 1; page <= 100; page++ {
		resp, err := a.traktRequest(r.Context(), account.AccessToken, http.MethodGet, fmt.Sprintf("/users/hidden/recommendations?limit=%d&page=%d", pageSize, page), nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		var pageRows []hiddenRow
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&pageRows)
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			http.Error(w, "trakt hidden recommendations request failed", http.StatusBadGateway)
			return
		}
		if decodeErr != nil {
			http.Error(w, decodeErr.Error(), http.StatusBadGateway)
			return
		}
		rows = append(rows, pageRows...)
		if len(pageRows) < pageSize {
			break
		}
	}

	moviesImported := 0
	showsImported := 0
	unmatched := 0
	for _, row := range rows {
		switch row.Type {
		case "movie":
			item, _ := index.matchMovie(row.Movie.Title, row.Movie.Year, row.Movie.IDs)
			if item == nil {
				unmatched++
				continue
			}
			if err := a.store.SaveItemRecommendationExclusion(r.Context(), user.ID, *item); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			moviesImported++
		case "show":
			show, found := localShows[normalizeMatch(row.Show.Title)]
			if !found {
				unmatched++
				continue
			}
			if err := a.store.SaveShowRecommendationExclusion(r.Context(), user.ID, show.libraryID, show.title); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			showsImported++
		}
	}
	a.invalidateResponseCache()
	writeJSON(w, http.StatusOK, map[string]any{
		"moviesImported": moviesImported,
		"showsImported":  showsImported,
		"unmatched":      unmatched,
		"traktItems":     len(rows),
	})
}

func (a *App) traktImportWatched(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	a.traktImportWatchedFor(w, r, user.ID)
}

// adminUserTraktStatus and adminTraktImportWatched let an admin see and run
// another user's Trakt import from the Users page. Trakt links are per-user,
// so without these an admin could only ever act on their own account.
func (a *App) adminUserTraktStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.adminTargetUser(w, r)
	if !ok {
		return
	}
	account, err := a.store.TraktAccount(r.Context(), userID)
	connected := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": a.traktConfigured(),
		"connected":  connected,
		"expiresAt":  account.ExpiresAt,
	})
}

func (a *App) adminTraktImportWatched(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.adminTargetUser(w, r)
	if !ok {
		return
	}
	a.log.Info("admin trakt watched import", "user", userID)
	a.traktImportWatchedFor(w, r, userID)
}

func (a *App) adminTargetUser(w http.ResponseWriter, r *http.Request) (int64, bool) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid user id", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

func (a *App) traktImportWatchedFor(w http.ResponseWriter, r *http.Request, userID int64) {
	account, err := a.traktAccountForRequest(r.Context(), userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "trakt account is not linked", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	items, err := a.store.AllItems(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	index := newTraktImportIndex(items)
	movieSource, err := a.traktWatchedMovies(r.Context(), account.AccessToken)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	showSource, err := a.traktWatchedShows(r.Context(), account.AccessToken)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	traktStats, err := a.traktUserStats(r.Context(), account.AccessToken)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	summary := traktImportSummary{
		MoviesSeen:   len(movieSource.Items),
		ShowsSeen:    len(showSource.Items),
		EpisodesSeen: countTraktEpisodes(showSource.Items),
		Debug: traktImportDebug{
			LocalMovies:       index.localMovies,
			LocalEpisodes:     index.localEpisodes,
			MovieIDs:          index.movieIDs,
			SyncWatchedMovies: movieSource.SyncWatched,
			UserWatchedMovies: movieSource.UserWatched,
			HistoryMovies:     movieSource.History,
			AllHistoryMovies:  movieSource.AllHistoryMovies,
			SyncWatchedShows:  showSource.SyncWatched,
			UserWatchedShows:  showSource.UserWatched,
			AllHistory:        movieSource.AllHistory,
			TraktStats:        &traktStats,
			TraktSources: map[string]traktPageDebug{
				"allHistory":        movieSource.AllHistoryDebug,
				"allHistoryMovies":  {Items: movieSource.AllHistoryMovies},
				"syncWatchedMovies": movieSource.SyncWatchedDebug,
				"userWatchedMovies": movieSource.UserWatchedDebug,
				"historyMovies":     movieSource.HistoryDebug,
				"syncWatchedShows":  showSource.SyncWatchedDebug,
				"userWatchedShows":  showSource.UserWatchedDebug,
			},
		},
	}
	seen := map[int64]struct{}{}
	for _, movie := range movieSource.Items {
		item, method := index.matchMovie(movie.Movie.Title, movie.Movie.Year, movie.Movie.IDs)
		if item == nil {
			summary.MoviesUnmatched++
			summary.Debug.UnmatchedMovies = appendSample(summary.Debug.UnmatchedMovies, traktMovieSample(movie))
			continue
		}
		if _, ok := seen[item.ID]; ok {
			continue
		}
		if err := markItemWatched(r.Context(), a.store, userID, *item); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		seen[item.ID] = struct{}{}
		summary.MoviesMatched++
		summary.ItemsMarked++
		summary.Debug.MatchedMovies = append(summary.Debug.MatchedMovies, fmt.Sprintf("%s (%d) -> %s [%s]", movie.Movie.Title, movie.Movie.Year, item.Title, method))
	}
	for _, show := range showSource.Items {
		for _, season := range show.Seasons {
			for _, episode := range season.Episodes {
				item, method := index.matchEpisode(show.Show.Title, show.Show.Year, show.Show.IDs, episode.IDs, season.Number, episode.Number)
				if item == nil {
					summary.EpisodesUnmatched++
					summary.Debug.UnmatchedEpisodes = appendSample(summary.Debug.UnmatchedEpisodes, fmt.Sprintf("%s S%02dE%02d", show.Show.Title, season.Number, episode.Number))
					continue
				}
				if _, ok := seen[item.ID]; ok {
					continue
				}
				if err := markItemWatched(r.Context(), a.store, userID, *item); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				seen[item.ID] = struct{}{}
				summary.EpisodesMatched++
				summary.ItemsMarked++
				summary.Debug.MatchedEpisodes = appendSample(summary.Debug.MatchedEpisodes, fmt.Sprintf("%s S%02dE%02d -> %s [%s]", show.Show.Title, season.Number, episode.Number, item.Title, method))
			}
		}
	}
	if summary.ItemsMarked > 0 {
		a.invalidateResponseCache()
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *App) traktImportExport(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	exportPath, err := expandLocalPath(in.Path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	export, err := readTraktExport(exportPath)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	summary, err := a.importTraktExportSource(r.Context(), user.ID, export)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if summary.ItemsMarked > 0 {
		a.invalidateResponseCache()
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *App) traktImportExportUpload(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256*1024*1024)
	if err := r.ParseMultipartForm(32 * 1024 * 1024); err != nil {
		http.Error(w, "invalid upload: "+err.Error(), http.StatusBadRequest)
		return
	}
	tempDir, err := os.MkdirTemp("", "popcorn-trakt-export-*")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(tempDir)

	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["export"]
	}
	if len(files) == 0 {
		http.Error(w, "upload a Trakt export zip or JSON files", http.StatusBadRequest)
		return
	}
	if len(files) == 1 && strings.EqualFold(filepath.Ext(files[0].Filename), ".zip") {
		zipPath := filepath.Join(tempDir, "export.zip")
		if err := saveUploadedFile(files[0], zipPath); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := extractZip(zipPath, tempDir); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	} else {
		for _, file := range files {
			rel, err := safeUploadPath(file.Filename)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err := saveUploadedFile(file, filepath.Join(tempDir, rel)); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
	}

	export, err := readTraktExport(tempDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	summary, err := a.importTraktExportSource(r.Context(), user.ID, export)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if summary.ItemsMarked > 0 {
		a.invalidateResponseCache()
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *App) importTraktExportSource(ctx context.Context, userID int64, export traktExportSource) (traktImportSummary, error) {
	items, err := a.store.AllItems(ctx)
	if err != nil {
		return traktImportSummary{}, err
	}
	index := newTraktImportIndex(items)
	summary := traktImportSummary{
		MoviesSeen:   len(export.Movies),
		ShowsSeen:    export.ShowsSeen,
		EpisodesSeen: len(export.Episodes),
		Debug: traktImportDebug{
			LocalMovies:   index.localMovies,
			LocalEpisodes: index.localEpisodes,
			MovieIDs:      index.movieIDs,
			EpisodeIDs:    index.episodeIDs,
			AllHistory:    export.AllHistory,
			TraktSources: map[string]traktPageDebug{
				"exportHistory": {Items: export.AllHistory},
				"exportMovies":  {Items: export.MovieRows},
				"exportEpisodes": {
					Items: export.EpisodeRows,
				},
			},
		},
	}
	seen := map[int64]struct{}{}
	markedItems := []media.Item{}
	for _, movie := range export.Movies {
		item, method := index.matchMovie(movie.Movie.Title, movie.Movie.Year, movie.Movie.IDs)
		if item == nil {
			summary.MoviesUnmatched++
			summary.Debug.UnmatchedMovies = appendSample(summary.Debug.UnmatchedMovies, traktMovieSample(movie))
			continue
		}
		if _, ok := seen[item.ID]; ok {
			continue
		}
		if err := markItemWatched(ctx, a.store, userID, *item); err != nil {
			return traktImportSummary{}, err
		}
		seen[item.ID] = struct{}{}
		markedItems = append(markedItems, *item)
		summary.MoviesMatched++
		summary.ItemsMarked++
		summary.Debug.MatchedMovies = append(summary.Debug.MatchedMovies, fmt.Sprintf("%s (%d) -> %s [%s]", movie.Movie.Title, movie.Movie.Year, item.Title, method))
	}
	for _, episode := range export.Episodes {
		item, method := index.matchEpisode(episode.Show.Title, episode.Show.Year, episode.Show.IDs, episode.Episode.IDs, episode.Episode.Season, episode.Episode.Number)
		label := fmt.Sprintf("%s S%02dE%02d", episode.Show.Title, episode.Episode.Season, episode.Episode.Number)
		if item == nil {
			summary.EpisodesUnmatched++
			summary.Debug.UnmatchedEpisodes = appendSample(summary.Debug.UnmatchedEpisodes, label)
			continue
		}
		if _, ok := seen[item.ID]; ok {
			continue
		}
		if err := markItemWatched(ctx, a.store, userID, *item); err != nil {
			return traktImportSummary{}, err
		}
		seen[item.ID] = struct{}{}
		markedItems = append(markedItems, *item)
		summary.EpisodesMatched++
		summary.ItemsMarked++
		summary.Debug.MatchedEpisodes = appendSample(summary.Debug.MatchedEpisodes, fmt.Sprintf("%s -> %s [%s]", label, item.Title, method))
	}
	if len(markedItems) > 0 {
		go a.traktSyncHistoryItems(userID, markedItems, false)
	}
	return summary, nil
}

func saveUploadedFile(file *multipart.FileHeader, dest string) error {
	src, err := file.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, src)
	return err
}

func extractZip(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	const maxExtractedBytes int64 = 512 * 1024 * 1024
	var total int64
	for _, entry := range zr.File {
		rel, err := safeUploadPath(entry.Name)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		remaining := maxExtractedBytes - total
		if remaining <= 0 {
			return fmt.Errorf("uploaded Trakt export is too large after extraction")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		src, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			src.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(src, remaining+1))
		closeErr := out.Close()
		src.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += n
		if total > maxExtractedBytes {
			return fmt.Errorf("uploaded Trakt export is too large after extraction")
		}
	}
	return nil
}

func safeUploadPath(name string) (string, error) {
	name = strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	clean := strings.TrimPrefix(path.Clean("/"+name), "/")
	if clean == "" || clean == "." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", fmt.Errorf("invalid upload path %q", name)
	}
	return filepath.FromSlash(clean), nil
}

func (a *App) traktImportWatchlist(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	account, err := a.traktAccountForRequest(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "trakt account is not linked", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	items, err := a.store.AllItems(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	shows, err := a.store.ListShows(r.Context(), "", "", "", "", 0, 1000, 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	itemIndex := newTraktImportIndex(items)
	showIndex := newTraktShowIndex(shows)
	source, err := a.traktWatchlist(r.Context(), account.AccessToken)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	summary := traktWatchlistImportSummary{
		EntriesSeen:  len(source.Movies) + len(source.Shows) + len(source.Episodes),
		MoviesSeen:   len(source.Movies),
		ShowsSeen:    len(source.Shows),
		EpisodesSeen: len(source.Episodes),
		TraktSources: map[string]traktPageDebug{
			"movies":   source.MoviesDebug,
			"shows":    source.ShowsDebug,
			"episodes": source.EpisodesDebug,
		},
	}
	seenItems := map[int64]struct{}{}
	seenShows := map[string]struct{}{}
	for _, movie := range source.Movies {
		item, method := itemIndex.matchMovie(movie.Movie.Title, movie.Movie.Year, movie.Movie.IDs)
		if item == nil {
			summary.MoviesUnmatched++
			summary.Unmatched = appendSample(summary.Unmatched, fmt.Sprintf("movie: %s (%d)", movie.Movie.Title, movie.Movie.Year))
			continue
		}
		if _, ok := seenItems[item.ID]; ok {
			continue
		}
		if err := a.store.SaveItemWatchlist(r.Context(), user.ID, *item); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		seenItems[item.ID] = struct{}{}
		summary.MoviesMatched++
		summary.ItemsMarked++
		summary.Matched = appendSample(summary.Matched, fmt.Sprintf("%s (%d) -> %s [%s]", movie.Movie.Title, movie.Movie.Year, item.Title, method))
	}
	for _, episode := range source.Episodes {
		item, method := itemIndex.matchEpisode(episode.Show.Title, episode.Show.Year, episode.Show.IDs, episode.Episode.IDs, episode.Episode.Season, episode.Episode.Number)
		if item == nil {
			summary.EpisodesUnmatched++
			summary.Unmatched = appendSample(summary.Unmatched, fmt.Sprintf("episode: %s S%02dE%02d", episode.Show.Title, episode.Episode.Season, episode.Episode.Number))
			continue
		}
		if _, ok := seenItems[item.ID]; ok {
			continue
		}
		if err := a.store.SaveItemWatchlist(r.Context(), user.ID, *item); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		seenItems[item.ID] = struct{}{}
		summary.EpisodesMatched++
		summary.ItemsMarked++
		summary.Matched = appendSample(summary.Matched, fmt.Sprintf("%s S%02dE%02d -> %s [%s]", episode.Show.Title, episode.Episode.Season, episode.Episode.Number, item.Title, method))
	}
	for _, traktShow := range source.Shows {
		show, method := showIndex.matchShow(traktShow.Show.Title, traktShow.Show.Year, traktShow.Show.IDs)
		if show == nil {
			summary.ShowsUnmatched++
			summary.Unmatched = appendSample(summary.Unmatched, fmt.Sprintf("show: %s (%d)", traktShow.Show.Title, traktShow.Show.Year))
			continue
		}
		key := strings.ToLower(show.LibraryID + "\n" + show.Title)
		if _, ok := seenShows[key]; ok {
			continue
		}
		if err := a.store.SaveShowWatchlist(r.Context(), user.ID, show.LibraryID, show.Title); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		seenShows[key] = struct{}{}
		summary.ShowsMatched++
		summary.ShowsMarked++
		summary.Matched = appendSample(summary.Matched, fmt.Sprintf("%s (%d) -> %s [%s]", traktShow.Show.Title, traktShow.Show.Year, show.Title, method))
	}
	if summary.ItemsMarked > 0 || summary.ShowsMarked > 0 {
		a.invalidateResponseCache()
	}
	writeJSON(w, http.StatusOK, summary)
}

func markItemWatched(ctx context.Context, store *media.Store, userID int64, item media.Item) error {
	duration := item.DurationMS
	position := duration
	if duration <= 0 {
		position = 0
	}
	if _, err := store.SaveProgress(ctx, userID, item.ID, position, duration, true); err != nil {
		return err
	}
	// Same rule as finishing it in the player: a watched title is off the
	// watchlist. Trakt drops it from its own watchlist when it is watched, so
	// keeping it here would leave the two lists permanently disagreeing.
	return store.DeleteItemWatchlist(ctx, userID, item.ID)
}

func countTraktEpisodes(shows []traktWatchedShow) int {
	total := 0
	for _, show := range shows {
		for _, season := range show.Seasons {
			total += len(season.Episodes)
		}
	}
	return total
}

func appendSample(samples []string, value string) []string {
	if len(samples) >= 30 {
		return samples
	}
	return append(samples, value)
}

func traktMovieSample(movie traktWatchedMovie) string {
	ids := []string{}
	if movie.Movie.IDs.IMDb != "" {
		ids = append(ids, "imdb="+movie.Movie.IDs.IMDb)
	}
	if movie.Movie.IDs.TMDb > 0 {
		ids = append(ids, fmt.Sprintf("tmdb=%d", movie.Movie.IDs.TMDb))
	}
	return fmt.Sprintf("%s (%d) %s", movie.Movie.Title, movie.Movie.Year, strings.Join(ids, " "))
}

func titleKeys(title, originalTitle string, year int) []string {
	keys := []string{}
	for _, value := range []string{title, originalTitle} {
		normalized := normalizeMatch(value)
		if normalized == "" {
			continue
		}
		if year > 0 {
			keys = append(keys, fmt.Sprintf("%s:%d", normalized, year))
		}
		keys = append(keys, normalized)
	}
	return keys
}

func episodeKey(showTitle string, season, episode int) string {
	show := normalizeMatch(showTitle)
	if show == "" || season < 0 || episode <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:s%d:e%d", show, season, episode)
}

func episodeKeyWithYear(showTitle string, year, season, episode int) string {
	show := normalizeMatch(showTitle)
	if show == "" || year <= 0 || season < 0 || episode <= 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d:s%d:e%d", show, year, season, episode)
}

func normalizeMatch(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	var b strings.Builder
	lastSpace := false
	for _, r := range v {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
