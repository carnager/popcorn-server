package organizer

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"popcorn/internal/config"
)

// IncomingName is the folder next to the libraries whose contents are meant
// for the library. Unlike a download folder, files leave it when imported.
const IncomingName = "_incoming"

const (
	pulseEvery     = 3 * time.Second
	incomingRescan = 10 * time.Second
)

func pathOverlapsLibs(dir string, libs []config.Library) bool {
	clean := filepath.Clean(dir)
	sep := string(filepath.Separator)
	for _, l := range libs {
		if strings.TrimSpace(l.Path) == "" {
			continue
		}
		root := filepath.Clean(l.Path)
		if clean == root || strings.HasPrefix(clean, root+sep) || strings.HasPrefix(root, clean+sep) {
			return true
		}
	}
	return false
}

func commonParentDir(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	split := func(p string) []string {
		p = filepath.ToSlash(filepath.Clean(p))
		p = strings.TrimPrefix(p, "/")
		if p == "" {
			return nil
		}
		return strings.Split(p, "/")
	}
	prefix := split(dirs[0])
	for _, d := range dirs[1:] {
		parts := split(d)
		n := min(len(prefix), len(parts))
		i := 0
		for i < n && prefix[i] == parts[i] {
			i++
		}
		prefix = prefix[:i]
	}
	if len(prefix) == 0 {
		return ""
	}
	return filepath.FromSlash("/" + strings.Join(prefix, "/"))
}

// defaultIncomingFolderForLibs picks <common library parent>/_incoming so a
// nested library like /Volumes/media/Videos/Kids/Movies does not hijack
// _incoming away from /Volumes/media/Videos/_incoming.
func defaultIncomingFolderForLibs(libs []config.Library) string {
	var parents []string
	for _, l := range libs {
		p := strings.TrimSpace(l.Path)
		if p == "" {
			continue
		}
		parent := filepath.Dir(filepath.Clean(p))
		if parent != "" && parent != "." && parent != string(filepath.Separator) {
			parents = append(parents, parent)
		}
	}
	if len(parents) == 0 {
		return ""
	}
	if common := commonParentDir(parents); common != "" {
		// Accept common ancestor if it is at least 2 segments deep (e.g. /Volumes/media
		// or /mnt/nas) or matches one of the library parents directly (e.g. single lib).
		depth := len(strings.Split(strings.TrimPrefix(filepath.ToSlash(common), "/"), "/"))
		isDirectParent := false
		for _, p := range parents {
			if filepath.Clean(p) == filepath.Clean(common) {
				isDirectParent = true
				break
			}
		}
		if depth >= 2 || isDirectParent {
			dir := filepath.Join(common, IncomingName)
			if !pathOverlapsLibs(dir, libs) {
				return dir
			}
		}
	}
	// Unrelated mount roots: prefer the shallowest library parent rather than
	// whichever library happens to appear first.
	best := ""
	bestDepth := 1 << 30
	for _, p := range parents {
		dir := filepath.Join(p, IncomingName)
		if pathOverlapsLibs(dir, libs) {
			continue
		}
		depth := len(strings.Split(strings.TrimPrefix(filepath.ToSlash(p), "/"), "/"))
		if best == "" || depth < bestDepth {
			best = dir
			bestDepth = depth
		}
	}
	return best
}

// incomingFolder resolves the effective incoming folder using the saved custom
// override when present, or the auto-detected common library parent otherwise.
func incomingFolder(s *Service) string {
	if s.incomingCustom {
		return s.incomingOverride
	}
	return defaultIncomingFolderForLibs(s.libs)
}

// scanFolders are the watched download folders plus _incoming. Only one level
// is created, so an unmounted NAS can't get a stray folder on the local disk.
func (s *Service) scanFolders() []string {
	folders := s.Folders()
	inc := s.IncomingDir()
	if inc == "" {
		return folders
	}
	if err := os.Mkdir(inc, 0o775); err != nil && !os.IsExist(err) {
		s.log.Warn("incoming folder unavailable", "error", err)
	}
	for _, f := range folders {
		if f == inc {
			return folders
		}
	}
	return append(folders, inc)
}

