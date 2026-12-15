package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type sharedSession func(context.Context, string) (access, clientID, base string, err error)
type Trakt struct {
	shared                   sharedSession
	verified                 sync.Map
	id, redirect, base, auth string
	box                      cipher.AEAD
	client                   http.Client
	users                    sync.Map
	retryAt                  atomic.Int64
}
type device struct {
	sync.Mutex
	Code          string `json:"device_code"`
	Verification  string `json:"verification_url"`
	UserCode      string `json:"user_code"`
	Interval      int
	Lifetime      int `json:"expires_in"`
	expires, next time.Time
}
type tokens struct {
	Access   string `json:"access_token"`
	Refresh  string `json:"refresh_token"`
	Lifetime int64  `json:"expires_in"`
	Created  int64  `json:"created_at"`
}

func ManagedTrakt(session sharedSession) *Trakt {
	return &Trakt{shared: session, client: http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func NewTrakt(id, redirect, keyPath string) (*Trakt, error) {
	if id == "" {
		return nil, nil
	}
	if redirect == "" {
		redirect = "http://127.0.0.1:8098/trakt"
	}
	box, err := tokenBox(keyPath)
	if err != nil {
		return nil, err
	}
	return &Trakt{id: id, redirect: redirect, auth: "https://auth.trakt.tv", box: box, base: "https://api.trakt.tv", client: http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

var (
	wrongAccount = errors.New("Disconnect the previous Trakt account before switching.")
	unavailable  = errors.New("Trakt unavailable. Retry later.")
	reconnect    = errors.New("Reconnect to Trakt.")
	invalidState = errors.New("Reload to check the current import.")
	denied       = errors.New("Authorization denied or expired. Connect again.")
)

type payload = map[string]any

func (t *Trakt) call(ctx context.Context, path, access string, body map[string]any, out any) (http.Header, int, error) {
	return t.apiCall(ctx, t.base, t.id, path, access, body, out)
}
func (t *Trakt) apiCall(ctx context.Context, base, id, path, access string, body payload, out any) (http.Header, int, error) {
	if t.retryAt.Load() > time.Now().Unix() {
		return nil, 429, unavailable
	}
	method := http.MethodGet
	var data io.Reader
	if body != nil {
		method = http.MethodPost
		if strings.HasPrefix(path, "/oauth/") {
			base = t.auth
			body["client_id"] = t.id
		}
		b, _ := json.Marshal(body)
		data = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, data)
	if err != nil {
		return nil, 0, unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("trakt-api-version", "2")
	req.Header.Set("trakt-api-key", id)
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	res, err := t.client.Do(req)
	if err != nil {
		return nil, 0, unavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		raw := res.Header.Get("Retry-After")
		seconds, _ := strconv.ParseInt(raw, 10, 64)
		if stamp, e := http.ParseTime(raw); e == nil {
			seconds = stamp.Unix() - time.Now().Unix()
		}
		if seconds <= 0 {
			seconds = 10
		}
		until := time.Now().Unix() + seconds + 1
		for prev := t.retryAt.Load(); prev < until && !t.retryAt.CompareAndSwap(prev, until); prev = t.retryAt.Load() {
		}
	}
	if res.StatusCode != 200 && res.StatusCode != 201 {
		return res.Header, res.StatusCode, unavailable
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil || json.Unmarshal(b, out) != nil {
		return nil, 0, unavailable
	}
	return res.Header, 200, nil
}
func (t *Trakt) seal(user string, v tokens) ([]byte, error) {
	if v.Access == "" || v.Refresh == "" || v.Lifetime <= 0 {
		return nil, unavailable
	}
	if v.Created == 0 {
		v.Created = time.Now().Unix()
	}
	b, _ := json.Marshal(v)
	return t.box.Seal(nil, nil, b, []byte(user)), nil
}

func (t *Trakt) authorize(ctx context.Context, db *sql.DB, user string, d *device, start bool) error {
	if start {
		var code device
		_, _, err := t.call(ctx, "/oauth/device/code", "", payload{}, &code)
		if err != nil || code.Code == "" || code.UserCode == "" || code.Lifetime <= 0 {
			return unavailable
		}
		u, err := url.Parse(code.Verification)
		if err != nil || u.Scheme != "https" || u.User != nil || (u.Host != "auth.trakt.tv" && u.Host != "trakt.tv") {
			return unavailable
		}
		d.Verification = u.String()
		d.Code, d.UserCode, d.Interval = code.Code, code.UserCode, max(1, code.Interval)
		d.expires = time.Now().Add(time.Duration(code.Lifetime) * time.Second)
		d.next = time.Now().Add(time.Duration(d.Interval) * time.Second)
		return nil
	}
	if d.Code == "" || time.Now().After(d.expires) {
		d.Code = ""
		return denied
	}
	if time.Now().Before(d.next) {
		return nil
	}
	var v tokens
	h, status, err := t.call(ctx, "/oauth/device/token", "", payload{"code": d.Code}, &v)
	if status == 429 {
		seconds, _ := strconv.Atoi(h.Get("Retry-After"))
		d.Interval = max(seconds, d.Interval+5)
	}
	d.next = time.Now().Add(time.Duration(d.Interval) * time.Second)
	switch status {
	case 400, 429:
		return nil
	case 404, 409, 410, 418:
		d.Code = ""
		return denied
	}
	if err != nil {
		return err
	}
	d.Code = ""
	blob, err := t.seal(user, v)
	if err != nil {
		return err
	}
	return t.bind(ctx, db, user, t.base, t.id, v.Access, blob)
}

func (t *Trakt) bind(ctx context.Context, db *sql.DB, user, base, id, access string, blob []byte) error {
	var settings struct {
		User struct {
			Username string
			IDs      struct {
				UUID, Slug string
				Trakt      int64
			}
		}
	}
	if _, _, err := t.apiCall(ctx, base, id, "/users/settings", access, nil, &settings); err != nil {
		return err
	}
	ids := settings.User.IDs
	external := ids.UUID
	if external == "" && ids.Trakt > 0 {
		external = strconv.FormatInt(ids.Trakt, 10)
	}
	if external == "" {
		external = ids.Slug
	}
	if external == "" || settings.User.Username == "" {
		return unavailable
	}
	result, err := db.Exec(`INSERT INTO trakt_links(user,external,name,tokens) VALUES(?,?,?,?)
 ON CONFLICT(user) DO UPDATE SET tokens=CASE WHEN length(excluded.tokens)=0 THEN trakt_links.tokens ELSE excluded.tokens END,name=excluded.name WHERE external=excluded.external`, user, external, settings.User.Username, blob)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return wrongAccount
	}
	return nil
}

// A changed Popcorn token must resolve to the original Trakt identity
// before an import or queued save can use it. Keep refresh credentials in Popcorn.
func (t *Trakt) managed(ctx context.Context, db *sql.DB, user string) (string, string, string, error) {
	access, id, base, err := t.shared(ctx, user)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", sql.ErrNoRows
	}
	if err != nil || access == "" || id == "" || base == "" {
		return "", "", "", unavailable
	}
	fingerprint := sha256.Sum256([]byte(base + "\x00" + id + "\x00" + access))
	if cached, ok := t.verified.Load(user); !ok || cached != fingerprint {
		if err := t.bind(ctx, db, user, base, id, access, []byte{}); err != nil {
			return "", "", "", err
		}
		t.verified.Store(user, fingerprint)
	}
	return access, id, base, nil
}

func (t *Trakt) fetch(ctx context.Context, db *sql.DB, user, path string, body payload, result any) ([]traktItem, http.Header, error) {
	if t.shared != nil {
		access, id, base, err := t.managed(ctx, db, user)
		if err != nil {
			return nil, nil, err
		}
		var rows []traktItem
		if body == nil {
			result = &rows
		}
		h, _, err := t.apiCall(ctx, base, id, path, access, body, result)
		return rows, h, err
	}
	var blob []byte
	if err := db.QueryRow("SELECT tokens FROM trakt_links WHERE user=?", user).Scan(&blob); err != nil {
		return nil, nil, err
	}
	b, err := t.box.Open(nil, nil, blob, []byte(user))
	var v tokens
	if err != nil || json.Unmarshal(b, &v) != nil {
		return nil, nil, reconnect
	}
	refresh := v.Created+v.Lifetime <= time.Now().Unix()+60
	for {
		if refresh {
			var next tokens
			_, status, err := t.call(context.WithoutCancel(ctx), "/oauth/token", "", payload{"refresh_token": v.Refresh, "grant_type": "refresh_token", "redirect_uri": t.redirect}, &next)
			if status == 400 || status == 401 {
				return nil, nil, reconnect
			}
			if err != nil {
				return nil, nil, err
			}
			blob, err = t.seal(user, next)
			if err != nil {
				return nil, nil, err
			}
			if _, err = db.Exec("UPDATE trakt_links SET tokens=? WHERE user=?", blob, user); err != nil {
				return nil, nil, err
			}
			v = next
		}
		var rows []traktItem
		out := result
		if body == nil {
			out = &rows
		}
		h, status, err := t.call(ctx, path, v.Access, body, out)
		if status == 401 {
			if refresh {
				return nil, nil, reconnect
			}
			refresh = true
			continue
		}
		if err != nil || (body == nil && rows == nil) {
			return nil, h, unavailable
		}
		return rows, h, nil
	}
}

func (t *Trakt) routes(mux *http.ServeMux, db *sql.DB) {
	handle := func(w http.ResponseWriter, r *http.Request) {
		user := dbUser(r)
		if !strings.HasPrefix(current(r).ID, "user-") {
			problem(w, 401, "Sign in first.")
			return
		}
		action := r.PathValue("action")
		if t == nil {
			if action == "" {
				json.NewEncoder(w).Encode(map[string]bool{"configured": false})
			} else {
				problem(w, 503, "Trakt is disabled.")
			}
			return
		}
		entry, _ := t.users.LoadOrStore(user, &device{})
		d := entry.(*device)
		d.Lock()
		defer d.Unlock()
		if t.shared != nil {
			switch action {
			case "connect", "poll", "disconnect", "cancel":
				problem(w, 403, "Manage Trakt in Popcorn settings.")
				return
			}
			_, _, _, err := t.managed(r.Context(), db, user)
			if errors.Is(err, sql.ErrNoRows) && action == "" {
				json.NewEncoder(w).Encode(map[string]bool{"configured": true, "managed": true})
				return
			}
			if err != nil {
				if err == wrongAccount {
					problem(w, 409, "Popcorn is linked to a different Trakt account.")
				} else {
					problem(w, 503, "Check your Trakt connection in Popcorn settings.")
				}
				return
			}
		}
		var err error
		switch action {
		case "":
		case "connect", "poll":
			err = t.authorize(r.Context(), db, user, d, action == "connect")
		case "upload":
			_, err = db.Exec(`INSERT OR IGNORE INTO trakt_queue(user,target,wanted) SELECT w.user,title,1 FROM wishlist w JOIN trakt_links USING(user) WHERE w.user=?`, user)
		case "disconnect":
			d.Code = ""
			_, err = db.Exec("DELETE FROM trakt_links WHERE user=?", user)
		case "cancel":
			d.Code = ""
		case "next":
			err = t.stagePage(r.Context(), db, user)
		case "start", "discard", "apply":
			err = mergeTrakt(db, user, action)
		default:
			missing(w, r)
			return
		}
		if err != nil {
			switch err {
			case unavailable, reconnect, denied, invalidState, wrongAccount:
				problem(w, 409, err.Error())
			default:
				fail(w)
			}
			return
		}
		state, err := traktStatus(db, user)
		if err != nil {
			fail(w)
			return
		}
		if d.Code != "" && time.Now().Before(d.expires) {
			state["code"] = d.UserCode
			state["verification"] = d.Verification
			state["interval"] = d.Interval
		}
		json.NewEncoder(w).Encode(state)
	}
	mux.HandleFunc("GET /api/v1/trakt/status", handle)
	mux.HandleFunc("POST /api/v1/trakt/{action}", handle)
}

func tokenBox(keyPath string) (cipher.AEAD, error) {
	key, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		rand.Read(key)
		f, e := os.OpenFile(keyPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		_, err = f.Write(key)
		if e = f.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid Caramel encryption key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return box, nil
}
