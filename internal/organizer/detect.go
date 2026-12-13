package organizer

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Release kinds.
const (
	KindMovie   = "movie"
	KindEpisode = "episode"
	KindSeason  = "season"
	KindSeries  = "series" // several seasons
	KindUnknown = "unknown"
	KindIgnored = "ignored"
)

const minVideoBytes = 40 << 20

// settleTime is how long a download must be unchanged before it counts as
// finished. A release inside this window is rechecked automatically.
var settleTime = 15 * time.Second

// File is one video of a release, on disk or inside an archive.
type File struct {
	Path       string `json:"path"`              // relative to the download folder
	Archive    string `json:"archive,omitempty"` // archive holding it, relative too
	Size       int64  `json:"size,omitempty"`
	Season     int    `json:"season"`
	Episode    int    `json:"episode"`
	EpisodeEnd int    `json:"episodeEnd,omitempty"`
	Numbered   bool   `json:"numbered"`
}

// Release is one top-level download, understood.
type Release struct {
	ID       string   `json:"id"`
	Folder   string   `json:"folder"`
	Entry    string   `json:"entry"`
	Kind     string   `json:"kind"`
	Reason   string   `json:"reason,omitempty"`
	Title    string   `json:"title"`
	Year     int      `json:"year,omitempty"`
	Seasons  []int    `json:"seasons,omitempty"`
	Files    []File   `json:"files,omitempty"`
	Archived bool     `json:"archived,omitempty"`
	Busy     bool     `json:"busy,omitempty"`
	partial  bool     // true when a .part/.!qb/etc. partial transfer file is present
	Manual   bool     `json:"manual,omitempty"`   // added by hand from outside the download folders
	Incoming bool     `json:"incoming,omitempty"` // in _incoming: leaves it when imported
	Problems []string `json:"problems,omitempty"`
	Size     int64    `json:"size"`
	ModTime  int64    `json:"modTime"`
}

// ArchiveLister reads the file names in an archive without extracting it.
type ArchiveLister interface {
	List(ctx context.Context, path string) (names []string, err error)
}

var (
	videoExts  = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".mov": true, ".ts": true, ".m2ts": true, ".wmv": true, ".webm": true, ".mpg": true, ".mpeg": true}
	partialExt = map[string]bool{".part": true, ".!qb": true, ".!ut": true, ".crdownload": true, ".aria2": true, ".tmp": true}
	reJunk     = regexp.MustCompile(`(?i)(?:^|[._ -])(sample|proof|trailer|teaser|featurette|extras?|behind.the.scenes|deleted.scenes|making.of)(?:[._ -]|$)`)
	reJunkDir  = regexp.MustCompile(`(?i)^(sample|samples|proof|proofs|subs|extras?|featurettes?)$`)
	rePartRar  = regexp.MustCompile(`(?i)\.part(\d+)\.rar$`)
	reRNN      = regexp.MustCompile(`(?i)\.r(\d{2})$`)
)

func isVideoExt(ext string) bool { return videoExts[strings.ToLower(ext)] }

func isJunk(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if reJunk.MatchString(parts[len(parts)-1]) {
		return true
	}
	for _, p := range parts[:len(parts)-1] {
		if reJunkDir.MatchString(p) {
			return true
		}
	}
	return false
}

// ReleaseID is stable across scans for the same download.
func ReleaseID(folder, entry string) string {
	sum := sha1.Sum([]byte(folder + "\x00" + entry))
	return hex.EncodeToString(sum[:8])
}

type diskFile struct {
	rel  string
	size int64
	mod  time.Time
}

