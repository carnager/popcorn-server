package organizer

import (
	"os"
	"strings"
	"testing"
)

func TestMetadataHealthOffline(t *testing.T) {
	h := newHarness(t)
	dir, item := h.libraryMovie(t)
	path := nfoFor(item.Path)
	content := "<movie><title>Offline</title><actor><name>Test</name><thumb>/config/old.jpg</thumb></actor></movie>"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.StudioTitleDetail(h.ctx, "m:7"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.checkMetadataBatch(h.ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := h.s.checkMetadataBatch(h.ctx); n != 0 || err != nil {
		t.Fatal("rechecked unchanged XML", n, err)
	}
	rep, err := h.s.MetadataHealth(h.ctx)
	if err != nil || rep.DeadThumbNFOs != 1 || rep.Pending != 0 {
		t.Fatal(rep, err)
	}
	res, err := h.s.StudioHygieneApply(h.ctx, StudioHygieneApplyRequest{FixDeadThumbs: true})
	if err != nil || res.ThumbsStripped != 1 || res.FilesModified != 1 || res.BackupPath != "" {
		t.Fatal(res, err)
	}
	h.wait("incremental health", func() bool {
		rep, err := h.s.MetadataHealth(h.ctx)
		return err == nil && rep.Pending == 0 && rep.DeadThumbNFOs == 0
	})
	h.wait("unavailable storage", func() bool {
		q, err := h.s.ExportQueue(h.ctx)
		return err == nil && len(q.Documents) == 1 && q.Documents[0].Attempts > 0
	})
	if err = h.s.SetExportRate(h.ctx, 0); err == nil {
		t.Fatal("accepted zero")
	}
	if err = h.s.SetExportRate(h.ctx, 4); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(dir+".offline", dir); err != nil {
		t.Fatal(err)
	}
	if err = h.s.SyncNow(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.wait("published repair", func() bool {
		q, err := h.s.ExportQueue(h.ctx)
		return err == nil && q.Rate == 4 && q.LastSuccess != 0 && len(q.Documents) == 0
	})
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "/config/") {
		t.Fatal(string(data), err)
	}
}

func TestHealthDocumentTypes(t *testing.T) {
	for _, tc := range []struct{ id, raw, issue string }{
		{"e:1", "<episodedetails><title>A</title></episodedetails><episodedetails><title>B</title></episodedetails>", "null"},
		{"m:1", "<movie><title>Bad</movie>", "invalid"},
		{"m:1", "<tvshow/>", "inconsistent"},
		{"m:1", "<movie><imdbid>tt123</imdbid></movie>", "missing_tmdb"},
		{"m:1", "<movie/>", "incomplete"},
		{"s:1", "", "missing"},
	} {
		_, _, got := inspectMetadata(tc.id, tc.raw)
		if !strings.Contains(got, tc.issue) {
			t.Error(tc, got)
		}
	}
}

func TestHealthDuplicateRecalculation(t *testing.T) {
	h := newHarness(t)
	const insert = `INSERT INTO studio_metadata(title_id,library_id,media_path,path,detail,xml,base_xml)
 VALUES(?, 'movies', 'media', ?, '{}','<movie><title>Film</title><tmdbid>8</tmdbid></movie>','')`
	for _, id := range []string{"m:7", "m:8"} {
		if _, err := h.s.db.ExecContext(h.ctx, insert, id, id+".nfo"); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want int) {
		t.Helper()
		h.wait("duplicate report", func() bool {
			if _, err := h.s.checkMetadataBatch(h.ctx); err != nil {
				t.Fatal(err)
			}
			rep, err := h.s.MetadataHealth(h.ctx)
			return err == nil && rep.ScannedNFOs == 2 && len(rep.Items) == want && (want == 0 || rep.Items[0].Kind == "duplicate")
		})
	}
	check(2)
	if _, err := h.s.db.ExecContext(h.ctx, "UPDATE studio_metadata SET xml=replace(xml,'8','9') WHERE title_id='m:8'"); err != nil {
		t.Fatal(err)
	}
	check(0)
}

func TestSyncNowPreservesPausesAndConflicts(t *testing.T) {
	h := newHarness(t)
	h.s.exportMu.Lock()
	defer h.s.exportMu.Unlock()
	h.s.mu.Lock()
	for i, lib := range h.s.libs {
		h.s.libs[i].PauseNFOExports = lib.ID == "movies"
	}
	h.s.mu.Unlock()
	_, err := h.s.db.ExecContext(h.ctx, `INSERT INTO studio_metadata(title_id,library_id,media_path,path,detail,xml,base_xml,state,due) VALUES
 ('m:1','movies','a','a.nfo','{}','','','pending',123),
 ('e:2','tv','b','b.nfo','{}','','','conflict',123),
 ('e:3','tv','c','c.nfo','{}','','','pending',123)`)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.s.SyncNow(h.ctx); err != nil {
		t.Fatal(err)
	}
	q, err := h.s.ExportQueue(h.ctx)
	if err != nil || len(q.Documents) != 3 {
		t.Fatal(q, err)
	}
	for _, d := range q.Documents {
		if (d.Due == 0) != (d.ID == "e:3") || (d.ID == "e:2" && d.State != "conflict") || (d.ID == "m:1" && d.State != "paused") {
			t.Fatal(d)
		}
	}
}
