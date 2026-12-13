package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/organizer"
)

func (a *App) studioCatalog(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	fresh := r.URL.Query().Get("fresh") == "1"
	cat, err := a.organizer.StudioCatalogFresh(r.Context(), fresh)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, cat)
}

func (a *App) studioTitleDetail(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	detail, err := a.organizer.StudioTitleDetail(r.Context(), id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *App) studioSaveNFO(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	var in organizer.StudioNFO
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	detail, err := a.organizer.StudioSaveNFO(r.Context(), id, in)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *App) studioRescrape(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var body struct {
		ID       string   `json:"id"`
		IDs      []string `json:"ids"`
		TMDbID   int      `json:"tmdbId"`
		Sections []string `json:"sections"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if len(body.IDs) > 0 {
		if err := a.organizer.StartBatchRescrape(body.IDs, body.Sections); err != nil {
			inboxError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"queued": true, "total": len(body.IDs)})
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	detail, err := a.organizer.StudioRescrape(r.Context(), id, body.TMDbID, body.Sections)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *App) studioRescrapePreview(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var body struct {
		ID       string   `json:"id"`
		TMDbID   int      `json:"tmdbId"`
		Sections []string `json:"sections"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	res, err := a.organizer.StudioRescrapePreview(r.Context(), id, body.TMDbID, body.Sections)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) studioArtworkOptions(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	season, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("season")))
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	res, err := a.organizer.StudioArtworkOptions(r.Context(), id, kind, season)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) studioApplyArtwork(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var body struct {
		ID     string `json:"id"`
		Kind   string `json:"kind"`
		Season int    `json:"season"`
		URL    string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" {
		id = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if id == "" || strings.TrimSpace(body.URL) == "" {
		http.Error(w, "missing id or url", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	st, err := a.organizer.StudioApplyArtwork(r.Context(), id, body.Kind, body.Season, body.URL)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *App) studioFetchTitleActors(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(body.ID)
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Minute)
	defer cancel()
	added, checked, err := a.organizer.FetchTitleActorPortraits(ctx, id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": added, "checked": checked})
}

func (a *App) studioSaveActorPortrait(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 11<<20)
	var name, titleID, imageURL string
	var data []byte
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(11 << 20); err != nil {
			http.Error(w, "invalid upload (max 10 MB)", http.StatusBadRequest)
			return
		}
		name = strings.TrimSpace(r.FormValue("name"))
		titleID = strings.TrimSpace(r.FormValue("titleId"))
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "missing file", http.StatusBadRequest)
			return
		}
		defer file.Close()
		var rerr error
		data, rerr = io.ReadAll(io.LimitReader(file, 10<<20+1))
		if rerr != nil {
			http.Error(w, "could not read upload", http.StatusBadRequest)
			return
		}
		if len(data) > 10<<20 {
			http.Error(w, "image exceeds 10 MB limit", http.StatusRequestEntityTooLarge)
			return
		}
	} else {
		var body struct {
			Name    string `json:"name"`
			TitleID string `json:"titleId"`
			URL     string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		name = strings.TrimSpace(body.Name)
		titleID = strings.TrimSpace(body.TitleID)
		imageURL = strings.TrimSpace(body.URL)
	}
	if name == "" {
		http.Error(w, "actor name is required", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	dest, err := a.organizer.SaveActorPortrait(r.Context(), name, titleID, data, imageURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"imageUrl": a.actorImageURL(name, dest, nil),
	})
}

func (a *App) studioSeasonPoster(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	season, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("season")))
	if id == "" || err != nil {
		http.NotFound(w, r)
		return
	}
	p, err := a.organizer.StudioSeasonPosterPath(r.Context(), id, season)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, p)
}

func (a *App) studioHygieneScan(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
	defer cancel()
	rep, err := a.organizer.StudioHygieneScan(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (a *App) studioHygieneApply(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var req organizer.StudioHygieneApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
	defer cancel()
	res, err := a.organizer.StudioHygieneApply(ctx, req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) studioRenamePreview(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var req organizer.StudioRenameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	res, err := a.organizer.StudioRenamePreview(r.Context(), req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) studioRenameApply(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var req organizer.StudioRenameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Minute)
	defer cancel()
	res, err := a.organizer.StudioRenameApply(ctx, req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if res.Renamed > 0 {
		a.invalidateResponseCache()
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) studioDeleteTitle(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var req struct {
		ID        string `json:"id"`
		Permanent bool   `json:"permanent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		http.Error(w, "missing id", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	res, err := a.organizer.StudioDeleteTitle(ctx, id, req.Permanent)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "title not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if res.DBPrefix != "" {
		if err := a.store.RemovePathPrefix(ctx, res.LibraryID, res.DBPrefix); err != nil {
			a.log.Warn("studio delete: prune db prefix failed", "library", res.LibraryID, "prefix", res.DBPrefix, "error", err)
		}
	} else if len(res.DBPaths) > 0 {
		if err := a.store.RemovePaths(ctx, res.LibraryID, res.DBPaths); err != nil {
			a.log.Warn("studio delete: prune db paths failed", "library", res.LibraryID, "error", err)
		}
	}
	if res.Kind == "tv" {
		if _, err := a.store.PruneOrphanShowRows(ctx, res.LibraryID); err != nil {
			a.log.Warn("studio delete: prune orphan show rows failed", "library", res.LibraryID, "error", err)
		}
	}
	a.invalidateResponseCache()
	a.log.Info("studio deleted title",
		"id", res.ID,
		"title", res.Title,
		"library", res.LibraryID,
		"mode", res.TrashMode,
		"files", res.RemovedFiles,
		"bytes", res.Reclaimed,
		"trashedTo", res.TrashedTo,
	)
	writeJSON(w, http.StatusOK, res)
}
