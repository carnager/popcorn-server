package organizer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"popcorn/internal/media"
)

type notFoundTMDb struct {
	fakeTMDb
}

func (n notFoundTMDb) Get(ctx context.Context, path string, query url.Values, dst any) error {
	if strings.Contains(path, "/3/tv/270756") {
		return fmt.Errorf("tmdb 404 (%w): %s", os.ErrNotExist, path)
	}
	return n.fakeTMDb.Get(ctx, path, query, dst)
}

func startFakeTVDbServer(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/login" {
			var body struct {
				APIKey string `json:"apikey"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.APIKey != "valid-tvdb-key" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"Invalid API key"}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"token":"fake-jwt-token"}}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer fake-jwt-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/series/264220/extended":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"id":               264220,
					"name":             "Star Trek Continues",
					"overview":         "English default overview.",
					"firstAired":       "2013-05-24",
					"averageRuntime":   50,
					"originalCountry":  "usa",
					"originalLanguage": "eng",
					"status":           map[string]any{"name": "Ended"},
					"genres":           []map[string]any{{"name": "Science Fiction"}, {"name": "Adventure"}},
					"originalNetwork":  map[string]any{"name": "YouTube"},
					"remoteIds": []map[string]any{
						{"id": "tt2732442", "type": 2, "sourceName": "IMDB"},
					},
					"contentRatings": []map[string]any{
						{"name": "TV-PG", "country": "usa"},
					},
					"characters": []map[string]any{
						{"id": 1, "name": "Captain James T. Kirk", "personName": "Vic Mignogna", "peopleType": "Actor", "image": "https://artworks.thetvdb.com/banners/person/kirk.jpg", "sort": 1},
					},
					"seasons": []map[string]any{
						{"id": 5001, "number": 1, "type": map[string]any{"id": 1, "type": "official"}},
					},
					"artworks": []map[string]any{
						{"id": 101, "image": "https://artworks.thetvdb.com/banners/posters/264220-1.jpg", "language": "eng", "type": 2, "score": 9.5, "width": 680, "height": 1000},
						{"id": 102, "image": "https://artworks.thetvdb.com/banners/fanart/264220-bg.jpg", "language": "", "type": 3, "score": 9.0, "width": 1920, "height": 1080},
						{"id": 103, "image": "https://artworks.thetvdb.com/banners/seasons/264220-s1.jpg", "language": "eng", "type": 7, "score": 8.5, "width": 680, "height": 1000, "seasonId": 5001},
					},
					"nameTranslations":     []string{"eng", "deu"},
					"overviewTranslations": []string{"eng", "deu"},
				},
			})
		case "/series/264220/translations/deu":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"name":     "Star Trek Continues",
					"overview": "Die Fan-Serie setzt die Fünf-Jahres-Mission fort.",
					"language": "deu",
				},
			})
		case "/series/264220/translations/eng":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"name":     "Star Trek Continues",
					"overview": "English fallback overview.",
					"tagline":  "The mission continues.",
					"language": "eng",
				},
			})
		case "/series/264220/episodes/default/deu":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"episodes": []map[string]any{
						{
							"id":           4560001,
							"seasonNumber": 1,
							"number":       1,
							"name":         "Episode 1", // generic -> should fall back to English title
							"overview":     "",          // empty -> should fall back to English overview
							"aired":        "2013-05-24",
							"runtime":      51,
							"image":        "https://artworks.thetvdb.com/banners/episodes/264220/4560001.jpg",
						},
					},
				},
			})
		case "/series/264220/episodes/default/eng":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"episodes": []map[string]any{
						{
							"id":           4560001,
							"seasonNumber": 1,
							"number":       1,
							"name":         "Pilgrim of Eternity",
							"overview":     "Apollo returns to challenge Captain Kirk.",
							"aired":        "2013-05-24",
							"runtime":      51,
							"image":        "https://artworks.thetvdb.com/banners/episodes/264220/4560001.jpg",
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func setupStarTrekContinues(t *testing.T, h *harness) (showDir, epVideo string) {
	t.Helper()
	showDir = filepath.Join(h.shows, "Star Trek Continues (2013)")
	seasonDir := filepath.Join(showDir, "Season 1")
	_ = os.MkdirAll(seasonDir, 0o755)
	epVideo = filepath.Join(seasonDir, "Star Trek Continues - S01E01.mkv")
	_ = os.WriteFile(epVideo, []byte("video"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "tvshow.nfo"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<tvshow>
  <title>Star Trek Continues</title>
  <tmdbid>270756</tmdbid>
  <uniqueid type="tmdb" default="true">270756</uniqueid>
  <uniqueid type="tvdb">264220</uniqueid>
  <uniqueid type="imdb">tt2732442</uniqueid>
</tvshow>
`), 0o644)
	h.items = []media.Item{
		{
			ID:            101,
			Kind:          "episode",
			LibraryID:     "tv",
			ShowTitle:     "Star Trek Continues",
			Title:         "Episode 1",
			SeasonNumber:  1,
			EpisodeNumber: 1,
			Year:          2013,
			Path:          epVideo,
			TVDbID:        "264220",
			TMDbID:        "270756",
		},
	}
	return showDir, epVideo
}

