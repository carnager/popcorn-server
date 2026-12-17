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

type Identity struct {
	MetadataLanguage           string
	TraktConfigured            bool
	ID                         int64
	CreatedAt, Username, Token string
}

type Options struct {
	DB               *sql.DB
	LegacyPath, TMDB string
	LegacyRequired   bool
	Users            []Identity
	TraktSession     func(context.Context, Identity) (access, clientID, base string, err error)
	// Authenticate returns sql.ErrNoRows for missing or expired sessions.
	Authenticate func(*http.Request) (Identity, error)
	// Profiles maps Popcorn user IDs to local account IDs.
	Profiles map[string]int64
}

func (u Identity) Key() string { return strconv.FormatInt(u.ID, 10) + ":" + u.CreatedAt }

func (u Identity) Profile() string {
	return fmt.Sprintf("user-popcorn-%x", sha256.Sum256([]byte(u.Key())))
}

func Mount(ctx context.Context, api http.Handler, o Options) (http.Handler, func(), error) {
	if o.DB == nil || o.Authenticate == nil || o.TMDB == "" {
		return nil, nil, errors.New("missing Caramel database, authentication or TMDB token")
	}
	files, err := fs.Sub(web.Files, "caramel-dist")
	if err != nil {
		return nil, nil, err
	}
	db := o.DB
	if err := Migrate(ctx, db, o.LegacyPath, o.LegacyRequired, o.Profiles); err != nil {
		return nil, nil, err
	}
	var owners sync.Map
	identify := func(u Identity) {
		owners.Store(strconv.FormatInt(u.ID, 10), Identity{ID: u.ID, CreatedAt: u.CreatedAt})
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
		identify(u)
		return server.Session{UserID: u.ID, Profile: u.Profile(), Name: u.Username,
			MetadataLanguage: u.MetadataLanguage, Token: u.Token, TraktConfigured: u.TraktConfigured}, nil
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
	return handler, func() { cancel(); tasks.Wait() }, nil
}
