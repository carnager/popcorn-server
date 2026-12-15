package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"popcorn/internal/caramel/tmdb"
)

// Keep slow availability checks independent of playback polling.
type requestState struct {
	sync.Mutex
	retry         time.Time
	retrySession  string
	retryApproval *bool
	receipt       string
	expires       time.Time
	session       string
	selection     requestTarget
}
type requestTarget struct {
	Kind    string `json:"kind"`
	TMDB    int    `json:"tmdbId"`
	Title   string `json:"title"`
	Season  *int   `json:"season,omitempty"`
	Episode *int   `json:"episode,omitempty"`
}

func (t requestTarget) valid() bool {
	if !tmdb.ValidTitle(t.Kind+"/"+strconv.Itoa(t.TMDB)) || strings.TrimSpace(t.Title) == "" {
		return false
	}
	if t.Kind == "movie" {
		return t.Season == nil && t.Episode == nil
	}
	return t.Kind == "tv" && t.Season != nil && *t.Season > 0 && t.Episode != nil && *t.Episode >= 0
}

type requestResult struct {
	Kind    string `json:"kind"`
	TMDB    int    `json:"tmdbId"`
	Title   string `json:"title"`
	Seasons []int  `json:"seasons,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Status  string `json:"status"`
}

func (t requestTarget) matches(q requestResult) bool {
	return t.Kind == q.Kind && t.TMDB == q.TMDB && (t.Kind == "movie" || len(q.Seasons) == 1 && q.Seasons[0] == *t.Season && q.Episode == *t.Episode)
}

type availability struct {
	State       string `json:"state"`
	Quality     string `json:"quality,omitempty"`
	AutoApprove *bool  `json:"autoApprove,omitempty"`
	Partial     bool   `json:"partial,omitempty"`
	RetryAfter  int    `json:"retryAfter,omitempty"`
	Receipt     string `json:"receipt,omitempty"`
}

func (p *Popcorn) queue(ctx context.Context, token string) ([]requestResult, error) {
	rows := []requestResult{}
	err := p.call(ctx, "/api/requests?mine=1", token, nil, &rows)
	if rows == nil {
		rows = []requestResult{}
	}
	return rows, err
}
func (p *Popcorn) requestRoutes(mux *http.ServeMux, db *sql.DB) {
	handle := func(w http.ResponseWriter, r *http.Request) {
		user := current(r).ID
		if !strings.HasPrefix(user, "user-") {
			problem(w, 401, "signin")
			return
		}
		if p == nil {
			problem(w, 503, "disabled")
			return
		}
		ctx := r.Context()
		_, token, err := p.link(ctx, db, user)
		if err != nil {
			fail(w)
			return
		}
		if token == "" {
			problem(w, 403, "connect")
			return
		}
		write := func(v any) { json.NewEncoder(w).Encode(v) }
		failure := func(err error) {
			if err == pcAuth {
				problem(w, 403, "connect")
			} else {
				problem(w, 502, "offline")
			}
		}
		if r.Method == "GET" {
			rows, err := p.queue(ctx, token)
			if err != nil {
				failure(err)
				return
			}
			write(rows)
			return
		}
		v, _ := p.users.LoadOrStore(user, &pcState{})
		state := &v.(*pcState).requests
		if !state.TryLock() {
			problem(w, 429, "busy")
			return
		}
		defer state.Unlock()
		body := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		body.DisallowUnknownFields()
		if r.URL.Path == "/api/v1/popcorn/requests/check" {
			var t requestTarget
			if body.Decode(&t) != nil || !t.valid() {
				problem(w, 400, "invalid")
				return
			}
			session := string(digest(token))
			var result availability
			if wait := time.Until(state.retry); wait > 0 && state.retrySession == session {
				// A tracker cooldown applies to searches, not to the request queue.
				// Reuse only the account policy, never another title's results.
				result = availability{State: "busy", RetryAfter: int(wait.Seconds()) + 1, AutoApprove: state.retryApproval}
			} else {
				input := map[string]any{"kind": t.Kind, "tmdbId": t.TMDB}
				if t.Kind == "tv" {
					input["season"] = *t.Season
					input["episode"] = *t.Episode
				}
				code, err := p.exchange(ctx, "/api/v1/requests/availability", token, input, &result, 40*time.Second)
				if code == 429 {
					result = availability{State: "busy", RetryAfter: 30}
				} else if err != nil {
					failure(err)
					return
				}
				if result.RetryAfter > 0 {
					state.retry = time.Now().Add(time.Duration(result.RetryAfter) * time.Second)
					state.retrySession, state.retryApproval = session, result.AutoApprove
				}
			}
			result.Receipt = ""
			switch result.State {
			case "available", "filtered", "missing", "busy":
				if result.AutoApprove == nil {
					break
				}
				// Confirm only the exact check, once, on the same linked account.
				state.receipt = rand.Text()
				state.expires = time.Now().Add(5 * time.Minute)
				state.session = session
				state.selection = t
				result.Receipt = state.receipt
			}
			write(result)
			return
		}
		var confirm struct{ Receipt string }
		if body.Decode(&confirm) != nil || confirm.Receipt == "" || confirm.Receipt != state.receipt || state.session != string(digest(token)) || time.Now().After(state.expires) {
			problem(w, 409, "expired")
			return
		}
		state.receipt = ""
		t := state.selection
		input := map[string]any{"kind": t.Kind, "tmdbId": t.TMDB, "title": t.Title}
		if t.Kind == "tv" {
			input["seasons"] = []int{*t.Season}
			input["episode"] = *t.Episode
		}
		var q requestResult
		code, err := p.exchange(ctx, "/api/requests", token, input, &q, 40*time.Second)
		switch code {
		case 409:
			problem(w, 409, "conflict")
			return
		case 503:
			problem(w, 503, "unsupported")
			return
		case 401, 403:
			problem(w, 403, "connect")
			return
		case 429:
			problem(w, 429, "busy")
			return
		}
		if err == nil && t.matches(q) && q.Status != "" {
			write(map[string]any{"status": q.Status, "existing": code == 200})
			return
		}
		// A lost response is not evidence that the write failed. Never replay it.
		rows, err := p.queue(ctx, token)
		if err == nil {
			for _, row := range rows {
				if t.matches(row) && row.Status != "declined" && row.Status != "failed" && row.Status != "available" {
					write(map[string]any{"status": row.Status, "existing": true})
					return
				}
			}
		}
		problem(w, 502, "uncertain")
	}
	mux.HandleFunc("GET /api/v1/popcorn/requests", handle)
	mux.HandleFunc("POST /api/v1/popcorn/requests/check", handle)
	mux.HandleFunc("POST /api/v1/popcorn/requests", handle)
}
