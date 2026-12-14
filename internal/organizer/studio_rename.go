package organizer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"popcorn/internal/config"
	"popcorn/internal/media"
)

// StudioRenameTemplates controls how movies and TV shows are named.
type StudioRenameTemplates struct {
	MovieFolder  string `json:"movieFolder"`  // e.g. "{title} ({year})"
	MovieFile    string `json:"movieFile"`    // e.g. "{title} ({year})"
	ShowFolder   string `json:"showFolder"`   // e.g. "{title} ({year})"
	SeasonFolder string `json:"seasonFolder"` // e.g. "Season {season}"
	EpisodeFile  string `json:"episodeFile"`  // e.g. "{title} - S{season:02d}E{episode:02d} - {epTitle}"
	ASCII        bool   `json:"ascii"`        // transliterate umlauts/accents like Popcorn's importer
}

// DefaultRenameTemplates matches Popcorn's native library naming convention.
func DefaultRenameTemplates() StudioRenameTemplates {
	return StudioRenameTemplates{
		MovieFolder:  "{title} ({year})",
		MovieFile:    "{title} ({year})",
		ShowFolder:   "{title} ({year})",
		SeasonFolder: "Season {season}",
		EpisodeFile:  "{title} - S{season:02d}E{episode:02d} - {epTitle}",
		ASCII:        true,
	}
}

// StudioRenameRequest previews or applies renames for selected IDs (or all if empty).
type StudioRenameRequest struct {
	IDs       []string              `json:"ids,omitempty"`
	Kind      string                `json:"kind,omitempty"` // "", "movie", "tv"
	Templates StudioRenameTemplates `json:"templates"`
}

// StudioRenameOp is one atomic file or directory move in a rename plan.
type StudioRenameOp struct {
	TitleID        string `json:"titleId"`
	Title          string `json:"title"`
	Kind           string `json:"kind"`   // "movie" or "tv"
	OpType         string `json:"opType"` // "dir" or "file"
	LibraryID      string `json:"libraryId"`
	OldPath        string `json:"oldPath"`
	NewPath        string `json:"newPath"`
	OldRel         string `json:"oldRel"`
	NewRel         string `json:"newRel"`
	Companions     int    `json:"companions,omitempty"`
	Conflict       string `json:"conflict,omitempty"`
	companionMoves [][2]string
}

// StudioRenamePreviewResult is returned by POST /api/studio/rename/preview.
type StudioRenamePreviewResult struct {
	Templates StudioRenameTemplates `json:"templates"`
	Ops       []StudioRenameOp      `json:"ops"`
	Total     int                   `json:"total"`
	Conflicts int                   `json:"conflicts"`
	Unchanged int                   `json:"unchanged"`
}

// StudioRenameApplyResult is returned by POST /api/studio/rename/apply.
type StudioRenameApplyResult struct {
	Renamed int               `json:"renamed"`
	Skipped int               `json:"skipped"`
	Errors  []string          `json:"errors,omitempty"`
	IDMap   map[string]string `json:"idMap,omitempty"`
}

func renameResolution(w, h int) string {
	switch {
	case h >= 2100 || w >= 3800:
		return "2160p"
	case h >= 1000 || w >= 1900:
		return "1080p"
	case h >= 700 || w >= 1200:
		return "720p"
	case h > 0:
		return "SD"
	default:
		return ""
	}
}

func sanitizeSegment(s string, ascii bool, colon string) string {
	if ascii {
		s = ASCIIName(s)
	}
	if colon == "-" {
		s = strings.ReplaceAll(s, ": ", " - ")
	}
	s = strings.ReplaceAll(s, ":", colon)
	s = strings.NewReplacer("/", " ", "\\", " ", "?", "", "*", "", "\"", "", "<", "", ">", "", "|", "").Replace(s)
	// Clean empty wrappers left behind when optional tokens like {year} or {epTitle} are empty
	s = strings.ReplaceAll(s, "()", "")
	s = strings.ReplaceAll(s, "[]", "")
	s = reSpaces.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, " .-")
	s = strings.TrimLeft(s, " .-")
	return strings.TrimSpace(s)
}

func renderTemplate(tmpl string, vars map[string]string, ascii bool, colon string) string {
	out := tmpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return sanitizeSegment(out, ascii, colon)
}