// Detect reads a download folder and describes every top-level entry. It only
// reads directory listings and archive indexes.
func Detect(ctx context.Context, root string, lister ArchiveLister, now time.Time) ([]Release, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []Release
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if r, ok := detectEntry(ctx, root, entry.Name(), lister, now); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// DetectPath describes one file or folder picked by hand.
func DetectPath(ctx context.Context, path string, lister ArchiveLister, now time.Time) (Release, bool) {
	r, ok := detectEntry(ctx, filepath.Dir(path), filepath.Base(path), lister, now)
	r.Manual = true
	return r, ok
}

func detectEntry(ctx context.Context, root, name string, lister ArchiveLister, now time.Time) (Release, bool) {
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil {
		return Release{}, false
	}
	var files []diskFile
	if info.IsDir() {
		_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			files = append(files, diskFile{rel, fi.Size(), fi.ModTime()})
			return nil
		})
	} else if info.Mode().IsRegular() {
		files = append(files, diskFile{name, info.Size(), info.ModTime()})
	}
	if len(files) == 0 {
		return Release{}, false
	}
	return describe(ctx, root, name, files, lister, now), true
}

func describe(ctx context.Context, root, entry string, files []diskFile, lister ArchiveLister, now time.Time) Release {
	r := Release{ID: ReleaseID(root, entry), Folder: root, Entry: entry}
	var newest time.Time
	var names []string
	for _, f := range files {
		r.Size += f.size
		names = append(names, f.rel)
		if f.mod.After(newest) {
			newest = f.mod
		}
		if partialExt[strings.ToLower(filepath.Ext(f.rel))] {
			r.Busy = true
			r.partial = true
		}
	}
	r.ModTime = newest.Unix()
	if age := now.Sub(newest); age >= 0 && age < settleTime {
		r.Busy = true
	}
	var videos []File
	for _, f := range files {
		if isVideoExt(filepath.Ext(f.rel)) && f.size >= minVideoBytes && !isJunk(f.rel) {
			videos = append(videos, File{Path: f.rel, Size: f.size})
		}
	}
	if len(videos) == 0 {
		var locked bool
		videos, locked, r.Problems = archiveVideos(ctx, root, names, lister)
		r.Archived = len(videos) > 0
		if len(videos) == 0 {
			r.Kind, r.Reason = KindIgnored, ignoredReason(names, locked)
			r.Title = cleanTitle(entry)
			return r
		}
	}
	sort.Slice(videos, func(i, j int) bool { return videos[i].Path < videos[j].Path })
	classify(&r, videos)
	return r
}

func ignoredReason(names []string, locked bool) string {
	if locked {
		return "Archive is locked or unreadable"
	}
	count := map[string]int{}
	var hasSmallVideo bool
	for _, n := range names {
		ext := strings.ToLower(filepath.Ext(n))
		count[ext]++
		hasSmallVideo = hasSmallVideo || isVideoExt(ext)
	}
	switch {
	case count[".flac"]+count[".mp3"]+count[".m4a"] > 0:
		return "Music"
	case count[".bin"]+count[".rom"]+count[".iso"]+count[".pce"]+count[".exe"]+count[".zip"] > 0:
		return "Game or software"
	case hasSmallVideo:
		return "Only a sample or very small video"
	}
	return "No video"
}

// archiveVideos lists the first volume of every archive set.
func archiveVideos(ctx context.Context, root string, names []string, lister ArchiveLister) ([]File, bool, []string) {
	if lister == nil {
		return nil, false, nil
	}
	byDir := map[string][]string{}
	for _, n := range names {
		byDir[filepath.Dir(n)] = append(byDir[filepath.Dir(n)], n)
	}
	var out []File
	var problems []string
	locked := false
	for _, group := range byDir {
		heads, missing := archiveHeads(group)
		problems = append(problems, missing...)
		for _, head := range heads {
			inner, err := lister.List(ctx, filepath.Join(root, head))
			if err != nil {
				locked = true
				problems = append(problems, filepath.Base(head)+": locked or unreadable")
				continue
			}
			for _, name := range inner {
				if isVideoExt(filepath.Ext(name)) && !isJunk(name) {
					out = append(out, File{Path: filepath.Join(filepath.Dir(head), name), Archive: head})
				}
			}
		}
	}
	sort.Strings(problems)
	return out, locked, problems
}

