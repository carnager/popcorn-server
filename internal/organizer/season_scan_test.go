package organizer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"popcorn/internal/config"
	"popcorn/internal/media"
)

func TestSeasonScope(t *testing.T) {
	h := newHarness(t)
	show := filepath.Join(h.shows, "Example")
	dir := filepath.Join(show, "Season 1")
	h.items = []media.Item{
		{ID: 1, LibraryID: "tv", Kind: "episode", SeasonNumber: 1, EpisodeNumber: 1, Path: filepath.Join(dir, "one.mkv")},
		{ID: 2, LibraryID: "tv", Kind: "episode", SeasonNumber: 1, EpisodeNumber: 2, Path: filepath.Join(dir, "two.mkv")},
		{ID: 3, LibraryID: "tv", Kind: "episode", SeasonNumber: 2, EpisodeNumber: 1, Path: filepath.Join(show, "Season 2", "three.mkv")},
	}
	h.s.tmdb = nil
	result := make(chan []string, 1)
	initial, err := h.s.RescanSeason(h.ctx, "s:"+show, 1, func(_ context.Context, lib config.Library, paths []string) error {
		result <- paths
		return errors.New("offline")
	})
	if err != nil || !initial.Task.Running || initial.Task.Subject != "Example · Season 1" {
		t.Fatal(initial, err)
	}
	select {
	case paths := <-result:
		if len(paths) != 1 || paths[0] != dir {
			t.Fatal(paths)
		}
	case <-time.After(time.Second):
		t.Fatal("missing scan")
	}
	for i := 0; i < 100 && h.s.UpkeepState().Task.Running; i++ {
		time.Sleep(time.Millisecond)
	}
	if task := h.s.UpkeepState().Task; task.Error != "offline" || task.Running {
		t.Fatal(task)
	}
	h.items[2].Path = filepath.Join(dir, "three.mkv")
	if paths := seasonPaths(show, h.items, 1); len(paths) != 2 || paths[0] != h.items[0].Path || paths[1] != h.items[1].Path {
		t.Fatal(paths)
	}
	if paths := seasonPaths(show, h.items, 0); len(paths) != 0 {
		t.Fatal(paths)
	}
}

func TestEditStudioEpisode(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.shows, "Show", "Season 1")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "Show.S01E01.mkv")
	if err := os.WriteFile(video, []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}
	xml := "<episodedetails><season>1</season><episode>1</episode><title>Old</title><aired>2004-01-02</aired><watched>true</watched><uniqueid type=\"tmdb\">123</uniqueid></episodedetails>"
	if err := os.WriteFile(nfoFor(video), []byte(xml), 0644); err != nil {
		t.Fatal(err)
	}
	h.items = []media.Item{{ID: 12, Kind: "episode", LibraryID: "tv", SeasonNumber: 1, EpisodeNumber: 1, Path: video, VideoCodec: "av1"}}
	d, err := h.s.StudioTitleDetail(h.ctx, "e:12")
	if err != nil || d.NFO.Title != "Old" || d.NFO.Premiered != "2004-01-02" || d.Title.VideoCodec != "av1" {
		t.Fatal(d, err)
	}
	if err = os.Rename(dir, dir+".offline"); err != nil {
		t.Fatal(err)
	}
	d.NFO.Title = "Pilot & friends"
	d.NFO.Plot = "Plot"
	d.NFO.Writers = []string{"Writer"}
	updated, err := h.s.SaveMetadata(h.ctx, "e:12", d.NFO, &d.Revision)
	if err != nil || updated.ExportState != "pending" || updated.Revision != d.Revision+1 {
		t.Fatal(updated, err)
	}
	if _, err = h.s.SaveMetadata(h.ctx, "e:12", d.NFO, &d.Revision); !errors.Is(err, ErrStaleMetadata) {
		t.Fatal(err)
	}
	_, raw, err := h.s.savedDetail(h.ctx, "e:12")
	if err != nil || !strings.Contains(raw, "<watched>true</watched>") || !strings.Contains(raw, "<title>Pilot &amp; friends</title>") || !strings.Contains(raw, "<credits>Writer</credits>") || !strings.Contains(raw, "<uniqueid type=\"tmdb\">123</uniqueid>") {
		t.Fatal(raw, err)
	}
}
