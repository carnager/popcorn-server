package organizer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"popcorn/internal/media"
)

func TestStudioCatalogDetailAndNFOPatch(t *testing.T) {
	h := newHarness(t)
	dir, video := h.libraryMovie(t)
	_ = os.WriteFile(filepath.Join(dir, "poster.jpg"), []byte("\xff\xd8\xff\xe0p"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "fanart.jpg"), []byte("\xff\xd8\xff\xe0f"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "clearlogo.png"), []byte("\x89PNG\r\n\x1a\nl"), 0o644)

	cat, err := h.s.StudioCatalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Titles) != 1 || cat.Titles[0].ID != "m:7" || !cat.Titles[0].HasNFO {
		t.Fatalf("unexpected catalog: %+v", cat.Titles)
	}

	det, err := h.s.StudioTitleDetail(context.Background(), "m:7")
	if err != nil {
		t.Fatal(err)
	}
	if det.NFO.Title != "Test & Film" || det.NFO.TMDbID != "10" || det.NFO.IMDbID != "tt123" {
		t.Fatalf("unexpected NFO detail: %+v", det.NFO)
	}

	// Patch NFO surgically and confirm untouched tags (metacritic rating, userrating, comments) survive.
	in := det.NFO
	in.Title = "Auslöschung (Edited)"
	in.SortTitle = "Ausloeschung"
	in.Set = "Southern Reach"
	in.Genres = []string{"Sci-Fi", "Mystery"}
	in.Tagline = "Into Area X"
	updated, err := h.s.StudioSaveNFO(context.Background(), "m:7", in)
	if err != nil {
		t.Fatal(err)
	}
	if updated.NFO.Title != "Auslöschung (Edited)" || updated.NFO.Set != "Southern Reach" || len(updated.NFO.Genres) != 2 {
		t.Fatalf("unexpected saved NFO: %+v", updated.NFO)
	}
	raw, _ := os.ReadFile(strings.TrimSuffix(video.Path, ".mkv") + ".nfo")
	text := string(raw)
	for _, keep := range []string{"tinyMediaManager", `name="metacritic"`, "<userrating>9</userrating>", "<name>Southern Reach</name>", "<tagline>Into Area X</tagline>"} {
		if !strings.Contains(text, keep) {
			t.Errorf("expected patched NFO to contain %q:\n%s", keep, text)
		}
	}
}

func TestStudioRescrapeSelectiveAndArtworkSwap(t *testing.T) {
	h := newHarness(t)
	dir, video := h.libraryMovie(t)
	nfoPath := strings.TrimSuffix(video.Path, ".mkv") + ".nfo"

	// Rescrape only cast — original title "Test & Film" and metacritic rating must stay untouched.
	det, err := h.s.StudioRescrape(context.Background(), "m:7", 10, []string{"cast"})
	if err != nil {
		t.Fatal(err)
	}
	if det.NFO.Title != "Test & Film" {
		t.Fatalf("cast-only rescrape overwrote title: %q", det.NFO.Title)
	}
	raw, _ := os.ReadFile(nfoPath)
	if !strings.Contains(string(raw), `name="metacritic"`) {
		t.Fatalf("cast-only rescrape lost metacritic rating")
	}

	// Artwork options + apply
	opts, err := h.s.StudioArtworkOptions(context.Background(), "m:7", "poster", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Candidates) == 0 {
		t.Fatalf("expected poster candidates, got %+v", opts)
	}
	st, err := h.s.StudioApplyArtwork(context.Background(), "m:7", "poster", 0, opts.Candidates[0].FullURL)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Present || st.File != "poster.jpg" {
		t.Fatalf("unexpected applied poster status: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "poster.jpg")); err != nil {
		t.Fatalf("poster.jpg missing on disk: %v", err)
	}
}

func TestStudioHygieneScanAndApply(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.movies, "Legacy Film (2015)")
	_ = os.MkdirAll(dir, 0o755)
	video := filepath.Join(dir, "Legacy Film (2015).mkv")
	nfo := filepath.Join(dir, "Legacy Film (2015).nfo")
	sceneNFO := filepath.Join(dir, "legacy.film.2015.1080p-group.nfo")
	_ = os.WriteFile(video, []byte("v"), 0o644)
	_ = os.WriteFile(sceneNFO, []byte("===== ASCII SCENE NFO ====="), 0o644)
	_ = os.WriteFile(nfo, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<movie>
  <title>Legacy Film</title>
  <uniqueid type="imdb" default="true">tt123</uniqueid>
  <actor>
    <name>Jane Doe</name>
    <thumb>/config/metadata/People/J/Jane Doe/folder.jpg</thumb>
  </actor>
</movie>
`), 0o644)
	h.items = []media.Item{
		{ID: 91, Kind: "movie", LibraryID: "movies", Title: "Legacy Film", Year: 2015, Path: video, IMDbID: "tt123"},
	}

	rep, err := h.s.StudioHygieneScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.SceneNFOCount != 1 || rep.DeadThumbNFOs != 1 || rep.MissingTMDbNFOs != 1 {
		t.Fatalf("unexpected hygiene report: %+v", rep)
	}

	res, err := h.s.StudioHygieneApply(context.Background(), StudioHygieneApplyRequest{
		FixDeadThumbs:   true,
		FillTMDbIDs:     true,
		RemoveSceneNFOs: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.SceneNFOsRemoved != 1 || res.ThumbsStripped != 1 {
		t.Fatalf("unexpected hygiene apply result: %+v", res)
	}
	if fileExists(sceneNFO) {
		t.Errorf("scene NFO should have been removed")
	}
	after, _ := os.ReadFile(nfo)
	if strings.Contains(string(after), "/config/metadata/") {
		t.Errorf("legacy /config thumb still present:\n%s", after)
	}
}

func TestStudioRenamePreviewAndApply(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.movies, "messy.movie.dir")
	_ = os.MkdirAll(dir, 0o755)
	video := filepath.Join(dir, "messy.file.2019.mkv")
	nfo := filepath.Join(dir, "messy.file.2019.nfo")
	sub := filepath.Join(dir, "messy.file.2019.de.srt")
	_ = os.WriteFile(video, []byte("v"), 0o644)
	_ = os.WriteFile(nfo, []byte(`<movie><title>Clean Movie</title></movie>`), 0o644)
	_ = os.WriteFile(sub, []byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"), 0o644)
	h.items = []media.Item{
		{ID: 55, Kind: "movie", LibraryID: "movies", Title: "Clean Movie", Year: 2019, Path: video, Width: 1920, Height: 1080, VideoCodec: "hevc"},
	}

	req := StudioRenameRequest{
		IDs:       []string{"m:55"},
		Templates: DefaultRenameTemplates(),
	}
	prev, err := h.s.StudioRenamePreview(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if prev.Conflicts != 0 || len(prev.Ops) != 2 {
		t.Fatalf("expected 2 conflict-free ops (dir + file), got %+v", prev)
	}

	applied, err := h.s.StudioRenameApply(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if applied.Renamed != 2 || len(applied.Errors) != 0 {
		t.Fatalf("unexpected apply result: %+v", applied)
	}
	wantDir := filepath.Join(h.movies, "Clean Movie (2019)")
	for _, f := range []string{"Clean Movie (2019).mkv", "Clean Movie (2019).nfo", "Clean Movie (2019).de.srt"} {
		if !fileExists(filepath.Join(wantDir, f)) {
			t.Errorf("expected renamed file %s in %s", f, wantDir)
		}
	}
}
