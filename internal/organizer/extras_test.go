package organizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func fakeYtDlp(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDownloadThemeFromThemerrDB(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != organizerUA {
			t.Errorf("User-Agent = %q, want %q", r.Header.Get("User-Agent"), organizerUA)
		}
		switch r.URL.Path {
		case "/tv_shows/themoviedb/1398.json":
			_, _ = w.Write([]byte(`{"id":1398,"youtube_theme_url":"https://www.youtube.com/watch?v=G9BdttCfBTI"}`))
		case "/tv_shows/themoviedb/404.json":
			http.NotFound(w, r)
		case "/tv_shows/themoviedb/999.json":
			_, _ = w.Write([]byte(`{"id":999,"youtube_theme_url":"https://evil.example/video"}`))
		default:
			http.Error(w, "boom", http.StatusBadGateway)
		}
	}))
	defer srv.Close()

	oldBase, oldCooldown := themerrBase, themeCooldown
	themerrBase, themeCooldown = srv.URL, 0
	t.Cleanup(func() { themerrBase, themeCooldown = oldBase, oldCooldown })

	h := newHarness(t)
	h.s.fetchTheme = h.s.downloadTheme
	h.s.ytdlp = fakeYtDlp(t, `
out=""
url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    --) shift; url="$1"; break ;;
    *) shift ;;
  esac
done
if [ "$url" != "https://www.youtube.com/watch?v=G9BdttCfBTI" ]; then
  echo "ERROR: unexpected url $url" >&2
  exit 1
fi
mp3=$(echo "$out" | sed 's/%(ext)s/mp3/')
printf 'ID3sopranos' > "$mp3"
`)

	// Success case
	data, err := h.s.downloadTheme(context.Background(), 1398)
	if err != nil {
		t.Fatalf("downloadTheme(1398): %v", err)
	}
	if string(data) != "ID3sopranos" {
		t.Fatalf("got %q, want ID3sopranos", data)
	}

	// 404 returns nil, nil and caches the miss so a second call does not hit HTTP again
	hitsBefore := hits.Load()
	data, err = h.s.downloadTheme(context.Background(), 404)
	if err != nil || data != nil {
		t.Fatalf("404: got (%q, %v), want (nil, nil)", data, err)
	}
	data, err = h.s.downloadTheme(context.Background(), 404)
	if err != nil || data != nil {
		t.Fatalf("404 cached: got (%q, %v), want (nil, nil)", data, err)
	}
	if hits.Load()-hitsBefore != 1 {
		t.Fatalf("expected cached 404 miss (1 HTTP hit), got %d", hits.Load()-hitsBefore)
	}

	// Non-YouTube URL is rejected
	if _, err := h.s.downloadTheme(context.Background(), 999); err == nil || !strings.Contains(err.Error(), "unexpected theme URL") {
		t.Fatalf("non-YouTube URL: got err=%v", err)
	}

	// Upstream 502 surfaces an error
	if _, err := h.s.downloadTheme(context.Background(), 502); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("502: got err=%v", err)
	}
}

func TestDownloadThemeErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"youtube_theme_url":"https://youtu.be/abc123"}`))
	}))
	defer srv.Close()

	oldBase, oldCooldown := themerrBase, themeCooldown
	themerrBase, themeCooldown = srv.URL, 0
	t.Cleanup(func() { themerrBase, themeCooldown = oldBase, oldCooldown })

	h := newHarness(t)

	// Missing yt-dlp binary
	h.s.ytdlp = filepath.Join(t.TempDir(), "no-such-yt-dlp")
	if _, err := h.s.downloadTheme(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "yt-dlp not found") {
		t.Fatalf("missing yt-dlp: got %v", err)
	}

	// yt-dlp exits non-zero with ERROR line
	h.s.ytdlp = fakeYtDlp(t, `echo "WARNING: something"; echo "ERROR: Video unavailable" >&2; exit 1`)
	if _, err := h.s.downloadTheme(context.Background(), 2); err == nil || err.Error() != "Video unavailable" {
		t.Fatalf("yt-dlp error: got %v, want Video unavailable", err)
	}

	// yt-dlp skips download due to --max-filesize
	h.s.ytdlp = fakeYtDlp(t, `echo "[download] File is larger than max-filesize (35000000 > 31457280). Aborting."`)
	if _, err := h.s.downloadTheme(context.Background(), 3); err == nil || !strings.Contains(err.Error(), "30 MB") {
		t.Fatalf("max-filesize: got %v", err)
	}
}
