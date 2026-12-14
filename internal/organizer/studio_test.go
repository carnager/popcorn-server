package organizer

import (
	"context"
	"encoding/json"
	"net/url"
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
	h.wait("NFO export", func() bool {
		d, _, err := h.s.savedDetail(h.ctx, "m:7")
		return err == nil && d.ExportState == "synced"
	})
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
	if _, err := h.s.StudioTitleDetail(h.ctx, "m:91"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.checkMetadataBatch(h.ctx); err != nil {
		t.Fatal(err)
	}
	health, err := h.s.MetadataHealth(h.ctx)
	if err != nil || health.DeadThumbNFOs != 1 || health.MissingTMDbNFOs != 1 {
		t.Fatal(health, err)
	}
	if rep.SceneNFOCount != 1 || rep.DeadThumbNFOs != 0 || rep.MissingTMDbNFOs != 0 {
		t.Fatalf("unexpected hygiene report: %+v", rep)
	}

	if err := os.WriteFile(sceneNFO, []byte("Updated release notes"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.StudioHygieneApply(h.ctx, StudioHygieneApplyRequest{Fingerprint: rep.Fingerprint, RemoveSceneNFOs: true}); err == nil || !fileExists(sceneNFO) {
		t.Fatal("removed unreviewed content")
	}
	rep, err = h.s.StudioHygieneScan(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.s.StudioHygieneApply(context.Background(), StudioHygieneApplyRequest{
		Fingerprint:     rep.Fingerprint,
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
	h.wait("hygiene export", func() bool {
		d, _, err := h.s.savedDetail(h.ctx, "m:91")
		return err == nil && d.ExportState == "synced" && d.Revision > 0
	})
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

type episodeFallbackTMDb struct {
	fakeTMDb
}

func (f episodeFallbackTMDb) Get(ctx context.Context, path string, values url.Values, dest any) error {
	if path == "/3/tv/20/season/2" {
		lang := ""
		if values != nil {
			lang = values.Get("language")
		}
		if lang == "en-US" {
			return json.Unmarshal([]byte(`{"episodes":[
				{"id":901,"episode_number":1,"name":"Episode VII","overview":"English plot 1","air_date":"2022-12-22","runtime":52,"vote_average":7.8,"vote_count":14},
				{"id":902,"episode_number":2,"name":"Episode VIII","overview":"English plot 2","air_date":"2022-12-29","runtime":49,"vote_average":7.9,"vote_count":12}
			]}`), dest)
		}
		// German has generic placeholder for ep 1 and empty title/plot for ep 2
		return json.Unmarshal([]byte(`{"episodes":[
			{"id":901,"episode_number":1,"name":"Folge 1","overview":"","air_date":"2022-12-22","runtime":52,"vote_average":7.8,"vote_count":14},
			{"id":902,"episode_number":2,"name":"","overview":"","air_date":"2022-12-29","runtime":49,"vote_average":7.9,"vote_count":12}
		]}`), dest)
	}
	return f.fakeTMDb.Get(ctx, path, values, dest)
}

func TestStudioRescrapeTVEpisodesAndEnglishFallback(t *testing.T) {
	h := newHarness(t)
	h.s.mu.Lock()
	h.s.tmdb = episodeFallbackTMDb{}
	h.s.mu.Unlock()

	showDir := filepath.Join(h.shows, "The Head (2020)")
	s2Dir := filepath.Join(showDir, "Season 2")
	if err := os.MkdirAll(s2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(showDir, "tvshow.nfo"), []byte(`<tvshow><title>The Head</title><uniqueid type="tmdb">20</uniqueid></tvshow>`), 0o644)

	ep1Vid := filepath.Join(s2Dir, "the.head.2020.s02e01.german.720p.web.x264-wayne.mkv")
	ep1NFO := filepath.Join(s2Dir, "the.head.2020.s02e01.german.720p.web.x264-wayne.nfo")
	ep2Vid := filepath.Join(s2Dir, "the.head.2020.s02e02.german.1080p.web.x264-wvf.mkv")
	ep2NFO := filepath.Join(s2Dir, "the.head.2020.s02e02.german.1080p.web.x264-wvf.nfo")
	_ = os.WriteFile(ep1Vid, []byte("vid1"), 0o644)
	_ = os.WriteFile(ep2Vid, []byte("vid2"), 0o644)
	// Existing broken tMM NFO on ep 1; ep 2 has no NFO at all yet.
	_ = os.WriteFile(ep1NFO, []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<episodedetails>
  <title>the head 2020 german web wayne</title>
  <showtitle>The Head</showtitle>
  <season>2</season>
  <episode>1</episode>
  <plot/>
  <aired/>
  <watched>true</watched>
</episodedetails>`), 0o644)

	h.items = []media.Item{
		{ID: 301, LibraryID: "tv", Kind: "episode", ShowTitle: "The Head", SeasonNumber: 2, EpisodeNumber: 1, EpisodeTitle: "the head 2020 german web wayne", Path: ep1Vid},
		{ID: 302, LibraryID: "tv", Kind: "episode", ShowTitle: "The Head", SeasonNumber: 2, EpisodeNumber: 2, EpisodeTitle: "the head 2020 german web wvf", Path: ep2Vid},
	}

	// Preview first: must report episode diffs without modifying disk.
	prev, err := h.s.StudioRescrapePreview(context.Background(), "s:"+showDir, 20, []string{"metadata", "episodes", "ids", "ratings"})
	if err != nil {
		t.Fatalf("StudioRescrapePreview: %v", err)
	}
	if prev.TotalChanges == 0 || len(prev.EpisodeChanges) != 2 {
		t.Fatalf("expected 2 episode diffs in preview, got %+v", prev)
	}
	if prev.EpisodeChanges[0].Changes[0].Field != "Title" || prev.EpisodeChanges[0].Changes[0].After != "Episode VII" {
		t.Fatalf("unexpected ep 1 diff: %+v", prev.EpisodeChanges[0])
	}
	if !prev.EpisodeChanges[1].NewNFO {
		t.Fatalf("expected ep 2 preview to flag NewNFO=true: %+v", prev.EpisodeChanges[1])
	}
	if fileExists(ep2NFO) {
		t.Fatalf("preview must not create %s", ep2NFO)
	}

	if err := os.Rename(showDir, showDir+".offline"); err != nil {
		t.Fatal(err)
	}
	detail, err := h.s.StudioRescrape(context.Background(), "s:"+showDir, 20, []string{"metadata", "episodes", "ids", "ratings"})
	if err != nil {
		t.Fatalf("StudioRescrape: %v", err)
	}

	if len(detail.Seasons) != 1 || len(detail.Seasons[0].Episodes) != 2 {
		t.Fatalf("unexpected seasons: %+v", detail.Seasons)
	}
	if detail.Seasons[0].Episodes[0].Title != "Episode VII" {
		t.Errorf("ep 1 title = %q, want Episode VII (fallback from generic Folge 1)", detail.Seasons[0].Episodes[0].Title)
	}
	if detail.Seasons[0].Episodes[1].Title != "Episode VIII" {
		t.Errorf("ep 2 title = %q, want Episode VIII (fallback from empty de-DE)", detail.Seasons[0].Episodes[1].Title)
	}

	if detail.Seasons[0].Episodes[0].ExportState != "pending" {
		t.Fatal(detail.Seasons)
	}
	if err := h.s.dropSyncedSnapshot(h.ctx, "s:"+showDir); err == nil {
		t.Fatal("allowed move during pending episode export")
	}
	if err := os.Rename(showDir+".offline", showDir); err != nil {
		t.Fatal(err)
	}
	h.wait("episode export", func() bool {
		b, _ := os.ReadFile(ep1NFO)
		return fileExists(ep2NFO) && strings.Contains(string(b), "Episode VII")
	})
	raw1, err := os.ReadFile(ep1NFO)
	if err != nil {
		t.Fatalf("read ep1 nfo: %v", err)
	}
	s1 := string(raw1)
	if !strings.Contains(s1, "<title>Episode VII</title>") || !strings.Contains(s1, "<plot>English plot 1</plot>") || !strings.Contains(s1, "<watched>true</watched>") {
		t.Errorf("ep1 nfo not patched properly:\n%s", s1)
	}
	if !fileExists(ep2NFO) {
		t.Fatalf("expected missing ep2 NFO to be created at %s", ep2NFO)
	}

	// Second preview after apply should report 0 episode changes.
	afterPrev, err := h.s.StudioRescrapePreview(context.Background(), "s:"+showDir, 20, []string{"episodes"})
	if err != nil {
		t.Fatalf("StudioRescrapePreview after apply: %v", err)
	}
	if len(afterPrev.EpisodeChanges) != 0 || afterPrev.UnchangedEpisodes != 2 {
		t.Fatalf("expected 0 episode diffs after apply, got %+v", afterPrev)
	}
}

func TestStudioRenameTVShowUsesNFOYear(t *testing.T) {
	h := newHarness(t)
	showDir := filepath.Join(h.shows, "Raumschiff Enterprise")
	epDir := filepath.Join(showDir, "Season 1")
	if err := os.MkdirAll(epDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(showDir, "tvshow.nfo"), []byte(`<tvshow><title>Raumschiff Enterprise</title><year>1966</year></tvshow>`), 0o644)
	ep := filepath.Join(epDir, "Raumschiff Enterprise - S01E01 - Das Letzte seiner Art.mkv")
	_ = os.WriteFile(ep, []byte("vid"), 0o644)

	h.items = []media.Item{
		{ID: 401, LibraryID: "tv", Kind: "episode", ShowTitle: "Raumschiff Enterprise", SeasonNumber: 1, EpisodeNumber: 1, EpisodeTitle: "Das Letzte seiner Art", Path: ep},
	}

	prev, err := h.s.StudioRenamePreview(context.Background(), StudioRenameRequest{
		IDs:       []string{"s:" + showDir},
		Templates: DefaultRenameTemplates(),
	})
	if err != nil {
		t.Fatalf("StudioRenamePreview: %v", err)
	}
	if len(prev.Ops) != 1 || prev.Ops[0].OpType != "dir" || prev.Ops[0].NewRel != "Raumschiff Enterprise (1966)" {
		t.Fatalf("expected show folder rename to include NFO year 1966, got %+v", prev.Ops)
	}

	applied, err := h.s.StudioRenameApply(context.Background(), StudioRenameRequest{
		IDs:       []string{"s:" + showDir},
		Templates: DefaultRenameTemplates(),
	})
	if err != nil {
		t.Fatalf("StudioRenameApply: %v", err)
	}
	wantNewID := "s:" + filepath.Join(h.shows, "Raumschiff Enterprise (1966)")
	if applied.Renamed != 1 || applied.IDMap["s:"+showDir] != wantNewID {
		t.Fatalf("expected IDMap[%q]=%q, got %+v", "s:"+showDir, wantNewID, applied)
	}
	// Even if a client reloads the old ID before the async scan prunes DB rows,
	// StudioTitleDetail must never return a nil Files slice (JSON null).
	detail, err := h.s.StudioTitleDetail(context.Background(), "s:"+showDir)
	if err != nil {
		t.Fatalf("StudioTitleDetail stale id: %v", err)
	}
	if detail.Files == nil {
		t.Fatalf("expected non-nil Files slice on StudioTitleDetail, got nil")
	}
}

type nfoLangFallbackTMDb struct {
	fakeTMDb
}

func (f nfoLangFallbackTMDb) Get(ctx context.Context, path string, values url.Values, dest any) error {
	if path == "/3/movie/99" {
		lang := ""
		if values != nil {
			lang = values.Get("language")
		}
		switch lang {
		case "fr-FR":
			return json.Unmarshal([]byte(`{
				"id": 99,
				"title": "Titre Français",
				"original_title": "Original Title",
				"overview": "",
				"tagline": "",
				"release_date": "2024-05-01",
				"runtime": 110,
				"genres": [{"name": "Science-Fiction"}],
				"release_dates": {
					"results": [
						{"iso_3166_1": "US", "release_dates": [{"certification": "PG-13"}]},
						{"iso_3166_1": "DE", "release_dates": [{"certification": "12"}]}
					]
				}
			}`), dest)
		case "en-US":
			return json.Unmarshal([]byte(`{
				"id": 99,
				"title": "English Title",
				"original_title": "Original Title",
				"overview": "English fallback plot.",
				"tagline": "English tagline.",
				"release_date": "2024-05-01",
				"runtime": 110,
				"genres": [{"name": "Sci-Fi"}]
			}`), dest)
		}
	}
	return f.fakeTMDb.Get(ctx, path, values, dest)
}

func TestNFOLanguageAndFallback(t *testing.T) {
	h := newHarness(t)
	h.s.mu.Lock()
	h.s.tmdb = nfoLangFallbackTMDb{}
	h.s.mu.Unlock()

	movieDir := filepath.Join(h.movies, "Test Movie (2024)")
	if err := os.MkdirAll(movieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	vid := filepath.Join(movieDir, "Test Movie (2024).mkv")
	nfoPath := filepath.Join(movieDir, "Test Movie (2024).nfo")
	_ = os.WriteFile(vid, []byte("vid"), 0o644)
	h.items = []media.Item{
		{ID: 501, LibraryID: "movies", Kind: "movie", Title: "Test Movie", Year: 2024, Path: vid},
	}

	waitForExport := func() {
		h.wait("language export", func() bool {
			d, _, err := h.s.savedDetail(h.ctx, "m:501")
			return err == nil && d.ExportState == "synced"
		})
	}

	// 1. Primary fr-FR + fallback en-US: keeps French title, fills missing plot/tagline from English, uses US cert fallback.
	h.s.SetNFOLanguages("fr-FR", "en-US")
	if _, err := h.s.StudioRescrape(context.Background(), "m:501", 99, []string{"metadata", "ids"}); err != nil {
		t.Fatalf("StudioRescrape fr-FR/en-US: %v", err)
	}
	waitForExport()
	raw, err := os.ReadFile(nfoPath)
	if err != nil {
		t.Fatalf("read nfo: %v", err)
	}
	doc := string(raw)
	if !strings.Contains(doc, "<title>Titre Français</title>") {
		t.Errorf("expected French title, got:\n%s", doc)
	}
	if !strings.Contains(doc, "<plot>English fallback plot.</plot>") {
		t.Errorf("expected English fallback plot, got:\n%s", doc)
	}
	if !strings.Contains(doc, "<tagline>English tagline.</tagline>") {
		t.Errorf("expected English fallback tagline, got:\n%s", doc)
	}
	if !strings.Contains(doc, "<certification>PG-13</certification>") {
		t.Errorf("expected US fallback certification PG-13, got:\n%s", doc)
	}

	// 2. Primary fr-FR with NO fallback (""): plot stays empty and no English fallback is applied.
	if err := h.s.dropSyncedSnapshot(h.ctx, "m:501"); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(nfoPath)
	h.s.SetNFOLanguages("fr-FR", "")
	if _, err := h.s.StudioRescrape(context.Background(), "m:501", 99, []string{"metadata", "ids"}); err != nil {
		t.Fatalf("StudioRescrape fr-FR only: %v", err)
	}
	waitForExport()
	raw2, err := os.ReadFile(nfoPath)
	if err != nil {
		t.Fatalf("read nfo 2: %v", err)
	}
	if strings.Contains(string(raw2), "English fallback plot") {
		t.Errorf("expected no fallback plot when fallback is disabled, got:\n%s", string(raw2))
	}
}

func TestStudioCatalogFastYearlessShowAndCachePatch(t *testing.T) {
	h := newHarness(t)
	showDir := filepath.Join(h.shows, "Slow Horses") // intentionally no (Year) in folder name
	seasonDir := filepath.Join(showDir, "Season 1")
	_ = os.MkdirAll(seasonDir, 0o755)
	epVideo := filepath.Join(seasonDir, "Slow Horses - S01E01.mkv")
	_ = os.WriteFile(epVideo, []byte("v"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "poster.jpg"), []byte("\xff\xd8\xff\xe0p"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "fanart.jpg"), []byte("\xff\xd8\xff\xe0f"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "clearlogo.png"), []byte("\x89PNG\r\n\x1a\nl"), 0o644)
	_ = os.WriteFile(filepath.Join(seasonDir, "poster.jpg"), []byte("\xff\xd8\xff\xe0s"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "tvshow.nfo"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<tvshow>
  <title>Slow Horses</title>
  <year>2022</year>
  <tmdbid>95480</tmdbid>
  <uniqueid type="tmdb" default="true">95480</uniqueid>
  <uniqueid type="tvdb">397296</uniqueid>
  <uniqueid type="imdb">tt5875444</uniqueid>
</tvshow>
`), 0o644)
	h.items = []media.Item{
		{
			ID:            701,
			Kind:          "episode",
			LibraryID:     "tv",
			ShowTitle:     "Slow Horses",
			EpisodeTitle:  "Failure's Contagious",
			SeasonNumber:  1,
			EpisodeNumber: 1,
			Path:          epVideo,
		},
	}

	ctx := context.Background()
	// Cold StudioCatalogFast must not schedule SMB probes.
	fast, err := h.s.StudioCatalogFast(ctx)
	if err != nil {
		t.Fatalf("StudioCatalogFast: %v", err)
	}
	if fast.Probing || len(fast.Titles) != 1 || fast.Titles[0].Title != "Slow Horses" {
		t.Fatalf("unexpected cold fast catalog: %+v", fast)
	}

	// Full fresh catalog reads tvshow.nfo once in parallel pool and resolves Year + all external IDs.
	full, err := h.s.StudioCatalogFresh(ctx, true)
	if err != nil {
		t.Fatalf("StudioCatalogFresh: %v", err)
	}
	if full.Probing || len(full.Titles) != 1 {
		t.Fatalf("unexpected full catalog: %+v", full)
	}
	row := full.Titles[0]
	if row.Year != 2022 || row.TMDbID != 95480 || row.TVDbID != 397296 || row.IMDbID != "tt5875444" {
		t.Fatalf("expected year=2022 and IDs from tvshow.nfo, got %+v", row)
	}

	// StudioSeasonPosterPath resolves season poster via lightweight ReadDir.
	p, err := h.s.StudioSeasonPosterPath(ctx, row.ID, 1)
	if err != nil || filepath.Base(p) != "poster.jpg" {
		t.Fatalf("StudioSeasonPosterPath = %q, %v", p, err)
	}

	// Saving one title's NFO patches the cache in-place instead of forcing a full catalog rebuild.
	det, err := h.s.StudioTitleDetail(ctx, row.ID)
	if err != nil {
		t.Fatalf("StudioTitleDetail: %v", err)
	}
	if len(det.Seasons) != 1 || !det.Seasons[0].HasPoster {
		t.Fatalf("expected season 1 poster present in detail: %+v", det.Seasons)
	}
	in := det.NFO
	in.Title = "Slow Horses (Edited)"
	if _, err := h.s.StudioSaveNFO(ctx, row.ID, in); err != nil {
		t.Fatalf("StudioSaveNFO: %v", err)
	}
	warm, err := h.s.StudioCatalogFast(ctx)
	if err != nil {
		t.Fatalf("StudioCatalogFast after save: %v", err)
	}
	if warm.Probing {
		t.Fatalf("expected warm patched cache (Probing=false) after single-title NFO save")
	}
	if len(warm.Titles) != 1 || warm.Titles[0].Title != "Slow Horses (Edited)" {
		t.Fatalf("expected patched title in warm cache, got %+v", warm.Titles)
	}
}

func TestMultiEpisodeStudioRescrape(t *testing.T) {
	h := newHarness(t)
	h.s.mu.Lock()
	h.s.tmdb = episodeFallbackTMDb{}
	h.s.mu.Unlock()
	dir := filepath.Join(h.shows, "The Head (2020)")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "The Head S02E01E02.mkv")
	if err := os.WriteFile(video, []byte("vid"), 0644); err != nil {
		t.Fatal(err)
	}
	raw := `<episodedetails><season>2</season><episode>1</episode><title>Old</title><watched>true</watched></episodedetails>
<!--keep-->
<episodedetails><season>2</season><episode>2</episode><title>Old two</title><watched>false</watched></episodedetails>`
	if err := os.WriteFile(nfoFor(video), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte("<tvshow><title>The Head</title></tvshow>"), 0644); err != nil {
		t.Fatal(err)
	}
	h.items = []media.Item{{ID: 301, LibraryID: "tv", Kind: "episode", ShowTitle: "The Head", SeasonNumber: 2, EpisodeNumber: 1, Path: video}}
	preview, err := h.s.StudioRescrapePreview(h.ctx, "s:"+dir, 20, []string{"episodes"})
	if err != nil || len(preview.EpisodeChanges) != 2 || preview.EpisodeChanges[1].Episode != 2 {
		t.Fatal(preview, err)
	}
	if _, err := h.s.StudioRescrape(h.ctx, "s:"+dir, 20, []string{"episodes"}); err != nil {
		t.Fatal(err)
	}
	_, updated, err := h.s.savedDetail(h.ctx, "e:301")
	parts := strings.Split(updated, "<!--keep-->")
	if err != nil || len(parts) != 2 || !strings.Contains(parts[0], "<title>Episode VII</title>") || !strings.Contains(parts[1], "<title>Episode VIII</title>") || !strings.Contains(parts[0], "<watched>true</watched>") || !strings.Contains(parts[1], "<watched>false</watched>") {
		t.Fatal(updated, err)
	}
	if _, err := episodeParts("<episodedetails/><episodedetails/>", episodeRef{}); err == nil {
		t.Fatal("ambiguous multi-episode accepted")
	}
}