func TestTVDbFallbackRescrapeArtworkAndFill(t *testing.T) {
	srv := startFakeTVDbServer(t)
	prevBase := tvdbBaseURL
	tvdbBaseURL = srv.URL
	t.Cleanup(func() { tvdbBaseURL = prevBase })

	ctx := context.Background()
	if err := TestTVDbKey(ctx, "wrong-key"); err == nil {
		t.Fatal("expected TestTVDbKey to fail for invalid key")
	}
	if err := TestTVDbKey(ctx, "valid-tvdb-key"); err != nil {
		t.Fatalf("TestTVDbKey failed for valid key: %v", err)
	}

	h := newHarness(t)
	h.s.tmdb = notFoundTMDb{}
	h.s.SetTVDbKey("valid-tvdb-key")
	h.s.SetNFOLanguages("de-DE", "en-US")
	showDir, epVideo := setupStarTrekContinues(t, h)
	titleID := "s:" + showDir

	// 1. Rescrape preview falls back to TVDb when TMDb 404s.
	prev, err := h.s.StudioRescrapePreview(ctx, titleID, 0, []string{"metadata", "cast", "episodes"})
	if err != nil {
		t.Fatalf("StudioRescrapePreview failed on TVDb fallback: %v", err)
	}
	if prev.MatchedTitle != "Star Trek Continues" || prev.MatchedYear != 2013 {
		t.Fatalf("unexpected preview match: %+v", prev)
	}
	if len(prev.EpisodeChanges) != 1 || prev.EpisodeChanges[0].Changes[0].After != "Pilgrim of Eternity" {
		t.Fatalf("expected English fallback episode title from TVDb, got: %+v", prev.EpisodeChanges)
	}

	// 2. Rescrape writes German show plot + English fallback episode NFO from TVDb.
	det, err := h.s.StudioRescrape(ctx, titleID, 0, []string{"metadata", "cast", "ids", "episodes"})
	if err != nil {
		t.Fatalf("StudioRescrape failed on TVDb fallback: %v", err)
	}
	if !strings.Contains(det.NFO.Plot, "Fünf-Jahres-Mission") {
		t.Fatalf("expected German plot from TVDb, got %q", det.NFO.Plot)
	}
	h.wait("episode export", func() bool { return fileExists(nfoFor(epVideo)) })
	epNFOBytes, err := os.ReadFile(strings.TrimSuffix(epVideo, ".mkv") + ".nfo")
	if err != nil {
		t.Fatalf("episode NFO not created: %v", err)
	}
	epNFOText := string(epNFOBytes)
	if !strings.Contains(epNFOText, "<title>Pilgrim of Eternity</title>") || !strings.Contains(epNFOText, `type="tvdb"`) {
		t.Fatalf("unexpected episode NFO:\n%s", epNFOText)
	}

	// 3. Artwork options return TVDb candidates and clear TMDb 404 warning.
	opts, err := h.s.StudioArtworkOptions(ctx, titleID, "poster", 0)
	if err != nil {
		t.Fatalf("StudioArtworkOptions failed: %v", err)
	}
	if opts.Warning != "" {
		t.Fatalf("expected TMDb 404 warning cleared when TVDb returns art, got %q", opts.Warning)
	}
	if len(opts.Candidates) != 1 || opts.Candidates[0].Source != "tvdb" {
		t.Fatalf("expected 1 TVDb poster candidate, got %+v", opts.Candidates)
	}

	// 4. Fill Missing stages poster, fanart, season poster, and episode still from TVDb.
	title, _, err := h.s.resolveStudioTitle(ctx, titleID)
	if err != nil {
		t.Fatal(err)
	}
	added, _, warnings, err := h.s.fillTitle(ctx, title, 0, map[string]bool{
		"poster":  true,
		"fanart":  true,
		"seasons": true,
		"stills":  true,
	})
	if err != nil {
		t.Fatalf("fillTitle failed: %v", err)
	}
	if len(warnings) > 0 {
		t.Fatalf("unexpected warnings during TVDb fill: %v", warnings)
	}
	if added < 4 {
		t.Fatalf("expected >=4 staged assets from TVDb, got %d", added)
	}
	for _, want := range []string{
		filepath.Join(showDir, "poster.jpg"),
		filepath.Join(showDir, "fanart.jpg"),
		filepath.Join(showDir, "Season 1", "season01-poster.jpg"),
		strings.TrimSuffix(epVideo, ".mkv") + ".jpg",
	} {
		if _, err := os.Stat(want); err != nil {
			t.Errorf("expected %s to exist after TVDb fill: %v", want, err)
		}
	}
}

