package organizer

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PlannedFile is one file and the name it would get in the library.
type PlannedFile struct {
	Source     string `json:"source"`
	Archive    string `json:"archive,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Season     int    `json:"season"`
	Episode    int    `json:"episode"`
	EpisodeEnd int    `json:"episodeEnd,omitempty"`
	Numbered   bool   `json:"numbered"`
	Excluded   bool   `json:"excluded,omitempty"`
	Target     string `json:"target,omitempty"` // relative to Root
	State      string `json:"state"`            // new, exists, excluded, unresolved
	Note       string `json:"note,omitempty"`
}

// Plan is what adding a release would do. Building it changes nothing.
type Plan struct {
	Kind      string `json:"kind"`
	LibraryID string `json:"libraryId,omitempty"`
	Root      string `json:"root,omitempty"`
	Folder    string `json:"folder,omitempty"`
	ExistsAs string `json:"existsAs,omitempty"`
	// MaybeAs is the library folder of this match while it is unconfirmed.
	MaybeAs  string        `json:"maybeAs,omitempty"`
	Files    []PlannedFile `json:"files"`
	New      int           `json:"new"`
	Existing int           `json:"existing"`
	Unsolved int           `json:"unresolved"`
	Ready    bool          `json:"ready"`
	Blockers []string      `json:"blockers,omitempty"`
}

// Detail is one release with its plan and alternatives.
type Detail struct {
	Summary
	Folder     string      `json:"folder"`
	Choice     *Choice     `json:"choice,omitempty"`
	Candidates []Candidate `json:"candidates,omitempty"`
	Plan       Plan        `json:"plan"`
	MatchError string      `json:"matchError,omitempty"`
}

// Detail builds the review of one release.
func (s *Service) Detail(ctx context.Context, id string) (Detail, error) {
	s.mu.RLock()
	e := s.entries[id]
	idx := s.index
	var snapshot entry
	if e != nil {
		snapshot = *e
		snapshot.Files = append([]File{}, e.Files...)
	}
	s.mu.RUnlock()
	if e == nil || idx == nil {
		return Detail{}, ErrNotFound
	}
	d := Detail{Summary: snapshot.summary(), Folder: snapshot.Folder, Choice: snapshot.choice, MatchError: snapshot.MatchError}
	if s.tmdb != nil && snapshot.Kind != KindIgnored {
		kinds := []string{"movie", "tv"}
		if k := snapshot.treatedAs(); k != "" {
			kinds = []string{k}
		}
		for _, k := range kinds {
			if list, err := s.Search(ctx, k, snapshot.Title, snapshot.Year); err == nil {
				d.Candidates = append(d.Candidates, list...)
			}
		}
		sort.SliceStable(d.Candidates, func(i, j int) bool { return d.Candidates[i].Score > d.Candidates[j].Score })
		if len(d.Candidates) > 8 {
			d.Candidates = d.Candidates[:8]
		}
	}
	d.Plan = s.buildPlan(ctx, &snapshot, idx)
	return d, nil
}

func (s *Service) buildPlan(ctx context.Context, e *entry, idx *Index) Plan {
	p := Plan{Kind: e.treatedAs(), Files: []PlannedFile{}}
	base := func(f File) PlannedFile {
		return PlannedFile{Source: f.Path, Archive: f.Archive, Size: f.Size, Season: f.Season, Episode: f.Episode, EpisodeEnd: f.EpisodeEnd, Numbered: f.Numbered, Excluded: e.excluded(f.Path)}
	}
	switch {
	case e.Match == nil:
		p.Blockers = append(p.Blockers, "Choose what this is")
		for _, f := range e.Files {
			pf := base(f)
			pf.State = "unresolved"
			p.Files = append(p.Files, pf)
		}
	case p.Kind == "movie":
		s.planMovie(e, idx, &p, base)
	default:
		s.planShow(ctx, e, idx, &p, base)
	}
	for _, f := range p.Files {
		switch f.State {
		case "new":
			p.New++
		case "exists":
			p.Existing++
		case "unresolved":
			p.Unsolved++
		}
	}
	if e.Busy {
		p.Blockers = append(p.Blockers, "Still downloading")
	}
	if e.Archived {
		for _, problem := range e.Problems {
			p.Blockers = append(p.Blockers, problem)
		}
	}
	duplicate := false
	for _, f := range p.Files {
		duplicate = duplicate || strings.HasPrefix(f.Note, "Same episode as")
	}
	switch {
	case duplicate:
		p.Blockers = append(p.Blockers, "Several files for the same episode: leave the extras out")
	case p.Unsolved > 0:
		p.Blockers = append(p.Blockers, "Some files have no target yet")
	}
	if p.New == 0 && len(p.Blockers) == 0 {
		p.Blockers = append(p.Blockers, "Nothing new to add")
	}
	p.Ready = len(p.Blockers) == 0
	return p
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *Service) planMovie(e *entry, idx *Index, p *Plan, base func(File) PlannedFile) {
	chosenLib := ""
	if e.choice != nil {
		chosenLib = e.choice.LibraryID
	}
	libID, root := idx.TargetLibrary("movie", chosenLib)
	p.LibraryID = libID
	p.Root = root
	p.Folder = MovieBase(e.Match.Title, e.Match.Year)
	have := idx.Movie(e.Match.ID)
	if have != nil && !e.trusted(have.Title) {
		p.MaybeAs = have.Dir
		have = nil
	}
	if have != nil {
		p.ExistsAs = have.Dir
		if have.LibraryID != "" {
			p.LibraryID = have.LibraryID
		}
	}
	if root == "" && have == nil {
		p.Blockers = append(p.Blockers, "No movie library configured")
	}
	if !e.Match.Confident && have == nil {
		p.Blockers = append(p.Blockers, "Confirm the match first")
	}
	active := 0
	for _, f := range e.Files {
		if !e.excluded(f.Path) {
			active++
		}
	}
	if active > 1 {
		p.Blockers = append(p.Blockers, "A movie needs exactly one video: exclude the others")
	}
	for _, f := range e.Files {
		pf := base(f)
		if pf.Excluded {
			pf.State = "excluded"
			p.Files = append(p.Files, pf)
			continue
		}
		pf.Target = MovieTarget(e.Match.Title, e.Match.Year, f.Path)
		switch {
		case have != nil:
			pf.State, pf.Note = "exists", "Already in the library"
		case p.MaybeAs != "":
			pf.State, pf.Note = "exists", "In your library, if this match is right"
		case root != "" && exists(filepath.Join(root, p.Folder)):
			pf.State, pf.Note = "exists", "A folder with this name already exists"
		default:
			pf.State = "new"
		}
		p.Files = append(p.Files, pf)
	}
}

func (s *Service) planShow(ctx context.Context, e *entry, idx *Index, p *Plan, base func(File) PlannedFile) {
	chosenLib := ""
	if e.choice != nil {
		chosenLib = e.choice.LibraryID
	}
	libID, root := idx.TargetLibrary("tv", chosenLib)
	var show *LibShow
	if s := idx.ShowByID(e.Match.ID); s != nil && e.trusted(s.Title) {
		show = s
	} else if e.Match.Confident {
		show = idx.Show(e.Match.ID, e.Match.Title, e.Match.OriginalTitle, e.Title)
	} else {
		p.Blockers = append(p.Blockers, "Confirm the match first")
		if s := idx.ShowByID(e.Match.ID); s != nil {
			p.MaybeAs = s.Dir
		}
	}
	showName, folder := e.Match.Title, ShowFolder(e.Match.Title, e.Match.Year)
	if show != nil {
		// A show that exists keeps its folder, its library, and its name.
		if showRoot := idx.LibraryRoot(show.LibraryID); showRoot != "" {
			libID, root = show.LibraryID, showRoot
		}
		showName = show.Title
		folder, _ = filepath.Rel(root, show.Dir)
		p.ExistsAs = show.Dir
	}
	p.LibraryID = libID
	p.Root = root
	p.Folder = folder
	if root == "" && show == nil {
		p.Blockers = append(p.Blockers, "No TV library configured")
	}
	titles := map[int]map[int]string{}
	taken := map[string]string{}
	for _, f := range e.Files {
		pf := base(f)
		switch {
		case pf.Excluded:
			pf.State = "excluded"
		case !f.Numbered:
			pf.State, pf.Note = "unresolved", "Needs a season and episode number"
		default:
			if _, ok := titles[f.Season]; !ok {
				t, err := s.SeasonTitles(ctx, e.Match.ID, f.Season)
				if err != nil {
					t = map[int]string{}
				}
				titles[f.Season] = t
			}
			last := max(f.EpisodeEnd, f.Episode)
			var names []string
			missing := false
			have := true
			for n := f.Episode; n <= last; n++ {
				if t := titles[f.Season][n]; t != "" {
					names = append(names, t)
				} else {
					missing = true
				}
				if show == nil || !show.Episodes[[2]int{f.Season, n}] {
					have = false
				}
			}
			stem := EpisodeBase(showName, f.Season, f.Episode, f.EpisodeEnd, names)
			pf.Target = filepath.Join(folder, SeasonFolder(f.Season), stem+lowerExt(f.Path))
			code := EpisodeBase("", f.Season, f.Episode, f.EpisodeEnd, nil)
			switch {
			case have:
				pf.State, pf.Note = "exists", "Episode is already in the library"
			case taken[code] != "":
				pf.State, pf.Note = "unresolved", "Same episode as "+filepath.Base(taken[code])
			case root != "" && exists(filepath.Join(root, pf.Target)):
				pf.State, pf.Note = "exists", "A file with this name already exists"
			default:
				pf.State = "new"
				taken[code] = f.Path
				if missing {
					pf.Note = "TMDb has no title for this episode"
				}
			}
			if pf.Note == "" && e.choice != nil && e.choice.Files[f.Path].Auto == autoByNumber {
				pf.Note = "Numbered from the file name: the title differs, so check it"
			}
		}
		p.Files = append(p.Files, pf)
	}
	sort.SliceStable(p.Files, func(i, j int) bool {
		a, b := p.Files[i], p.Files[j]
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		return a.Episode < b.Episode
	})
}

func lowerExt(path string) string {
	ext := filepath.Ext(path)
	out := []byte(ext)
	for i, c := range out {
		if c >= 'A' && c <= 'Z' {
			out[i] = c + 32
		}
	}
	return string(out)
}
