package organizer

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/config"
)

// StudioHygieneItem describes one detected NFO/folder hygiene issue.
type StudioHygieneItem struct {
	Digest  string `json:"digest,omitempty"`
	ID      string `json:"id,omitempty"`
	Kind    string `json:"kind"` // "dead_thumbs", "missing_tmdb", "scene_nfo", "artwork_clutter"
	Title   string `json:"title"`
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	Detail  string `json:"detail"`
	Count   int    `json:"count,omitempty"`
	Bytes   int64  `json:"bytes,omitempty"`
}

// StudioHygieneReport summarizes all detected hygiene issues across libraries.
type StudioHygieneReport struct {
	Fingerprint      string              `json:"fingerprint,omitempty"`
	Pending          int                 `json:"pending"`
	ScannedNFOs      int                 `json:"scannedNfos"`
	DeadThumbNFOs    int                 `json:"deadThumbNfos"`
	DeadThumbCount   int                 `json:"deadThumbCount"`
	MissingTMDbNFOs  int                 `json:"missingTmdbNfos"`
	SceneNFOCount    int                 `json:"sceneNfoCount"`
	ClutterCount     int                 `json:"clutterCount"`
	ClutterBytes     int64               `json:"clutterBytes"`
	LegacyActorDirs  int                 `json:"legacyActorDirs"`
	LegacyActorFiles int                 `json:"legacyActorFiles"`
	LegacyActorBytes int64               `json:"legacyActorBytes"`
	ActorsDir        string              `json:"actorsDir,omitempty"`
	Items            []StudioHygieneItem `json:"items"`
	ScannedAt        string              `json:"scannedAt"`
}

// StudioHygieneApplyRequest chooses which cleanup passes to execute.
type StudioHygieneApplyRequest struct {
	Fingerprint          string   `json:"fingerprint,omitempty"`
	IDs                  []string `json:"ids"`
	FixDeadThumbs        bool     `json:"fixDeadThumbs"`
	FillTMDbIDs          bool     `json:"fillTmdbIds"`
	RemoveSceneNFOs      bool     `json:"removeSceneNfos"`
	RemoveArtworkClutter bool     `json:"removeArtworkClutter"`
	ConsolidateActors    bool     `json:"consolidateActors"`
}

// StudioHygieneResult summarizes what was repaired.
type StudioHygieneResult struct {
	BackupPath         string   `json:"backupPath,omitempty"`
	FilesModified      int      `json:"filesModified"`
	ThumbsReplaced     int      `json:"thumbsReplaced"`
	ThumbsStripped     int      `json:"thumbsStripped"`
	TMDbIDsAdded       int      `json:"tmdbIdsAdded"`
	SceneNFOsRemoved   int      `json:"sceneNfosRemoved"`
	ClutterRemoved     int      `json:"clutterRemoved"`
	ActorsConsolidated int      `json:"actorsConsolidated"`
	ActorDirsRemoved   int      `json:"actorDirsRemoved"`
	BytesReclaimed     int64    `json:"bytesReclaimed"`
	Errors             []string `json:"errors,omitempty"`
}

var (
	reActorBlock     = regexp.MustCompile(`(?s)<actor\b[^>]*>.*?</actor>`)
	reActorName      = regexp.MustCompile(`(?s)<name>(.*?)</name>`)
	reActorThumb     = regexp.MustCompile(`(?s)([ \t]*<thumb>)(.*?)(</thumb>[ \t]*\r?\n?)`)
	reNumberedFanart = regexp.MustCompile(`(?i)(?:^|[-_.])(?:fanart|backdrop)\d+\.(?:jpg|jpeg|png|webp)$`)
	reAlwaysClutter  = regexp.MustCompile(`(?i)^(?:banner|disc|discart|keyart|thumb)\.(?:jpg|jpeg|png|webp)$`)
	reRedundantClear = regexp.MustCompile(`(?i)^clearart\.(?:jpg|jpeg|png|webp)$`)
	reRedundantLogo  = regexp.MustCompile(`(?i)^logo\.(?:jpg|jpeg|png|webp)$`)
	reRedundantBack  = regexp.MustCompile(`(?i)^backdrop\.(?:jpg|jpeg|png|webp)$`)
)

