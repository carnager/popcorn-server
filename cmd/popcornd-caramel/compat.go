package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path"
	"time"
)

// Older Caddy handle_path rules strip /caramel before forwarding. Only the
// Caramel subtree belongs on these listeners. Direct LAN bookmarks move to
// the main listener using the configured IP, never the incoming Host header.
func legacyHandler(next http.Handler, destination string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := *r.URL
		u.Path = "/caramel" + path.Clean("/"+u.Path)
		u.RawPath = ""
		if r.Header.Get("X-Forwarded-Proto") == "" {
			u.Scheme = "http"
			u.Host = destination
			u.User = nil
			http.Redirect(w, r, u.String(), http.StatusTemporaryRedirect)
			return
		}
		r = r.Clone(r.Context())
		r.URL = &u
		r.RequestURI = u.RequestURI()
		next.ServeHTTP(w, r)
	})
}

func compatibility(addrs []string, main string, next http.Handler, closeApp func()) (http.Handler, func(), error) {
	if len(addrs) == 0 {
		return next, closeApp, nil
	}
	_, port, err := net.SplitHostPort(main)
	if err != nil {
		closeApp()
		return nil, nil, err
	}
	var servers []*http.Server
	stop := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, s := range servers {
			if s.Shutdown(ctx) != nil {
				s.Close()
			}
		}
		closeApp()
	}
	for _, addr := range addrs {
		host, _, err := net.SplitHostPort(addr)
		if err != nil || net.ParseIP(host) == nil || net.ParseIP(host).IsUnspecified() {
			stop()
			return nil, nil, fmt.Errorf("compatibility listener needs an explicit IP: %s", addr)
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			stop()
			return nil, nil, err
		}
		srv := &http.Server{Handler: legacyHandler(next, net.JoinHostPort(host, port)), ReadHeaderTimeout: 5 * time.Second}
		servers = append(servers, srv)
		go func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("Caramel compatibility listener", "error", err)
			}
		}()
	}
	return next, stop, nil
}