// incomingSignature fingerprints the visible files. Hidden ones are skipped,
// so a transcode writing under a hidden name causes no rescans.
func incomingSignature(root string) string {
	h := sha1.New()
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != root && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			fmt.Fprintf(h, "%s\x00%d\x00%d\n", p, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
}

// Pulse is called by an open Add page. It notices new files in _incoming and
// returns a number that changes whenever the inbox was rescanned.
func (s *Service) Pulse(ctx context.Context) int64 {
	s.lastViewed.Store(time.Now().UnixNano())
	inc := s.IncomingDir()
	if inc == "" {
		return s.revision.Load()
	}
	s.pulseMu.Lock()
	defer s.pulseMu.Unlock()
	now := time.Now()
	if now.Sub(s.pulseAt) < pulseEvery {
		return s.revision.Load()
	}
	s.pulseAt = now
	sig := incomingSignature(inc)
	if s.pulseSig == "" {
		s.pulseSig = sig
		return s.revision.Load()
	}
	if sig != s.pulseSig && now.Sub(s.pulseScan) >= incomingRescan {
		s.pulseSig, s.pulseScan = sig, now
		s.Refresh(ctx)
	}
	return s.revision.Load()
}

// linkOrCopy puts a source into staging without moving it: until the title is
// published, the original keeps its name, so no failure can lose it.
func linkOrCopy(ctx context.Context, src, dst string, size int64, onCopy func(int64)) error {
	if err := os.Link(src, dst); err != nil {
		return copyFile(ctx, src, dst, onCopy)
	}
	info, err := os.Stat(dst)
	if err != nil {
		return err
	}
	if size > 0 && info.Size() != size {
		_ = os.Remove(dst)
		return fmt.Errorf("the file changed after it was queued")
	}
	onCopy(info.Size())
	if info.Mode().Perm()&0o044 != 0o044 {
		_ = os.Chmod(dst, info.Mode().Perm()|0o044)
	}
	return nil
}

var reVolume = regexp.MustCompile(`(?i)^(.*)\.part\d+\.rar$`)

// archiveVolumes lists every file of the archive set starting at head.
func archiveVolumes(head string) ([]string, error) {
	dir := filepath.Dir(head)
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(head)
	var match func(string) bool
	if m := reVolume.FindStringSubmatch(name); m != nil {
		base := strings.ToLower(m[1])
		match = func(n string) bool {
			v := reVolume.FindStringSubmatch(n)
			return v != nil && strings.ToLower(v[1]) == base
		}
	} else if strings.EqualFold(filepath.Ext(name), ".rar") {
		base := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
		match = func(n string) bool {
			if strings.EqualFold(n, name) {
				return true
			}
			loc := reRNN.FindStringIndex(n)
			return loc != nil && strings.ToLower(n[:loc[0]]) == base
		}
	} else {
		match = func(n string) bool { return n == name }
	}
	var out []string
	for _, d := range list {
		if !d.IsDir() && match(d.Name()) {
			out = append(out, filepath.Join(dir, d.Name()))
		}
	}
	return out, nil
}

// clearIncoming removes what has safely reached the library. A plain file goes
// once its library copy is there at full size. An archive goes only if every
// video in it was imported; anything else stays and shows up for review.
func (s *Service) clearIncoming(ctx context.Context, e *entry, plan *Plan, done []stagedFile) []string {
	imported := map[string]bool{}
	for _, f := range done {
		info, err := os.Stat(filepath.Join(plan.Root, f.plan.Target))
		if err != nil || info.Size() == 0 || (f.plan.Archive == "" && info.Size() != f.plan.Size) {
			return []string{"Left in " + IncomingName + ": could not confirm " + filepath.Base(f.plan.Target)}
		}
		imported[f.plan.Source] = true
	}
	var remove []string
	archives := map[string]bool{}
	for _, f := range e.Files {
		if f.Archive != "" {
			if _, seen := archives[f.Archive]; !seen {
				archives[f.Archive] = true
			}
			archives[f.Archive] = archives[f.Archive] && imported[f.Path]
		} else if imported[f.Path] {
			remove = append(remove, filepath.Join(e.Folder, f.Path))
		}
	}
	var warnings []string
	for head, complete := range archives {
		if !complete || len(e.Problems) > 0 {
			warnings = append(warnings, "Kept archive "+filepath.Base(head))
			continue
		}
		volumes, err := archiveVolumes(filepath.Join(e.Folder, head))
		if err != nil {
			warnings = append(warnings, "Kept archive "+filepath.Base(head))
			continue
		}
		remove = append(remove, volumes...)
	}
	root := filepath.Clean(s.IncomingDir())
	for _, path := range remove {
		if !strings.HasPrefix(path, root+string(filepath.Separator)) {
			continue
		}
		if err := os.Remove(path); err != nil {
			warnings = append(warnings, "Could not remove "+filepath.Base(path)+" from "+IncomingName)
			continue
		}
		// Empty parents go too; os.Remove refuses a folder with anything left.
		for dir := filepath.Dir(path); dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}
	// If the top-level release folder inside _incoming only has tiny scene
	// sidecar metadata left (.nfo/.sfv/.srr/.diz/.nzb), remove it so imported
	// releases don't linger as 0-file ignored folders. Unknown files (like
	// notes.txt) are always kept.
	releasePath := filepath.Clean(filepath.Join(e.Folder, e.Entry))
	if strings.HasPrefix(releasePath, root+string(filepath.Separator)) {
		if info, err := os.Stat(releasePath); err == nil && info.IsDir() && incomingDirOnlySceneSidecars(releasePath) {
			_ = os.RemoveAll(releasePath)
		}
	}
	// A later file of the same name must not inherit this one's decisions.
	if !exists(filepath.Join(e.Folder, e.Entry)) {
		_, _ = s.db.ExecContext(context.WithoutCancel(ctx), `DELETE FROM organizer_choices WHERE release_id = ?`, e.ID)
	}
	return warnings
}

var sceneSidecarExts = map[string]bool{
	".nfo": true,
	".sfv": true,
	".srr": true,
	".diz": true,
	".nzb": true,
	".url": true,
}

func incomingDirOnlySceneSidecars(dir string) bool {
	ok := true
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			ok = false
			return filepath.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !sceneSidecarExts[ext] {
			ok = false
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil || info.Size() > 1<<20 {
			ok = false
			return filepath.SkipAll
		}
		return nil
	})
	return ok
}

