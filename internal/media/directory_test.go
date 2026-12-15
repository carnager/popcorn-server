package media

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"popcorn/internal/config"
	"popcorn/internal/inventory"
)

func TestScannerInventoryParity(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "movie.mkv")
	poster := filepath.Join(dir, "movie-poster.jpg")
	mustWrite(t, poster, "image")
	list, err := inventory.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	stale := inventory.Directory{Modified: list.Modified - 1}
	for _, hints := range []map[string]inventory.Directory{nil, {dir: list}, {dir: stale}} {
		idx := directoryIndex{hints: hints}
		got, _ := idx.artworkPaths(config.Library{Type: "movies"}, video)
		if got != poster {
			t.Fatal(got)
		}
	}
}

func TestScopedSnapshotAndLiteralRemoval(t *testing.T) {
	s, ctx := newTestStore(t)
	for _, p := range []string{"/movies/a_b/title.mkv", "/movies/acb/title.mkv", "/movies/a_b2/title.mkv"} {
		if err := s.UpsertItem(ctx, Item{LibraryID: "movies", Kind: "movie", Path: p, Title: p}); err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.ScopedSnapshot(ctx, "movies", []string{"/movies/a_b/title.nfo"})
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	if err = s.RemovePathPrefix(ctx, "movies", "/movies/a_b"); err != nil {
		t.Fatal(err)
	}
	all, err := s.LibrarySnapshot(ctx, "movies")
	if err != nil || len(all) != 2 {
		t.Fatal(all, err)
	}
}

func BenchmarkSidecarLookup(b *testing.B) {
	dir := b.TempDir()
	video := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(filepath.Join(dir, "poster.jpg"), []byte("image"), 0644); err != nil {
		b.Fatal(err)
	}
	hints, err := inventory.Read(dir)
	if err != nil {
		b.Fatal(err)
	}
	lib := config.Library{Type: "movies"}
	for _, c := range []struct {
		name string
		idx  *directoryIndex
	}{{"direct", nil}, {"scan", &directoryIndex{}}, {"helper", &directoryIndex{hints: map[string]inventory.Directory{dir: hints}}}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				c.idx.artworkPaths(lib, video)
			}
		})
	}
}

func TestStudioArtworkWinsOnScopedRescan(t *testing.T) {
	store, ctx := newTestStore(t)
	root := t.TempDir()
	lib := config.Library{ID: "movies", Type: "movies", Path: root}
	dir := filepath.Join(root, "Bāhubali (2015)")
	mustMkdirAll(t, dir)
	stem := filepath.Join(dir, "Bāhubali - The Beginning (2015)")
	video := stem + ".mkv"
	mustWrite(t, video, "video")
	oldPoster, oldBackdrop := stem+"-poster.jpg", stem+"-fanart.jpg"
	for _, path := range []string{oldPoster, oldBackdrop, stem + "-backdrop.png"} {
		mustWrite(t, path, "old")
		mustChtimes(t, path, 1000)
	}
	info := mustStat(t, video)
	existing := Item{Path: video, Kind: "movie", LibraryID: lib.ID, Title: "Bāhubali", DurationMS: 123000, StreamsKnown: true, SizeBytes: info.Size(), MTimeUnix: info.ModTime().Unix(), PosterPath: oldPoster, BackdropPath: oldBackdrop, PosterMTimeUnix: 1000, BackdropMTimeUnix: 1000}
	if err := store.UpsertItem(ctx, existing); err != nil {
		t.Fatal(err)
	}
	poster, backdrop := filepath.Join(dir, "poster.webp"), filepath.Join(dir, "fanart.jpg")
	for _, path := range []string{poster, backdrop} {
		mustWrite(t, path, "new")
		mustChtimes(t, path, 1000)
	}
	scanner := NewScanner(config.Config{}, store, slog.Default())
	if !scanner.scanFileChanged(lib, video, info, existing) {
		t.Fatal("missed path-only artwork change")
	}
	if err := scanner.ScanPaths(ctx, lib, []string{dir}); err != nil {
		t.Fatal(err)
	}
	items, err := store.AllItems(ctx)
	if err != nil || len(items) != 1 || items[0].PosterPath != poster || items[0].BackdropPath != backdrop {
		t.Fatal(items, err)
	}
	existing.PosterPath, existing.BackdropPath = poster, backdrop
	if scanner.scanFileChanged(lib, video, info, existing) {
		t.Fatal("unchanged artwork triggered scan")
	}
	// The flat case must ignore generic artwork lying beside another movie.
	lib.Path = dir
	p, b := scanner.files.artworkPaths(lib, video)
	if p != oldPoster || b != oldBackdrop {
		t.Fatal(p, b)
	}
}
