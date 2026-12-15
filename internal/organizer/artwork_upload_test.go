package organizer

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"popcorn/internal/media"
	"testing"
)

func TestStudioLocalArtwork(t *testing.T) {
	h := newHarness(t)
	dir, it := h.libraryMovie(t)
	h.items[0].TMDbID = ""
	h.items[0].IMDbID = ""
	if err := os.Remove(nfoFor(it.Path)); err != nil {
		t.Fatal(err)
	}
	d, err := h.s.StudioTitleDetail(h.ctx, "m:7")
	if err != nil {
		t.Fatal(err)
	}
	h.s.exportMu.Lock()
	defer h.s.exportMu.Unlock()
	d.NFO.Title = "Pending metadata"
	d, err = h.s.SaveMetadata(h.ctx, "m:7", d.NFO, &d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 20, 30))); err != nil {
		t.Fatal(err)
	}
	for kind, file := range map[string]string{"poster": "poster.png", "logo": "clearlogo.png", "fanart": "fanart.png"} {
		st, err := h.s.StudioUploadArtwork(h.ctx, "m:7", kind, 0, data.Bytes())
		if err != nil || st.File != file {
			t.Fatal(st, err)
		}
		if _, err = h.s.StudioUploadArtwork(h.ctx, "m:7", kind, 0, data.Bytes()[:35]); err == nil {
			t.Fatal("accepted truncated PNG")
		}
		got, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || !bytes.Equal(got, data.Bytes()) {
			t.Fatal("lost artwork", err)
		}
	}
	after, _, err := h.s.savedDetail(h.ctx, "m:7")
	if err != nil || after.Revision != d.Revision || after.NFO.Title != "Pending metadata" || after.ExportState != "pending" || !after.Title.HasPoster || !after.Title.HasLogo || !after.Title.HasFanart {
		t.Fatal(after.Title, after.ExportState, err)
	}
	if _, err = h.s.StudioUploadArtwork(h.ctx, "m:7", "season", 1, data.Bytes()); err == nil {
		t.Fatal("accepted movie season")
	}
	if _, err = h.s.StudioUploadArtwork(h.ctx, "m:7", "../anything", 0, data.Bytes()); err == nil {
		t.Fatal("accepted arbitrary filename")
	}
}
func TestStudioUploadSeason(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.shows, "Test")
	folder := filepath.Join(dir, "Season 1")
	if err := os.MkdirAll(folder, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "Episode.mkv")
	if err := os.WriteFile(path, []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}
	h.items = []media.Item{{ID: 7, Kind: "episode", LibraryID: "tv", ShowTitle: "Test", SeasonNumber: 1, EpisodeNumber: 1, Path: path}}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 20, 30))); err != nil {
		t.Fatal(err)
	}
	st, err := h.s.StudioUploadArtwork(h.ctx, "s:"+dir, "season", 1, data.Bytes())
	if err != nil || st.File != "season01-poster.png" {
		t.Fatal(st, err)
	}
	if _, err := os.Stat(filepath.Join(folder, st.File)); err != nil {
		t.Fatal(err)
	}
}
