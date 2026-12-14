package organizer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

func TestOfflineMetadataExport(t *testing.T) {
	h := newHarness(t)
	dir, it := h.libraryMovie(t)
	ctx := context.Background()
	store := media.NewStore(h.s.db)
	if err := store.UpsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.db.Exec("UPDATE media_items SET id=7"); err != nil {
		t.Fatal(err)
	}
	d, err := h.s.StudioTitleDetail(ctx, "m:7")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(dir, dir+".offline"); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"First", "Second"} {
		d.NFO.Title = title
		d, err = h.s.SaveMetadata(ctx, "m:7", d.NFO, &d.Revision)
		if err != nil {
			t.Fatal(err)
		}
	}
	zero := int64(0)
	if _, err = h.s.SaveMetadata(ctx, "m:7", d.NFO, &zero); !errors.Is(err, ErrStaleMetadata) {
		t.Fatal(err)
	}
	if err = store.UpsertItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	saved, err := store.GetItem(ctx, 7)
	if err != nil || saved.Title != "Second" {
		t.Fatal(saved, err)
	}
	if err = os.Rename(dir+".offline", dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Ausloeschung (2018).nfo")
	if err = os.WriteFile(path, []byte("<movie>external</movie>"), 0644); err != nil {
		t.Fatal(err)
	}
	h.wait("conflict", func() bool {
		d, _, err := h.s.savedDetail(ctx, "m:7")
		return err == nil && d.ExportState == "conflict"
	})
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "<movie>external</movie>" {
		t.Fatal(string(b), err)
	}
	d, err = h.s.StudioTitleDetail(ctx, "m:7")
	if err != nil || d.NFO.Title != "Second" {
		t.Fatal(d, err)
	}
	review, err := h.s.ReviewExport(ctx, "m:7")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("<movie><title>External</title></movie>"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.ResolveExport(ctx, "m:7", review.Revision, review.Fingerprint, "saved"); !errors.Is(err, ErrStaleMetadata) {
		t.Fatal(err)
	}
	review, err = h.s.ReviewExport(ctx, "m:7")
	if err != nil {
		t.Fatal(err)
	}
	chosen, err := h.s.ResolveExport(ctx, "m:7", review.Revision, review.Fingerprint, "disk")
	if err != nil || chosen.NFO.Title != "External" {
		t.Fatal(chosen, err)
	}
}

func TestStudioInventoryAfterRestartWithoutStorage(t *testing.T) {
	h := newHarness(t)
	dir, item := h.libraryMovie(t)
	store := media.NewStore(h.s.db)
	if err := store.UpsertItem(h.ctx, item); err != nil {
		t.Fatal(err)
	}
	opts := Options{DB: h.s.db, Libraries: h.s.libs, ItemByID: store.GetItem, Items: store.AllItems, Log: h.s.log}
	first := New(h.ctx, opts)
	if err := first.refreshBatch(h.ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".offline"); err != nil {
		t.Fatal(err)
	}
	restarted := New(h.ctx, opts)
	cat, err := restarted.StudioCatalogFast(h.ctx)
	if err != nil || len(cat.Titles) != 1 || cat.Titles[0].Title != "Test & Film" || cat.Probing {
		t.Fatal(cat, err)
	}
	d, err := restarted.StudioTitleDetail(h.ctx, cat.Titles[0].ID)
	if err != nil || d.NFO.Title != "Test & Film" {
		t.Fatal(d, err)
	}
	before := d
	d.NFO.Title = "Saved offline"
	if _, err = restarted.SaveMetadata(h.ctx, cat.Titles[0].ID, d.NFO, &d.Revision); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+".offline", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.db.Exec("UPDATE studio_metadata SET due=0"); err != nil {
		t.Fatal(err)
	}
	resumed := New(h.ctx, opts)
	if err := resumed.exportOne(h.ctx); err != nil {
		t.Fatal(err)
	}
	target, _, err := resumed.resolveStudioTitleLite(h.ctx, before.Title.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := resumed.rememberDetail(h.ctx, target, before, "<movie/>", before.Revision); err != nil {
		t.Fatal(err)
	}
	got, _, err := resumed.savedDetail(h.ctx, before.Title.ID)
	if err != nil || got.NFO.Title != "Saved offline" {
		t.Fatal(got, err)
	}
	nfo, ok := readStudioNFO(d.NFOPath, dir, nil)
	if !ok || nfo.Title != "Saved offline" {
		t.Fatal(nfo)
	}
}

func TestIndexedEpisodeExportAndConflict(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.shows, "Test")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "Test S01E01.mkv")
	original := "<episodedetails><title>Old</title><watched>true</watched></episodedetails>"
	if err := os.WriteFile(video, []byte("vid"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nfoFor(video), []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	store := media.NewStore(h.s.db)
	item := media.Item{LibraryID: "tv", Kind: "episode", ShowTitle: "Test", SeasonNumber: 1, EpisodeNumber: 1, Title: "Old", EpisodeTitle: "Old", Path: video, NFOPath: nfoFor(video)}
	if err := store.UpsertItem(h.ctx, item); err != nil {
		t.Fatal(err)
	}
	if err := store.BackfillSidecars(h.ctx, "tv", h.s.log); err != nil {
		t.Fatal(err)
	}
	var err error
	h.items, err = store.AllItems(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	show, _, err := h.s.resolveStudioTitleLite(h.ctx, "s:"+dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".offline"); err != nil {
		t.Fatal(err)
	}
	target, d, raw, err := h.s.episodeInput(h.ctx, show, show.episodes[0])
	if err != nil || raw != original {
		t.Fatal(raw, err)
	}
	next := "<episodedetails><title>Saved</title><plot>Changed</plot><watched>true</watched></episodedetails>"
	if _, err = h.s.commitDocument(h.ctx, target, d, next, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertItem(h.ctx, item); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetItem(h.ctx, target.item.ID)
	if err != nil || got.EpisodeTitle != "Saved" || got.Overview != "Changed" {
		t.Fatal(got, err)
	}
	if err := os.Rename(dir+".offline", dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nfoFor(video), []byte("<episodedetails><title>Disk</title></episodedetails>"), 0644); err != nil {
		t.Fatal(err)
	}
	h.wait("episode conflict", func() bool {
		d, _, err := h.s.savedDetail(h.ctx, target.ID)
		return err == nil && d.ExportState == "conflict"
	})
	review, err := h.s.ReviewExport(h.ctx, target.ID)
	if err != nil || review.Saved != next {
		t.Fatal(review, err)
	}
	if _, err := h.s.ResolveExport(h.ctx, target.ID, review.Revision, review.Fingerprint, "saved"); err != nil {
		t.Fatal(err)
	}
	h.wait("episode export", func() bool { b, _ := os.ReadFile(nfoFor(video)); return string(b) == next })
}

func TestExclusiveExportPreservesNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.nfo")
	if err := os.WriteFile(path, []byte("external"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomicDocument(path, []byte("queued"), true); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "external" {
		t.Fatal(string(b), err)
	}
}

func TestFillDoesNotReplacePendingMetadata(t *testing.T) {
	h := newHarness(t)
	_, item := h.libraryMovie(t)
	title, _, err := h.s.resolveStudioTitleLite(h.ctx, "m:7")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(nfoFor(item.Path)); err != nil {
		t.Fatal(err)
	}
	d, err := h.s.StudioTitleDetail(h.ctx, title.ID)
	if err != nil {
		t.Fatal(err)
	}
	d.NFO.Title = "My edit"
	if _, err = h.s.SaveMetadata(h.ctx, title.ID, d.NFO, &d.Revision); err != nil {
		t.Fatal(err)
	}
	added := 0
	if err = h.s.fillDocument(h.ctx, title, nil, []byte("<movie><title>Provider</title></movie>"), &added); err != nil {
		t.Fatal(err)
	}
	saved, _, err := h.s.savedDetail(h.ctx, title.ID)
	if err != nil || added != 0 || saved.NFO.Title != "My edit" {
		t.Fatal(added, saved, err)
	}
}

func TestRestorePendingExportAfterLostAcknowledgement(t *testing.T) {
	h := newHarness(t)
	_, item := h.libraryMovie(t)
	store := media.NewStore(h.s.db)
	if err := store.UpsertItem(h.ctx, item); err != nil {
		t.Fatal(err)
	}
	// Keep the original server from acknowledging the simulated interrupted write.
	h.s.exportMu.Lock()
	defer h.s.exportMu.Unlock()
	source := &Service{db: h.s.db, libs: h.s.libs, itemByID: store.GetItem}
	d, err := source.StudioTitleDetail(h.ctx, "m:1")
	if err != nil {
		t.Fatal(err)
	}
	d.NFO.Title = "Recovered"
	next, err := source.SaveMetadata(h.ctx, "m:1", d.NFO, &d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := source.savedDetail(h.ctx, "m:1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.db.Exec("UPDATE studio_metadata SET writing=xml,due=0 WHERE title_id='m:1'"); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "restore.db")
	if _, err := source.db.Exec("VACUUM INTO ?", backup); err != nil {
		t.Fatal(err)
	}
	// File replacement succeeded after the snapshot. Recovery must acknowledge
	// it without replacing the file again or losing the saved revision.
	if err := writeAtomicFile(next.NFOPath, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(next.NFOPath)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var check string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil || check != "ok" {
		t.Fatal(check, err)
	}
	restored := &Service{db: db, libs: h.s.libs, itemByID: media.NewStore(db).GetItem}
	if err := restored.exportOne(h.ctx); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(next.NFOPath)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("already exported file replaced", err)
	}
	got, _, err := restored.savedDetail(h.ctx, "m:1")
	if err != nil || got.ExportState != "synced" || got.Revision != next.Revision || got.NFO.Title != "Recovered" {
		t.Fatal(got, err)
	}
}

func TestLibraryExportPauseAndResume(t *testing.T) {
	h := newHarness(t)
	_, item := h.libraryMovie(t)
	h.s.exportMu.Lock()
	defer h.s.exportMu.Unlock()
	libs := append([]config.Library(nil), h.s.libs...)
	libs[0].PauseNFOExports = true
	s := &Service{db: h.s.db, items: h.s.items, libs: libs}
	d, err := s.StudioTitleDetail(h.ctx, "m:7")
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"First", "Latest"} {
		d.NFO.Title = title
		d, err = s.SaveMetadata(h.ctx, "m:7", d.NFO, &d.Revision)
		if err != nil || d.ExportState != "paused" {
			t.Fatal(d, err)
		}
	}
	if _, err = s.db.Exec("UPDATE studio_metadata SET due=0"); err != nil {
		t.Fatal(err)
	}
	if err = s.exportOne(h.ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(nfoFor(item.Path)); err != nil || string(raw) != sampleNFO {
		t.Fatal(string(raw), err)
	}
	queue, err := s.ExportQueue(h.ctx)
	if err != nil || len(queue.Paused) != 1 || len(queue.Documents) != 1 || queue.Documents[0].ID != "m:7" || queue.Documents[0].State != "paused" {
		t.Fatal(queue, err)
	}
	if state := s.visibleExportState("tv", "pending"); state != "pending" {
		t.Fatal(state)
	}
	libs[0].PauseNFOExports = false
	s.UpdateConfig(libs, nil, "", "", "", "", "", "")
	if err = s.exportOne(h.ctx); err != nil {
		t.Fatal(err)
	}
	queue, err = s.ExportQueue(h.ctx)
	if err != nil || len(queue.Paused) != 0 || len(queue.Documents) != 0 {
		t.Fatal(queue, err)
	}
	if doc, ok := readStudioNFO(nfoFor(item.Path), filepath.Dir(item.Path), nil); !ok || doc.Title != "Latest" {
		t.Fatal(doc)
	}
}
