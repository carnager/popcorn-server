package organizer

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// StudioDeleteResult describes what StudioDeleteTitle removed from disk and
// which database paths should be pruned immediately.
type StudioDeleteResult struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Kind         string   `json:"kind"`
	LibraryID    string   `json:"libraryId"`
	Permanent    bool     `json:"permanent"`
	TrashMode    string   `json:"trashMode"` // "system", "local", or "permanent"
	TrashedTo    string   `json:"trashedTo,omitempty"`
	DeletedPaths []string `json:"deletedPaths"`
	RemovedFiles int      `json:"removedFiles"`
	Reclaimed    int64    `json:"reclaimedBytes"`
	DBPrefix     string   `json:"-"`
	DBPaths      []string `json:"-"`
}

// StudioDeleteTitle removes a movie or TV show from disk — moving it to OS Trash
// (when on the same filesystem), falling back to a same-mount .popcorn-trash
// directory on NAS/external mounts, or permanently erasing it when permanent is true.
func (s *Service) StudioDeleteTitle(ctx context.Context, id string, permanent bool) (StudioDeleteResult, error) {
	t, items, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return StudioDeleteResult{}, err
	}
	if err := s.dropSyncedSnapshot(ctx, id); err != nil {
		return StudioDeleteResult{}, err
	}
	libRoot := filepath.Clean(t.lib.Path)
	if libRoot == "" || libRoot == "." || libRoot == string(filepath.Separator) {
		return StudioDeleteResult{}, fmt.Errorf("invalid library root")
	}

	var targets []string
	res := StudioDeleteResult{
		ID:        t.ID,
		Title:     t.Title,
		Kind:      t.Kind,
		LibraryID: t.lib.ID,
		Permanent: permanent,
	}

	if t.flat {
		// Flat movie directly inside library root: delete ONLY the video file and
		// same-stem companions (.nfo, subtitles, -poster.jpg, etc.). Never delete the library root!
		video := filepath.Clean(t.item.Path)
		if err := ensureStrictlyUnder(libRoot, video); err != nil {
			return StudioDeleteResult{}, err
		}
		targets = append(targets, video)
		for _, comp := range findCompanionFiles(video) {
			compClean := filepath.Clean(comp)
			if err := ensureStrictlyUnder(libRoot, compClean); err == nil {
				targets = append(targets, compClean)
			}
		}
		res.DBPaths = []string{t.item.Path}
	} else {
		dir := filepath.Clean(t.dir)
		if err := ensureStrictlyUnder(libRoot, dir); err != nil {
			return StudioDeleteResult{}, err
		}
		targets = []string{dir}
		res.DBPrefix = dir
		for _, it := range items {
			res.DBPaths = append(res.DBPaths, it.Path)
		}
	}

	for _, p := range targets {
		files, bytes := measurePath(p)
		res.RemovedFiles += files
		res.Reclaimed += bytes
	}

	if permanent {
		for _, p := range targets {
			if err := os.RemoveAll(p); err != nil {
				return StudioDeleteResult{}, fmt.Errorf("delete %s: %w", filepath.Base(p), err)
			}
			res.DeletedPaths = append(res.DeletedPaths, p)
		}
		res.TrashMode = "permanent"
	} else {
		var mode, lastDest string
		for _, p := range targets {
			m, dest, err := moveToTrash(p, libRoot)
			if err != nil {
				return StudioDeleteResult{}, fmt.Errorf("trash %s: %w", filepath.Base(p), err)
			}
			mode = m
			lastDest = dest
			res.DeletedPaths = append(res.DeletedPaths, p)
		}
		res.TrashMode = mode
		if len(targets) == 1 {
			res.TrashedTo = lastDest
		} else if lastDest != "" {
			res.TrashedTo = filepath.Dir(lastDest)
		}
	}

	// Drop the deleted title from cached upkeep audit and studio catalog.
	s.removeUpkeepTitle(t.ID)
	s.InvalidateStudioCatalog()
	return res, nil
}

func (s *Service) removeUpkeepTitle(id string) {
	s.upkeep.mu.Lock()
	defer s.upkeep.mu.Unlock()
	if s.upkeep.titles != nil {
		delete(s.upkeep.titles, id)
	}
	if len(s.upkeep.audit.List) > 0 {
		next := make([]UpkeepTitle, 0, len(s.upkeep.audit.List))
		for _, item := range s.upkeep.audit.List {
			if item.ID != id {
				next = append(next, item)
			}
		}
		s.upkeep.audit.List = next
	}
}

// ensureStrictlyUnder rejects paths equal to root, escaping root via "..", or
// symlinks pointing outside root.
func ensureStrictlyUnder(root, target string) error {
	cleanRoot := filepath.Clean(root)
	cleanTarget := filepath.Clean(target)
	if cleanTarget == cleanRoot {
		return fmt.Errorf("refusing to delete library root %s", cleanRoot)
	}
	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path %s is outside library %s", cleanTarget, cleanRoot)
	}
	// Resolve symlinks on root and target's parent (if target itself is a symlink,
	// we only remove the symlink entry, not what it points to).
	realRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err == nil {
		if realParent, err := filepath.EvalSymlinks(filepath.Dir(cleanTarget)); err == nil {
			prel, perr := filepath.Rel(realRoot, realParent)
			if perr != nil || prel == ".." || strings.HasPrefix(prel, ".."+string(filepath.Separator)) {
				return fmt.Errorf("path %s resolves outside library %s", cleanTarget, cleanRoot)
			}
		}
	}
	return nil
}

