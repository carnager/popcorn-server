package organizer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"popcorn/internal/media"
)

func TestStudioDeleteTitleTrashAndPermanent(t *testing.T) {
	h := newHarness(t)

	// Point XDG_DATA_HOME into the same temp dir so Linux system trash is testable
	// without touching the user's real ~/.local/share/Trash.
	xdg := filepath.Join(t.TempDir(), "xdg")
	t.Setenv("XDG_DATA_HOME", xdg)

	// 1. Dedicated movie folder -> Move to Trash
	dir1 := filepath.Join(h.movies, "Trash Me (2024)")
	if err := os.MkdirAll(dir1, 0o755); err != nil {
		t.Fatal(err)
	}
	v1 := filepath.Join(dir1, "Trash Me (2024).mkv")
	_ = os.WriteFile(v1, []byte("video-bytes"), 0o644)
	_ = os.WriteFile(filepath.Join(dir1, "poster.jpg"), []byte("img"), 0o644)

	// 2. Dedicated movie folder -> Permanent delete
	dir2 := filepath.Join(h.movies, "Nuke Me (2025)")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	v2 := filepath.Join(dir2, "Nuke Me (2025).mkv")
	_ = os.WriteFile(v2, []byte("permanent-video"), 0o644)

	// 3. Flat movie + companion + unrelated sibling in library root
	flatVid := filepath.Join(h.movies, "Flat Movie (2020).mkv")
	flatNfo := filepath.Join(h.movies, "Flat Movie (2020).nfo")
	flatSub := filepath.Join(h.movies, "Flat Movie (2020).en.srt")
	keepVid := filepath.Join(h.movies, "Keep Me (2021).mkv")
	_ = os.WriteFile(flatVid, []byte("flat-video"), 0o644)
	_ = os.WriteFile(flatNfo, []byte("<movie/>"), 0o644)
	_ = os.WriteFile(flatSub, []byte("1\n"), 0o644)
	_ = os.WriteFile(keepVid, []byte("precious"), 0o644)

	// 4. TV show folder -> Move to Trash
	showDir := filepath.Join(h.shows, "Short Show (2023)")
	ep1 := filepath.Join(showDir, "Season 1", "Short Show - S01E01.mkv")
	if err := os.MkdirAll(filepath.Dir(ep1), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(ep1, []byte("ep1-data"), 0o644)

	h.items = []media.Item{
		{ID: 101, LibraryID: "movies", Kind: "movie", Title: "Trash Me", Year: 2024, Path: v1},
		{ID: 102, LibraryID: "movies", Kind: "movie", Title: "Nuke Me", Year: 2025, Path: v2},
		{ID: 103, LibraryID: "movies", Kind: "movie", Title: "Flat Movie", Year: 2020, Path: flatVid},
		{ID: 104, LibraryID: "movies", Kind: "movie", Title: "Keep Me", Year: 2021, Path: keepVid},
		{ID: 201, LibraryID: "tv", Kind: "episode", ShowTitle: "Short Show", SeasonNumber: 1, EpisodeNumber: 1, Path: ep1},
	}

	ctx := context.Background()

	// Case 1: Trash dedicated movie folder
	res1, err := h.s.StudioDeleteTitle(ctx, "m:101", false)
	if err != nil {
		t.Fatalf("trash movie: %v", err)
	}
	if exists(dir1) {
		t.Fatalf("expected %s to be moved out of library", dir1)
	}
	if res1.TrashedTo == "" || !exists(res1.TrashedTo) {
		t.Fatalf("expected trashed folder at %q", res1.TrashedTo)
	}
	if res1.RemovedFiles != 2 || res1.Reclaimed == 0 {
		t.Fatalf("unexpected stats: %+v", res1)
	}
	if runtime.GOOS == "linux" && res1.TrashMode == "system" {
		infoPath := filepath.Join(xdg, "Trash", "info", filepath.Base(res1.TrashedTo)+".trashinfo")
		raw, err := os.ReadFile(infoPath)
		if err != nil {
			t.Fatalf("expected .trashinfo at %s: %v", infoPath, err)
		}
		if !strings.Contains(string(raw), "[Trash Info]") || !strings.Contains(string(raw), "DeletionDate=") {
			t.Fatalf("unexpected .trashinfo content: %s", string(raw))
		}
	}

	// Case 2: Permanent delete dedicated movie folder
	res2, err := h.s.StudioDeleteTitle(ctx, "m:102", true)
	if err != nil {
		t.Fatalf("permanent delete movie: %v", err)
	}
	if exists(dir2) {
		t.Fatalf("expected %s to be deleted", dir2)
	}
	if res2.TrashMode != "permanent" || res2.TrashedTo != "" {
		t.Fatalf("expected permanent mode with empty TrashedTo, got %+v", res2)
	}

	// Case 3: Flat movie deletes only video + same-stem companions, leaving sibling & library root intact
	res3, err := h.s.StudioDeleteTitle(ctx, "m:103", true)
	if err != nil {
		t.Fatalf("delete flat movie: %v", err)
	}
	if exists(flatVid) || exists(flatNfo) || exists(flatSub) {
		t.Fatalf("expected flat movie and companions deleted")
	}
	if !exists(h.movies) || !exists(keepVid) {
		t.Fatalf("flat movie delete damaged library root or sibling movie!")
	}
	if res3.RemovedFiles != 3 || res3.DBPrefix != "" || len(res3.DBPaths) != 1 {
		t.Fatalf("unexpected flat delete result: %+v", res3)
	}

	// Case 4: TV show trash
	res4, err := h.s.StudioDeleteTitle(ctx, "s:"+showDir, false)
	if err != nil {
		t.Fatalf("trash tv show: %v", err)
	}
	if exists(showDir) {
		t.Fatalf("expected TV show folder moved out of library")
	}
	if res4.TrashedTo == "" || !exists(res4.TrashedTo) || res4.DBPrefix != showDir {
		t.Fatalf("unexpected TV delete result: %+v", res4)
	}
}

func TestEnsureStrictlyUnderGuard(t *testing.T) {
	root := t.TempDir()
	if err := ensureStrictlyUnder(root, root); err == nil {
		t.Fatal("expected error when target equals root")
	}
	if err := ensureStrictlyUnder(root, filepath.Dir(root)); err == nil {
		t.Fatal("expected error when target is parent of root")
	}
	child := filepath.Join(root, "Movie (2024)")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureStrictlyUnder(root, child); err != nil {
		t.Fatalf("valid child rejected: %v", err)
	}
}
