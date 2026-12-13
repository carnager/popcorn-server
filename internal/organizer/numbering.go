package organizer

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// How a file got its automatic episode number.
const (
	autoByTitle  = "title"
	autoByNumber = "number"
)

var (
	leadingNumber  = regexp.MustCompile(`(?i)^(?:(?:episode|folge|teil|ep|e)[ ._-]*)?(\d{1,4})(?:[ ._-]+(.+))?$`)
	seasonFolder   = regexp.MustCompile(`(?i)(?:season|staffel)[ ._-]*(\d{1,2})`)
	genericEpisode = regexp.MustCompile(`(?i)^(?:episode|folge)\s*\d+$`)
)

// tvEpisode is one regular episode as TMDb lists it.
type tvEpisode struct {
	Season, Number int
	Titles         []string
}

// showEpisodes lists a show's regular episodes in order, specials left out.
func (s *Service) showEpisodes(ctx context.Context, id int) ([]tvEpisode, error) {
	if s.tmdb == nil {
		return nil, fmt.Errorf("TMDb is not configured")
	}
	var seasons []int
	err := s.cached(ctx, fmt.Sprintf("seasons:%d", id), &seasons, func() (any, error) {
		var res struct {
			Seasons []struct {
				Number int `json:"season_number"`
			} `json:"seasons"`
		}
		if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d", id), nil, &res); err != nil {
			return nil, err
		}
		out := []int{}
		for _, n := range res.Seasons {
			if n.Number > 0 {
				out = append(out, n.Number)
			}
		}
		sort.Ints(out)
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	var eps []tvEpisode
	for _, season := range seasons {
		german, err := s.SeasonTitles(ctx, id, season)
		if err != nil {
			return nil, err
		}
		numbers := make([]int, 0, len(german))
		for n := range german {
			numbers = append(numbers, n)
		}
		sort.Ints(numbers)
		for _, n := range numbers {
			eps = append(eps, tvEpisode{Season: season, Number: n, Titles: []string{german[n]}})
		}
	}
	return eps, nil
}

func normalTitle(s string) string { return strings.Join(tokens(s), " ") }

// assignEpisodes numbers files that have none. A matching episode title wins;
// otherwise a leading number counts within the folder's season, or through the
// whole show. A slot two files want stays open, because guessing there could
// file an episode under the wrong number.
func assignEpisodes(files []File, eps []tvEpisode, skip func(string) bool) map[string]FileChoice {
	byTitle := map[string][]int{}
	bySlot := map[[2]int]int{}
	for i, ep := range eps {
		bySlot[[2]int{ep.Season, ep.Number}] = i
		for _, t := range ep.Titles {
			if n := normalTitle(t); n != "" && !genericEpisode.MatchString(strings.TrimSpace(t)) {
				byTitle[n] = append(byTitle[n], i)
			}
		}
	}
	taken := map[int]bool{}
	for _, f := range files {
		if f.Numbered && !skip(f.Path) {
			for n := f.Episode; n <= max(f.EpisodeEnd, f.Episode); n++ {
				if i, ok := bySlot[[2]int{f.Season, n}]; ok {
					taken[i] = true
				}
			}
		}
	}
	type wish struct {
		path, how string
		slot      int
	}
	var wishes []wish
	for _, f := range files {
		if f.Numbered || skip(f.Path) {
			continue
		}
		stem := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
		number, rest := 0, stem
		if m := leadingNumber.FindStringSubmatch(stem); m != nil {
			number, _ = strconv.Atoi(m[1])
			rest = m[2]
		}
		hint := 0
		if m := seasonFolder.FindStringSubmatch(filepath.Base(filepath.Dir(f.Path))); m != nil {
			hint, _ = strconv.Atoi(m[1])
		}
		byNumber := -1
		if number > 0 {
			if hint > 0 {
				if i, ok := bySlot[[2]int{hint, number}]; ok {
					byNumber = i
				}
			} else if number <= len(eps) {
				byNumber = number - 1
			}
		}
		named := byTitle[normalTitle(rest)]
		if hint > 0 {
			var inSeason []int
			for _, i := range named {
				if eps[i].Season == hint {
					inSeason = append(inSeason, i)
				}
			}
			named = inSeason
		}
		switch {
		case len(named) == 1:
			wishes = append(wishes, wish{f.Path, autoByTitle, named[0]})
		case len(named) > 1 && byNumber >= 0 && containsInt(named, byNumber):
			wishes = append(wishes, wish{f.Path, autoByTitle, byNumber})
		case len(named) == 0 && byNumber >= 0:
			wishes = append(wishes, wish{f.Path, autoByNumber, byNumber})
		}
	}
	wanted := map[int]int{}
	for _, w := range wishes {
		wanted[w.slot]++
	}
	out := map[string]FileChoice{}
	for _, w := range wishes {
		if wanted[w.slot] > 1 || taken[w.slot] {
			continue
		}
		season, episode := eps[w.slot].Season, eps[w.slot].Number
		out[w.path] = FileChoice{Season: &season, Episode: &episode, Auto: w.how}
	}
	return out
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// stripAutoNumbers forgets numbers that were derived from another match.
func stripAutoNumbers(c *Choice) {
	for path, f := range c.Files {
		if f.Auto == "" {
			continue
		}
		if f.Excluded {
			c.Files[path] = FileChoice{Excluded: true}
		} else {
			delete(c.Files, path)
		}
	}
}

func (s *Service) saveChoice(ctx context.Context, id string, choice *Choice) error {
	data, err := json.Marshal(choice)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO organizer_choices(release_id, choice_json, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(release_id) DO UPDATE SET choice_json = excluded.choice_json, updated_at = CURRENT_TIMESTAMP`, id, string(data))
	return err
}

// autoNumber fills in what it can for a confirmed show. A failed lookup just
// leaves the fields empty for the user.
func (s *Service) autoNumber(ctx context.Context, id string, e *entry, choice *Choice, showID int) {
	eps, err := s.showEpisodes(ctx, showID)
	if err != nil || len(eps) == 0 {
		return
	}
	s.mu.RLock()
	files := append([]File{}, e.Files...)
	excluded := map[string]bool{}
	for p, fc := range choice.Files {
		if fc.Excluded {
			excluded[p] = true
		}
	}
	s.mu.RUnlock()
	found := assignEpisodes(files, eps, func(p string) bool { return excluded[p] })
	if len(found) == 0 {
		return
	}
	s.mu.Lock()
	if choice.Files == nil {
		choice.Files = map[string]FileChoice{}
	}
	for path, f := range found {
		choice.Files[path] = f
	}
	choiceCopy := *choice
	filesCopy := make(map[string]FileChoice, len(choice.Files))
	for k, v := range choice.Files {
		filesCopy[k] = v
	}
	choiceCopy.Files = filesCopy
	s.mu.Unlock()
	if s.saveChoice(ctx, id, &choiceCopy) != nil {
		return
	}
	s.mu.Lock()
	applyFileChoices(e)
	s.mu.Unlock()
}

// BatchFailure is one release a batch action could not handle.
type BatchFailure struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Error string `json:"error"`
}

// BatchResult says how a batch action went.
type BatchResult struct {
	Done   int            `json:"done"`
	Failed []BatchFailure `json:"failed"`
}

// Batch applies one action to several releases: import, confirm, skip or
// unskip. One release failing does not stop the others.
func (s *Service) Batch(ctx context.Context, action string, ids []string) (BatchResult, error) {
	var one func(string) error
	switch action {
	case "import":
		one = func(id string) error { _, err := s.Import(ctx, id); return err }
	case "confirm":
		one = func(id string) error { return s.confirm(ctx, id) }
	case "skip":
		one = func(id string) error { return s.setSkip(ctx, id, true) }
	case "unskip":
		one = func(id string) error { return s.setSkip(ctx, id, false) }
	case "delete":
		one = func(id string) error { return s.DeleteIncoming(ctx, id) }
	default:
		return BatchResult{}, fmt.Errorf("unknown action")
	}
	out := BatchResult{Failed: []BatchFailure{}}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if err := one(id); err != nil {
			title := id
			s.mu.RLock()
			if e := s.entries[id]; e != nil {
				title = e.Entry
			}
			s.mu.RUnlock()
			out.Failed = append(out.Failed, BatchFailure{ID: id, Title: title, Error: err.Error()})
			continue
		}
		out.Done++
	}
	return out, nil
}

func copyChoice(c *Choice) *Choice {
	out := &Choice{}
	if c == nil {
		return out
	}
	*out = *c
	out.Files = make(map[string]FileChoice, len(c.Files))
	for k, v := range c.Files {
		out.Files[k] = v
	}
	return out
}

func (s *Service) confirm(ctx context.Context, id string) error {
	s.mu.RLock()
	e := s.entries[id]
	var next *Choice
	if e != nil && e.Match != nil {
		next = copyChoice(e.choice)
		next.Kind, next.TMDbID = e.Match.Kind, e.Match.ID
	}
	found := e != nil
	s.mu.RUnlock()
	if !found {
		return ErrNotFound
	}
	if next == nil {
		return fmt.Errorf("no match to confirm")
	}
	return s.SetChoice(ctx, id, next)
}

func (s *Service) setSkip(ctx context.Context, id string, skip bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entries[id]
	if e == nil {
		return ErrNotFound
	}
	next := copyChoice(e.choice)
	next.Skip = skip
	if err := s.saveChoice(ctx, id, next); err != nil {
		return err
	}
	e.choice = next
	if s.index != nil {
		e.judge(s.index)
	}
	return nil
}
