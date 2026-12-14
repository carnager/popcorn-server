// Package nasagent carries scoped scan notifications and checked NFO exports
// over one outbound WebSocket. Mutual TLS runs inside the socket so even
// installations using plain HTTP on the LAN authenticate both peers.
package nasagent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
	"popcorn/internal/inventory"
	"popcorn/internal/nfoexport"
)

const Endpoint = "/api/agent/v1"

type Agent struct {
	Roots   map[string]string
	config  *tls.Config
	session atomic.Pointer[yamux.Session]
	log     *slog.Logger
}

func Load(dir string, server bool, log *slog.Logger) (*Agent, error) {
	if dir == "" {
		return nil, nil
	}
	read := func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) }
	a := &Agent{log: log}
	raw, err := read("libraries.json")
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &a.Roots) != nil || len(a.Roots) == 0 {
		return nil, errors.New("invalid agent libraries.json")
	}
	for id, root := range a.Roots {
		if id == "" || len(id) > 255 || strings.ContainsAny(id, "\r\n") || !filepath.IsAbs(root) || root == "/" || root != filepath.Clean(root) {
			return nil, fmt.Errorf("invalid agent library %q", id)
		}
		for other, second := range a.Roots {
			if id != other && (root == second || strings.HasPrefix(root, second+"/")) {
				return nil, errors.New("overlapping agent roots")
			}
		}
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		return nil, err
	}
	peer, err := read("peer.pem")
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(peer) {
		return nil, errors.New("invalid agent peer certificate")
	}
	a.config = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, RootCAs: pool, ServerName: "popcorn-agent", ClientCAs: pool}
	// Fail the TLS handshake if the two installations disagree about the scope.
	ids, _ := json.Marshal(slices.Sorted(maps.Keys(a.Roots)))
	a.config.NextProtos = []string{fmt.Sprintf("popcorn-agent-v1-%x", sha256.Sum256(ids))}
	if server {
		a.config.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return a, nil
}

func (a *Agent) Connected() bool {
	if a == nil {
		return false
	}
	s := a.session.Load()
	return s != nil && !s.IsClosed()
}

func (a *Agent) connect(ctx context.Context, ws *websocket.Conn, server bool) (*yamux.Session, error) {
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	wrap, mux := tls.Client, yamux.Client
	if server {
		wrap, mux = tls.Server, yamux.Server
	}
	secure := wrap(conn, a.config)
	handshake, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := secure.HandshakeContext(handshake); err != nil {
		return nil, err
	}
	if secure.ConnectionState().NegotiatedProtocol != a.config.NextProtos[0] {
		return nil, errors.New("agent scope mismatch")
	}
	// A TLS 1.3 client can return from Handshake before its certificate is
	// accepted. Wait for the authenticated server before reporting success.
	secure.SetDeadline(time.Now().Add(8 * time.Second))
	if server {
		if _, err := secure.Write([]byte{1}); err != nil {
			return nil, err
		}
	} else {
		var ack [1]byte
		if _, err := io.ReadFull(secure, ack[:]); err != nil {
			return nil, err
		}
		if ack[0] != 1 {
			return nil, errors.New("agent not acknowledged")
		}
	}
	secure.SetDeadline(time.Time{})
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard
	cfg.KeepAliveInterval = 15 * time.Second
	cfg.StreamOpenTimeout = 10 * time.Second
	cfg.StreamCloseTimeout = 15 * time.Second
	return mux(secure, cfg)
}

type Changes struct {
	Library   string
	Paths     []string
	Inventory map[string]inventory.Directory
}

