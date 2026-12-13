package organizer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"popcorn/internal/media"
)

func TestSharedActorsDirAndConsolidation(t *testing.T) {
	h := newHarness(t)
	shared := filepath.Join(t.TempDir(), ".actors")
	h.s.actorsDir = shared

	// Create two movies with duplicate & unique portraits in per-folder .actors/.
	m1 := filepath.Join(h.movies, "Film One (2020)")
	m2 := filepath.Join(h.movies, "Film Two (2021)")
	_ = os.MkdirAll(filepath.Join(m1, ".actors"), 0o755)
	_ = os.MkdirAll(filepath.Join(m2, ".actors"), 0o755)
	_ = os.WriteFile(filepath.Join(m1, "Film One (2020).nfo"), []byte(`<movie><title>Film One</title></movie>`), 0o644)
	_ = os.WriteFile(filepath.Join(m2, "Film Two (2021).nfo"), []byte(`<movie><title>Film Two</title></movie>`), 0o644)

	smallJPG := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 32)...)
	largeJPG := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 128)...)
	_ = os.WriteFile(filepath.Join(m1, ".actors", "Jane_Doe.jpg"), smallJPG, 0o644)
	_ = os.WriteFile(filepath.Join(m2, ".actors", "Jane_Doe.jpg"), largeJPG, 0o644)
	_ = os.WriteFile(filepath.Join(m2, ".actors", "John_Smith.jpg"), smallJPG, 0o644)

	rep, err := h.s.StudioHygieneScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.LegacyActorDirs != 2 || rep.LegacyActorFiles != 3 {
		t.Fatalf("unexpected legacy actor counts: dirs=%d files=%d", rep.LegacyActorDirs, rep.LegacyActorFiles)
	}

	res, err := h.s.StudioHygieneApply(context.Background(), StudioHygieneApplyRequest{ConsolidateActors: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.ActorsConsolidated != 2 || res.ActorDirsRemoved != 2 {
		t.Fatalf("unexpected consolidation result: %+v", res)
	}
	// Larger Jane_Doe.jpg should have been kept.
	info, err := os.Stat(filepath.Join(shared, "Jane_Doe.jpg"))
	if err != nil || info.Size() != int64(len(largeJPG)) {
		t.Fatalf("expected consolidated larger Jane_Doe.jpg, got err=%v size=%v", err, info)
	}
	if _, err := os.Stat(filepath.Join(shared, "John_Smith.jpg")); err != nil {
		t.Fatalf("expected consolidated John_Smith.jpg: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m1, ".actors")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy m1/.actors removed, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(m2, ".actors")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy m2/.actors removed, got err=%v", err)
	}

	// Manual SaveActorPortrait writes into the shared directory.
	pngBytes := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}, make([]byte, 24)...)
	dest, err := h.s.SaveActorPortrait(context.Background(), "Alice Example", "", pngBytes, "")
	if err != nil {
		t.Fatalf("SaveActorPortrait: %v", err)
	}
	if filepath.Dir(dest) != shared || filepath.Base(dest) != "Alice_Example.png" {
		t.Fatalf("unexpected portrait dest %q", dest)
	}
	if got := h.s.findLocalActorThumb("Alice Example", m1); got != dest {
		t.Fatalf("findLocalActorThumb = %q, want %q", got, dest)
	}
}

func TestUpkeepUsesWikidataFallbackForBlankActorThumbs(t *testing.T) {
	h := newHarness(t)
	shared := filepath.Join(t.TempDir(), ".actors")
	h.s.actorsDir = shared
	wikiJPG := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 40)...)
	h.s.fetchWikidata = func(_ context.Context, name string, _ int) ([]byte, error) {
		if name == "Lucia Moniz" {
			return wikiJPG, nil
		}
		return nil, nil
	}

	dir := filepath.Join(h.movies, "Euro Film (2024)")
	_ = os.MkdirAll(dir, 0o755)
	video := filepath.Join(dir, "Euro Film (2024).mkv")
	_ = os.WriteFile(video, []byte("v"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "poster.jpg"), []byte("p"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "fanart.jpg"), []byte("f"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "clearlogo.png"), []byte("l"), 0o644)
	// Actor has NO <thumb> URL in the NFO at all.
	_ = os.WriteFile(filepath.Join(dir, "Euro Film (2024).nfo"),
		[]byte(`<movie><title>Euro Film</title><uniqueid type="tmdb">10</uniqueid><actor><name>Lucia Moniz</name></actor><actor><name>Unknown Extra</name></actor></movie>`), 0o644)
	h.items = []media.Item{{ID: 91, LibraryID: "movies", Kind: "movie", Title: "Euro Film", Year: 2024, TMDbID: "10", Path: video}}

	st := h.audit()
	if st.Audit.Totals.Actors != 2 {
		t.Fatalf("expected 2 missing actors without thumbs, got %+v", st.Audit.Totals)
	}
	if err := h.s.StartFill(nil, "actors"); err != nil {
		t.Fatal(err)
	}
	task := h.taskDone()
	if task.Added != 1 || task.Failed != 0 {
		t.Fatalf("expected 1 added via Wikidata fallback, got %+v", task)
	}
	if _, err := os.Stat(filepath.Join(shared, "Lucia_Moniz.jpg")); err != nil {
		t.Fatalf("expected Lucia_Moniz.jpg in shared actorsDir: %v", err)
	}
	// Remaining unfindable actor should now be marked unavailable so it doesn't nag.
	after := h.s.UpkeepState().Audit
	if after.Totals.Actors != 0 || after.Unavailable.Actors != 1 {
		t.Fatalf("expected remaining actor moved to unavailable, got totals=%+v unavail=%+v", after.Totals, after.Unavailable)
	}
}
