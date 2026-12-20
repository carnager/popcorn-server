package server

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"popcorn/internal/media"
)

type externalTrack struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Format   string `json:"format"`
	filename string
}

// Match the complete video stem and a dot boundary. Never open a client-supplied filename.
func externalTracks(root *os.Root, video string) ([]externalTrack, error) {
	dir := filepath.Dir(video)
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(dir))
	if err != nil {
		return nil, err
	}
	return matchExternalTracks(entries, video), nil
}

func matchExternalTracks(entries []fs.DirEntry, video string) []externalTrack {
	dir := filepath.Dir(video)
	name := filepath.Base(video)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	tracks := []externalTrack{}
	for _, entry := range entries {
		file := entry.Name()
		ext := strings.ToLower(filepath.Ext(file))
		switch ext {
		case ".srt", ".ass", ".ssa", ".vtt":
		default:
			continue
		}
		base := file[:len(file)-len(ext)]
		if len(base) < len(stem) || !strings.EqualFold(base[:len(stem)], stem) ||
			(len(base) > len(stem) && base[len(stem)] != '.') {
			continue
		}
		if !entry.Type().IsRegular() {
			continue
		}
		label := strings.Trim(base[len(stem):], ". ")
		if label == "" {
			label = "External"
		}
		digest := sha256.Sum256([]byte(file))
		tracks = append(tracks, externalTrack{ID: fmt.Sprintf("%x%s", digest[:12], ext),
			Label: label, Format: ext[1:], filename: filepath.Join(dir, file)})
	}
	return tracks
}

func (a *App) externalSubtitles(w http.ResponseWriter, r *http.Request) {
	item, ok := a.lookupItem(w, r)
	if !ok {
		return
	}
	library := a.libraryRoot(item.LibraryID)
	path := media.ResolveExistingPath(item.Path)
	video, err := filepath.Rel(library, path)
	if library == "" || path == "" || err != nil || !filepath.IsLocal(video) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	tracks, err := externalTracks(root, video)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("track")
	if id == "" {
		writeJSON(w, 200, tracks)
		return
	}
	for _, track := range tracks {
		if id != track.ID {
			continue
		}
		f, err := root.Open(track.filename)
		if err != nil {
			break
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			break
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, track.ID, info.ModTime(), f)
		return
	}
	http.NotFound(w, r)
}
