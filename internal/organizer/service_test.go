package organizer

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"popcorn/internal/database"
	"popcorn/internal/media"
)

// A download that lands just before a scan must not stay in "Downloading"
// until someone happens to rescan.
func TestSettlingDownloadIsRecheckedAutomatically(t *testing.T) {
	old := settleTime
	settleTime = 150 * time.Millisecond
	t.Cleanup(func() { settleTime = old })
	db, err := database.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{
		DB: db, Log: slog.New(slog.DiscardHandler),
		Items:   func(context.Context) ([]media.Item, error) { return nil, nil },
		ShowTMDbID: func(context.Context, string, string) string { return "" },
	})
	if err := s.SetFolders(ctx, []string{root}); err != nil {
		t.Fatal(err)
	}
	touch(t, root, "Some.Film.2019.German.1080p.WEB.x264-X/film.mkv", 700<<20)
	s.State() // someone has the page open
	s.Refresh(ctx)
	sawBusy := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := s.State()
		if st.Counts[StatusBusy] == 1 {
			sawBusy = true
		}
		if sawBusy && st.Counts[StatusBusy] == 0 && len(st.Releases) == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("still settling: sawBusy=%v counts=%v", sawBusy, s.State().Counts)
}

func TestMarkSettledBypassesSettlingDelay(t *testing.T) {
	old := settleTime
	settleTime = 30 * time.Second
	t.Cleanup(func() { settleTime = old })
	db, err := database.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Options{
		DB: db, Log: slog.New(slog.DiscardHandler),
		Items:   func(context.Context) ([]media.Item, error) { return nil, nil },
		ShowTMDbID: func(context.Context, string, string) string { return "" },
	})
	if err := s.SetFolders(ctx, []string{root}); err != nil {
		t.Fatal(err)
	}
	relDir := filepath.Join(root, "Some.Film.2019.German.1080p.WEB.x264-X")
	touch(t, root, "Some.Film.2019.German.1080p.WEB.x264-X/film.mkv", 700<<20)
	s.MarkSettled(relDir)
	s.Refresh(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := s.State()
		if !st.Scanning && len(st.Releases) == 1 {
			if st.Counts[StatusBusy] != 0 {
				t.Fatalf("expected settled release not to be busy, got counts=%v", st.Counts)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for scan")
}
