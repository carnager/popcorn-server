package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"popcorn/internal/media"
)

type subtitleSyncState struct {
	mu      sync.Mutex
	preview *subtitlePreview
}

type subtitlePreview struct {
	token, video, track string
	videoInfo           fs.FileInfo
	user, item          int64
	expires             time.Time
	source              [32]byte
	fixed               []byte
}

type studioSubtitle struct {
	externalTrack
	Name   string `json:"name"`
	Backup bool   `json:"backup"`
}

func backupName(track string, fixed, original []byte) string {
	return fmt.Sprintf(".popcorn-%s-%x-%x.bak", track, sha256.Sum256(fixed), sha256.Sum256(original))
}

// One directory listing for all sidecars, even in a flat movie library.
func syncBackups(entries []fs.DirEntry) map[string][]string {
	backups := make(map[string][]string)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, ".popcorn-") || !strings.HasSuffix(name, ".bak") {
			continue
		}
		id, _, ok := strings.Cut(strings.TrimPrefix(name, ".popcorn-"), "-")
		if ok {
			backups[id] = append(backups[id], name)
		}
	}
	return backups
}

func loadSidecar(dir *os.Root, name string) ([]byte, fs.FileMode, error) {
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("Expected a regular subtitle file.")
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, 0, err
	}
	data, err := readSyncFile(f)
	return data, info.Mode().Perm(), err
}

func createSyncFile(dir *os.Root, name string, data []byte, mode fs.FileMode) error {
	f, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		dir.Remove(name)
	}
	return err
}

func applySubtitle(dir *os.Root, name, track string, original, fixed []byte, mode fs.FileMode) error {
	tmp := ".popcorn-" + randomHex(16) + ".tmp"
	if err := createSyncFile(dir, tmp, fixed, mode); err != nil {
		return err
	}
	defer dir.Remove(tmp)
	backup := backupName(track, fixed, original)
	if err := createSyncFile(dir, backup, original, mode); err != nil {
		return err
	}
	if err := dir.Rename(tmp, name); err != nil {
		dir.Remove(backup)
		return err
	}
	return nil
}

func (a *App) studioSubtitles(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	item, ok := a.lookupItem(w, r)
	if !ok {
		return
	}
	library := a.libraryRoot(item.LibraryID)
	path := media.ResolveExistingPath(item.Path)
	rel, err := filepath.Rel(library, path)
	if item.Kind != "movie" || library == "" || path == "" || err != nil || !filepath.IsLocal(rel) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	dir, err := root.OpenRoot(filepath.Dir(rel))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer dir.Close()
	video := filepath.Base(rel)
	videoInfo, err := dir.Lstat(video)
	if err != nil || !videoInfo.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	state := &a.subSync
	if r.Method == http.MethodPost {
		if !state.mu.TryLock() {
			http.Error(w, "Another subtitle operation is running.", 409)
			return
		}
		defer state.mu.Unlock()
	}
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		http.Error(w, "Cannot list subtitles.", 500)
		return
	}
	tracks := matchExternalTracks(entries, video)
	saved := syncBackups(entries)
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		list := make([]studioSubtitle, 0, len(tracks))
		for _, t := range tracks {
			list = append(list, studioSubtitle{t, t.filename, len(saved[t.ID]) > 0})
		}
		writeJSON(w, 200, map[string]any{"available": alassPath() != "", "tracks": list})
		return
	}
	var track externalTrack
	for _, t := range tracks {
		if t.ID == r.PathValue("track") {
			track = t
			break
		}
	}
	if track.ID == "" {
		http.NotFound(w, r)
		return
	}
	name := track.filename
	data, mode, err := loadSidecar(dir, name)
	if err != nil {
		http.Error(w, err.Error(), 422)
		return
	}
	backups := saved[track.ID]
	action := r.PathValue("action")
	if action == "undo" {
		if len(backups) != 1 {
			http.Error(w, "No unique backup found.", 409)
			return
		}
		original, _, err := loadSidecar(dir, backups[0])
		if err != nil || backupName(track.ID, data, original) != backups[0] {
			http.Error(w, "The subtitle or backup has changed. Restore it manually.", 409)
			return
		}
		if err := dir.Rename(backups[0], name); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.WriteHeader(204)
		return
	}
	if len(backups) > 0 {
		http.Error(w, "Undo the previous fix before analyzing again.", 409)
		return
	}
	switch action {
	case "analyze", "audio":
		if alassPath() == "" {
			http.Error(w, "Install alass on the server to analyze subtitles.", 503)
			return
		}
		fixed, report, err := a.analyzeSubtitle(r.Context(), item, path, track.Format, data, action == "audio")
		if err != nil {
			http.Error(w, err.Error(), 422)
			return
		}
		if report.Reference == "" {
			writeJSON(w, 200, map[string]bool{"needsAudio": true})
			return
		}
		if report.Changed > 0 {
			report.Token = randomHex(24)
			state.preview = &subtitlePreview{
				token: report.Token, video: path, track: name, videoInfo: videoInfo,
				user: user.ID, item: item.ID, expires: time.Now().Add(15 * time.Minute),
				source: sha256.Sum256(data), fixed: fixed,
			}
		}
		writeJSON(w, 200, report)
	case "apply":
		var body struct {
			Token string `json:"token"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body) != nil {
			http.Error(w, "Missing preview token.", 400)
			return
		}
		p := state.preview
		if p == nil || p.token != body.Token || p.user != user.ID || p.item != item.ID || p.video != path || p.track != name ||
			!os.SameFile(p.videoInfo, videoInfo) || p.videoInfo.Size() != videoInfo.Size() || !p.videoInfo.ModTime().Equal(videoInfo.ModTime()) ||
			time.Now().After(p.expires) || p.source != sha256.Sum256(data) {
			http.Error(w, "Movie or subtitle changed, or preview expired. Analyze again.", 409)
			return
		}
		if err := applySubtitle(dir, name, track.ID, data, p.fixed, mode); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		state.preview = nil
		w.WriteHeader(204)
	default:
		http.NotFound(w, r)
	}
}
