package server

import (
	"context"
	"strings"
	"time"
)

// Episode IDs belong to episodes, not series. Match by indexed show ID,
// falling back to a unique monitored title only for untagged legacy rows.
func (a *App) wantedEpisodes(ctx context.Context, shows []MonitoredShow) error {
	if len(shows) == 0 {
		return nil
	}
	rows, err := a.store.DB().QueryContext(ctx, `
 SELECT m.tmdb_id,i.season_number,i.episode_number
 FROM monitored_shows m
 CROSS JOIN media_shows s ON s.tmdb_id=CAST(m.tmdb_id AS TEXT)
 CROSS JOIN media_items i INDEXED BY idx_media_show ON i.library_id=s.library_id AND i.show_title=s.show_title
 WHERE m.enabled=1 AND (m.library_id='' OR m.library_id=s.library_id) AND i.kind='episode'
 UNION
 SELECT m.tmdb_id,i.season_number,i.episode_number
 FROM monitored_shows m
 CROSS JOIN media_items i INDEXED BY idx_episode_inventory ON i.show_title=m.title COLLATE NOCASE
 LEFT JOIN media_shows s ON s.library_id=i.library_id AND s.show_title=i.show_title
 WHERE m.enabled=1 AND (m.library_id='' OR m.library_id=i.library_id) AND i.kind='episode'
 AND COALESCE(s.tmdb_id,'')=''
 AND NOT EXISTS (SELECT 1 FROM monitored_shows other WHERE other.enabled=1
 AND other.tmdb_id<>m.tmdb_id AND other.title=m.title COLLATE NOCASE
 AND (other.library_id='' OR other.library_id=i.library_id))
 ORDER BY 1,2,3`)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[int]*MonitoredShow{}
	for i := range shows {
		byID[shows[i].TMDbID] = &shows[i]
	}
	for rows.Next() {
		var id int
		var season, episode *int
		if err := rows.Scan(&id, &season, &episode); err != nil {
			return err
		}
		m := byID[id]
		if m == nil || episode == nil {
			continue
		}
		n := 0
		if season != nil {
			n = *season
		}
		if m.HaveEpisodes == nil {
			m.HaveEpisodes = make(map[int][]int)
		}
		m.HaveEpisodes[n] = append(m.HaveEpisodes[n], *episode)
	}
	return rows.Err()
}

func (a *App) populateWanted(ctx context.Context, reqs []MediaRequest, shows []MonitoredShow) error {
	if err := a.wantedEpisodes(ctx, shows); err != nil {
		return err
	}
	type target struct {
		kind  string
		id    int
		title string
		alt   *[]string
	}
	var targets []target
	ids := map[string][]int{}
	for i := range reqs {
		r := &reqs[i]
		if r.TMDbID > 0 {
			targets = append(targets, target{r.Kind, r.TMDbID, r.Title, &r.AltTitles})
		}
	}
	for i := range shows {
		m := &shows[i]
		targets = append(targets, target{"tv", m.TMDbID, m.Title, &m.AltTitles})
	}
	for _, t := range targets {
		ids[t.kind] = append(ids[t.kind], t.id)
	}
	type key struct {
		kind string
		id   int
	}
	missing := map[key]bool{}
	for kind, list := range ids {
		for _, lang := range []string{"de-DE", "en-US"} {
			cache, err := a.store.TMDbTitleTranslations(ctx, kind, lang, list)
			if err != nil {
				return err
			}
			for _, t := range targets {
				if t.kind != kind {
					continue
				}
				title := strings.TrimSpace(cache[t.id].Title)
				if title == "" {
					missing[key{kind, t.id}] = true
					continue
				}
				if strings.EqualFold(title, t.title) || len(*t.alt) > 0 && strings.EqualFold(title, (*t.alt)[0]) {
					continue
				}
				*t.alt = append(*t.alt, title)
			}
		}
	}
	if len(missing) > 0 && a.tmdbConfigured() && a.wantedRefresh.CompareAndSwap(false, true) {
		go func() {
			defer a.wantedRefresh.Store(false)
			ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
			defer cancel()
			for k := range missing {
				if ctx.Err() != nil {
					return
				}
				a.tmdbAltTitles(ctx, k.kind, k.id, "")
			}
		}()
	}
	return nil
}