func findCompanionFiles(videoPath string) []string {
	dir := filepath.Dir(videoPath)
	ext := filepath.Ext(videoPath)
	base := strings.TrimSuffix(filepath.Base(videoPath), ext)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == filepath.Base(videoPath) {
			continue
		}
		if !strings.HasPrefix(name, base) {
			continue
		}
		rest := name[len(base):]
		// Only match companion suffixes like ".nfo", ".de.srt", "-thumb.jpg", "-poster.jpg", "-fanart.jpg"
		if strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "-") {
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out
}

func (s *Service) buildRenamePlan(ctx context.Context, req StudioRenameRequest) (StudioRenamePreviewResult, error) {
	tmpl := req.Templates
	def := DefaultRenameTemplates()
	if strings.TrimSpace(tmpl.MovieFolder) == "" {
		tmpl.MovieFolder = def.MovieFolder
	}
	if strings.TrimSpace(tmpl.MovieFile) == "" {
		tmpl.MovieFile = def.MovieFile
	}
	if strings.TrimSpace(tmpl.ShowFolder) == "" {
		tmpl.ShowFolder = def.ShowFolder
	}
	if strings.TrimSpace(tmpl.SeasonFolder) == "" {
		tmpl.SeasonFolder = def.SeasonFolder
	}
	if strings.TrimSpace(tmpl.EpisodeFile) == "" {
		tmpl.EpisodeFile = def.EpisodeFile
	}

	items, err := s.items(ctx)
	if err != nil {
		return StudioRenamePreviewResult{}, err
	}
	libs := map[string]config.Library{}
	for _, l := range s.libs {
		libs[l.ID] = l
	}
	idFilter := map[string]bool{}
	for _, id := range req.IDs {
		idFilter[id] = true
	}

	res := StudioRenamePreviewResult{Templates: tmpl, Ops: []StudioRenameOp{}}
	claimedTargets := map[string]bool{}

	// Group shows first
	type showGroup struct {
		id        string
		lib       config.Library
		dir       string
		title     string
		origTitle string
		year      int
		tmdb      string
		imdb      string
		eps       []media.Item
	}
	shows := map[string]*showGroup{}

	for _, it := range items {
		lib, ok := libs[it.LibraryID]
		if !ok {
			continue
		}
		switch it.Kind {
		case "movie":
			if req.Kind != "" && req.Kind != "movie" {
				continue
			}
			id := "m:" + strconv.FormatInt(it.ID, 10)
			if len(idFilter) > 0 && !idFilter[id] {
				continue
			}
			dir := filepath.Dir(it.Path)
			flat := filepath.Clean(dir) == filepath.Clean(lib.Path)
			yearStr := ""
			if it.Year > 0 {
				yearStr = strconv.Itoa(it.Year)
			}
			vars := map[string]string{
				"title":         it.Title,
				"originalTitle": it.OriginalTitle,
				"year":          yearStr,
				"resolution":    renameResolution(it.Width, it.Height),
				"codec":         strings.ToUpper(it.VideoCodec),
				"tmdbId":        it.TMDbID,
				"imdbId":        it.IMDbID,
			}
			newFolder := renderTemplate(tmpl.MovieFolder, vars, tmpl.ASCII, "-")
			newStem := renderTemplate(tmpl.MovieFile, vars, tmpl.ASCII, "-")
			ext := strings.ToLower(filepath.Ext(it.Path))
			targetDir := filepath.Join(lib.Path, newFolder)
			if flat {
				targetDir = lib.Path
			}
			newVideo := filepath.Join(targetDir, newStem+ext)
			if filepath.Clean(newVideo) == filepath.Clean(it.Path) && (flat || filepath.Clean(targetDir) == filepath.Clean(dir)) {
				res.Unchanged++
				continue
			}
			oldBase := strings.TrimSuffix(filepath.Base(it.Path), filepath.Ext(it.Path))
			companions := findCompanionFiles(it.Path)
			var compMoves [][2]string
			for _, c := range companions {
				suffix := filepath.Base(c)[len(oldBase):]
				compMoves = append(compMoves, [2]string{c, filepath.Join(targetDir, newStem+suffix)})
			}
			// If renaming a dedicated movie folder, record folder rename + file rename inside new folder
			if !flat && filepath.Clean(targetDir) != filepath.Clean(dir) {
				oldRel, _ := filepath.Rel(lib.Path, dir)
				newRel, _ := filepath.Rel(lib.Path, targetDir)
				op := StudioRenameOp{
					TitleID:   id,
					Title:     it.Title,
					Kind:      "movie",
					OpType:    "dir",
					LibraryID: lib.ID,
					OldPath:   dir,
					NewPath:   targetDir,
					OldRel:    filepath.ToSlash(oldRel),
					NewRel:    filepath.ToSlash(newRel),
				}
				if newFolder == "" {
					op.Conflict = "empty folder name"
				} else if claimedTargets[strings.ToLower(targetDir)] || (fileExists(targetDir) && !strings.EqualFold(dir, targetDir)) {
					op.Conflict = "target folder already exists"
				}
				if op.Conflict != "" {
					res.Conflicts++
				} else {
					claimedTargets[strings.ToLower(targetDir)] = true
				}
				res.Ops = append(res.Ops, op)
			}
			// Video file (and companions) rename
			srcVideoAfterDir := filepath.Join(targetDir, filepath.Base(it.Path))
			if filepath.Clean(srcVideoAfterDir) != filepath.Clean(newVideo) {
				oldRel, _ := filepath.Rel(lib.Path, it.Path)
				newRel, _ := filepath.Rel(lib.Path, newVideo)
				// Adjust companion source paths if dir will move first
				var adjComp [][2]string
				for _, cm := range compMoves {
					src := cm[0]
					if !flat && filepath.Clean(targetDir) != filepath.Clean(dir) {
						src = filepath.Join(targetDir, filepath.Base(cm[0]))
					}
					adjComp = append(adjComp, [2]string{src, cm[1]})
				}
				op := StudioRenameOp{
					TitleID:        id,
					Title:          it.Title,
					Kind:           "movie",
					OpType:         "file",
					LibraryID:      lib.ID,
					OldPath:        srcVideoAfterDir,
					NewPath:        newVideo,
					OldRel:         filepath.ToSlash(oldRel),
					NewRel:         filepath.ToSlash(newRel),
					Companions:     len(adjComp),
					companionMoves: adjComp,
				}
				if newStem == "" {
					op.Conflict = "empty file name"
				} else if claimedTargets[strings.ToLower(newVideo)] || (filepath.Clean(targetDir) == filepath.Clean(dir) && fileExists(newVideo) && !strings.EqualFold(it.Path, newVideo)) {
					op.Conflict = "target file already exists"
				}
				if op.Conflict != "" {
					res.Conflicts++
				} else {
					claimedTargets[strings.ToLower(newVideo)] = true
				}
				res.Ops = append(res.Ops, op)
			}

		case "episode":
			if req.Kind != "" && req.Kind != "tv" {
				continue
			}
			rel, err := filepath.Rel(lib.Path, it.Path)
			if err != nil || strings.HasPrefix(rel, "..") {
				continue
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) < 2 {
				continue
			}
			dir := filepath.Join(lib.Path, parts[0])
			id := "s:" + dir
			if len(idFilter) > 0 && !idFilter[id] {
				continue
			}
			sg := shows[dir]
			if sg == nil {
				nfoPath := filepath.Join(dir, "tvshow.nfo")
				nfo, hasNFO := readStudioNFO(nfoPath, dir, nil)
				year := 0
				if hasNFO {
					if nfo.Year > 0 {
						year = nfo.Year
					} else if y := yearOf(nfo.Premiered); y > 0 {
						year = y
					}
				}
				if year == 0 {
					if m := reFolderYear.FindStringSubmatch(parts[0]); m != nil {
						year, _ = strconv.Atoi(m[1])
					} else {
						year = ParseName(parts[0]).Year
					}
				}
				if year == 0 && it.Year > 0 {
					year = it.Year
				}
				title := it.ShowTitle
				if title == "" && hasNFO && nfo.Title != "" {
					title = nfo.Title
				}
				if title == "" {
					title = parts[0]
				}
				imdb, tmdb := nfo.IMDbID, nfo.TMDbID
				if imdb == "" && tmdb == "" {
					imdb, tmdb, _ = media.ReadNFOExternalIDs(nfoPath)
				}
				sg = &showGroup{
					id:        id,
					lib:       lib,
					dir:       dir,
					title:     title,
					origTitle: nfo.OriginalTitle,
					year:      year,
					tmdb:      tmdb,
					imdb:      imdb,
				}
				shows[dir] = sg
			}
			sg.eps = append(sg.eps, it)
		}
	}

	for _, sg := range shows {
		yearStr := ""
		if sg.year > 0 {
			yearStr = strconv.Itoa(sg.year)
		}
		showVars := map[string]string{
			"title":         sg.title,
			"originalTitle": sg.origTitle,
			"year":          yearStr,
			"tmdbId":        sg.tmdb,
			"imdbId":        sg.imdb,
		}
		newShowFolder := renderTemplate(tmpl.ShowFolder, showVars, tmpl.ASCII, " ")
		targetShowDir := filepath.Join(sg.lib.Path, newShowFolder)
		dirMoves := filepath.Clean(targetShowDir) != filepath.Clean(sg.dir)
		changedShow := false

		if dirMoves {
			oldRel, _ := filepath.Rel(sg.lib.Path, sg.dir)
			newRel, _ := filepath.Rel(sg.lib.Path, targetShowDir)
			op := StudioRenameOp{
				TitleID:   sg.id,
				Title:     sg.title,
				Kind:      "tv",
				OpType:    "dir",
				LibraryID: sg.lib.ID,
				OldPath:   sg.dir,
				NewPath:   targetShowDir,
				OldRel:    filepath.ToSlash(oldRel),
				NewRel:    filepath.ToSlash(newRel),
			}
			if newShowFolder == "" {
				op.Conflict = "empty show folder name"
			} else if claimedTargets[strings.ToLower(targetShowDir)] || (fileExists(targetShowDir) && !strings.EqualFold(sg.dir, targetShowDir)) {
				op.Conflict = "target show folder already exists"
			}
			if op.Conflict != "" {
				res.Conflicts++
			} else {
				claimedTargets[strings.ToLower(targetShowDir)] = true
			}
			res.Ops = append(res.Ops, op)
			changedShow = true
		}

		sort.Slice(sg.eps, func(i, j int) bool {
			if sg.eps[i].SeasonNumber != sg.eps[j].SeasonNumber {
				return sg.eps[i].SeasonNumber < sg.eps[j].SeasonNumber
			}
			return sg.eps[i].EpisodeNumber < sg.eps[j].EpisodeNumber
		})

		for _, ep := range sg.eps {
			seasonDirName := "Specials"
			if ep.SeasonNumber > 0 {
				seasonDirName = renderTemplate(tmpl.SeasonFolder, map[string]string{
					"season":     strconv.Itoa(ep.SeasonNumber),
					"season:02d": fmt.Sprintf("%02d", ep.SeasonNumber),
				}, tmpl.ASCII, " ")
			}
			epVars := map[string]string{
				"title":         sg.title,
				"originalTitle": sg.origTitle,
				"year":          yearStr,
				"season":        strconv.Itoa(ep.SeasonNumber),
				"season:02d":    fmt.Sprintf("%02d", ep.SeasonNumber),
				"episode":       strconv.Itoa(ep.EpisodeNumber),
				"episode:02d":   fmt.Sprintf("%02d", ep.EpisodeNumber),
				"epTitle":       ep.EpisodeTitle,
				"resolution":    renameResolution(ep.Width, ep.Height),
				"codec":         strings.ToUpper(ep.VideoCodec),
				"tmdbId":        sg.tmdb,
				"imdbId":        sg.imdb,
			}
			newEpStem := renderTemplate(tmpl.EpisodeFile, epVars, tmpl.ASCII, " ")
			ext := strings.ToLower(filepath.Ext(ep.Path))
			targetEpPath := filepath.Join(targetShowDir, seasonDirName, newEpStem+ext)

			// Source path after show dir rename (if any)
			relInsideShow, _ := filepath.Rel(sg.dir, ep.Path)
			srcAfterShow := filepath.Join(targetShowDir, relInsideShow)
			if filepath.Clean(srcAfterShow) == filepath.Clean(targetEpPath) {
				if !dirMoves {
					res.Unchanged++
				}
				continue
			}

			oldBase := strings.TrimSuffix(filepath.Base(ep.Path), filepath.Ext(ep.Path))
			var adjComp [][2]string
			for _, c := range findCompanionFiles(ep.Path) {
				relC, _ := filepath.Rel(sg.dir, c)
				srcC := filepath.Join(targetShowDir, relC)
				suffix := filepath.Base(c)[len(oldBase):]
				adjComp = append(adjComp, [2]string{srcC, filepath.Join(targetShowDir, seasonDirName, newEpStem+suffix)})
			}
			oldRel, _ := filepath.Rel(sg.lib.Path, ep.Path)
			newRel, _ := filepath.Rel(sg.lib.Path, targetEpPath)
			op := StudioRenameOp{
				TitleID:        sg.id,
				Title:          sg.title,
				Kind:           "tv",
				OpType:         "file",
				LibraryID:      sg.lib.ID,
				OldPath:        srcAfterShow,
				NewPath:        targetEpPath,
				OldRel:         filepath.ToSlash(oldRel),
				NewRel:         filepath.ToSlash(newRel),
				Companions:     len(adjComp),
				companionMoves: adjComp,
			}
			if newEpStem == "" {
				op.Conflict = "empty episode file name"
			} else if claimedTargets[strings.ToLower(targetEpPath)] || (!dirMoves && fileExists(targetEpPath) && !strings.EqualFold(ep.Path, targetEpPath)) {
				op.Conflict = "target episode file already exists"
			}
			if op.Conflict != "" {
				res.Conflicts++
			} else {
				claimedTargets[strings.ToLower(targetEpPath)] = true
			}
			res.Ops = append(res.Ops, op)
			changedShow = true
		}

		if !changedShow && len(sg.eps) == 0 {
			res.Unchanged++
		}
	}

	res.Total = len(res.Ops)
	return res, nil
}

