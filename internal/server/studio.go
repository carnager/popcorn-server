package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"popcorn/internal/organizer"
)

func (a *App) studioCatalog(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	cat, err := a.organizer.StudioCatalog(r.Context())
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
		okCount := 0
		var errs []string
		for _, id := range body.IDs {
			if _, err := a.organizer.StudioRescrape(r.Context(), id, 0, body.Sections); err != nil {
				errs = append(errs, id+": "+err.Error())
			} else {
				okCount++
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"updated": okCount, "errors": errs})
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
	rep, err := a.organizer.StudioHygieneScan(r.Context())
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
	res, err := a.organizer.StudioHygieneApply(r.Context(), req)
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
	res, err := a.organizer.StudioRenameApply(r.Context(), req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