// archiveHeads picks each set's first volume and reports gaps in its numbering.
func archiveHeads(names []string) (heads, problems []string) {
	parts := map[string][]int{}
	partName := map[string]string{}
	rnn := map[string][]int{}
	for _, n := range names {
		lower := strings.ToLower(n)
		if m := rePartRar.FindStringSubmatchIndex(n); m != nil {
			base := lower[:m[0]]
			v, _ := strconv.Atoi(n[m[2]:m[3]])
			parts[base] = append(parts[base], v)
			if cur, ok := partName[base]; !ok || n < cur {
				partName[base] = n
			}
			continue
		}
		if m := reRNN.FindStringSubmatchIndex(n); m != nil {
			v, _ := strconv.Atoi(n[m[2]:m[3]])
			rnn[lower[:m[0]]] = append(rnn[lower[:m[0]]], v)
			continue
		}
		switch filepath.Ext(lower) {
		case ".rar", ".zip", ".7z":
			heads = append(heads, n)
		}
	}
	for base, nums := range parts {
		heads = append(heads, partName[base])
		sort.Ints(nums)
		if nums[0] != 1 || nums[len(nums)-1] != len(nums) {
			problems = append(problems, filepath.Base(partName[base])+": volumes are missing")
		}
	}
	for base, nums := range rnn {
		sort.Ints(nums)
		if nums[0] != 0 || nums[len(nums)-1] != len(nums)-1 {
			problems = append(problems, filepath.Base(base)+": volumes are missing")
		}
	}
	sort.Strings(heads)
	return heads, problems
}

func classify(r *Release, videos []File) {
	top := ParseName(r.Entry)
	numbered := 0
	seasons := map[int]bool{}
	for i := range videos {
		v := &videos[i]
		s, e, end, _, ok := ParseEpisode(filepath.Base(v.Path))
		if !ok {
			s, e, end, _, ok = ParseEpisode(filepath.ToSlash(filepath.Dir(v.Path)))
		}
		if ok {
			v.Season, v.Episode, v.EpisodeEnd, v.Numbered = s, e, end, true
			seasons[s] = true
			numbered++
		}
	}
	r.Files = videos
	r.Title, r.Year = top.Title, top.Year
	for s := range seasons {
		r.Seasons = append(r.Seasons, s)
	}
	sort.Ints(r.Seasons)

	if numbered > 0 && float64(numbered) >= float64(len(videos))*0.6 {
		if !top.HasEpisode && !top.SeasonPack {
			// A loose file or oddly named folder: the title is in the file name.
			if inner := ParseName(filepath.Base(videos[0].Path)); inner.Title != "" {
				r.Title = inner.Title
				if inner.Year != 0 {
					r.Year = inner.Year
				}
			}
		}
		switch {
		case len(videos) == 1:
			r.Kind = KindEpisode
		case len(seasons) == 1:
			r.Kind = KindSeason
		default:
			r.Kind = KindSeries
		}
		if numbered < len(videos) {
			r.Problems = append(r.Problems, strconv.Itoa(len(videos)-numbered)+" files without an episode number")
		}
		return
	}
	if top.SeasonPack || len(videos) > 2 {
		r.Kind, r.Reason = KindUnknown, "Looks like a series, but the files have no clear episode numbers"
		return
	}
	if _, ok := FolgeNumber(r.Entry); ok {
		r.Kind, r.Reason = KindUnknown, "Numbered like an episode, without a season"
		return
	}
	if len(videos) == 2 {
		r.Kind, r.Reason = KindUnknown, "Two videos: a film in two parts, or two episodes?"
		return
	}
	if top.Year == 0 {
		r.Kind, r.Reason = KindUnknown, "No year or episode marker in the name"
		return
	}
	r.Kind = KindMovie
}
