package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"popcorn/internal/auth"
	"popcorn/internal/caramel"
	"popcorn/internal/config"
	"popcorn/internal/server"
)

var caramelConfig = flag.String("caramel-config", "", "optional Caramel TOML with database, provider overrides and profile mappings")

func mount(ctx context.Context, cfg config.Config, store *auth.Store, app *server.App, api http.Handler) (http.Handler, func(), error) {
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
		if settings.Database == "" {
			return nil, nil, errors.New("missing database in Caramel TOML")
		}
		if !filepath.IsAbs(settings.Database) {
			settings.Database = filepath.Join(filepath.Dir(*caramelConfig), settings.Database)
		}
	} else {
		settings.Database = cfg.DatabasePath + ".caramel.db"
	}
	carPath, err := filepath.Abs(settings.Database)
	if err != nil {
		return nil, nil, err
	}
	popPath, err := filepath.Abs(cfg.DatabasePath)
	if err != nil {
		return nil, nil, err
	}
	carInfo, _ := os.Stat(carPath)
	popInfo, _ := os.Stat(popPath)
	if carPath == popPath || (carInfo != nil && popInfo != nil && os.SameFile(carInfo, popInfo)) {
		return nil, nil, errors.New("Caramel needs its own database file")
	}
	if settings.Token == "" {
		settings.Token = cfg.TMDbReadToken
	}
	profiles := map[string]int64{}
	for key, localID := range settings.Profiles {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil || id <= 0 || key != strconv.FormatInt(id, 10) {
			return nil, nil, fmt.Errorf("invalid Popcorn user ID %q", key)
		}
		user, err := store.User(ctx, id)
		if err != nil {
			return nil, nil, fmt.Errorf("Popcorn user %d: %w", id, err)
		}
		profiles[caramel.Identity{ID: id, CreatedAt: user.CreatedAt}.Key()] = localID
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
		return caramel.Identity{ID: user.ID, CreatedAt: user.CreatedAt, Username: user.Username, Token: token, LocalHistory: func(ctx context.Context) ([]caramel.Play, error) { return app.CaramelHistory(ctx, user) }}, nil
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
	handler, closeApp, err := caramel.Mount(ctx, api, caramel.Options{Database: carPath, TMDB: settings.Token, Users: owners, TraktSession: shared, Profiles: profiles, Authenticate: authenticate})
	if err != nil {
		return nil, nil, err
	}
	return compatibility(settings.Compatibility, cfg.Listen, handler, closeApp)
}
