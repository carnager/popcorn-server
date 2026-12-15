package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"popcorn/internal/config"
	"popcorn/internal/inventory"
	"popcorn/internal/media"
	"popcorn/internal/nasagent"
	"popcorn/internal/organizer"
)

// scanPath runs a targeted incremental scan of specific directories, intended
// for a filesystem watcher running locally on the storage host (e.g. TrueNAS).
// It scans only the directories that actually changed, so it stays fast no
// matter how large the library is.
func (a *App) scanPath(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if !user.IsAdmin && r.Context().Value(integrationScopeKey{}) != "scan" {
		http.Error(w, "forbidden", 403)
		return
	}
	var in struct {
		Paths     []string                       `json:"paths"`
		Inventory map[string]inventory.Directory `json:"inventory"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	byLib := map[string][]string{}
	libByID := map[string]config.Library{}
	for _, p := range in.Paths {
		lib, abs, ok := a.libraryForPath(p)
		if !ok {
			continue
		}
		if !user.CanAccessLibrary(lib.ID) {
			http.Error(w, "forbidden", 403)
			return
		}
		byLib[lib.ID] = append(byLib[lib.ID], abs)
		libByID[lib.ID] = lib
	}
	if len(byLib) == 0 {
		// Nothing mapped to a known library; ack so the watcher doesn't retry.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	for id, paths := range byLib {
		a.enqueueScanWithInventory(libByID[id], paths, in.Inventory)
	}
	w.WriteHeader(http.StatusAccepted)
}

// enqueueScopedScan hands paths to the per-library scan worker. Notifications
// are queued in a pending set and never dropped: a single worker per library
// drains the set in batches, so a burst of notifications coalesces into a few
// scans instead of a herd of goroutines racing for the scan lease — where
// starved ones used to give up after a minute and silently lose their paths
// (a freshly imported show then simply never appeared).
func (a *App) enqueueScopedScan(lib config.Library, paths []string) {
	a.enqueueScanWithInventory(lib, paths, nil)
}

func (a *App) enqueueScanWithInventory(lib config.Library, paths []string, hints map[string]inventory.Directory) {
	a.scopedMu.Lock()
	set := a.scopedPending[lib.ID]
	if set == nil {
		set = map[string]bool{}
		a.scopedPending[lib.ID] = set
	}
	if a.scopedInventory == nil {
		a.scopedInventory = map[string]map[string]inventory.Directory{}
	}
	if a.scopedInventory[lib.ID] == nil {
		a.scopedInventory[lib.ID] = map[string]inventory.Directory{}
	}
	batch := a.scopedInventory[lib.ID]
	for _, p := range paths {
		delete(batch, p)
		if hint, ok := hints[p]; ok && len(batch) < 64 && len(hint.Names) <= 1024 {
			batch[p] = hint
		}
		set[p] = true
	}
	start := !a.scopedRunning[lib.ID]
	if start {
		a.scopedRunning[lib.ID] = true
	}
	a.scopedMu.Unlock()
	if start {
		go a.scopedScanWorker(lib)
	}
}

func (a *App) scopedScanWorker(lib config.Library) {
	for {
		a.scopedMu.Lock()
		set := a.scopedPending[lib.ID]
		if len(set) == 0 {
			a.scopedRunning[lib.ID] = false
			a.scopedMu.Unlock()
			return
		}
		delete(a.scopedPending, lib.ID)
		hints := a.scopedInventory[lib.ID]
		delete(a.scopedInventory, lib.ID)
		a.scopedMu.Unlock()
		paths := make([]string, 0, len(set))
		for p := range set {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		if !a.runScopedScan(lib, paths, hints) {
			// Lease stayed busy through the whole wait; put the paths back and
			// keep trying. They stay pending until a scan actually covers them.
			a.enqueueScopedScanLocked(lib, paths)
		}
	}
}

func (a *App) enqueueScopedScanLocked(lib config.Library, paths []string) {
	a.scopedMu.Lock()
	set := a.scopedPending[lib.ID]
	if set == nil {
		set = map[string]bool{}
		a.scopedPending[lib.ID] = set
	}
	for _, p := range paths {
		set[p] = true
	}
	a.scopedMu.Unlock()
}

// libraryForPath maps an absolute path to the library that contains it, picking
// the longest matching library root.
func (a *App) libraryForPath(p string) (config.Library, string, bool) {
	abs, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil || abs == "" {
		return config.Library{}, "", false
	}
	abs = filepath.Clean(abs)
	var best config.Library
	bestLen := -1
	for _, lib := range a.config().Libraries {
		root, err := filepath.Abs(lib.Path)
		if err != nil {
			continue
		}
		root = filepath.Clean(root)
		if abs == root || strings.HasPrefix(abs, root+string(filepath.Separator)) {
			if len(root) > bestLen {
				best = lib
				bestLen = len(root)
			}
		}
	}
	return best, abs, bestLen >= 0
}

// runScopedScan runs one batched scan, waiting out a busy scan lease (a
// manual full scan can hold it for a while). Returns false when the lease
// stayed busy for the whole wait so the caller can requeue the paths.
func (a *App) runScopedScan(lib config.Library, paths []string, hints map[string]inventory.Directory) bool {
	cfg := a.config()
	scanner := media.NewScanner(cfg, a.store, a.log)
	scanner.OnItemsAdded = a.ItemsAdded
	scanner.Inventory = hints
	for attempt := 0; attempt < 30; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.ScanTimeout)
		err := scanner.ScanPaths(ctx, lib, paths)
		cancel()
		if errors.Is(err, media.ErrScanAlreadyRunning) {
			time.Sleep(2 * time.Second)
			continue
		}
		if err != nil {
			a.log.Warn("scoped scan failed", "library", lib.ID, "paths", len(paths), "error", err)
		} else {
			a.log.Info("scoped scan finished", "library", lib.ID, "paths", len(paths))
		}
		a.invalidateLibraryCache()
		return true
	}
	a.log.Warn("scan lease stayed busy, requeueing scoped scan", "library", lib.ID, "paths", len(paths))
	return false
}

// Resolve paths against the server's own library mapping. The peer sends
// relative names only and cannot request a library-wide scan.
func (a *App) agentChanges(change nasagent.Changes) error {
	root := a.agent.Roots[change.Library]
	if root == "" || len(change.Paths) == 0 {
		return errors.New("unknown or empty library batch")
	}
	var library config.Library
	paths := make([]string, 0, len(change.Paths))
	hints := map[string]inventory.Directory{}
	for _, rel := range change.Paths {
		if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || rel == "." {
			return errors.New("invalid agent path")
		}
		path := filepath.Join(root, rel)
		lib, abs, ok := a.libraryForPath(path)
		if !ok || lib.ID != change.Library || filepath.Clean(lib.Path) != root || abs != path {
			return errors.New("agent library mismatch")
		}
		library = lib
		paths = append(paths, path)
		if d, ok := change.Inventory[rel]; ok {
			hints[path] = d
		}
	}
	a.enqueueScanWithInventory(library, paths, hints)
	return nil
}

func (a *App) studioSeasonScan(w http.ResponseWriter, r *http.Request) {
	if !a.requireInbox(w, r) {
		return
	}
	var in struct {
		ID     string `json:"id"`
		Season *int   `json:"season"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || in.Season == nil || *in.Season < 0 || !strings.HasPrefix(in.ID, "s:") {
		http.Error(w, "Choose a show and season", 400)
		return
	}
	initial, err := a.organizer.RescanSeason(r.Context(), in.ID, *in.Season, a.scanSeasonPaths)
	if err != nil {
		switch {
		case errors.Is(err, organizer.ErrUpkeepBusy):
			http.Error(w, "Another maintenance task is running. Try again when it finishes.", 409)
		case errors.Is(err, os.ErrNotExist):
			http.Error(w, "Season no longer indexed", 404)
		default:
			http.Error(w, err.Error(), 500)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, initial)
}

func (a *App) scanSeasonPaths(parent context.Context, lib config.Library, paths []string) (err error) {
	cfg := a.config()
	ctx, cancel := context.WithTimeout(parent, cfg.ScanTimeout)
	defer cancel()
	a.log.Info("season rescan requested", "library", lib.ID, "paths", paths)
	defer func() {
		if err != nil {
			a.log.Warn("season rescan failed", "library", lib.ID, "error", err)
		}
	}()
	scanner := media.NewScanner(cfg, a.store, a.log)
	scanner.OnItemsAdded = a.ItemsAdded
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		for _, p := range paths {
			if _, err = os.Stat(p); err != nil {
				return err
			}
		}
		err = scanner.ScanPaths(ctx, lib, paths)
		if !errors.Is(err, media.ErrScanAlreadyRunning) {
			a.invalidateLibraryCache()
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
