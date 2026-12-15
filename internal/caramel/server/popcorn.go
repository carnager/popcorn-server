package server

import (
	"bytes"
	"context"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"popcorn/internal/caramel/tmdb"
)

const popcornSchema = `
CREATE TABLE IF NOT EXISTS popcorn_links(user TEXT PRIMARY KEY, server TEXT NOT NULL, name TEXT NOT NULL, token BLOB NOT NULL);
`

type Popcorn struct {
	session SessionLookup
	base    string
	box     cipher.AEAD
	client  http.Client
	users   sync.Map
}
type pcState struct {
	sync.Mutex
	last     map[int64]pcProgress
	requests requestState
}
type pcProgress struct {
	ItemID   int64  `json:"itemId"`
	Position int64  `json:"positionMs"`
	Duration int64  `json:"durationMs"`
	State    string `json:"state"`
	ShowID   string `json:"showTmdbId"`
	Updated  string `json:"updatedAt"`
}
type pcActor struct {
	Name string `json:"name"`
	Role string `json:"role"`
}
type pcTitle struct {
	Title        string    `json:"title"`
	Show         string    `json:"showTitle"`
	EpisodeTitle string    `json:"episodeTitle"`
	Season       int       `json:"seasonNumber"`
	Episode      int       `json:"episodeNumber"`
	Kind         string    `json:"kind"`
	TMDB         string    `json:"tmdbId,omitempty"`
	Directors    string    `json:"directors"`
	Actors       []pcActor `json:"actors"`
}
type playing struct {
	pcTitle
	State    string `json:"state"`
	Position int64  `json:"positionMs"`
	Duration int64  `json:"durationMs"`
}

var pcOffline = errors.New("popcornd unavailable")
var pcAuth = errors.New("popcornd sign-in required")

func NewPopcorn(base, keyPath string) (*Popcorn, error) {
	if base == "" {
		return nil, nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("invalid POPCORND_URL")
	}
	box, err := tokenBox(keyPath)
	if err != nil {
		return nil, err
	}
	return &Popcorn{base: strings.TrimRight(base, "/"), box: box, client: http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (p *Popcorn) call(ctx context.Context, path, token string, input, out any) error {
	_, err := p.exchange(ctx, path, token, input, out, p.client.Timeout)
	return err
}
func (p *Popcorn) exchange(ctx context.Context, path, token string, input, out any, timeout time.Duration) (int, error) {
	method := http.MethodGet
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return 0, pcOffline
		}
		method = http.MethodPost
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, body)
	if err != nil {
		return 0, pcOffline
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := p.client
	client.Timeout = timeout
	res, err := client.Do(req)
	if err != nil {
		return 0, pcOffline
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return res.StatusCode, pcAuth
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res.StatusCode, pcOffline
	}
	if out != nil && json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out) != nil {
		return res.StatusCode, pcOffline
	}
	return res.StatusCode, nil
}
func (p *Popcorn) capabilities(ctx context.Context) (bool, error) {
	var info struct {
		Server, API string
		Features    []string
	}
	if p.call(ctx, "/api/v1/capabilities", "", nil, &info) != nil || info.Server != "popcornd" || info.API != "v1" {
		return false, pcOffline
	}
	for _, f := range info.Features {
		if f == "activePlayback" {
			return true, nil
		}
	}
	return false, nil
}

func (p *Popcorn) link(ctx context.Context, db *sql.DB, user string) (string, string, error) {
	if p.session != nil {
		s, ok := ctx.Value(sessionKey{}).(Session)
		if !ok || s.Profile != user {
			return "", "", pcAuth
		}
		return s.Name, s.Token, nil
	}
	var name, token string
	var encrypted []byte
	err := db.QueryRowContext(ctx, "SELECT name,token FROM popcorn_links WHERE user=? AND server=?", user, p.base).Scan(&name, &encrypted)
	if err != nil && err != sql.ErrNoRows {
		return "", "", err
	}
	aad := []byte(user + "\x00" + p.base)
	if len(encrypted) > 0 {
		raw, e := p.box.Open(nil, nil, encrypted, aad)
		if e == nil {
			token = string(raw)
		}
	}
	return name, token, nil
}

