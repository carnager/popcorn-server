package server

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"popcorn/internal/auth"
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
		e.Kind = "movie"
		if e.Title == "" {
			e.Title = target
		}
		if parts := strings.Split(target, "/"); len(parts) == 4 && parts[0] == "tv" {
			e.Kind = "episode"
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
	if len(events) > 0 {
		for i, e := range resp.Items {
			if parsed, err := time.Parse(time.DateTime, e.WatchedAt); err == nil {
				resp.Items[i].WatchedAt = parsed.UTC().Format(time.RFC3339)
			}
		}
		merged := mergeHistoryEntries(events, resp.Items)
		resp.Items = make([]watchHistoryEntry, 0, len(merged))
		counts := map[string]int{}
		for _, e := range merged {
			if counts[e.Kind] < limit {
				resp.Items = append(resp.Items, e)
				counts[e.Kind]++
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
