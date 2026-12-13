package organizer

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"popcorn/internal/config"
	"popcorn/internal/media"
)

// LibMovie and LibShow are what the organizer needs to know about titles that
// already exist.
type LibMovie struct {
	LibraryID string
	Title     string
	Year      int
	Dir       string
}

type LibShow struct {
	LibraryID string
	Title     string
	Year      int
	Dir       string // absolute show folder
	HasID     bool   // its tvshow.nfo has a TMDb ID
	Episodes  map[[2]int]bool
}

// Index finds existing titles by ID first; names are only a fallback, because
// local titles are often translations of the name in a release.
type Index struct {
	MoviesRoot string
	ShowsRoot  string
	Libraries  []config.Library
	libRoots   map[string]string
	moviesTMDB map[int]*LibMovie
	moviesIMDB map[string]*LibMovie
	moviesName map[string][]*LibMovie
	showsTMDB  map[int]*LibShow
	showsName  map[string]*LibShow
}

// LibraryRoot returns the configured filesystem path for a library ID.
func (idx *Index) LibraryRoot(id string) string {
	if idx == nil || id == "" {
		return ""
	}
	return idx.libRoots[id]
}

// TargetLibrary resolves the destination library ID and root path for a given
// release kind ("movie" or "tv") and optional user-chosen library ID.
func (idx *Index) TargetLibrary(kind, chosenID string) (string, string) {
	if idx == nil {
		return "", ""
	}
	wantType := "movies"
	if kind == "tv" {
		wantType = "tv"
	}
	if chosenID != "" {
		for _, l := range idx.Libraries {
			if l.ID == chosenID && l.Type == wantType {
				return l.ID, l.Path
			}
		}
	}
	for _, l := range idx.Libraries {
		if l.Type == wantType {
			return l.ID, l.Path
		}
	}
	if kind == "tv" {
		return "", idx.ShowsRoot
	}
	return "", idx.MoviesRoot
}

var reEpisodeCode = regexp.MustCompile(`S(\d{1,2})E(\d{1,4})`)

var normMap = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")

// normTitle reduces a title to letters and digits for comparison.
func normTitle(s string) string {
	s = strings.ToLower(ASCIIName(normMap.Replace(strings.ToLower(s))))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// BuildIndex reads the library. nfoPath returns a show's tvshow.nfo.
func BuildIndex(items []media.Item, libs []config.Library, nfoPath func(libraryID, show string) string) *Index {
	idx := &Index{
		Libraries:  append([]config.Library(nil), libs...),
		moviesTMDB: map[int]*LibMovie{}, moviesIMDB: map[string]*LibMovie{}, moviesName: map[string][]*LibMovie{},
		showsTMDB: map[int]*LibShow{}, showsName: map[string]*LibShow{},
	}
	roots := map[string]string{}
	for _, l := range libs {
		roots[l.ID] = l.Path
		if l.Type == "tv" && idx.ShowsRoot == "" {
			idx.ShowsRoot = l.Path
		}
		if l.Type == "movies" && idx.MoviesRoot == "" {
			idx.MoviesRoot = l.Path
		}
	}
	idx.libRoots = roots
	shows := map[string]*LibShow{}
	for _, it := range items {
		switch it.Kind {
		case "movie":
			m := &LibMovie{LibraryID: it.LibraryID, Title: it.Title, Year: it.Year, Dir: filepath.Dir(it.Path)}
			if n, _ := strconv.Atoi(it.TMDbID); n > 0 {
				idx.moviesTMDB[n] = m
			}
			if it.IMDbID != "" {
				idx.moviesIMDB[it.IMDbID] = m
			}
			names := []string{it.Title, it.OriginalTitle, strings.TrimSuffix(filepath.Base(m.Dir), " ("+strconv.Itoa(it.Year)+")")}
			for _, name := range names {
				if k := normTitle(name); k != "" {
					idx.moviesName[k] = append(idx.moviesName[k], m)
				}
			}
		case "episode":
			key := it.LibraryID + "\x00" + it.ShowTitle
			s := shows[key]
			if s == nil {
				s = &LibShow{LibraryID: it.LibraryID, Title: it.ShowTitle, Episodes: map[[2]int]bool{}}
				if rel, err := filepath.Rel(roots[it.LibraryID], it.Path); err == nil {
					s.Dir = filepath.Join(roots[it.LibraryID], strings.Split(filepath.ToSlash(rel), "/")[0])
				}
				shows[key] = s
			}
			s.Episodes[[2]int{it.SeasonNumber, it.EpisodeNumber}] = true
			// A file can hold several episodes: S02E01 S02E02.
			for _, m := range reEpisodeCode.FindAllStringSubmatch(filepath.Base(it.Path), -1) {
				sn, _ := strconv.Atoi(m[1])
				en, _ := strconv.Atoi(m[2])
				s.Episodes[[2]int{sn, en}] = true
			}
		}
	}
	reYear := regexp.MustCompile(`\((\d{4})\)$`)
	for _, s := range shows {
		if m := reYear.FindStringSubmatch(filepath.Base(s.Dir)); m != nil {
			s.Year, _ = strconv.Atoi(m[1])
		}
		idx.showsName[normTitle(s.Title)] = s
		idx.showsName[normTitle(reYear.ReplaceAllString(filepath.Base(s.Dir), ""))] = s
		if nfoPath != nil {
			if p := nfoPath(s.LibraryID, s.Title); p != "" {
				_, tmdb, _ := media.ReadNFOExternalIDs(p)
				if n, _ := strconv.Atoi(tmdb); n > 0 {
					idx.showsTMDB[n] = s
					s.HasID = true
				}
			}
		}
	}
	return idx
}

// Movie finds an existing movie by TMDb ID.
func (i *Index) Movie(tmdbID int) *LibMovie { return i.moviesTMDB[tmdbID] }

// MovieByName is the fallback when there is no match to go by.
func (i *Index) MovieByName(title string, year int) *LibMovie {
	for _, m := range i.moviesName[normTitle(title)] {
		if year == 0 || m.Year == 0 || abs(m.Year-year) <= 1 {
			return m
		}
	}
	return nil
}

// Show finds the show a confirmed TMDb ID belongs to. A name only counts for
// shows without a known ID: with one, the same name is a different show (two
// series called "The Office"), and filing episodes there would be wrong.
func (i *Index) Show(tmdbID int, names ...string) *LibShow {
	if s := i.showsTMDB[tmdbID]; s != nil {
		return s
	}
	for _, n := range names {
		if s := i.showsName[normTitle(n)]; s != nil && !s.HasID {
			return s
		}
	}
	return nil
}

// ShowByName is a hint for review only; it never decides anything.
func (i *Index) ShowByName(names ...string) *LibShow {
	for _, n := range names {
		if s := i.showsName[normTitle(n)]; s != nil {
			return s
		}
	}
	return nil
}

// ShowByID looks up a show without any name fallback.
func (i *Index) ShowByID(tmdbID int) *LibShow { return i.showsTMDB[tmdbID] }

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
