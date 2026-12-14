package nasagent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"popcorn/internal/inventory"
	"popcorn/internal/nfoexport"
	"testing"
	"time"
)

func identity(t *testing.T, root string) (string, []byte) {
	t.Helper()
	dir := t.TempDir()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"popcorn-agent"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	priv, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	roots, _ := json.Marshal(map[string]string{"movies": root})
	for name, data := range map[string][]byte{"key.pem": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: priv}), "cert.pem": cert, "libraries.json": roots} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, cert
}

func TestAgent(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	root := t.TempDir()
	serverDir, serverCert := identity(t, "/mount")
	clientDir, clientCert := identity(t, root)
	load := func(dir string, peer []byte, server bool) *Agent {
		if err := os.WriteFile(filepath.Join(dir, "peer.pem"), peer, 0600); err != nil {
			t.Fatal(err)
		}
		a, err := Load(dir, server, slog.Default())
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	hub := load(serverDir, clientCert, true)
	watcher := load(clientDir, serverCert, false)
	changes := make(chan Changes, 1)
	ready := make(chan bool, 3)
	srv := httptest.NewServer(hub.Handler(ctx, func(c Changes) error { changes <- c; return nil }, func() { ready <- true }))
	defer srv.Close()
	bogusDir, _ := identity(t, root)
	wrong := load(bogusDir, serverCert, false)
	short, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	if err := wrong.watch(short, srv.URL+Endpoint); err == nil || hub.Connected() {
		t.Fatal("untrusted watcher accepted")
	}
	go watcher.Run(ctx, srv.URL)
	wait := func() {
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			t.Fatal("no connection")
		}
	}
	wait()
	if err := os.Mkdir(filepath.Join(root, "Film"), 0755); err != nil {
		t.Fatal(err)
	}
	req := nfoexport.Request{Media: "Film/item.mkv", File: "Film/item.nfo"}
	if err := os.WriteFile(filepath.Join(root, req.Media), []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}
	target := "<movie><title>Film</title></movie>"
	auth := func(hash string) error {
		if hash != nfoexport.Digest("") {
			return nfoexport.ErrConflict
		}
		return nil
	}
	publish := func(data string) error { return hub.Publish(ctx, "movies", req, data, auth) }
	if err := publish(target); err != nil {
		t.Fatal(err)
	}
	if err := publish("replace"); !errors.Is(err, nfoexport.ErrConflict) {
		t.Fatal(err)
	}
	if err := publish(target); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Film")
	hint, err := inventory.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = watcher.Notify([]string{dir}, map[string]inventory.Directory{dir: hint}); err != nil {
		t.Fatal(err)
	}
	change := <-changes
	if change.Library != "movies" || len(change.Paths) != 1 || change.Paths[0] != "Film" || change.Inventory["Film"].Names[0] != "item.nfo" {
		t.Fatal(change)
	}
	hub.session.Load().Close()
	if err := publish(target); err == nil {
		t.Fatal("published offline")
	}
	wait()
	if err := publish(target); err != nil {
		t.Fatal("replay", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, req.File)); err != nil || string(data) != target {
		t.Fatal(string(data), err)
	}
	if err := hub.Publish(ctx, "unknown", req, target, auth); err == nil {
		t.Fatal("unknown library")
	}
	cancel()
}
