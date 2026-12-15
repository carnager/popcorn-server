package organizer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"popcorn/internal/config"
	"popcorn/internal/media"
)

// A season may span folders, or share its directory with other seasons.
// Only recurse into dedicated folders. For mixed layouts scan exact files.
func seasonPaths(show string, items []media.Item, season int) []string {
	var paths []string
	seen := map[string]bool{}
	for _, it := range items {
		if it.SeasonNumber != season {
			continue
		}
		path := filepath.Dir(it.Path)
		if path == show {
			path = it.Path
		} else {
			for _, other := range items {
				if other.SeasonNumber == season {
					continue
				}
				if rel, err := filepath.Rel(path, other.Path); err == nil && filepath.IsLocal(rel) {
					path = it.Path
					break
				}
			}
		}
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	return paths
}

func (s *Service) RescanSeason(ctx context.Context, id string, season int, scan func(context.Context, config.Library, []string) error) (UpkeepState, error) {
	t, items, err := s.resolveStudioTitleLite(ctx, id)
	if err != nil {
		return UpkeepState{}, err
	}
	if t.Kind != "tv" || season < 0 {
		return UpkeepState{}, os.ErrNotExist
	}
	paths := seasonPaths(t.dir, items, season)
	if len(paths) == 0 {
		return UpkeepState{}, os.ErrNotExist
	}
	work, err := s.startTask("season-scan", false)
	if err != nil {
		return UpkeepState{}, err
	}
	label := fmt.Sprintf("%s · Season %d", t.Title, season)
	if season == 0 {
		label = t.Title + " · Specials"
	}
	s.bump(func(task *UpkeepTask) { task.Stage = "Rescanning " + label; task.Subject = label })
	initial := s.UpkeepState()
	go func() {
		err := scan(work, t.lib, paths)
		s.endTask(work, err)
	}()
	return initial, nil
}

// Keep artwork and export state from the cached show. File identity and
// technical data always come from the current library index.
func syncSeasonFiles(d *StudioTitleDetail, items []media.Item) {
	seasons := map[int]StudioSeason{}
	episodes := map[int64]StudioEpisode{}
	for _, sec := range d.Seasons {
		for _, ep := range sec.Episodes {
			episodes[ep.ID] = ep
		}
		sec.Episodes = nil
		seasons[sec.Number] = sec
	}
	for _, it := range items {
		sec := seasons[it.SeasonNumber]
		sec.Number = it.SeasonNumber
		ep, ok := episodes[it.ID]
		if !ok {
			ep = StudioEpisode{ID: it.ID, HasNFO: it.NFOPath != "", HasThumb: it.PosterPath != ""}
		}
		ep.Season, ep.Episode = it.SeasonNumber, it.EpisodeNumber
		if it.EpisodeTitle != "" {
			ep.Title = it.EpisodeTitle
		}
		ep.File = filepath.Base(it.Path)
		rel, _ := filepath.Rel(d.Title.Dir, it.Path)
		ep.RelPath = filepath.ToSlash(rel)
		if len(sec.Episodes) == 0 {
			sec.Folder = filepath.ToSlash(filepath.Dir(rel))
			if sec.Folder == "." {
				sec.Folder = ""
			}
		}
		ep.Width, ep.Height, ep.VideoCodec, ep.SizeBytes = it.Width, it.Height, it.VideoCodec, it.SizeBytes
		sec.Episodes = append(sec.Episodes, ep)
		seasons[sec.Number] = sec
	}
	d.Seasons = nil
	for _, sec := range seasons {
		if len(sec.Episodes) == 0 {
			continue
		}
		sort.Slice(sec.Episodes, func(i, j int) bool { return sec.Episodes[i].Episode < sec.Episodes[j].Episode })
		d.Seasons = append(d.Seasons, sec)
	}
	sort.Slice(d.Seasons, func(i, j int) bool { return d.Seasons[i].Number < d.Seasons[j].Number })
	d.Title.EpisodeCount = len(items)
	d.Title.SeasonCount = len(d.Seasons)
}