// DeleteIncoming permanently removes a release entry from _incoming. External
// watched download folders are never touched.
func (s *Service) DeleteIncoming(ctx context.Context, id string) error {
	s.mu.RLock()
	e := s.entries[id]
	inc := s.incoming
	s.mu.RUnlock()
	if e == nil {
		return ErrNotFound
	}
	if !e.Incoming || inc == "" {
		return fmt.Errorf("only items inside %s can be deleted from disk", IncomingName)
	}
	root := filepath.Clean(inc)
	var active int
	if s.db != nil {
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM organizer_jobs WHERE release_id = ? AND status IN (?, ?)`, id, JobQueued, JobRunning).Scan(&active); err == nil && active > 0 {
			return fmt.Errorf("cannot delete while an import job is active")
		}
	}
	target := filepath.Clean(filepath.Join(e.Folder, e.Entry))
	if target == root || !strings.HasPrefix(target, root+string(filepath.Separator)) {
		return fmt.Errorf("refusing to delete path outside %s", IncomingName)
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	if s.db != nil {
		_, _ = s.db.ExecContext(context.WithoutCancel(ctx), `DELETE FROM organizer_choices WHERE release_id = ?`, id)
	}
	s.mu.Lock()
	delete(s.entries, id)
	s.revision.Add(1)
	s.mu.Unlock()
	return nil
}
