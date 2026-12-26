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
	at, started   time.Time
	scrobbled     string // the state last sent to Trakt
}

// Keep one session per user and item. Return a snapshot so SQLite writes
// never hold the live playback lock.
func (a *App) reportLive(user int64, item media.Item, state string, position, duration int64) (liveReport, bool) {
	switch state {
	case "", "start", "playing", "paused", "stopped":
	default:
		return liveReport{}, false
	}
	a.playbackMu.Lock()
	defer a.playbackMu.Unlock()
	a.expireLive()
	key := liveKey{user, item.ID}
	prev, ok := a.live[key]
	// Late Android TV heartbeats and repeated stops must not create sessions.
	if !ok && (state == "" || state == "stopped") {
		return liveReport{}, false
	}
	if state == "" {
		state = prev.State
	}
	now := time.Now()
	started := prev.started
	if !ok {
		started = now
	}
	report := liveReport{
		activePlayback: activePlayback{ItemID: item.ID, State: state, PositionMS: max(0, position), DurationMS: max(0, duration)},
		at:             now, started: started, library: item.LibraryID, show: item.ShowTitle, scrobbled: prev.scrobbled,
	}
	if state == "stopped" {
		delete(a.live, key)
	} else {
		if a.live == nil {
			a.live = make(map[liveKey]liveReport)
		}
		a.live[key] = report
	}
	return report, true
}

// scrobbleState returns the state to send to Trakt for a progress report.
// Heartbeats without a state repeat the current one, which only matters when
// the report that named it came too early to count.
func (a *App) scrobbleState(user, item int64, state string) (string, bool) {
	a.playbackMu.Lock()
	defer a.playbackMu.Unlock()
	key := liveKey{user, item}
	live, ok := a.live[key]
	if state == "" {
		if !ok || live.State == live.scrobbled {
			return "", false
		}
		state = live.State
	}
	if ok {
		live.scrobbled = state
		a.live[key] = live
	}
	return state, true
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