func (a *Agent) Handler(ctx context.Context, notify func(Changes) error, ready func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" {
			http.Error(w, "agent only", 403)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		s, err := a.connect(ctx, ws, true)
		if err != nil {
			a.log.Warn("agent handshake failed", "error", err)
			return
		}
		defer s.Close()
		if old := a.session.Swap(s); old != nil {
			old.Close()
		}
		defer a.session.CompareAndSwap(s, nil)
		a.log.Info("NAS agent connected", "libraries", len(a.Roots))
		defer a.log.Info("NAS agent disconnected")
		ready()
		for {
			stream, err := s.AcceptStreamWithContext(ctx)
			if err != nil {
				return
			}
			stream.SetDeadline(time.Now().Add(20 * time.Second))
			var change Changes
			err = json.NewDecoder(io.LimitReader(stream, 4<<20)).Decode(&change)
			if err == nil && a.Roots[change.Library] != "" && len(change.Paths) > 0 && len(change.Paths) <= 256 {
				if err = notify(change); err == nil {
					stream.Write([]byte{1})
				}
			}
			stream.Close()
		}
	})
}

func (a *Agent) Run(ctx context.Context, base string) {
	delay := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := a.watch(ctx, strings.TrimSuffix(base, "/")+Endpoint)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		a.log.Warn("NAS agent disconnected", "error", err, "retry", delay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(30*time.Second, 2*delay)
	}
}

func (a *Agent) watch(ctx context.Context, url string) error {
	dial, cancel := context.WithTimeout(ctx, 10*time.Second)
	ws, _, err := websocket.Dial(dial, url, nil)
	cancel()
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	s, err := a.connect(ctx, ws, false)
	if err != nil {
		return err
	}
	defer s.Close()
	a.session.Store(s)
	defer a.session.CompareAndSwap(s, nil)
	a.log.Info("connected to popcornd", "libraries", len(a.Roots))
	for {
		stream, err := s.AcceptStreamWithContext(ctx)
		if err != nil {
			return err
		}
		stream.SetDeadline(time.Now().Add(45 * time.Second))
		in := bufio.NewReader(stream)
		id, err := in.ReadSlice('\n')
		if err == nil {
			root := a.Roots[string(id[:len(id)-1])]
			if root != "" {
				if err = nfoexport.Serve(root, in, stream); err != nil && !errors.Is(err, io.EOF) {
					a.log.Warn("NFO publication failed", "error", err)
				}
			}
		}
		stream.Close()
	}
}

func (a *Agent) open() (net.Conn, error) {
	s := a.session.Load()
	if s == nil {
		return nil, errors.New("NAS agent offline")
	}
	return s.Open()
}

// Each export gets its own ordered stream. Closing a stream on a conflict
// does not interrupt the notification stream or subsequent publications.
func (a *Agent) Publish(ctx context.Context, id string, req nfoexport.Request, target string, authorize func(string) error) error {
	if a.Roots[id] == "" {
		return errors.New("unknown agent library")
	}
	c, err := a.open()
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(45 * time.Second))
	stop := context.AfterFunc(ctx, func() { c.SetDeadline(time.Now()) })
	defer stop()
	if _, err = io.WriteString(c, id+"\n"); err != nil {
		return err
	}
	return nfoexport.Exchange(c, c, req, target, authorize)
}

func (a *Agent) Notify(paths []string, hints map[string]inventory.Directory) error {
	for id, root := range a.Roots {
		batch := Changes{Library: id, Inventory: make(map[string]inventory.Directory)}
		for _, p := range paths {
			rel, err := filepath.Rel(root, p)
			if err != nil || !filepath.IsLocal(rel) || rel == "." {
				continue
			}
			batch.Paths = append(batch.Paths, rel)
			if d, ok := hints[p]; ok {
				batch.Inventory[rel] = d
			}
			if len(batch.Paths) == 256 {
				if err := a.send(batch); err != nil {
					return err
				}
				batch = Changes{Library: id, Inventory: make(map[string]inventory.Directory)}
			}
		}
		if len(batch.Paths) > 0 {
			if err := a.send(batch); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Agent) send(batch Changes) error {
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		batch.Inventory = nil
		data, err = json.Marshal(batch)
		if err != nil {
			return err
		}
	}
	c, err := a.open()
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(12 * time.Second))
	if _, err = io.Copy(c, bytes.NewReader(data)); err != nil {
		return err
	}
	var ack [1]byte
	if _, err = io.ReadFull(c, ack[:]); err != nil {
		return err
	}
	if ack[0] != 1 {
		return errors.New("agent notification rejected")
	}
	return nil
}
