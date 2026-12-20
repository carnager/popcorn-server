package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Reports may finish out of order. Completion belongs to this play only,
// independent of prior watches and manual changes to the resume point.
func (a *App) recordPlayback(ctx context.Context, user int64, v liveReport, completed bool) {
	_, err := a.store.DB().ExecContext(ctx, `
 INSERT INTO playback_sessions(user_id,item_id,started_ns,last_ns,position_ms,duration_ms,completed)
 VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(user_id,item_id,started_ns) DO UPDATE SET
 position_ms=CASE WHEN excluded.last_ns >= last_ns THEN excluded.position_ms ELSE position_ms END,
 duration_ms=CASE WHEN excluded.last_ns >= last_ns THEN excluded.duration_ms ELSE duration_ms END,
 last_ns=MAX(last_ns,excluded.last_ns), completed=MAX(completed,excluded.completed)`,
		user, v.ItemID, v.started.UnixNano(), v.at.UnixNano(), v.PositionMS, v.DurationMS, completed)
	if err != nil {
		a.log.Warn("record playback session", "error", err)
	}
}

type playbackEntry struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	Title      string `json:"title"`
	Library    string `json:"library"`
	StartedAt  string `json:"startedAt"`
	LastAt     string `json:"lastAt"`
	State      string `json:"state"`
	PositionMS int64  `json:"positionMs"`
	DurationMS int64  `json:"durationMs"`
	Completed  bool   `json:"completed"`
}

type playbackPage struct {
	Sessions []playbackEntry `json:"sessions"`
	More     bool            `json:"more"`
}

func (a *App) studioPlayback(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	query := `SELECT p.id,p.user_id,p.item_id,u.username,
 CASE WHEN m.kind='episode' AND m.show_title!='' AND instr(m.title,m.show_title)=0
 THEN printf('%s - S%02dE%02d - %s',m.show_title,m.season_number,m.episode_number,m.title)
 ELSE m.title END,m.library_id,
 p.started_ns,p.last_ns,p.position_ms,p.duration_ms,p.completed
 FROM playback_sessions p JOIN users u ON u.id=p.user_id JOIN media_items m ON m.id=p.item_id WHERE 1=1`
	var args []any
	if raw := r.URL.Query().Get("before"); raw != "" {
		before, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || before <= 0 {
			http.Error(w, "invalid before", 400)
			return
		}
		query += " AND p.id < ?"
		args = append(args, before)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		query += " AND (instr(searchnorm(u.username),searchnorm(?))>0 OR instr(searchnorm(coalesce(m.show_title,'') || ' ' || m.title),searchnorm(?))>0)"
		args = append(args, q, q)
	}
	rows, err := a.store.DB().QueryContext(r.Context(), query+" ORDER BY p.id DESC LIMIT 51", args...)
	if err != nil {
		http.Error(w, "could not load playback", 500)
		return
	}
	defer rows.Close()
	page := playbackPage{Sessions: []playbackEntry{}}
	a.playbackMu.Lock()
	a.expireLive()
	active := make(map[liveKey]liveReport, len(a.live))
	for k, v := range a.live {
		active[k] = v
	}
	a.playbackMu.Unlock()
	for rows.Next() {
		if len(page.Sessions) == 50 {
			page.More = true
			break
		}
		var v playbackEntry
		var key liveKey
		var start, last int64
		if err := rows.Scan(&v.ID, &key.user, &key.item, &v.Username, &v.Title, &v.Library, &start, &last, &v.PositionMS, &v.DurationMS, &v.Completed); err != nil {
			http.Error(w, "could not read playback", 500)
			return
		}
		v.StartedAt = time.Unix(0, start).UTC().Format(time.RFC3339Nano)
		v.LastAt = time.Unix(0, last).UTC().Format(time.RFC3339Nano)
		v.State = "ended"
		if live, ok := active[key]; ok && live.started.UnixNano() == start {
			v.State = live.State
		}
		page.Sessions = append(page.Sessions, v)
	}
	if rows.Err() != nil {
		http.Error(w, "could not read playback", 500)
		return
	}
	writeJSON(w, 200, page)
}
