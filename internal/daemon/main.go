package daemon

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
	"popcorn/internal/nasagent"
	"popcorn/internal/server"
)

// Mount adds an optional application to the same listener and session store.
type Mount func(context.Context, config.Config, *auth.Store, *server.App, http.Handler) (http.Handler, func(), error)

func Main(mount Mount) {
	configPath := flag.String("config", "", "path to config.toml or config.json")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}
	levelVar := new(slog.LevelVar)
	levelVar.Set(logLevel(cfg.LogLevel))
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: levelVar}))

	db, err := database.Open(cfg.DatabasePath)
	if err != nil {
		log.Error("open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	store := media.NewStore(db)
	authStore := auth.NewStore(db)
	if adminPassword, ok := os.LookupEnv("POPCORN_ADMIN_PASSWORD"); ok && adminPassword != "" {
		adminUser := envDefault("POPCORN_ADMIN_USER", "admin")
		if created, user, err := authStore.EnsureBootstrap(context.Background(), adminUser, adminPassword); err != nil {
			log.Error("bootstrap admin user", "error", err)
			os.Exit(1)
		} else if created {
			log.Warn("created bootstrap admin user", "username", user.Username, "passwordEnv", "POPCORN_ADMIN_PASSWORD")
		}
	} else if count, err := authStore.UserCount(context.Background()); err == nil && count == 0 {
		log.Info("first-time setup required; open Popcorn in a browser to create an admin account", "addr", cfg.Listen)
	}
	agent, err := nasagent.Load(os.Getenv("POPCORN_AGENT_DIR"), true, log)
	if err != nil {
		log.Error("NAS agent configuration", "error", err)
		os.Exit(1)
	}
	app := server.New(server.Options{
		Caramel:     mount != nil,
		Agent:       agent,
		Config:      cfg,
		Log:         log,
		LogLevelVar: levelVar,
		Store:       store,
		Auth:        authStore,
	})
	defer app.Close()
	if agent != nil {
		for id, path := range agent.Roots {
			matched := false
			for _, lib := range app.CurrentConfig().Libraries {
				if lib.ID == id && filepath.Clean(lib.Path) == path {
					matched = true
					break
				}
			}
			if !matched {
				log.Error("NAS agent library does not match server configuration", "library", id)
				os.Exit(1)
			}
		}
	}

	scanCtx, stopScanner := context.WithCancel(context.Background())
	defer stopScanner()
	autoScanner := media.NewAutoScanner(app.CurrentConfig(), store, log)
	autoScanner.OnItemsAdded(app.ItemsAdded)
	app.SetConfigChangeHook(autoScanner.Reload)
	go autoScanner.Run(scanCtx)

	handler := app.Routes()
	if mount != nil {
		combined, closeApp, err := mount(scanCtx, app.CurrentConfig(), authStore, app, handler)
		if err != nil {
			log.Error("mount application", "error", err)
			os.Exit(1)
		}
		defer closeApp()
		handler = combined
	}
	httpServer := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Info("popcorn listening", "addr", cfg.Listen, "database", cfg.DatabasePath)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("serve", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	stopScanner()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Error("shutdown", "error", err)
		os.Exit(1)
	}
	app.Close()
}

func envDefault(key, fallback string) string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	return v
}

func logLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
