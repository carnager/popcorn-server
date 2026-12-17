package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/media"
)

// Merge saved plays after fetching the live feed. Never put personal edits
// into the Trakt cache. A delete must be visible on the next request.
func (a *App) writeHistory(w http.ResponseWriter, r *http.Request, user auth.User, resp watchHistoryResponse, limit int) {
	resp = filterHistoryForUser(user, resp)
	if !a.caramel {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	rows, err := a.store.DB().QueryContext(r.Context(), `
 SELECT id,target,watched,name FROM discovery_events e
 WHERE user=? AND (? OR imported=0)
 AND (? OR (target,watched) NOT IN (SELECT target,watched FROM discovery_progress
   WHERE user=?1 AND target IS NOT NULL))
 ORDER BY watched DESC,id DESC LIMIT ?`, user.ID, resp.Source != "trakt", resp.Source == "trakt", 2*limit)
	if err != nil {
		http.Error(w, "history unavailable", 500)
		return
	}
	defer rows.Close()
	var events []watchHistoryEntry
	for rows.Next() {
		var id int64
		var target string
		var e watchHistoryEntry
		if err := rows.Scan(&id, &target, &e.WatchedAt, &e.Title); err != nil {
			http.Error(w, "history unavailable", 500)
			return
		}
		e.ID = fmt.Sprintf("caramel:%d", id)
		e.Source = "local"
		e.Target = target
		e.Kind = "movie"
		if e.Title == "" {
			e.Title = target
		}
		if parts := strings.Split(target, "/"); len(parts) == 4 && parts[0] == "tv" {
			e.Kind = "episode"
			e.ShowTitle, _, _ = strings.Cut(e.Title, " · S")
			if !strings.Contains(e.Title, " · S") {
				e.Subtitle = "S" + parts[2] + "E" + parts[3]
			}
		}
		events = append(events, e)
	}
	if rows.Err() != nil {
		http.Error(w, "history unavailable", 500)
		return
	}
	// Never mutate the Trakt cache. A local file or an access grant can
	// change between reads, and each client can request a different limit.
	if len(events) > 0 && resp.Source != "trakt" {
		for i, e := range resp.Items {
			if parsed, err := time.Parse(time.DateTime, e.WatchedAt); err == nil {
				resp.Items[i].WatchedAt = parsed.UTC().Format(time.RFC3339)
			}
		}
	}
	merged := resp.Items
	if len(events) > 0 {
		merged = mergeHistoryEntries(events, resp.Items)
	}
	resp.Items = make([]watchHistoryEntry, 0, min(len(merged), 2*limit))
	counts := map[string]int{}
	for _, e := range merged {
		if counts[e.Kind] < limit {
			resp.Items = append(resp.Items, e)
			counts[e.Kind]++
		}
	}
	if err := a.matchHistoryItems(r.Context(), user, resp.Items); err != nil {
		http.Error(w, "history unavailable", 500)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// Match each play to an accessible copy. Episode targets carry the series
// TMDb ID, so a series in the library does not imply the episode is present.
func (a *App) matchHistoryItems(ctx context.Context, user auth.User, entries []watchHistoryEntry) error {
	targets := map[string][]string{}
	for _, e := range entries {
		if e.Item == nil && e.Target != "" {
			targets[e.Target] = strings.Split(e.Target, "/")
		}
	}
	if len(targets) == 0 {
		return nil
	}
	keys, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	rows, err := a.store.DB().QueryContext(ctx, `
    SELECT t.key,m.library_id,m.id FROM json_each(?1) t
    JOIN media_items m ON m.kind='movie' AND m.tmdb_id!='' AND m.tmdb_id=json_extract(t.value,'$[1]')
    WHERE json_extract(t.value,'$[0]')='movie'
    UNION ALL
    SELECT t.key,m.library_id,m.id FROM json_each(?1) t
    JOIN media_shows s ON s.tmdb_id=json_extract(t.value,'$[1]')
    JOIN media_items m ON m.library_id=s.library_id AND m.show_title=s.show_title
      AND m.season_number=json_extract(t.value,'$[2]') AND m.episode_number=json_extract(t.value,'$[3]')
    WHERE m.kind='episode' AND json_extract(t.value,'$[0]')='tv'
    ORDER BY 3`, string(keys))
	if err != nil {
		return err
	}
	defer rows.Close()
	ids := map[string]int64{}
	var matched []int64
	for rows.Next() {
		var target, library string
		var id int64
		if err := rows.Scan(&target, &library, &id); err != nil {
			return err
		}
		if ids[target] == 0 && user.CanAccessLibrary(library) {
			ids[target] = id
			matched = append(matched, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	items, err := a.store.ItemsByIDs(ctx, matched)
	if err != nil {
		return err
	}
	byID := map[int64]*media.Item{}
	for i := range items {
		if user.CanAccessLibrary(items[i].LibraryID) {
			byID[items[i].ID] = &items[i]
		}
	}
	for i, e := range entries {
		if e.Item == nil {
			entries[i].Item = byID[ids[e.Target]]
		}
	}
	return nil
}
