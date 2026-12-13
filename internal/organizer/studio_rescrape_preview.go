package organizer

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// StudioRescrapeFieldDiff describes one metadata field that will be added or
// changed by a Studio re-scrape.
type StudioRescrapeFieldDiff struct {
	Field  string `json:"field"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Action string `json:"action"` // "add", "change", "create"
}

// StudioRescrapeEpisodeDiff describes the changes for a single TV episode NFO.
type StudioRescrapeEpisodeDiff struct {
	Season  int                       `json:"season"`
	Episode int                       `json:"episode"`
	File    string                    `json:"file"`
	NewNFO  bool                      `json:"newNfo,omitempty"`
	Changes []StudioRescrapeFieldDiff `json:"changes"`
}

// StudioRescrapePreviewResult is returned by POST /api/studio/title/rescrape/preview.
type StudioRescrapePreviewResult struct {
	ID                string                      `json:"id"`
	TMDbID            int                         `json:"tmdbId"`
	MatchedTitle      string                      `json:"matchedTitle"`
	MatchedYear       int                         `json:"matchedYear,omitempty"`
	NewNFO            bool                        `json:"newNfo,omitempty"`
	ShowChanges       []StudioRescrapeFieldDiff   `json:"showChanges"`
	EpisodeChanges    []StudioRescrapeEpisodeDiff `json:"episodeChanges,omitempty"`
	TotalChanges      int                         `json:"totalChanges"`
	UnchangedFields   int                         `json:"unchangedFields"`
	UnchangedEpisodes int                         `json:"unchangedEpisodes,omitempty"`
}

func normDiffStr(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

func normDiffList(list []string) string {
	cleaned := make([]string, 0, len(list))
	for _, s := range list {
		if t := strings.TrimSpace(s); t != "" {
			cleaned = append(cleaned, t)
		}
	}
	return strings.Join(cleaned, ", ")
}

func addFieldDiff(out *[]StudioRescrapeFieldDiff, unchanged *int, field, before, after string) {
	b := normDiffStr(before)
	a := normDiffStr(after)
	if a == "" || b == a {
		*unchanged++
		return
	}
	action := "change"
	if b == "" {
		action = "add"
	}
	*out = append(*out, StudioRescrapeFieldDiff{
		Field:  field,
		Before: b,
		After:  a,
		Action: action,
	})
}

func formatTMDbRatingStr(val float64, votes int) string {
	if votes <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1f (%d votes)", val, votes)
}

func existingTMDbRatingStr(nfo StudioNFO) string {
	for _, r := range nfo.Ratings {
		if strings.EqualFold(r.Name, "themoviedb") || strings.EqualFold(r.Name, "tmdb") {
			return formatTMDbRatingStr(r.Value, r.Votes)
		}
	}
	return ""
}

type parsedEpisodeNFO struct {
	Title     string
	ShowTitle string
	Plot      string
	Aired     string
	Premiered string
	Runtime   int
	TMDbID    string
	Directors []string
	Writers   []string
	TMDbRate  float64
	TMDbVotes int
}

func readEpisodeNFOFields(path string) (parsedEpisodeNFO, bool) {
	data, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return parsedEpisodeNFO{}, false
	}
	var raw struct {
		Title     string   `xml:"title"`
		ShowTitle string   `xml:"showtitle"`
		Plot      string   `xml:"plot"`
		Aired     string   `xml:"aired"`
		Premiered string   `xml:"premiered"`
		Runtime   string   `xml:"runtime"`
		TMDbID    string   `xml:"tmdbid"`
		Directors []string `xml:"director"`
		Writers   []string `xml:"credits"`
		UniqueIDs []struct {
			Type  string `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"uniqueid"`
		Ratings struct {
			List []struct {
				Name  string  `xml:"name,attr"`
				Value float64 `xml:"value"`
				Votes int     `xml:"votes"`
			} `xml:"rating"`
		} `xml:"ratings"`
	}
	if err := xml.Unmarshal(data, &raw); err != nil {
		return parsedEpisodeNFO{}, false
	}
	out := parsedEpisodeNFO{
		Title:     strings.TrimSpace(raw.Title),
		ShowTitle: strings.TrimSpace(raw.ShowTitle),
		Plot:      strings.TrimSpace(raw.Plot),
		Aired:     strings.TrimSpace(raw.Aired),
		Premiered: strings.TrimSpace(raw.Premiered),
		TMDbID:    strings.TrimSpace(raw.TMDbID),
		Directors: raw.Directors,
		Writers:   raw.Writers,
	}
	if n, err := strconv.Atoi(strings.TrimSpace(raw.Runtime)); err == nil {
		out.Runtime = n
	}
	for _, u := range raw.UniqueIDs {
		if strings.EqualFold(strings.TrimSpace(u.Type), "tmdb") && strings.TrimSpace(u.Value) != "" {
			out.TMDbID = strings.TrimSpace(u.Value)
		}
	}
	for _, r := range raw.Ratings.List {
		if strings.EqualFold(r.Name, "themoviedb") || strings.EqualFold(r.Name, "tmdb") {
			out.TMDbRate = r.Value
			out.TMDbVotes = r.Votes
		}
	}
	return out, true
}

// StudioRescrapePreview computes a dry-run diff of what StudioRescrape would
// change on disk without modifying any files.
func (s *Service) StudioRescrapePreview(ctx context.Context, id string, overrideTMDbID int, sections []string) (StudioRescrapePreviewResult, error) {
	if s.tmdb == nil {
		return StudioRescrapePreviewResult{}, errors.New("TMDb is not configured")
	}
	t, _, err := s.resolveStudioTitle(ctx, id)
	if err != nil {
		return StudioRescrapePreviewResult{}, err
	}
	tmdbID := overrideTMDbID
	if tmdbID <= 0 {
		var reason string
		tmdbID, reason = s.resolveTMDb(ctx, t)
		if tmdbID <= 0 {
			if reason == "" {
				reason = "could not resolve TMDb ID"
			}
			return StudioRescrapePreviewResult{}, errors.New(reason)
		}
	}

	sec := map[string]bool{}
	for _, x := range sections {
		sec[strings.ToLower(strings.TrimSpace(x))] = true
	}
	if len(sec) == 0 {
		sec["metadata"], sec["cast"], sec["ratings"], sec["ids"], sec["episodes"] = true, true, true, true, true
	}

	curNFO, hasExisting := readStudioNFO(t.nfo, t.dir, nil)

	res := StudioRescrapePreviewResult{
		ID:          t.ID,
		TMDbID:      tmdbID,
		NewNFO:      !hasExisting,
		ShowChanges: []StudioRescrapeFieldDiff{},
	}

	if t.Kind == "movie" {
		var m tmdbMovie
		if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/movie/%d", tmdbID), url.Values{"language": {"de-DE"}, "append_to_response": {"credits,release_dates,external_ids"}}, &m); err != nil {
			return StudioRescrapePreviewResult{}, err
		}
		res.MatchedTitle = m.Title
		res.MatchedYear = yearOf(m.ReleaseDate)
		if !hasExisting {
			res.ShowChanges = append(res.ShowChanges, StudioRescrapeFieldDiff{
				Field:  "Movie NFO",
				After:  fmt.Sprintf("Create %s (%s)", filepath.Base(t.nfo), m.Title),
				Action: "create",
			})
		} else {
			if sec["metadata"] {
				cert := ""
				for _, r := range m.ReleaseDates.Results {
					if r.Country == "DE" {
						for _, d := range r.Dates {
							if c := strings.TrimSpace(d.Certification); c != "" {
								cert = c
								break
							}
						}
					}
				}
				_, directors, writers := people(m.Credits)
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Title", curNFO.Title, m.Title)
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Original title", curNFO.OriginalTitle, m.OriginalTitle)
				if y := yearOf(m.ReleaseDate); y > 0 {
					curY := ""
					if curNFO.Year > 0 {
						curY = strconv.Itoa(curNFO.Year)
					}
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Year", curY, strconv.Itoa(y))
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Premiered", curNFO.Premiered, m.ReleaseDate)
				if m.Runtime > 0 {
					curR := ""
					if curNFO.Runtime > 0 {
						curR = fmt.Sprintf("%d min", curNFO.Runtime)
					}
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Runtime", curR, fmt.Sprintf("%d min", m.Runtime))
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Tagline", curNFO.Tagline, m.Tagline)
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Plot", curNFO.Plot, m.Overview)
				if cert != "" {
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Certification", curNFO.OfficialRating, cert)
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Genres", normDiffList(curNFO.Genres), normDiffList(names(m.Genres)))
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Studios", normDiffList(curNFO.Studios), normDiffList(names(m.Companies)))
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Countries", normDiffList(curNFO.Countries), normDiffList(names(m.Countries)))
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Directors", normDiffList(curNFO.Directors), normDiffList(directors))
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Writers", normDiffList(curNFO.Writers), normDiffList(writers))
			}
			if sec["ids"] {
				imdb := m.IMDb
				if imdb == "" {
					imdb = m.External.IMDb
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "TMDb ID", curNFO.TMDbID, strconv.Itoa(m.ID))
				if imdb != "" {
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "IMDb ID", curNFO.IMDbID, imdb)
				}
			}
			if sec["ratings"] && m.VoteCount > 0 {
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "TMDb Rating", existingTMDbRatingStr(curNFO), formatTMDbRatingStr(m.VoteAverage, m.VoteCount))
			}
			if sec["cast"] {
				actors, _, _ := people(m.Credits)
				beforeNames := make([]string, 0, len(curNFO.Actors))
				for _, a := range curNFO.Actors {
					beforeNames = append(beforeNames, a.Name)
				}
				afterNames := make([]string, 0, len(actors))
				for _, a := range actors {
					afterNames = append(afterNames, a.Name)
				}
				if strings.Join(beforeNames, "|") != strings.Join(afterNames, "|") && len(actors) > 0 {
					res.ShowChanges = append(res.ShowChanges, StudioRescrapeFieldDiff{
						Field:  "Cast",
						Before: fmt.Sprintf("%d actors", len(curNFO.Actors)),
						After:  fmt.Sprintf("%d actors", len(actors)),
						Action: "change",
					})
				} else {
					res.UnchangedFields++
				}
			}
		}
	} else {
		var m tmdbShow
		if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d", tmdbID), url.Values{"language": {"de-DE"}, "append_to_response": {"credits,content_ratings,external_ids"}}, &m); err != nil {
			return StudioRescrapePreviewResult{}, err
		}
		res.MatchedTitle = m.Name
		res.MatchedYear = yearOf(m.FirstAir)
		if !hasExisting {
			res.ShowChanges = append(res.ShowChanges, StudioRescrapeFieldDiff{
				Field:  "Show NFO",
				After:  fmt.Sprintf("Create tvshow.nfo (%s)", m.Name),
				Action: "create",
			})
		} else {
			if sec["metadata"] {
				cert := ""
				for _, r := range m.ContentRating.Results {
					if r.Country == "DE" {
						cert = r.Rating
					}
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Title", curNFO.Title, m.Name)
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Original title", curNFO.OriginalTitle, m.OriginalName)
				if y := yearOf(m.FirstAir); y > 0 {
					curY := ""
					if curNFO.Year > 0 {
						curY = strconv.Itoa(curNFO.Year)
					}
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Year", curY, strconv.Itoa(y))
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Premiered", curNFO.Premiered, m.FirstAir)
				if len(m.RunTimes) > 0 && m.RunTimes[0] > 0 {
					curR := ""
					if curNFO.Runtime > 0 {
						curR = fmt.Sprintf("%d min", curNFO.Runtime)
					}
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Runtime", curR, fmt.Sprintf("%d min", m.RunTimes[0]))
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Tagline", curNFO.Tagline, m.Tagline)
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Plot", curNFO.Plot, m.Overview)
				if m.Status != "" {
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Status", curNFO.Status, m.Status)
				}
				if cert != "" {
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Certification", curNFO.OfficialRating, cert)
				}
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Genres", normDiffList(curNFO.Genres), normDiffList(names(m.Genres)))
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Studios", normDiffList(curNFO.Studios), normDiffList(names(m.Networks)))
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "Countries", normDiffList(curNFO.Countries), normDiffList(names(m.Countries)))
			}
			if sec["ids"] {
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "TMDb ID", curNFO.TMDbID, strconv.Itoa(m.ID))
				if m.External.IMDb != "" {
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "IMDb ID", curNFO.IMDbID, m.External.IMDb)
				}
				if m.External.TVDb > 0 {
					addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "TVDb ID", curNFO.TVDbID, strconv.Itoa(m.External.TVDb))
				}
			}
			if sec["ratings"] && m.VoteCount > 0 {
				addFieldDiff(&res.ShowChanges, &res.UnchangedFields, "TMDb Rating", existingTMDbRatingStr(curNFO), formatTMDbRatingStr(m.VoteAverage, m.VoteCount))
			}
			if sec["cast"] {
				actors, _, _ := people(m.Credits)
				beforeNames := make([]string, 0, len(curNFO.Actors))
				for _, a := range curNFO.Actors {
					beforeNames = append(beforeNames, a.Name)
				}
				afterNames := make([]string, 0, len(actors))
				for _, a := range actors {
					afterNames = append(afterNames, a.Name)
				}
				if strings.Join(beforeNames, "|") != strings.Join(afterNames, "|") && len(actors) > 0 {
					res.ShowChanges = append(res.ShowChanges, StudioRescrapeFieldDiff{
						Field:  "Cast",
						Before: fmt.Sprintf("%d actors", len(curNFO.Actors)),
						After:  fmt.Sprintf("%d actors", len(actors)),
						Action: "change",
					})
				} else {
					res.UnchangedFields++
				}
			}
		}

		if sec["episodes"] && len(t.episodes) > 0 {
			showTitle := strings.TrimSpace(m.Name)
			if showTitle == "" {
				showTitle = t.Title
			}
			seasonData := map[int]map[int]tmdbEpisode{}
			sortedEps := append([]episodeRef(nil), t.episodes...)
			sort.Slice(sortedEps, func(i, j int) bool {
				if sortedEps[i].season != sortedEps[j].season {
					return sortedEps[i].season < sortedEps[j].season
				}
				return sortedEps[i].episode < sortedEps[j].episode
			})
			for _, ep := range sortedEps {
				if _, loaded := seasonData[ep.season]; !loaded {
					eps, ferr := s.fetchSeasonEpisodes(ctx, tmdbID, ep.season)
					if ferr != nil {
						seasonData[ep.season] = map[int]tmdbEpisode{}
					} else {
						seasonData[ep.season] = eps
					}
				}
				epData, ok := seasonData[ep.season][ep.episode]
				if !ok {
					res.UnchangedEpisodes++
					continue
				}
				epNFO := nfoFor(ep.video)
				curEp, existsNFO := readEpisodeNFOFields(epNFO)
				if !existsNFO {
					changes := []StudioRescrapeFieldDiff{
						{Field: "Title", After: epData.Name, Action: "create"},
					}
					if strings.TrimSpace(epData.Overview) != "" {
						changes = append(changes, StudioRescrapeFieldDiff{Field: "Plot", After: epData.Overview, Action: "create"})
					}
					if epData.AirDate != "" {
						changes = append(changes, StudioRescrapeFieldDiff{Field: "Aired", After: epData.AirDate, Action: "create"})
					}
					res.EpisodeChanges = append(res.EpisodeChanges, StudioRescrapeEpisodeDiff{
						Season:  ep.season,
						Episode: ep.episode,
						File:    filepath.Base(ep.video),
						NewNFO:  true,
						Changes: changes,
					})
					continue
				}
				var epChanges []StudioRescrapeFieldDiff
				var epUnchanged int
				addFieldDiff(&epChanges, &epUnchanged, "Title", curEp.Title, epData.Name)
				addFieldDiff(&epChanges, &epUnchanged, "Show", curEp.ShowTitle, showTitle)
				addFieldDiff(&epChanges, &epUnchanged, "Plot", curEp.Plot, epData.Overview)
				addFieldDiff(&epChanges, &epUnchanged, "Aired", curEp.Aired, epData.AirDate)
				if epData.Runtime > 0 {
					curR := ""
					if curEp.Runtime > 0 {
						curR = fmt.Sprintf("%d min", curEp.Runtime)
					}
					addFieldDiff(&epChanges, &epUnchanged, "Runtime", curR, fmt.Sprintf("%d min", epData.Runtime))
				}
				directors, writers := crewNames(epData.Crew)
				if len(directors) > 0 {
					addFieldDiff(&epChanges, &epUnchanged, "Directors", normDiffList(curEp.Directors), normDiffList(directors))
				}
				if len(writers) > 0 {
					addFieldDiff(&epChanges, &epUnchanged, "Writers", normDiffList(curEp.Writers), normDiffList(writers))
				}
				if epData.ID > 0 {
					addFieldDiff(&epChanges, &epUnchanged, "TMDb ID", curEp.TMDbID, strconv.Itoa(epData.ID))
				}
				if epData.VoteCount > 0 {
					addFieldDiff(&epChanges, &epUnchanged, "TMDb Rating", formatTMDbRatingStr(curEp.TMDbRate, curEp.TMDbVotes), formatTMDbRatingStr(epData.VoteAverage, epData.VoteCount))
				}
				if len(epChanges) > 0 {
					res.EpisodeChanges = append(res.EpisodeChanges, StudioRescrapeEpisodeDiff{
						Season:  ep.season,
						Episode: ep.episode,
						File:    filepath.Base(ep.video),
						Changes: epChanges,
					})
				} else {
					res.UnchangedEpisodes++
				}
			}
		}
	}

	res.TotalChanges = len(res.ShowChanges)
	for _, ep := range res.EpisodeChanges {
		res.TotalChanges += len(ep.Changes)
	}
	return res, nil
}
