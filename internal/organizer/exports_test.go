package organizer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
