package nfoexport

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelperProcess(t *testing.T) {
	if root := os.Getenv("TEST_NFO_ROOT"); root != "" {
		if Serve(root, os.Stdin, os.Stdout) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func TestPublication(t *testing.T) {
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "ssh"), []byte("#!/bin/sh\nexec \"$TEST_NFO_BINARY\" -test.run=TestHelperProcess\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_NFO_ROOT", root)
	t.Setenv("TEST_NFO_BINARY", exe)
	t.Setenv("PATH", root)
	if err = os.WriteFile(filepath.Join(root, "movie.mkv"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	req := Request{"movie.mkv", "movie.nfo"}
	path := filepath.Join(root, req.File)
	auth := func(hash string) error {
		if hash != Digest("") {
			return ErrConflict
		}
		return nil
	}
	if err = Publish(t.Context(), "fixture", req, "<movie/>", auth); err != nil {
		t.Fatal(err)
	}
	if err = Publish(t.Context(), "fixture", req, "<movie/>", auth); err != nil {
		t.Fatal("lost acknowledgement", err)
	}
	if err = Publish(t.Context(), "fixture", req, "<movie>new</movie>", auth); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err = Publish(t.Context(), "fixture", req, "<movie>new</movie>", func(string) error { return os.WriteFile(path, []byte("external edit"), 0644) }); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "external edit" {
		t.Fatal(string(b), err)
	}
	if err = os.Symlink(t.TempDir(), filepath.Join(root, "outside")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../a.nfo", "movie.mkv", "outside/a.nfo", "/file.nfo"} {
		req.File = name
		data, _ := json.Marshal(req)
		var out bytes.Buffer
		if Serve(root, strings.NewReader(string(data)+"\n\"bad\""), &out) == nil {
			t.Fatal(name)
		}
	}
}
