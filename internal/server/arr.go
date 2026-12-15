package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A single worker owns dispatch. Disabled and bridge configurations do no polling.
func (a *App) restartArr() {
	a.arrMu.Lock()
	defer a.arrMu.Unlock()
	if a.arrCancel != nil {
		a.arrCancel()
		a.arrCancel = nil
	}
	all, err := a.readAllAppSettings(a.ctx)
	p := storedProviders(all)
	if err != nil || p.Provider != "arr" {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.arrCancel = cancel
	go func() {
		timer := time.NewTimer(0)
		defer timer.Stop()
		monitored := map[int]bool{}
		for {
			select {
			case <-ctx.Done():
				return
			case <-a.arrWake:
			case <-timer.C:
			}
			a.syncArr(ctx, p, monitored)
			timer.Reset(30 * time.Second)
		}
	}()
}

type arrService struct {
	arrEndpoint
	name, resource, field string
}

func (a *App) syncArr(ctx context.Context, p acquisitionProviders, monitored map[int]bool) {
	a.reconcileFulfilledRequests(ctx)
	reqs, err := a.queryMediaRequests(ctx, "active", 0, -1)
	if err != nil {
		return
	}
	sonarr := arrService{p.Sonarr, "Sonarr", "series", "tvdbId"}
	radarr := arrService{p.Radarr, "Radarr", "movie", "tmdbId"}
	for _, svc := range []arrService{sonarr, radarr} {
		if svc.URL == "" {
			continue
		}
		var tracked []MediaRequest
		for _, r := range reqs {
			if ctx.Err() != nil {
				return
			}
			if (r.Kind == "tv") != (svc.name == "Sonarr") || r.Status == reqStatusUpcoming {
				continue
			}
			if r.Status == reqStatusApproved {
				log := a.log.With("provider", svc.name, "request", r.ID)
				log.Info("submitting approved request")
				title, err := svc.submit(ctx, r, false)
				if err != nil {
					log.Warn("acquisition submission failed", "error", err)
					a.arrStatus(ctx, r, reqStatusFailed, 0, svc.name+": "+err.Error(), "")
					continue
				}
				ext := svc.name + ":" + strconv.Itoa(title.ID)
				log.Info("acquisition request linked", "externalId", ext)
				if title.hasFiles(r) {
					a.arrStatus(ctx, r, reqStatusImporting, 0, svc.name+" · Waiting for library scan", ext)
					continue
				}
				a.arrStatus(ctx, r, reqStatusSearching, 0, svc.name+" · Waiting for a release", ext)
				continue
			}
			if strings.HasPrefix(r.ExternalID, svc.name+":") {
				tracked = append(tracked, r)
			}
		}
		if len(tracked) > 0 {
			a.syncArrQueue(ctx, svc, tracked)
		}
	}
	if !p.SyncMonitored || sonarr.URL == "" {
		return
	}
	shows, err := a.listMonitoredShows(ctx, true)
	if err != nil {
		return
	}
	for _, show := range shows {
		if ctx.Err() != nil {
			return
		}
		if show.TVDbID <= 0 || monitored[show.TVDbID] {
			continue
		}
		_, err := sonarr.submit(ctx, MediaRequest{Kind: "tv", TVDbID: show.TVDbID}, true)
		if err != nil {
			a.log.Warn("Sonarr monitoring sync failed", "tvdb", show.TVDbID, "error", err)
			continue
		}
		monitored[show.TVDbID] = true
	}
}

func (a *App) arrStatus(ctx context.Context, r MediaRequest, status string, progress float64, message, ext string) {
	if r.Status == status && r.Progress == progress && r.StatusMessage == message && r.ExternalID == ext {
		return
	}
	_, err := a.store.DB().ExecContext(ctx, `UPDATE media_requests SET status=?,progress=?,status_message=?,external_id=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND status=? AND external_id=?`, status, progress, message, ext, r.ID, r.Status, r.ExternalID)
	if err != nil {
		a.log.Warn("could not update acquisition status", "request", r.ID, "error", err)
	}
}

type arrSeason struct {
	SeasonNumber int
	Statistics   struct{ EpisodeFileCount int }
}
type arrTitle struct {
	ID         int
	TVDbID     int
	TMDbID     int
	HasFile    bool
	Seasons    []arrSeason
	Statistics struct{ EpisodeFileCount int }
}

func (title arrTitle) hasFiles(r MediaRequest) bool {
	if r.Kind == "movie" {
		return title.HasFile
	}
	if len(r.Seasons) == 0 {
		return title.Statistics.EpisodeFileCount > 0
	}
	for _, n := range r.Seasons {
		if !slices.ContainsFunc(title.Seasons, func(s arrSeason) bool { return s.SeasonNumber == n && s.Statistics.EpisodeFileCount > 0 }) {
			return false
		}
	}
	return true
}

func (s arrService) submit(ctx context.Context, r MediaRequest, future bool) (arrTitle, error) {
	id, prefix := r.TMDbID, "tmdb:"
	if r.Kind == "tv" {
		id, prefix = r.TVDbID, "tvdb:"
	}
	if id <= 0 {
		return arrTitle{}, fmt.Errorf("missing %s", s.field)
	}
	number := strconv.Itoa(id)
	var existing []arrTitle
	if err := s.call(ctx, s.resource+"?"+s.field+"="+number, nil, &existing); err != nil {
		return arrTitle{}, err
	}
	if len(existing) > 0 {
		title := existing[0]
		if title.ID <= 0 || (r.Kind == "tv" && title.TVDbID != id) || (r.Kind == "movie" && title.TMDbID != id) {
			return arrTitle{}, errors.New("invalid title response")
		}
		if future || title.hasFiles(r) {
			return title, nil
		}
		// Existing library paths, profiles and monitoring choices belong to the user.
		// Search only the requested scope, once per approval.
		command := map[string]any{"name": "MoviesSearch", "movieIds": []int{title.ID}}
		if r.Kind == "tv" {
			if len(r.Seasons) > 0 {
				for _, season := range r.Seasons {
					if err := s.call(ctx, "command", map[string]any{"name": "SeasonSearch", "seriesId": title.ID, "seasonNumber": season}, nil); err != nil {
						return arrTitle{}, err
					}
				}
				return title, nil
			}
			command = map[string]any{"name": "SeriesSearch", "seriesId": title.ID}
		}
		return title, s.call(ctx, "command", command, nil)
	}
	var results []map[string]any
	if err := s.call(ctx, s.resource+"/lookup?term="+url.QueryEscape(prefix+number), nil, &results); err != nil {
		return arrTitle{}, err
	}
	for _, item := range results {
		if item[s.field] != float64(id) {
			continue
		}
		delete(item, "id")
		delete(item, "path")
		item["rootFolderPath"] = s.RootFolder
		item["qualityProfileId"] = s.QualityProfileID
		item["monitored"] = true
		if r.Kind == "tv" {
			item["seasonFolder"] = true
			options := map[string]any{"monitor": "all", "searchForMissingEpisodes": !future}
			if future {
				options["monitor"] = "future"
			} else if len(r.Seasons) > 0 {
				options["monitor"] = "skip"
				item["monitorNewItems"] = "none"
				seasons, _ := item["seasons"].([]any)
				found := map[int]bool{}
				for _, v := range seasons {
					season, ok := v.(map[string]any)
					if !ok {
						continue
					}
					n, ok := season["seasonNumber"].(float64)
					if !ok {
						continue
					}
					season["monitored"] = slices.Contains(r.Seasons, int(n))
					found[int(n)] = true
				}
				for _, n := range r.Seasons {
					if !found[n] {
						return arrTitle{}, fmt.Errorf("season %d missing from TVDB listing", n)
					}
				}
			}
			item["addOptions"] = options
		} else {
			item["minimumAvailability"] = "released"
			item["addOptions"] = map[string]bool{"searchForMovie": true}
		}
		var added arrTitle
		if err := s.call(ctx, s.resource, item, &added); err != nil {
			return arrTitle{}, err
		}
		if added.ID <= 0 {
			return arrTitle{}, errors.New("missing added title ID")
		}
		return added, nil
	}
	return arrTitle{}, errors.New("no exact match for " + prefix + number)
}

type arrQueueItem struct {
	SeriesID, MovieID            int
	Size, SizeLeft               float64
	Status, TrackedDownloadState string
	Episode                      struct{ SeasonNumber int }
}

func (a *App) syncArrQueue(ctx context.Context, s arrService, reqs []MediaRequest) {
	byID := map[int][]arrQueueItem{}
	for page := 1; ; page++ {
		var q struct {
			Records      []arrQueueItem
			TotalRecords int
		}
		path := fmt.Sprintf("queue?page=%d&pageSize=200&includeEpisode=true", page)
		if err := s.call(ctx, path, nil, &q); err != nil {
			for _, r := range reqs {
				a.arrStatus(ctx, r, r.Status, r.Progress, s.name+" · "+err.Error()+" · Retrying", r.ExternalID)
			}
			return
		}
		for _, item := range q.Records {
			id := item.SeriesID
			if s.name == "Radarr" {
				id = item.MovieID
			}
			byID[id] = append(byID[id], item)
		}
		if len(q.Records) == 0 || page*200 >= q.TotalRecords {
			break
		}
	}
	for _, r := range reqs {
		id, err := strconv.Atoi(strings.TrimPrefix(r.ExternalID, s.name+":"))
		if err != nil || id <= 0 {
			continue
		}
		status, message := reqStatusSearching, "Waiting for a release"
		var total, left, pct float64
		for _, item := range byID[id] {
			if len(r.Seasons) > 0 && !slices.Contains(r.Seasons, item.Episode.SeasonNumber) {
				continue
			}
			if strings.EqualFold(item.Status, "failed") || strings.EqualFold(item.TrackedDownloadState, "importBlocked") {
				status, message = reqStatusFailed, "Check the queue in "+s.name
				break
			}
			total += item.Size
			left += item.SizeLeft
			if strings.EqualFold(item.Status, "completed") {
				if status != reqStatusDownloading {
					status, message = reqStatusImporting, "Importing"
				}
			} else {
				status, message = reqStatusDownloading, item.Status
			}
		}
		if total > 0 {
			pct = min(100, max(0, 100*(total-left)/total))
		}
		// Check a title only when its download leaves the queue. Waiting for
		// a release or a library scan should cost one queue read per service.
		if status == reqStatusSearching {
			if r.Status == reqStatusImporting && strings.HasSuffix(r.StatusMessage, "Waiting for library scan") {
				status, message = reqStatusImporting, "Waiting for library scan"
			} else if r.Status == reqStatusDownloading || r.Status == reqStatusImporting {
				var title arrTitle
				if err := s.call(ctx, s.resource+"/"+strconv.Itoa(id), nil, &title); err != nil {
					status, message = r.Status, err.Error()+" · Retrying"
				} else if title.hasFiles(r) {
					status, message = reqStatusImporting, "Waiting for library scan"
				}
			}
		}
		a.arrStatus(ctx, r, status, pct, s.name+" · "+message, r.ExternalID)
	}
}