// StudioRenamePreview computes a dry-run diff of file & folder renames.
func (s *Service) StudioRenamePreview(ctx context.Context, req StudioRenameRequest) (StudioRenamePreviewResult, error) {
	return s.buildRenamePlan(ctx, req)
}

// StudioRenameApply executes all conflict-free renames from the plan and
// triggers a scoped library rescan for affected libraries.
func (s *Service) StudioRenameApply(ctx context.Context, req StudioRenameRequest) (StudioRenameApplyResult, error) {
	plan, err := s.buildRenamePlan(ctx, req)
	if err != nil {
		return StudioRenameApplyResult{}, err
	}
	checked := map[string]bool{}
	for _, op := range plan.Ops {
		if !checked[op.TitleID] && op.Conflict == "" {
			if err := s.dropSyncedSnapshot(ctx, op.TitleID); err != nil {
				return StudioRenameApplyResult{}, err
			}
			checked[op.TitleID] = true
		}
	}
	var out StudioRenameApplyResult
	changed := map[string]map[string]bool{}
	mark := func(libID, dir string) {
		if changed[libID] == nil {
			changed[libID] = map[string]bool{}
		}
		changed[libID][dir] = true
	}

	// Track titles whose directory rename failed so we don't try to move their files under the new dir.
	failedDirTitle := map[string]bool{}
	for _, op := range plan.Ops {
		if op.Conflict != "" {
			out.Skipped++
			if op.OpType == "dir" {
				failedDirTitle[op.TitleID] = true
			}
			continue
		}
		if op.OpType == "file" && failedDirTitle[op.TitleID] {
			out.Skipped++
			continue
		}
		if op.OpType == "dir" {
			if err := os.Rename(op.OldPath, op.NewPath); err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", op.OldRel, err))
				failedDirTitle[op.TitleID] = true
				continue
			}
			out.Renamed++
			if op.Kind == "tv" && op.TitleID != "" {
				if out.IDMap == nil {
					out.IDMap = map[string]string{}
				}
				out.IDMap[op.TitleID] = "s:" + op.NewPath
			}
			mark(op.LibraryID, op.OldPath)
			mark(op.LibraryID, op.NewPath)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(op.NewPath), 0o755); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", op.OldRel, err))
			continue
		}
		if err := os.Rename(op.OldPath, op.NewPath); err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", op.OldRel, err))
			continue
		}
		for _, cm := range op.companionMoves {
			if fileExists(cm[0]) && !fileExists(cm[1]) {
				_ = os.Rename(cm[0], cm[1])
			}
		}
		// Remove old season dir if now empty
		if oldDir := filepath.Dir(op.OldPath); oldDir != filepath.Dir(op.NewPath) {
			if entries, err := os.ReadDir(oldDir); err == nil && len(entries) == 0 {
				_ = os.Remove(oldDir)
			}
		}
		out.Renamed++
		mark(op.LibraryID, filepath.Dir(op.OldPath))
		mark(op.LibraryID, filepath.Dir(op.NewPath))
	}

	if out.Renamed > 0 {
		s.InvalidateStudioCatalog()
	}
	if len(changed) > 0 {
		s.rescan(changed)
	}
	return out, nil
}