func measurePath(p string) (files int, bytes int64) {
	info, err := os.Lstat(p)
	if err != nil {
		return 0, 0
	}
	if !info.IsDir() {
		return 1, info.Size()
	}
	_ = filepath.WalkDir(p, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		files++
		if fi, ferr := d.Info(); ferr == nil {
			bytes += fi.Size()
		}
		return nil
	})
	return files, bytes
}

// moveToTrash attempts an atomic same-filesystem move into OS Trash first
// (macOS ~/.Trash or Linux FreeDesktop XDG Trash with .trashinfo), and falls
// back to a same-mount .popcorn-trash folder so NAS/external media is never
// copied across devices.
func moveToTrash(src, libRoot string) (mode, dest string, err error) {
	srcParent := filepath.Dir(src)
	if d, ok, terr := trySystemTrash(src, srcParent); ok {
		return "system", d, nil
	} else if terr != nil {
		// Fall through to local same-mount trash only on non-fatal mismatch;
		// trySystemTrash returns ok=false, err=nil when cross-device or unavailable.
		return "", "", terr
	}

	// Same-mount .popcorn-trash: try sibling of library root first (e.g. Videos/.popcorn-trash),
	// falling back to <libRoot>/.popcorn-trash if the parent is a different mount or read-only.
	candidates := []string{
		filepath.Join(filepath.Dir(libRoot), ".popcorn-trash"),
		filepath.Join(libRoot, ".popcorn-trash"),
	}
	var lastErr error
	for _, trashDir := range candidates {
		same, err := sameDevice(srcParent, filepath.Dir(trashDir))
		if err != nil || !same {
			continue
		}
		if err := os.MkdirAll(trashDir, 0o755); err != nil {
			lastErr = err
			continue
		}
		target := uniqueTrashPath(trashDir, filepath.Base(src))
		if err := os.Rename(src, target); err != nil {
			lastErr = err
			continue
		}
		return "local", target, nil
	}
	if lastErr != nil {
		return "", "", lastErr
	}
	return "", "", fmt.Errorf("could not find a writable same-filesystem trash folder for %s", src)
}

func trySystemTrash(src, srcParent string) (dest string, used bool, err error) {
	home, herr := os.UserHomeDir()
	if herr != nil || strings.TrimSpace(home) == "" {
		return "", false, nil
	}

	switch runtime.GOOS {
	case "darwin":
		trashDir := filepath.Join(home, ".Trash")
		if info, statErr := os.Stat(trashDir); statErr != nil || !info.IsDir() {
			return "", false, nil
		}
		same, devErr := sameDevice(srcParent, trashDir)
		if devErr != nil || !same {
			return "", false, nil
		}
		target := uniqueTrashPath(trashDir, filepath.Base(src))
		if renameErr := os.Rename(src, target); renameErr != nil {
			return "", false, nil
		}
		return target, true, nil

	case "linux":
		dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
		if dataHome == "" {
			dataHome = filepath.Join(home, ".local", "share")
		}
		trashBase := filepath.Join(dataHome, "Trash")
		filesDir := filepath.Join(trashBase, "files")
		infoDir := filepath.Join(trashBase, "info")
		if mkErr := os.MkdirAll(filesDir, 0o700); mkErr != nil {
			return "", false, nil
		}
		if mkErr := os.MkdirAll(infoDir, 0o700); mkErr != nil {
			return "", false, nil
		}
		same, devErr := sameDevice(srcParent, filesDir)
		if devErr != nil || !same {
			return "", false, nil
		}
		name, infoPath, createErr := createTrashInfo(infoDir, filesDir, src)
		if createErr != nil {
			return "", false, nil
		}
		target := filepath.Join(filesDir, name)
		if renameErr := os.Rename(src, target); renameErr != nil {
			_ = os.Remove(infoPath)
			return "", false, nil
		}
		return target, true, nil

	default:
		return "", false, nil
	}
}

// createTrashInfo atomically reserves a FreeDesktop .trashinfo file for src.
func createTrashInfo(infoDir, filesDir, src string) (name, infoPath string, err error) {
	base := filepath.Base(src)
	escapedPath := encodeTrashPath(src)
	now := time.Now().Format("2006-01-02T15:04:05")
	content := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n", escapedPath, now)

	for i := 0; i < 1000; i++ {
		cand := base
		if i > 0 {
			ext := filepath.Ext(base)
			stem := strings.TrimSuffix(base, ext)
			cand = fmt.Sprintf("%s.%d%s", stem, i, ext)
		}
		if _, err := os.Lstat(filepath.Join(filesDir, cand)); err == nil {
			continue
		}
		ip := filepath.Join(infoDir, cand+".trashinfo")
		f, err := os.OpenFile(ip, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", "", err
		}
		_, werr := f.WriteString(content)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			_ = os.Remove(ip)
			if werr != nil {
				return "", "", werr
			}
			return "", "", cerr
		}
		return cand, ip, nil
	}
	return "", "", fmt.Errorf("could not allocate unique trash name for %s", base)
}

func encodeTrashPath(p string) string {
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func uniqueTrashPath(trashDir, base string) string {
	stamp := time.Now().UTC().Format("20060102-150405")
	cand := filepath.Join(trashDir, base)
	if _, err := os.Lstat(cand); os.IsNotExist(err) {
		return cand
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 0; i < 1000; i++ {
		name := fmt.Sprintf("%s.%s%s", stem, stamp, ext)
		if i > 0 {
			name = fmt.Sprintf("%s.%s.%d%s", stem, stamp, i, ext)
		}
		cand = filepath.Join(trashDir, name)
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(trashDir, fmt.Sprintf("%s.%d%s", stem, time.Now().UnixNano(), ext))
}