func (p *Popcorn) routes(mux *http.ServeMux, db *sql.DB) {
	p.requestRoutes(mux, db)
	handle := func(w http.ResponseWriter, r *http.Request) {
		user := current(r).ID
		if !strings.HasPrefix(user, "user-") {
			problem(w, 401, "Sign in first.")
			return
		}
		if p == nil {
			if r.Method == "GET" {
				json.NewEncoder(w).Encode(map[string]bool{"configured": false})
			} else {
				problem(w, 503, "popcornd disabled")
			}
			return
		}
		value, _ := p.users.LoadOrStore(user, &pcState{})
		state := value.(*pcState)
		state.Lock()
		defer state.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
		defer cancel()
		name, token, err := p.link(ctx, db, user)
		if err != nil {
			fail(w)
			return
		}
		aad := []byte(user + "\x00" + p.base)
		reply := map[string]any{"configured": true, "server": p.base, "name": name}
		if p.session != nil {
			delete(reply, "server")
			if r.Method != "GET" {
				problem(w, 403, "Managed by Popcorn.")
				return
			}
		}
		switch r.Method {
		case "POST":
			var login struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&login) != nil || strings.TrimSpace(login.Username) == "" || login.Password == "" {
				problem(w, 400, "Missing credentials")
				return
			}
			if _, err = p.capabilities(ctx); err != nil {
				problem(w, 502, pcOffline.Error())
				return
			}
			var auth struct {
				Token string
				User  struct{ Username string }
			}
			err = p.call(ctx, "/api/v1/auth/login", "", login, &auth)
			if err == pcAuth {
				problem(w, 403, "Sign-in failed")
				return
			}
			if err != nil || auth.Token == "" || auth.User.Username == "" {
				problem(w, 502, pcOffline.Error())
				return
			}
			blob := p.box.Seal(nil, nil, []byte(auth.Token), aad)
			if _, err = db.Exec("INSERT OR REPLACE INTO popcorn_links VALUES(?,?,?,?)", user, p.base, auth.User.Username, blob); err != nil {
				fail(w)
				return
			}
			if token != "" && token != auth.Token {
				p.call(ctx, "/api/v1/auth/logout", token, struct{}{}, nil)
			}
			state.last = nil
			reply["name"] = auth.User.Username
		case "DELETE":
			if _, err = db.Exec("DELETE FROM popcorn_links WHERE user=?", user); err != nil {
				fail(w)
				return
			}
			if token != "" {
				reply["revoked"] = p.call(ctx, "/api/v1/auth/logout", token, struct{}{}, nil) == nil
			}
			state.last = nil
			reply["name"] = ""
		case "GET":
			if name != "" {
				if token == "" {
					reply["expired"] = true
				} else {
					items, legacy, err := p.playing(ctx, token, state)
					reply["legacy"] = legacy
					if err == pcAuth {
						reply["expired"] = true
					} else if err != nil {
						reply["offline"] = true
					} else {
						reply["items"] = items
					}
				}
			}
		}
		json.NewEncoder(w).Encode(reply)
	}
	for _, method := range []string{"GET", "POST", "DELETE"} {
		mux.HandleFunc(method+" /api/v1/popcorn", handle)
	}
}

func (p *Popcorn) playing(ctx context.Context, token string, state *pcState) ([]playing, bool, error) {
	supported, err := p.capabilities(ctx)
	if err != nil {
		return nil, false, err
	}
	var reports []pcProgress
	if supported {
		err = p.call(ctx, "/api/v1/playback/active", token, nil, &reports)
	} else {
		reports, err = p.legacy(ctx, token, state)
	}
	if err != nil {
		return nil, !supported, err
	}
	items := []playing{}
	for _, report := range reports {
		if report.ItemID <= 0 || len(items) >= 5 {
			continue
		}
		var title pcTitle
		if err = p.call(ctx, "/api/v1/items/"+strconv.FormatInt(report.ItemID, 10), token, nil, &title); err != nil {
			return nil, !supported, err
		}
		kind := "movie"
		if title.Kind == "episode" {
			kind = "tv"
			title.TMDB = report.ShowID
		}
		if !tmdb.ValidTitle(kind + "/" + title.TMDB) {
			title.TMDB = ""
		}
		items = append(items, playing{title, report.State, report.Position, report.Duration})
	}
	return items, !supported, nil
}

var deviceID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

func freshReport(raw string, limit time.Duration) bool {
	stamp, err := time.Parse("2006-01-02 15:04:05", raw)
	if err != nil {
		stamp, err = time.Parse(time.RFC3339, raw)
	}
	age := time.Since(stamp)
	return err == nil && age >= -30*time.Second && age <= limit
}

// Older servers have device heartbeats for Android TV. For other players,
// never infer live playback from a single stored resume point.
func (p *Popcorn) legacy(ctx context.Context, token string, state *pcState) ([]pcProgress, error) {
	var devices []struct{ ID, LastSeenAt string }
	if err := p.call(ctx, "/api/devices", token, nil, &devices); err != nil {
		return nil, err
	}
	var active []pcProgress
	seen := map[int64]bool{}
	for _, d := range devices[:min(5, len(devices))] {
		if !deviceID.MatchString(d.ID) || !freshReport(d.LastSeenAt, time.Minute) {
			continue
		}
		var v pcProgress
		if p.call(ctx, fmt.Sprintf("/api/devices/%s/state", d.ID), token, nil, &v) == nil && freshReport(v.Updated, 25*time.Second) && (v.State == "playing" || v.State == "paused" || v.State == "buffering") {
			active = append(active, v)
			seen[v.ItemID] = true
		}
	}
	var progress []pcProgress
	if err := p.call(ctx, "/api/progress?limit=8", token, nil, &progress); err != nil && len(active) == 0 {
		return nil, err
	}
	next := map[int64]pcProgress{}
	for _, v := range progress {
		if seen[v.ItemID] || !freshReport(v.Updated, 45*time.Second) {
			continue
		}
		if prev, ok := state.last[v.ItemID]; ok && freshReport(prev.Updated, 60*time.Second) && (v.Position > prev.Position || v.Position == prev.Position && prev.State == "estimated") {
			v.State = "estimated"
			active = append(active, v)
		}
		next[v.ItemID] = v
	}
	state.last = next
	return active, nil
}
