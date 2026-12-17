package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"popcorn/internal/auth"
	"popcorn/internal/caramel"
	"popcorn/internal/config"
	"popcorn/internal/server"
)

var caramelConfig = flag.String("caramel-config", "", "optional Caramel TOML with legacy migration settings and listener overrides")

func mount(ctx context.Context, cfg config.Config, db *sql.DB, store *auth.Store, app *server.App, api http.Handler) (http.Handler, func(), error) {
	var settings struct {
		Compatibility []string         `toml:"compat_listen"`
		Database      string           `toml:"database"`
		Token         string           `toml:"tmdb_read_token"`
		Profiles      map[string]int64 `toml:"popcorn_profiles"`
	}
	if *caramelConfig != "" {
		data, err := os.ReadFile(*caramelConfig)
		if err != nil {
			return nil, nil, err
		}
		if toml.Unmarshal(data, &settings) != nil {
			return nil, nil, errors.New("invalid Caramel TOML")
		}
		if settings.Database != "" && !filepath.IsAbs(settings.Database) {
			settings.Database = filepath.Join(filepath.Dir(*caramelConfig), settings.Database)
		}
	}
	if settings.Compatibility == nil {
		settings.Compatibility = cfg.CaramelCompatListen
	}
	required := settings.Database != "" || len(settings.Profiles) > 0
	if settings.Database == "" {
		settings.Database = cfg.DatabasePath + ".caramel.db"
	}
	if settings.Token == "" {
		settings.Token = cfg.TMDbReadToken
	}
	authenticate := func(r *http.Request) (caramel.Identity, error) {
		var token string
		if auth := r.Header.Get("Authorization"); auth != "" {
			scheme, value, ok := strings.Cut(auth, " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") {
				return caramel.Identity{}, sql.ErrNoRows
			}
			token = strings.TrimSpace(value)
		} else if cookie, err := r.Cookie("popcorn_token"); err == nil {
			token = cookie.Value
		}
		user, err := store.UserByToken(r.Context(), token)
		if err != nil {
			return caramel.Identity{}, err
		}
		return caramel.Identity{ID: user.ID, CreatedAt: user.CreatedAt, Username: user.Username,
			MetadataLanguage: auth.NormalizeMetadataLanguage(user.MetadataLanguage),
			Token:            token, TraktConfigured: app.CaramelTraktConfigured()}, nil
	}
	members, err := store.Users(ctx)
	if err != nil {
		return nil, nil, err
	}
	var owners []caramel.Identity
	for _, u := range members {
		owners = append(owners, caramel.Identity{ID: u.ID, CreatedAt: u.CreatedAt})
	}
	shared := func(ctx context.Context, owner caramel.Identity) (string, string, string, error) {
		u, err := store.User(ctx, owner.ID)
		if err != nil {
			return "", "", "", err
		}
		if u.Disabled || u.CreatedAt != owner.CreatedAt {
			return "", "", "", sql.ErrNoRows
		}
		return app.CaramelTrakt(ctx, u.ID)
	}
	handler, closeApp, err := caramel.Mount(ctx, api, caramel.Options{DB: db, LegacyPath: settings.Database, LegacyRequired: required, TMDB: settings.Token, Users: owners, TraktSession: shared, Profiles: settings.Profiles, Authenticate: authenticate})
	if err != nil {
		return nil, nil, err
	}
	return compatibility(settings.Compatibility, cfg.Listen, handler, closeApp)
}