func foldName(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(ASCIIName(s))), " ")
}

func isLegacyOrBrokenThumb(thumb string) bool {
	if strings.HasPrefix(thumb, "/config/") {
		return true
	}
	u, err := url.Parse(thumb)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "m.media-amazon.com"
}

func confirmedMissingThumb(ctx context.Context, raw string) bool {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, raw, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "popcornd")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone
}

type nfoRootProbe struct {
	XMLName   xml.Name `xml:""`
	Title     string   `xml:"title"`
	TMDbID    string   `xml:"tmdbid"`
	IMDbID    string   `xml:"imdbid"`
	TVDbID    string   `xml:"tvdbid"`
	ID        string   `xml:"id"`
	UniqueIDs []struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"uniqueid"`
	Actors []struct {
		Name  string `xml:"name"`
		Thumb string `xml:"thumb"`
	} `xml:"actor"`
}

func parseNFOProbe(data []byte) (nfoRootProbe, bool) {
	var p nfoRootProbe
	if err := xml.Unmarshal(data, &p); err != nil {
		return p, false
	}
	if p.XMLName.Local != "movie" && p.XMLName.Local != "tvshow" {
		return p, false
	}
	return p, true
}

func probeIDs(p nfoRootProbe) (tmdbID int, imdbID string, tvdbID int) {
	tmdbID, _ = strconv.Atoi(strings.TrimSpace(p.TMDbID))
	imdbID = strings.TrimSpace(p.IMDbID)
	tvdbID, _ = strconv.Atoi(strings.TrimSpace(p.TVDbID))
	for _, u := range p.UniqueIDs {
		val := strings.TrimSpace(u.Value)
		if val == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(u.Type)) {
		case "tmdb":
			if tmdbID == 0 {
				tmdbID, _ = strconv.Atoi(val)
			}
		case "imdb":
			if imdbID == "" {
				imdbID = val
			}
		case "tvdb":
			if tvdbID == 0 {
				tvdbID, _ = strconv.Atoi(val)
			}
		}
	}
	if imdbID == "" && strings.HasPrefix(strings.TrimSpace(p.ID), "tt") {
		imdbID = strings.TrimSpace(p.ID)
	}
	return tmdbID, imdbID, tvdbID
}

// StorageProgress is an immutable snapshot. Done counts completed entries
// in the current stage, excluding the one currently being processed.
type StorageProgress struct {
	Applying bool   `json:"applying"`
	Stage    string `json:"stage"`
	Current  string `json:"current,omitempty"`
	Done     int    `json:"done"`
	Total    int    `json:"total"`
}

var ErrStorageBusy = errors.New("storage inspection or cleanup already in progress")

func (s *Service) StorageProgress() *StorageProgress { return s.storageProgress.Load() }

func (s *Service) storageStep(applying bool, stage, current string, done, total int) {
	s.storageProgress.Store(&StorageProgress{Applying: applying, Stage: stage, Current: current, Done: done, Total: total})
}

// StudioHygieneScan is an explicit inspection of physical storage only.
func (s *Service) StudioHygieneScan(ctx context.Context) (StudioHygieneReport, error) {
	if !s.storageProgress.CompareAndSwap(nil, &StorageProgress{Stage: "Listing folders"}) {
		return StudioHygieneReport{}, ErrStorageBusy
	}
	defer s.storageProgress.Store(nil)
	return s.inspectStorage(ctx, false, nil)
}

func (s *Service) inspectStorage(ctx context.Context, applying bool, reviewed *StudioHygieneReport) (StudioHygieneReport, error) {
	sharedActors := s.sharedActorsDir()
	rep := StudioHygieneReport{
		ActorsDir: sharedActors,
		Items:     []StudioHygieneItem{},
		ScannedAt: time.Now().Format(time.RFC3339),
	}
	s.mu.RLock()
	libs := append([]config.Library(nil), s.libs...)
	s.mu.RUnlock()
	// A background cleanup can reuse the server's own reviewed list. Recheck
	// every affected folder and compare the complete fingerprint before touching
	// any files. Never trust a client-supplied path or expand the reviewed scope.
	reviewedDirs := map[string]bool{}
	if reviewed != nil {
		for _, item := range reviewed.Items {
			reviewedDirs[filepath.Dir(item.Path)] = true
		}
	}
	// Retain the root listings for the count and the walk. No extra pass on the mount.
	folders := make([][]os.DirEntry, len(libs))
	total, done := 0, 0
	for i, lib := range libs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		s.storageStep(applying, "Listing library folders", lib.ID, i, len(libs))
		entries, err := os.ReadDir(lib.Path)
		if err != nil {
			return rep, fmt.Errorf("cannot inspect %s: %w", lib.ID, err)
		}
		for _, entry := range entries {
			if reviewed != nil && !reviewedDirs[filepath.Join(lib.Path, entry.Name())] {
				continue
			}
			if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
				folders[i] = append(folders[i], entry)
				total++
			}
		}
	}
	stage := "Inspecting folders"
	if applying {
		stage = "Rechecking folders before cleanup"
		if reviewed != nil {
			stage = "Rechecking reviewed folders"
		}
	}
	for i, lib := range libs {
		for _, entry := range folders[i] {
			if err := ctx.Err(); err != nil {
				return rep, err
			}
			s.storageStep(applying, stage, lib.ID+" / "+entry.Name(), done, total)
			done++
			dir := filepath.Join(lib.Path, entry.Name())
			sub, err := os.ReadDir(dir)
			if err != nil {
				return rep, err
			}
			var nfoFiles []string
			files := make(map[string]bool, len(sub))
			hasActors := false
			for _, f := range sub {
				if f.IsDir() && f.Name() == ".actors" {
					hasActors = true
				}
				if f.Type().IsRegular() {
					files[f.Name()] = true
				}
				if f.Type().IsRegular() && strings.HasSuffix(strings.ToLower(f.Name()), ".nfo") {
					nfoFiles = append(nfoFiles, filepath.Join(dir, f.Name()))
				}
			}
			if len(nfoFiles) == 0 {
				continue
			}
			var validCount int
			invalidFiles := map[string][32]byte{}
			for _, p := range nfoFiles {
				data, err := os.ReadFile(p)
				if err != nil {
					return rep, err
				}
				if _, ok := parseNFOProbe(data); ok {
					validCount++
					rep.ScannedNFOs++
				} else if text := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")); text != "" && !strings.HasPrefix(text, "<") && !strings.EqualFold(filepath.Base(p), "movie.nfo") && !strings.EqualFold(filepath.Base(p), "tvshow.nfo") {
					// Never offer malformed XML or a recognized metadata path for removal.
					invalidFiles[p] = sha256.Sum256(data)
				}
			}
			if validCount > 0 && len(invalidFiles) > 0 {
				for p, digest := range invalidFiles {
					var indexed bool
					if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM studio_metadata WHERE path=?) OR EXISTS(SELECT 1 FROM media_items WHERE nfo_path=?)", p, p).Scan(&indexed); err != nil {
						return rep, err
					}
					if indexed {
						continue
					}
					rel, _ := filepath.Rel(lib.Path, p)
					rep.SceneNFOCount++
					rep.Items = append(rep.Items, StudioHygieneItem{
						Kind:    "scene_nfo",
						Digest:  fmt.Sprintf("%x", digest),
						Title:   entry.Name(),
						Path:    p,
						RelPath: filepath.ToSlash(rel),
						Detail:  "Non-XML release .nfo beside a valid library NFO",
					})
				}
			}

			// Detect legacy per-folder .actors/ directories when a shared actors folder is active
			if sharedActors != "" && hasActors {
				actorsSub := filepath.Join(dir, ".actors")
				if filepath.Clean(actorsSub) != filepath.Clean(sharedActors) {
					if aEntries, aErr := os.ReadDir(actorsSub); aErr == nil {
						var fCount int
						var fBytes int64
						for _, af := range aEntries {
							if af.IsDir() {
								continue
							}
							ext := strings.ToLower(filepath.Ext(af.Name()))
							if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
								continue
							}
							if aInfo, iErr := af.Info(); iErr == nil {
								fCount++
								fBytes += aInfo.Size()
							}
						}
						if fCount > 0 || len(aEntries) == 0 {
							rel, _ := filepath.Rel(lib.Path, actorsSub)
							rep.LegacyActorDirs++
							rep.LegacyActorFiles += fCount
							rep.LegacyActorBytes += fBytes
							rep.Items = append(rep.Items, StudioHygieneItem{
								Kind:    "legacy_actors",
								Title:   entry.Name(),
								Path:    actorsSub,
								RelPath: filepath.ToSlash(rel),
								Detail:  fmt.Sprintf("%d actor portrait%s in per-title .actors/", fCount, map[bool]string{true: "", false: "s"}[fCount == 1]),
								Count:   fCount,
								Bytes:   fBytes,
							})
						}
					}
				}
			}

			// Detect unused Kodi/tMM artwork clutter in top-level title folders
			hasClearlogo := anyImageInSet(files, "clearlogo", "clearlogoart")
			hasAnyLogo := hasClearlogo || anyImageInSet(files, "logo")
			hasFanart := anyImageInSet(files, "fanart")
			for _, f := range sub {
				if f.IsDir() {
					continue
				}
				name := f.Name()
				reason := ""
				switch {
				case reNumberedFanart.MatchString(name):
					reason = "Extra numbered backdrop unused by Popcorn"
				case reAlwaysClutter.MatchString(name):
					reason = "Kodi/tMM artwork unused by Popcorn"
				case reRedundantClear.MatchString(name) && hasAnyLogo:
					reason = "Redundant clearart (clearlogo/logo already present)"
				case reRedundantLogo.MatchString(name) && hasClearlogo:
					reason = "Duplicate logo (clearlogo already present)"
				case reRedundantBack.MatchString(name) && hasFanart:
					reason = "Duplicate backdrop (fanart already present)"
				}
				if reason == "" {
					continue
				}
				p := filepath.Join(dir, name)
				info, err := f.Info()
				if err != nil {
					continue
				}
				rel, _ := filepath.Rel(lib.Path, p)
				rep.ClutterCount++
				rep.ClutterBytes += info.Size()
				rep.Items = append(rep.Items, StudioHygieneItem{
					Kind:    "artwork_clutter",
					Title:   entry.Name(),
					Path:    p,
					RelPath: filepath.ToSlash(rel),
					Detail:  reason,
					Bytes:   info.Size(),
				})
			}
		}
	}
	s.storageStep(applying, "Preparing inspection report", "", done, total)
	sort.Slice(rep.Items, func(i, j int) bool {
		if rep.Items[i].Kind != rep.Items[j].Kind {
			return rep.Items[i].Kind < rep.Items[j].Kind
		}
		a, b := strings.ToLower(rep.Items[i].Title), strings.ToLower(rep.Items[j].Title)
		if a == b {
			return rep.Items[i].Path < rep.Items[j].Path
		}
		return a < b
	})
	data, err := json.Marshal(rep.Items)
	if err != nil {
		return rep, err
	}
	rep.Fingerprint = fmt.Sprintf("%x", sha256.Sum256(data))
	return rep, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" && v != "0" {
			return v
		}
	}
	return ""
}

func (s *Service) backupFilesTarGz(ctx context.Context, dest string, files []string) (err error) {
	if len(files) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	gw := gzip.NewWriter(f)
	defer func() { err = errors.Join(err, gw.Close()) }()
	tw := tar.NewWriter(gw)
	defer func() { err = errors.Join(err, tw.Close()) }()
	seen := map[string]bool{}
	for i, p := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.storageStep(true, "Backing up release NFOs", filepath.Base(p), i, len(files))
		if seen[p] {
			continue
		}
		seen[p] = true
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		hdr := &tar.Header{
			Name:    strings.TrimPrefix(filepath.ToSlash(p), "/"),
			Mode:    int64(st.Mode().Perm()),
			Size:    int64(len(data)),
			ModTime: st.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	return nil
}

// StudioHygieneApply backs up all affected NFO files and runs the selected
// cleanup repairs safely.
func (s *Service) StudioHygieneApply(ctx context.Context, req StudioHygieneApplyRequest) (StudioHygieneResult, error) {
	return s.ApplyReviewedStorage(ctx, req, nil)
}

func (s *Service) ApplyReviewedStorage(ctx context.Context, req StudioHygieneApplyRequest, reviewed *StudioHygieneReport) (StudioHygieneResult, error) {
	var res StudioHygieneResult
	var rep StudioHygieneReport
	if req.RemoveSceneNFOs || req.RemoveArtworkClutter || req.ConsolidateActors {
		if !s.storageProgress.CompareAndSwap(nil, &StorageProgress{Applying: true, Stage: "Preparing cleanup"}) {
			return res, ErrStorageBusy
		}
		defer s.storageProgress.Store(nil)
		var err error
		if reviewed != nil && (req.Fingerprint == "" || req.Fingerprint != reviewed.Fingerprint) {
			return res, errors.New("inspect storage again before applying cleanup")
		}
		rep, err = s.inspectStorage(ctx, true, reviewed)
		if err != nil {
			return res, err
		}
		if req.Fingerprint != "" && req.Fingerprint != rep.Fingerprint {
			return res, errors.New("cleanup candidates changed, inspect storage again")
		}
	}
	if req.FillTMDbIDs || req.FixDeadThumbs {
		health, err := s.MetadataHealth(ctx)
		if err != nil {
			return res, err
		}
		selected := map[string]bool{}
		for _, id := range req.IDs {
			selected[id] = true
		}
		for _, item := range health.Items {
			if req.IDs == nil || selected[item.ID] {
				rep.Items = append(rep.Items, item)
			}
		}
	}
	var toBackup []string
	hasClutter := false
	hasLegacyActors := false
	for _, it := range rep.Items {
		if it.Kind == "scene_nfo" && req.RemoveSceneNFOs {
			toBackup = append(toBackup, it.Path)
		}
		if it.Kind == "artwork_clutter" && req.RemoveArtworkClutter {
			hasClutter = true
		}
		if it.Kind == "legacy_actors" && req.ConsolidateActors {
			hasLegacyActors = true
		}
	}
	if !req.FixDeadThumbs && !req.FillTMDbIDs && len(toBackup) == 0 && !hasClutter && !hasLegacyActors {
		return res, nil
	}

	if len(toBackup) > 0 {
		backupDir := filepath.Join(os.TempDir(), "popcorn-studio-backups")
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			backupDir = filepath.Join(home, ".local", "share", "popcorn", "backups")
		}
		backupPath := filepath.Join(backupDir, fmt.Sprintf("nfo-hygiene-%s.tar.gz", time.Now().Format("20060102-150405.000000000")))
		if err := s.backupFilesTarGz(ctx, backupPath, toBackup); err != nil {
			return res, fmt.Errorf("backup failed: %w", err)
		}
		res.BackupPath = backupPath
	}

	changedDirs := map[string]map[string]bool{}
	defer func() {
		if len(changedDirs) > 0 {
			s.rescan(changedDirs)
		}
	}()
	markChanged := func(path string) {
		s.mu.RLock()
		defer s.mu.RUnlock()
		for _, lib := range s.libs {
			if rel, err := filepath.Rel(lib.Path, path); err == nil && !strings.HasPrefix(rel, "..") {
				if changedDirs[lib.ID] == nil {
					changedDirs[lib.ID] = map[string]bool{}
				}
				changedDirs[lib.ID][filepath.Dir(path)] = true
				return
			}
		}
	}

	// 1. Remove leftover scene NFOs
	if req.RemoveSceneNFOs {
		done := 0
		for _, it := range rep.Items {
			if it.Kind != "scene_nfo" {
				continue
			}
			if err := ctx.Err(); err != nil {
				return res, err
			}
			s.storageStep(true, "Removing release NFOs", it.RelPath, done, rep.SceneNFOCount)
			done++

			data, err := os.ReadFile(it.Path)
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != it.Digest {
				res.Errors = append(res.Errors, fmt.Sprintf("%s changed or became unavailable, skipped", it.RelPath))
				continue
			}
			if err := os.Remove(it.Path); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", it.Title, err))
			} else {
				res.SceneNFOsRemoved++
				markChanged(it.Path)
			}
		}
	}

	// 1b. Remove unused Kodi/tMM artwork clutter
	if req.RemoveArtworkClutter {
		done := 0
		for _, it := range rep.Items {
			if it.Kind != "artwork_clutter" {
				continue
			}
			if err := ctx.Err(); err != nil {
				return res, err
			}
			s.storageStep(true, "Removing unused artwork", it.RelPath, done, rep.ClutterCount)
			done++

			if err := os.Remove(it.Path); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", it.Title, err))
			} else {
				res.ClutterRemoved++
				res.BytesReclaimed += it.Bytes
				markChanged(it.Path)
			}
		}
	}

	// 1c. Consolidate per-title .actors/ folders into the shared actors directory
	if req.ConsolidateActors {
		sharedActors := s.sharedActorsDir()
		if sharedActors == "" {
			res.Errors = append(res.Errors, "shared actors directory is not configured")
		} else if err := os.MkdirAll(sharedActors, 0o755); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("create actors dir: %v", err))
		} else {
			s.storageStep(true, "Checking shared actor folder", "", 0, 0)
			existingSize := map[string]int64{}
			if curEntries, err := os.ReadDir(sharedActors); err == nil {
				for _, e := range curEntries {
					if e.IsDir() {
						continue
					}
					if info, err := e.Info(); err == nil {
						existingSize[strings.ToLower(e.Name())] = info.Size()
					}
				}
			}
			done := 0
			for _, it := range rep.Items {
				if it.Kind != "legacy_actors" {
					continue
				}
				if err := ctx.Err(); err != nil {
					return res, err
				}
				s.storageStep(true, "Consolidating actor folders", it.RelPath, done, rep.LegacyActorDirs)
				done++

				aEntries, err := os.ReadDir(it.Path)
				if err != nil {
					continue
				}
				allHandled := true
				for _, af := range aEntries {
					if af.IsDir() {
						allHandled = false
						continue
					}
					ext := strings.ToLower(filepath.Ext(af.Name()))
					if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
						allHandled = false
						continue
					}
					src := filepath.Join(it.Path, af.Name())
					info, err := af.Info()
					if err != nil {
						allHandled = false
						continue
					}
					key := strings.ToLower(af.Name())
					prevSize, exists := existingSize[key]
					if !exists || info.Size() > prevSize {
						data, rerr := os.ReadFile(src)
						if rerr != nil {
							res.Errors = append(res.Errors, fmt.Sprintf("%s/%s: %v", it.Title, af.Name(), rerr))
							allHandled = false
							continue
						}
						dest := filepath.Join(sharedActors, af.Name())
						tmp, terr := os.CreateTemp(sharedActors, ".actor-mig-*.tmp")
						if terr != nil {
							res.Errors = append(res.Errors, fmt.Sprintf("%s/%s: %v", it.Title, af.Name(), terr))
							allHandled = false
							continue
						}
						tmpPath := tmp.Name()
						_, werr := tmp.Write(data)
						cerr := tmp.Chmod(0o644)
						clerr := tmp.Close()
						if werr != nil || cerr != nil || clerr != nil {
							_ = os.Remove(tmpPath)
							res.Errors = append(res.Errors, fmt.Sprintf("%s/%s: write failed", it.Title, af.Name()))
							allHandled = false
							continue
						}
						if rerr := os.Rename(tmpPath, dest); rerr != nil {
							_ = os.Remove(tmpPath)
							res.Errors = append(res.Errors, fmt.Sprintf("%s/%s: %v", it.Title, af.Name(), rerr))
							allHandled = false
							continue
						}
						if !exists {
							res.ActorsConsolidated++
						} else {
							res.BytesReclaimed += prevSize
						}
						existingSize[key] = info.Size()
					} else {
						res.BytesReclaimed += info.Size()
					}
					if err := os.Remove(src); err != nil {
						res.Errors = append(res.Errors, fmt.Sprintf("%s/%s: %v", it.Title, af.Name(), err))
						allHandled = false
					}
				}
				if allHandled {
					if err := os.Remove(it.Path); err == nil {
						res.ActorDirsRemoved++
					}
				}
			}
		}
	}

	// Resolve by database ID. Never fall back to reading the disk copy.
	input := func(it StudioHygieneItem) (*upkeepTitle, StudioTitleDetail, string, error) {
		t, _, err := s.resolveStudioTitleLite(ctx, it.ID)
		if err != nil {
			return nil, StudioTitleDetail{}, "", err
		}
		d, raw, err := s.savedDetail(ctx, it.ID)
		if err == nil && (d.Title.LibraryID != t.lib.ID || d.NFOPath != it.Path || filepath.Dir(it.Path) != t.dir || d.ExportState == "conflict") {
			err = ErrStaleMetadata
		}
		t.nfo = it.Path
		return t, d, raw, err
	}

	s.mu.RLock()
	tmdb := s.tmdb
	s.mu.RUnlock()
	// 2. Fill missing TMDb IDs via TMDb /3/find
	if req.FillTMDbIDs && tmdb == nil {
		res.Errors = append(res.Errors, "TMDb is not configured")
	}
	if req.FillTMDbIDs && tmdb != nil {
		for _, it := range rep.Items {
			if it.Kind != "missing_tmdb" {
				continue
			}
			target, detail, data, err := input(it)
			if err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", it.Title, err))
				continue
			}
			probe, ok := parseNFOProbe([]byte(data))
			if !ok {
				continue
			}
			existing, imdbID, tvdbID := probeIDs(probe)
			if existing > 0 {
				continue
			}
			kind := "movie"
			if probe.XMLName.Local == "tvshow" {
				kind = "tv"
			}
			source, extID := "imdb_id", imdbID
			if extID == "" && tvdbID > 0 {
				source, extID = "tvdb_id", strconv.Itoa(tvdbID)
			}
			if extID == "" {
				continue
			}
			var found struct {
				Movies []struct {
					ID int `json:"id"`
				} `json:"movie_results"`
				Shows []struct {
					ID int `json:"id"`
				} `json:"tv_results"`
			}
			if err := tmdb.Get(ctx, "/3/find/"+extID, url.Values{"external_source": {source}}, &found); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", it.Title, err))
				continue
			}
			tmdbID := 0
			if kind == "movie" && len(found.Movies) > 0 {
				tmdbID = found.Movies[0].ID
			} else if kind == "tv" && len(found.Shows) > 0 {
				tmdbID = found.Shows[0].ID
			}
			if tmdbID <= 0 {
				continue
			}
			rootTag := probe.XMLName.Local
			doc := string(data)
			doc = patchXMLSingleTag(doc, rootTag, "tmdbid", strconv.Itoa(tmdbID))
			doc = patchXMLUniqueID(doc, rootTag, "tmdb", strconv.Itoa(tmdbID))
			if !wellFormedXML(doc) {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: patched XML invalid", it.Title))
				continue
			}
			if _, err := s.commitDocument(ctx, target, detail, doc, nil, false); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", it.Title, err))
				continue
			}
			res.TMDbIDsAdded++
			res.FilesModified++
		}
	}

	// 3. Replace or strip dead actor thumbs using TMDb credits
	if req.FixDeadThumbs {
		for _, it := range rep.Items {
			if it.Kind != "dead_thumbs" {
				continue
			}
			target, detail, data, err := input(it)
			if err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", it.Title, err))
				continue
			}
			probe, ok := parseNFOProbe([]byte(data))
			if !ok {
				continue
			}
			tmdbID, _, _ := probeIDs(probe)
			exact := map[string]string{}
			folded := map[string]string{}
			if tmdbID > 0 && tmdb != nil {
				paths := []string{fmt.Sprintf("/3/movie/%d/credits", tmdbID)}
				if probe.XMLName.Local == "tvshow" {
					paths = []string{fmt.Sprintf("/3/tv/%d/aggregate_credits", tmdbID), fmt.Sprintf("/3/tv/%d/credits", tmdbID)}
				}
				for _, p := range paths {
					var c struct {
						Cast []struct {
							Name    string `json:"name"`
							Profile string `json:"profile_path"`
						} `json:"cast"`
					}
					if err := tmdb.Get(ctx, p, nil, &c); err == nil {
						for _, a := range c.Cast {
							if a.Name == "" || a.Profile == "" {
								continue
							}
							if _, exists := exact[strings.ToLower(a.Name)]; !exists {
								exact[strings.ToLower(a.Name)] = a.Profile
							}
							if fn := foldName(a.Name); fn != "" {
								if _, exists := folded[fn]; !exists {
									folded[fn] = a.Profile
								}
							}
						}
					}
				}
			}

			txt := string(data)
			changed := false
			updated := reActorBlock.ReplaceAllStringFunc(txt, func(blk string) string {
				nm := reActorName.FindStringSubmatch(blk)
				tm := reActorThumb.FindStringSubmatch(blk)
				if nm == nil || tm == nil {
					return blk
				}
				name := strings.TrimSpace(html.UnescapeString(nm[1]))
				thumb := strings.TrimSpace(html.UnescapeString(tm[2]))
				if !isLegacyOrBrokenThumb(thumb) {
					return blk
				}
				prof := exact[strings.ToLower(name)]
				if prof == "" {
					prof = folded[foldName(name)]
				}
				if prof != "" {
					newURL := tmdbImageBase + "h632" + prof
					changed = true
					res.ThumbsReplaced++
					return reActorThumb.ReplaceAllString(blk, "${1}"+xmlEscapeText(newURL)+"${3}")
				}
				if strings.HasPrefix(thumb, "/config/") || confirmedMissingThumb(ctx, thumb) {
					changed = true
					res.ThumbsStripped++
					return reActorThumb.ReplaceAllString(blk, "")
				}
				return blk
			})
			if !changed {
				continue
			}
			if !wellFormedXML(updated) {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: patched XML invalid", it.Title))
				continue
			}
			if _, err := s.commitDocument(ctx, target, detail, updated, nil, true); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", it.Title, err))
				continue
			}
			res.FilesModified++
		}
	}

	if res.FilesModified > 0 {
		s.clearUnavailable(ctx, "", "actors")
	}
	return res, nil
}
