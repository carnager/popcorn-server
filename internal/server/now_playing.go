package server

import (
	"net/http"
	"sort"
	"time"

	"popcorn/internal/media"
)

type activePlayback struct {
	ItemID     int64  `json:"itemId"`
	PositionMS int64  `json:"positionMs"`
	DurationMS int64  `json:"durationMs"`
	State      string `json:"state"`
	ShowTMDbID string `json:"showTmdbId,omitempty"`
}
type liveKey struct{ user, item int64 }
type liveReport struct {
	activePlayback
	library, show string
	at            time.Time
}

// Live state is ephemeral. A seek or short watch should be visible without
// moving a saved resume point or generating a history event.
func (a *App) reportLive(user int64, item media.Item, state string, position, duration int64) {
	switch state {
	case "", "start", "playing", "paused", "stopped":
	default:
		return
	}
	a.playbackMu.Lock()
	defer a.playbackMu.Unlock()
	key := liveKey{user, item.ID}
	if state == "stopped" {
		delete(a.live, key)
		return
	}
	a.expireLive()
	// Android TV heartbeats omit the state. Never revive a stopped or expired session.
	if state == "" {
		prev, ok := a.live[key]
		if !ok {
			return
		}
		state = prev.State
	}
	if a.live == nil {
		a.live = make(map[liveKey]liveReport)
	}
	a.live[key] = liveReport{activePlayback: activePlayback{ItemID: item.ID, State: state, PositionMS: max(0, position), DurationMS: max(0, duration)}, at: time.Now(), library: item.LibraryID, show: item.ShowTitle}
}
func (a *App) expireLive() {
	for key, v := range a.live {
		ttl := time.Minute
		if v.State == "paused" {
			ttl = 5 * time.Minute
		}
		if time.Since(v.at) > ttl {
			delete(a.live, key)
		}
	}
}
func (a *App) nowPlaying(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	a.playbackMu.Lock()
	a.expireLive()
	reports := []liveReport{}
	for k, v := range a.live {
		if k.user == user.ID && user.CanAccessLibrary(v.library) {
			reports = append(reports, v)
		}
	}
	a.playbackMu.Unlock()
	sort.Slice(reports, func(i, j int) bool { return reports[i].at.After(reports[j].at) })
	items := []activePlayback{}
	for _, v := range reports {
		if v.show != "" {
			_, v.ShowTMDbID, _, _ = a.store.ShowIDs(r.Context(), v.library, v.show)
		}
		items = append(items, v.activePlayback)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, 200, items)
}
