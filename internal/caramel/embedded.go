// Package caramel mounts the discovery UI and API inside popcornd.
package caramel

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"sync"

	"popcorn/internal/caramel/server"
	"popcorn/web"
)

type Play = server.Play

type Identity struct {
	LocalHistory               func(context.Context) ([]Play, error)
	ID                         int64
	CreatedAt, Username, Token string
}

type Options struct {
	Database, TMDB string
	Users          []Identity
	TraktSession   func(context.Context, Identity) (access, clientID, base string, err error)
	// Authenticate returns sql.ErrNoRows for missing or expired sessions.
	Authenticate func(*http.Request) (Identity, error)
	// Profiles explicitly maps existing Popcorn identities to local account IDs.
	Profiles map[string]int64
}

func (u Identity) Key() string { return strconv.FormatInt(u.ID, 10) + ":" + u.CreatedAt }

func bindProfiles(db *sql.DB, profiles map[string]int64) (map[string]string, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("CREATE TABLE IF NOT EXISTS popcorn_profiles(identity TEXT PRIMARY KEY,account INTEGER UNIQUE NOT NULL REFERENCES accounts(id))"); err != nil {
		return nil, err
	}
	for key, id := range profiles {
		result, err := tx.Exec(`INSERT INTO popcorn_profiles(identity,account)
 SELECT ?,id FROM accounts WHERE id=? ON CONFLICT(identity) DO UPDATE SET account=excluded.account WHERE account=excluded.account`, key, id)
		if err != nil {
			return nil, err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return nil, fmt.Errorf("unknown or conflicting Caramel account %d", id)
		}
	}
	rows, err := tx.Query("SELECT identity,account FROM popcorn_profiles")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	mapped := map[string]string{}
	for rows.Next() {
		var key string
		var id int64
		if err := rows.Scan(&key, &id); err != nil {
			return nil, err
		}
		mapped[key] = "user-" + strconv.FormatInt(id, 10)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return mapped, tx.Commit()
}

func Mount(ctx context.Context, api http.Handler, o Options) (http.Handler, func(), error) {
	if o.Database == "" || o.Authenticate == nil || o.TMDB == "" {
		return nil, nil, errors.New("missing Caramel database, authentication or TMDB token")
	}
	files, err := fs.Sub(web.Files, "caramel-dist")
	if err != nil {
		return nil, nil, err
	}
	db, err := server.Open(o.Database)
	if err != nil {
		return nil, nil, err
	}
	ok := false
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	mapped, err := bindProfiles(db, o.Profiles)
	if err != nil {
		return nil, nil, err
	}
	var owners sync.Map
	identify := func(u Identity) string {
		profile := mapped[u.Key()]
		if profile == "" {
			profile = fmt.Sprintf("user-popcorn-%x", sha256.Sum256([]byte(u.Key())))
		}
		owners.Store(profile, Identity{ID: u.ID, CreatedAt: u.CreatedAt})
		return profile
	}
	for _, u := range o.Users {
		identify(u)
	}
	var trakt *server.Trakt
	if o.TraktSession != nil {
		trakt = server.ManagedTrakt(func(ctx context.Context, profile string) (string, string, string, error) {
			owner, ok := owners.Load(profile)
			if !ok {
				return "", "", "", sql.ErrNoRows
			}
			return o.TraktSession(ctx, owner.(Identity))
		})
	}
	lookup := func(r *http.Request) (server.Session, error) {
		u, err := o.Authenticate(r)
		if err != nil {
			return server.Session{}, err
		}
		if u.ID <= 0 || u.CreatedAt == "" {
			return server.Session{}, errors.New("invalid Popcorn identity")
		}
		profile := identify(u)
		return server.Session{Profile: profile, Name: u.Username, Token: u.Token, LocalHistory: u.LocalHistory}, nil
	}
	handler, err := server.Embedded(db, files, o.TMDB, trakt, api, lookup)
	if err != nil {
		return nil, nil, err
	}
	worker, cancel := context.WithCancel(ctx)
	var tasks sync.WaitGroup
	if trakt != nil {
		tasks.Go(func() { trakt.RunContext(worker, db) })
	}
	ok = true
	return handler, func() { cancel(); tasks.Wait(); db.Close() }, nil
}