func TestTMDb404GracefulUpkeepWithoutTVDbKey(t *testing.T) {
	h := newHarness(t)
	h.s.tmdb = notFoundTMDb{}
	h.s.SetTVDbKey("") // explicitly no TVDb key configured
	h.s.fetchTheme = func(context.Context, int) ([]byte, error) { return nil, nil }

	showDir, epVideo := setupStarTrekContinues(t, h)
	_ = os.WriteFile(filepath.Join(showDir, "poster.jpg"), []byte("\xff\xd8\xff\xe0p"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "fanart.jpg"), []byte("\xff\xd8\xff\xe0f"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "clearlogo.png"), []byte("\x89PNG\r\n\x1a\nl"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "Season 1", "poster.jpg"), []byte("\xff\xd8\xff\xe0s"), 0o644)
	_ = os.WriteFile(strings.TrimSuffix(epVideo, ".mkv")+".nfo", []byte("<episodedetails><title>Ep 1</title></episodedetails>"), 0o644)
	_ = os.WriteFile(strings.TrimSuffix(epVideo, ".mkv")+".jpg", []byte("\xff\xd8\xff\xe0e"), 0o644)

	ctx := context.Background()
	titleID := "s:" + showDir
	title, _, err := h.s.resolveStudioTitle(ctx, titleID)
	if err != nil {
		t.Fatal(err)
	}
	if title.Missing.Theme != 1 {
		t.Fatalf("expected missing theme=1 before fill, got %+v", title.Missing)
	}

	_, _, warnings, err := h.s.fillTitle(ctx, title, 0, nil)
	if err != nil {
		t.Fatalf("fillTitle should not error on TMDb 404: %v", err)
	}
	if len(warnings) > 0 {
		t.Fatalf("fillTitle should not emit warnings on TMDb 404, got: %v", warnings)
	}

	// Re-checking with unavailable table should clear theme from actionable missing counts.
	unavail := h.s.loadUnavailable(ctx)
	h.s.refreshUpkeepTitle(title, unavail)
	if title.Missing.total() != 0 {
		t.Fatalf("expected 0 remaining actionable missing items after TMDb 404 pass, got %+v", title.Missing)
	}
	if title.Unavailable.Theme != 1 {
		t.Fatalf("expected theme marked unavailable, got %+v", title.Unavailable)
	}
}
