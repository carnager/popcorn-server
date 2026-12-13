package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/media"
)

const setupInProgressKey = "setup.inProgress"

func (a *App) needsInitialSetup(ctx context.Context) bool {
	if a.auth == nil {
		return false
	}
	n, err := a.auth.UserCount(ctx)
	return err == nil && n == 0
}

func (a *App) setupInProgress(ctx context.Context) bool {
	if a.store == nil {
		return false
	}
	var val string
	err := a.store.DB().QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, setupInProgressKey).Scan(&val)
	return err == nil && val == "1"
}

func (a *App) setupStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	needsSetup := a.needsInitialSetup(ctx)
	inProgress := !needsSetup && a.setupInProgress(ctx)
	cfg := a.config()
	writeJSON(w, http.StatusOK, map[string]any{
		"needsSetup":           needsSetup,
		"inProgress":           inProgress,
		"hasLibraries":         len(cfg.Libraries) > 0,
		"librariesLockedByEnv": cfg.EnvOverrides != nil && cfg.EnvOverrides["libraries"],
		"effectiveActorsDir":   cfg.EffectiveActorsDir(),
		"tmdbConfigured":       strings.TrimSpace(cfg.TMDbAPIKey) != "" || strings.TrimSpace(cfg.TMDbReadToken) != "",
	})
}

func (a *App) setupCreateAdmin(w http.ResponseWriter, r *http.Request) {
	if a.auth == nil {
		http.Error(w, "auth unavailable", http.StatusServiceUnavailable)
		return
	}
	var in struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Password    string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	user, err := a.auth.BootstrapAdmin(r.Context(), in.Username, in.DisplayName, in.Password)
	if err != nil {
		if errors.Is(err, auth.ErrSetupComplete) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	token, err := a.auth.CreateSession(r.Context(), user.ID, auth.SessionTTL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if a.store != nil {
		_ = a.saveAppSetting(r.Context(), setupInProgressKey, "1")
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "popcorn_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookie(r),
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(30 * 24 * time.Hour),
	})
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "user": user})
}

func (a *App) setupComplete(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		StartScan bool `json:"startScan"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)

	if a.store != nil {
		_ = a.deleteAppSetting(r.Context(), setupInProgressKey)
	}
	scanStarted := false
	cfg := a.config()
	if in.StartScan && len(cfg.Libraries) > 0 {
		if release, ok := media.TryStartScan(); ok {
			scanStarted = true
			a.invalidateResponseCache()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), cfg.ScanTimeout)
				defer cancel()
				scanner := media.NewScanner(cfg, a.store, a.log)
				scanner.OnItemsAdded = a.ItemsAdded
				if err := scanner.ScanWithLease(ctx, release); err != nil {
					a.log.Error("initial library scan failed", "error", err)
				}
				a.invalidateResponseCache()
			}()
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "scanStarted": scanStarted})
}
