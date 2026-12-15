package organizer

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"popcorn/internal/config"
	"popcorn/internal/database"
	"popcorn/internal/media"
)

// fakeTMDb answers just enough for one movie (id 10) and one show (id 20).
type fakeTMDb struct{}

func (fakeTMDb) Get(_ context.Context, path string, values url.Values, dest any) error {
	var body string
	switch {
	case path == "/3/search/movie":
		body = `{"results":[{"id":10,"title":"Auslöschung","original_title":"Annihilation","release_date":"2018-02-22","poster_path":"/p.jpg"}]}`
	case path == "/3/search/tv":
		body = `{"results":[{"id":20,"name":"Stilles Wasser","original_name":"Still Water","first_air_date":"2022-01-01","poster_path":"/p.jpg"}]}`
	case path == "/3/movie/10":
		body = `{"id":10,"title":"Auslöschung","original_title":"Annihilation","overview":"Plot","tagline":"Tag","release_date":"2018-02-22","runtime":115,"vote_average":6.9,"vote_count":100,"imdb_id":"tt2798920","genres":[{"name":"Science Fiction"}],"credits":{"cast":[{"name":"Natalie Portman","character":"Lena","profile_path":"/a.jpg"}],"crew":[{"name":"Alex Garland","job":"Director"}]},"release_dates":{"results":[{"iso_3166_1":"DE","release_dates":[{"certification":"16"}]}]}}`
	case path == "/3/tv/20":
		body = `{"id":20,"name":"Stilles Wasser","original_name":"Still Water","overview":"Show plot","first_air_date":"2022-01-01","status":"Ended","credits":{"cast":[{"name":"Miodrag 'Miki' Krstović","character":"X","profile_path":"/m.jpg"},{"name":"No Picture","character":"Y"}]},"external_ids":{"tvdb_id":777,"imdb_id":"tt777"},"content_ratings":{"results":[{"iso_3166_1":"DE","rating":"12"}]}}`
	case path == "/3/tv/20/season/1":
		body = `{"episodes":[{"id":201,"episode_number":1,"name":"Eins","overview":"E1"},{"id":202,"episode_number":2,"name":"Zwei: Teil","overview":"E2","still_path":"/still2.jpg"}]}`
	case strings.HasSuffix(path, "/external_ids"):
		body = `{"tvdb_id":999,"imdb_id":"tt999"}`
	case strings.HasSuffix(path, "/images"):
		body = `{"posters":[{"file_path":"/de.jpg","iso_639_1":"de","vote_average":9},{"file_path":"/en.jpg","iso_639_1":"en","vote_average":5}],"backdrops":[{"file_path":"/text.jpg","iso_639_1":"en","vote_average":9},{"file_path":"/clean.jpg","iso_639_1":null,"vote_average":5}],"logos":[{"file_path":"/logo.svg","iso_639_1":"en","vote_average":10},{"file_path":"/logo-de.png","iso_639_1":"de","vote_average":9},{"file_path":"/logo-en.png","iso_639_1":"en","vote_average":5}]}`
	default:
		return fmt.Errorf("unexpected TMDb path %s", path)
	}
	return json.Unmarshal([]byte(body), dest)
}

type harness struct {
	t         *testing.T
	s         *Service
	ctx       context.Context
	downloads string
	movies    string
	shows     string
	mu        sync.Mutex
	items     []media.Item
	scanned   []string
	images    []string
	probeErr  error
	imageErr  error
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	oldSettle, oldRate := settleTime, copyRate
	settleTime, copyRate = time.Millisecond, 1<<40
	t.Cleanup(func() { settleTime, copyRate = oldSettle, oldRate })
	base := t.TempDir()
	h := &harness{t: t, downloads: filepath.Join(base, "dl"), movies: filepath.Join(base, "Videos", "Movies"), shows: filepath.Join(base, "Videos", "TV Shows")}
	for _, d := range []string{h.downloads, h.movies, h.shows} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := database.Open(filepath.Join(base, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.ctx = ctx
	t.Cleanup(func() { cancel(); time.Sleep(30 * time.Millisecond); _ = db.Close() })
	h.s = New(ctx, Options{
		DB: db, Log: slog.New(slog.DiscardHandler), TMDb: fakeTMDb{},
		Libraries: []config.Library{{ID: "movies", Name: "Movies", Type: "movies", Path: h.movies}, {ID: "tv", Name: "TV Shows", Type: "tv", Path: h.shows}},
		Items: func(context.Context) ([]media.Item, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return append([]media.Item{}, h.items...), nil
		},
		ShowTMDbID: func(_ context.Context, _, show string) string {
			if show == "Stilles Wasser" {
				return "20"
			}
			return ""
		},
		Lister: NewShellLister(),
		ScanPaths: func(_ config.Library, paths []string) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.scanned = append(h.scanned, paths...)
		},
		Indexed: func(context.Context, []string) bool { return true },
		Probe: func(context.Context, string) (time.Duration, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return time.Hour, h.probeErr
		},
		FetchImage: func(_ context.Context, path string) ([]byte, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.images = append(h.images, path)
			if h.imageErr != nil {
				return nil, h.imageErr
			}
			return []byte("\xFF\xD8\xFFimage" + path), nil
		},
		FetchTheme: func(_ context.Context, tmdb int) ([]byte, error) {
			if tmdb != 20 {
				return nil, nil
			}
			return []byte("ID3theme"), nil
		},
		FetchTrailer: func(context.Context, int, string) (bool, error) {
			return false, nil
		},
	})
	if err := h.s.SetFolders(ctx, []string{h.downloads}); err != nil {
		t.Fatal(err)
	}
	h.s.Start(ctx)
	return h
}

// video writes a file with real, varying bytes over the size threshold.
func (h *harness) video(rel string) {
	h.t.Helper()
	p := filepath.Join(h.downloads, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	data := make([]byte, minVideoBytes+4096)
	for i := 0; i < len(data); i += 512 {
		data[i] = byte(i >> 9)
	}
	if err := os.WriteFile(p, append(data, rel...), 0o644); err != nil {
		h.t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(p, old, old)
}

func (h *harness) scan() {
	h.t.Helper()
	time.Sleep(5 * time.Millisecond)
	h.s.Refresh(h.ctx)
	h.wait("scan", func() bool {
		st := h.s.State()
		return !st.Scanning && !st.Matching && st.ScannedAt != ""
	})
}

func (h *harness) wait(what string, ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.t.Fatalf("timed out waiting for %s", what)
}

func (h *harness) release(part string) Summary {
	h.t.Helper()
	for _, r := range h.s.State().Releases {
		if strings.Contains(r.Entry, part) {
			return r
		}
	}
	h.t.Fatalf("no release %q", part)
	return Summary{}
}

func (h *harness) job(id int64) JobView {
	h.t.Helper()
	var out JobView
	h.wait("job", func() bool {
		for _, j := range h.s.Jobs(h.ctx) {
			if j.ID == id && !(j.Status == JobQueued || j.Status == JobRunning) {
				out = j
				return true
			}
		}
		return false
	})
	return out
}

// snapshot records every file under a folder: path, size, mtime, hash.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, _ := d.Info()
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		sum := sha256.New()
		_, _ = io.Copy(sum, f)
		rel, _ := filepath.Rel(root, p)
		out[rel] = fmt.Sprintf("%d %d %s", info.Size(), info.ModTime().UnixNano(), hex.EncodeToString(sum.Sum(nil)))
		return nil
	})
	return out
}

func sameSnapshot(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	if len(a) != len(b) {
		t.Errorf("%s: %d files before, %d after", what, len(a), len(b))
	}
	for k, v := range a {
		if b[k] != v {
			t.Errorf("%s: %s changed", what, k)
		}
	}
}

func (h *harness) noStaging() {
	h.t.Helper()
	entries, _ := os.ReadDir(filepath.Join(filepath.Dir(h.movies), stagingName))
	if len(entries) != 0 {
		h.t.Errorf("staging not cleaned: %v", entries)
	}
}

func (h *harness) useIMDb() {
	t := h.t
	h.s.imdb.path = filepath.Join(t.TempDir(), "ratings.gz")
	h.s.fetchIMDb = func(context.Context) (io.ReadCloser, error) {
		return imdbFile(t, "tt2798920\t7.7\t1234\ntt777\t8.3\t99\ntt999\t6.2\t22\n"), nil
	}
}

func TestImportMovie(t *testing.T) {
	h := newHarness(t)
	h.useIMDb()
	const rel = "Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv"
	h.video(rel)
	h.scan()
	before := snapshot(t, h.downloads)
	id, err := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if err != nil {
		t.Fatal(err)
	}
	j := h.job(id)
	if j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	sameSnapshot(t, "downloads", before, snapshot(t, h.downloads))
	h.noStaging()
	dir := filepath.Join(h.movies, "Ausloeschung (2018)")
	src, _ := os.ReadFile(filepath.Join(h.downloads, rel))
	got, err := os.ReadFile(filepath.Join(dir, "Ausloeschung (2018).mkv"))
	if err != nil || string(got) != string(src) {
		t.Fatalf("published video differs (%v)", err)
	}
	nfo := filepath.Join(dir, "Ausloeschung (2018).nfo")
	if imdb, tmdb, _ := media.ReadNFOExternalIDs(nfo); imdb != "tt2798920" || tmdb != "10" {
		t.Errorf("scanner reads ids %q %q", imdb, tmdb)
	}
	if ratings := media.ReadNFOSourceRatings(nfo); ratings.IMDb != 7.7 || ratings.TMDb != 6.9 {
		t.Fatalf("movie ratings %+v", ratings)
	}
	text, _ := os.ReadFile(nfo)
	for _, want := range []string{"<title>Auslöschung</title>", "<originaltitle>Annihilation</originaltitle>", "<mpaa>16</mpaa>", "<director>Alex Garland</director>", "<name>Natalie Portman</name>", "<original_filename>rh-a.mkv</original_filename>"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("NFO lacks %s", want)
		}
	}
	// English poster first; a backdrop without text preferred.
	poster, _ := os.ReadFile(filepath.Join(dir, "poster.jpg"))
	fanart, _ := os.ReadFile(filepath.Join(dir, "fanart.jpg"))
	if !strings.HasSuffix(string(poster), "/en.jpg") || !strings.HasSuffix(string(fanart), "/clean.jpg") {
		t.Errorf("artwork choice: %q %q", poster, fanart)
	}
	if len(h.scanned) != 1 || h.scanned[0] != dir {
		t.Errorf("scanned %v", h.scanned)
	}
}

// The inbox survives an import: the refresh after a job must not run on the
// job's context, which ends with it.
func TestInboxKeepsItsReleasesAfterAnImport(t *testing.T) {
	h := newHarness(t)
	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.video("Still.Water.S01E02.German.720p.WEB.x264-X.mkv")
	h.scan()
	id, err := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if err != nil {
		t.Fatal(err)
	}
	h.job(id)
	time.Sleep(60 * time.Millisecond)
	h.wait("refresh", func() bool { st := h.s.State(); return !st.Scanning && !st.Matching })
	if n := len(h.s.State().Releases); n != 2 {
		t.Fatalf("%d releases after an import, want 2", n)
	}
}

func TestUnreadableFolderKeepsItsReleases(t *testing.T) {
	h := newHarness(t)
	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.scan()
	moved := h.downloads + ".away"
	if err := os.Rename(h.downloads, moved); err != nil {
		t.Fatal(err)
	}
	defer os.Rename(moved, h.downloads)
	h.s.Refresh(h.ctx)
	h.wait("failed scan", func() bool { st := h.s.State(); return !st.Scanning && st.Error != "" })
	if n := len(h.s.State().Releases); n != 1 {
		t.Fatalf("%d releases after a failed scan, want 1", n)
	}
}

// The moment a job is done, the release already reads as in the library.
func TestFinishedJobShowsInLibraryImmediately(t *testing.T) {
	h := newHarness(t)
	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.scan()
	h.s.scanPaths = func(config.Library, []string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.items = append(h.items, media.Item{Kind: "movie", LibraryID: "movies", Title: "Auslöschung", Year: 2018, TMDbID: "10",
			Path: filepath.Join(h.movies, "Ausloeschung (2018)", "Ausloeschung (2018).mkv")})
	}
	r := h.release("Ausloeschung")
	id, err := h.s.Import(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	d, err := h.s.Detail(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != StatusInLibrary {
		t.Fatalf("right after the job: %s (%s)", d.Status, d.StatusText)
	}
	if d.Plan.Files[0].Note != "Already in the library" {
		t.Errorf("note: %q", d.Plan.Files[0].Note)
	}
}

func TestImportFromZipLeavesArchiveAlone(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.downloads, "Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Create(filepath.Join(dir, "a.zip"))
	w := zip.NewWriter(f)
	inner, _ := w.Create("rh-a.mkv")
	_, _ = inner.Write([]byte(strings.Repeat("video", 4096)))
	_ = w.Close()
	_ = f.Close()
	h.scan()
	r := h.release("Ausloeschung")
	if !r.Archived {
		t.Fatalf("not seen as archived: %+v", r)
	}
	before := snapshot(t, h.downloads)
	id, err := h.s.Import(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	sameSnapshot(t, "downloads", before, snapshot(t, h.downloads))
	got, _ := os.ReadFile(filepath.Join(h.movies, "Ausloeschung (2018)", "Ausloeschung (2018).mkv"))
	if string(got) != strings.Repeat("video", 4096) {
		t.Errorf("extracted %d bytes", len(got))
	}
	h.noStaging()
}

func (h *harness) existingShow() {
	h.t.Helper()
	dir := filepath.Join(h.shows, "Stilles Wasser (2022)")
	if err := os.MkdirAll(filepath.Join(dir, "Season 1"), 0o755); err != nil {
		h.t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "tvshow.nfo"), []byte(`<tvshow><title>Stilles Wasser</title><uniqueid type="tmdb">20</uniqueid></tvshow>`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "poster.jpg"), []byte("mine"), 0o644)
	ep := filepath.Join(dir, "Season 1", "Stilles Wasser - S01E01 - Eins.mkv")
	_ = os.WriteFile(ep, []byte("my episode"), 0o644)
	h.items = []media.Item{{Kind: "episode", LibraryID: "tv", ShowTitle: "Stilles Wasser", SeasonNumber: 1, EpisodeNumber: 1, Path: ep}}
}

func TestImportEpisodeIntoExistingShowOnlyAdds(t *testing.T) {
	h := newHarness(t)
	h.existingShow()
	h.video("Still.Water.S01E02.German.720p.WEB.x264-X.mkv")
	h.scan()
	r := h.release("S01E02")
	if r.Status != StatusNew {
		t.Fatalf("status %s (%s)", r.Status, r.StatusText)
	}
	library := snapshot(t, h.shows)
	id, err := h.s.Import(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	after := snapshot(t, h.shows)
	for k, v := range library {
		if after[k] != v {
			t.Errorf("existing file changed: %s", k)
		}
	}
	base := filepath.Join("Stilles Wasser (2022)", "Season 1", "Stilles Wasser - S01E02 - Zwei Teil")
	for _, ext := range []string{".mkv", ".nfo", ".jpg"} {
		if _, ok := after[base+ext]; !ok {
			t.Errorf("missing %s", base+ext)
		}
	}
	if _, ok := after[filepath.Join("Stilles Wasser (2022)", "Season 1", "season01-poster.jpg")]; !ok {
		t.Error("season without a poster did not get one")
	}
	if len(after) != len(library)+4 {
		t.Errorf("%d new files, want 4", len(after)-len(library))
	}
	h.noStaging()
}

// Several copies of one episode are never resolved by guessing.
func TestDuplicateEpisodesNeedADecision(t *testing.T) {
	h := newHarness(t)
	for _, n := range []string{"a.s01e02.mkv", "a.s01e02 (1).mkv"} {
		h.video("Still.Water.S01E02.German.720p.WEB.x264-X/" + n)
	}
	h.scan()
	r := h.release("S01E02")
	if r.Status != StatusReview || !strings.Contains(r.StatusText, "same episode") {
		t.Fatalf("%s: %s", r.Status, r.StatusText)
	}
	if _, err := h.s.Import(h.ctx, r.ID); err == nil {
		t.Fatal("imported with duplicates")
	}
	d, _ := h.s.Detail(h.ctx, r.ID)
	if err := h.s.SetChoice(h.ctx, r.ID, &Choice{Files: map[string]FileChoice{d.Plan.Files[1].Source: {Excluded: true}}}); err != nil {
		t.Fatal(err)
	}
	if d, _ = h.s.Detail(h.ctx, r.ID); !d.Plan.Ready || d.Plan.New != 1 {
		t.Fatalf("after leaving one out: %+v", d.Plan.Blockers)
	}
}

func TestNewShowGetsAllExtras(t *testing.T) {
	h := newHarness(t)
	h.useIMDb()
	h.video("Still.Water.S01.German.720p.WEB.x264-X/a.s01e01.mkv")
	h.video("Still.Water.S01.German.720p.WEB.x264-X/a.s01e02.mkv")
	h.scan()
	id, err := h.s.Import(h.ctx, h.release("Still.Water").ID)
	if err != nil {
		t.Fatal(err)
	}
	j := h.job(id)
	if j.Status != JobDone || len(j.Warnings) != 0 {
		t.Fatalf("job: %+v", j)
	}
	dir := filepath.Join(h.shows, "Stilles Wasser (2022)")
	if media.ReadNFOSourceRatings(filepath.Join(dir, "tvshow.nfo")).IMDb != 8.3 ||
		media.ReadNFOSourceRatings(filepath.Join(dir, "Season 1", "Stilles Wasser - S01E02 - Zwei Teil.nfo")).IMDb != 6.2 {
		t.Fatal("show and episode should have distinct IMDb ratings")
	}
	for _, f := range []string{"tvshow.nfo", "poster.jpg", "fanart.jpg", "clearlogo.png", "theme.mp3", "Season 1/season01-poster.jpg", "Season 1/Stilles Wasser - S01E02 - Zwei Teil.jpg"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	if logo, _ := os.ReadFile(filepath.Join(dir, "clearlogo.png")); !strings.HasSuffix(string(logo), "/logo-en.png") {
		t.Errorf("logo choice: %q", logo)
	}
	actors := filepath.Join(dir, ".actors")
	if got := media.FindActorThumb("Miodrag 'Miki' Krstović", actors); got == "" {
		t.Error("the scanner can't find the saved actor image")
	}
	if entries, _ := os.ReadDir(actors); len(entries) != 1 {
		t.Errorf("%d actor images, want 1", len(entries))
	}
	if !contains(h.images, "h632/m.jpg") {
		t.Errorf("actor size not requested: %v", h.images)
	}
}

func TestImageLanguagePreference(t *testing.T) {
	list := []tmdbImage{{Path: "/zh.png", Language: "zh", Vote: 10}, {Path: "/no.png", Language: "no", Vote: 1}}
	if got := pickImage(list, "en", "de", "", "no"); got != "/no.png" {
		t.Errorf("own language not used: %q", got)
	}
	if got := pickImage(append(list, tmdbImage{Path: "/de.png", Language: "de"}), "en", "de", "", "no"); got != "/de.png" {
		t.Errorf("German should beat the original language: %q", got)
	}
	if got := pickImage(list[:1], "en", "de", "", "no"); got != "" {
		t.Errorf("unrelated language chosen: %q", got)
	}
	if got := imageLanguages("no"); got != "en,de,null,no" {
		t.Errorf("query: %q", got)
	}
}

func TestFailedExtrasDoNotFailTheImport(t *testing.T) {
	h := newHarness(t)
	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.scan()
	h.mu.Lock()
	h.imageErr = errors.New("image server down")
	h.mu.Unlock()
	id, err := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if err != nil {
		t.Fatal(err)
	}
	j := h.job(id)
	if j.Status != JobDone || len(j.Warnings) == 0 {
		t.Fatalf("job: %+v", j)
	}
	if _, err := os.Stat(filepath.Join(h.movies, "Ausloeschung (2018)", "Ausloeschung (2018).mkv")); err != nil {
		t.Error(err)
	}
}

// A release under another name: the title is in the library, but only the
// user can say this download is that title.
func TestUnsureMatchOfALibraryTitle(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.movies, "Ausloeschung (2018)")
	_ = os.MkdirAll(dir, 0o755)
	h.items = []media.Item{{Kind: "movie", LibraryID: "movies", Title: "Auslöschung", Year: 2018, TMDbID: "10", Path: filepath.Join(dir, "Ausloeschung (2018).mkv")}}
	h.video("Arachnid.2018.German.720p.BluRay.x264-X/x.mkv")
	h.scan()
	r := h.release("Arachnid")
	if r.Status != StatusReview || r.StatusText != "Probably in your library: Auslöschung" {
		t.Fatalf("%s: %s", r.Status, r.StatusText)
	}
	d, err := h.s.Detail(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Plan.MaybeAs != dir || d.Plan.Files[0].Note != "In your library, if this match is right" || d.Plan.Ready {
		t.Fatalf("plan: %+v", d.Plan)
	}
	if err := h.s.SetChoice(h.ctx, r.ID, &Choice{Kind: "movie", TMDbID: 10}); err != nil {
		t.Fatal(err)
	}
	if d, _ = h.s.Detail(h.ctx, r.ID); d.Status != StatusInLibrary {
		t.Fatalf("after confirming: %s (%s)", d.Status, d.StatusText)
	}
}

type spellingTMDb struct {
	fakeTMDb
	mu      sync.Mutex
	queries []string
}

func (f *spellingTMDb) Get(_ context.Context, path string, values url.Values, dest any) error {
	f.mu.Lock()
	f.queries = append(f.queries, values.Get("query"))
	f.mu.Unlock()
	body := `{"results":[]}`
	switch values.Get("query") {
	case "Die neuen Tödliche":
		body = `{"results":[{"id":1,"title":"Etwas ganz anderes","release_date":"1990-01-01"}]}`
	case "Die neuen Tödliche Verführung":
		body = `{"results":[{"id":2,"title":"Die neuen Tödliche Verführung","release_date":"2013-01-01"}]}`
	}
	return json.Unmarshal([]byte(body), dest)
}

// The word "neuen" must survive while the umlauts around it come back.
func TestSearchRestoresOnlyRealUmlauts(t *testing.T) {
	h := newHarness(t)
	f := &spellingTMDb{}
	h.s.tmdb = f
	list, err := h.s.Search(h.ctx, "movie", "Die neuen Toedliche Verfuehrung", 2013)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 || list[0].ID != 2 || list[0].Score < confidentScore {
		t.Fatalf("got %+v (asked %v)", list, f.queries)
	}
}

func TestImportNeverOverwrites(t *testing.T) {
	h := newHarness(t)
	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.scan()
	r := h.release("Ausloeschung")
	// The folder appears after review, e.g. from another tool.
	dir := filepath.Join(h.movies, "Ausloeschung (2018)")
	_ = os.MkdirAll(dir, 0o755)
	mine := filepath.Join(dir, "Ausloeschung (2018).mkv")
	_ = os.WriteFile(mine, []byte("precious"), 0o644)
	if _, err := h.s.Import(h.ctx, r.ID); err == nil {
		t.Fatal("import of an existing target was accepted")
	}
	// And if it appears after the job was queued, publishing refuses too.
	staged := filepath.Join(t.TempDir(), "x")
	_ = os.MkdirAll(staged, 0o755)
	_ = os.WriteFile(filepath.Join(staged, "new"), []byte("new"), 0o644)
	if err := publishDir(staged, dir); err == nil {
		t.Error("publishDir replaced an existing folder")
	}
	if err := publishFiles(staged, dir, []string{"new"}); err != nil {
		t.Fatal(err)
	}
	if err := publishFiles(staged, dir, []string{"new"}); err == nil {
		t.Error("publishFiles replaced an existing file")
	}
	if got, _ := os.ReadFile(mine); string(got) != "precious" {
		t.Errorf("existing file changed: %q", got)
	}
}

// A folder that gained content between claiming the name and the rename stays.
func TestPublishDirCannotReplaceContent(t *testing.T) {
	base := t.TempDir()
	staged, target := filepath.Join(base, "staged"), filepath.Join(base, "target")
	_ = os.MkdirAll(staged, 0o755)
	_ = os.WriteFile(filepath.Join(staged, "new"), []byte("new"), 0o644)
	_ = os.MkdirAll(target, 0o755)
	_ = os.WriteFile(filepath.Join(target, "mine"), []byte("mine"), 0o644)
	if err := unix.Rename(staged, target); err == nil {
		t.Fatal("rename replaced a folder with content")
	}
	if got, _ := os.ReadFile(filepath.Join(target, "mine")); string(got) != "mine" {
		t.Errorf("content changed: %q", got)
	}
}

func TestPublishFilesRollsBackOnlyItsOwnLinks(t *testing.T) {
	staged, target := t.TempDir(), t.TempDir()
	for _, n := range []string{"a.nfo", "b.mkv"} {
		_ = os.WriteFile(filepath.Join(staged, n), []byte("new"), 0o644)
	}
	_ = os.WriteFile(filepath.Join(target, "b.mkv"), []byte("old"), 0o644)
	if err := publishFiles(staged, target, []string{"a.nfo", "b.mkv"}); err == nil {
		t.Fatal("expected a conflict")
	}
	if _, err := os.Stat(filepath.Join(target, "a.nfo")); !errors.Is(err, os.ErrNotExist) {
		t.Error("sidecar left behind")
	}
	if got, _ := os.ReadFile(filepath.Join(target, "b.mkv")); string(got) != "old" {
		t.Errorf("existing file changed: %q", got)
	}
}

func TestPublishAndLinkIntoFallbackWithoutHardlinks(t *testing.T) {
	orig := linkFile
	linkFile = func(_, _ string) error { return unix.EOPNOTSUPP }
	t.Cleanup(func() { linkFile = orig })

	// publishFiles: creates files via O_EXCL copy and still refuses to overwrite or leave sidecars on conflict.
	staged, target := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(staged, "ep.nfo"), []byte("<episodedetails/>"), 0o644)
	_ = os.WriteFile(filepath.Join(staged, "ep.mkv"), []byte("video-bytes"), 0o644)
	if err := publishFiles(staged, target, []string{"ep.nfo", "ep.mkv"}); err != nil {
		t.Fatalf("publishFiles fallback failed: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "ep.nfo")); string(got) != "<episodedetails/>" {
		t.Fatalf("ep.nfo content = %q", got)
	}
	if err := publishFiles(staged, target, []string{"ep.nfo"}); err == nil {
		t.Fatal("publishFiles fallback overwrote existing file")
	}

	// Conflict rollback under fallback leaves neither new sidecar nor damaged existing file.
	staged2, target2 := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(staged2, "a.nfo"), []byte("new"), 0o644)
	_ = os.WriteFile(filepath.Join(staged2, "b.mkv"), []byte("new"), 0o644)
	_ = os.WriteFile(filepath.Join(target2, "b.mkv"), []byte("precious"), 0o644)
	if err := publishFiles(staged2, target2, []string{"a.nfo", "b.mkv"}); err == nil {
		t.Fatal("expected conflict")
	}
	if _, err := os.Stat(filepath.Join(target2, "a.nfo")); !errors.Is(err, os.ErrNotExist) {
		t.Error("sidecar left behind after fallback rollback")
	}
	if got, _ := os.ReadFile(filepath.Join(target2, "b.mkv")); string(got) != "precious" {
		t.Errorf("existing file changed: %q", got)
	}

	// linkInto: copies new files and skips existing ones without error.
	upStaged, upTarget := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(upStaged, "movie.nfo"), []byte("<movie/>"), 0o644)
	_ = os.WriteFile(filepath.Join(upStaged, "poster.jpg"), []byte("new-poster"), 0o644)
	_ = os.WriteFile(filepath.Join(upTarget, "poster.jpg"), []byte("keep-poster"), 0o644)
	added, err := linkInto(upStaged, upTarget)
	if err != nil {
		t.Fatalf("linkInto fallback failed: %v", err)
	}
	if added != 1 {
		t.Fatalf("linkInto added = %d, want 1", added)
	}
	if got, _ := os.ReadFile(filepath.Join(upTarget, "movie.nfo")); string(got) != "<movie/>" {
		t.Errorf("movie.nfo = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(upTarget, "poster.jpg")); string(got) != "keep-poster" {
		t.Errorf("existing poster overwritten: %q", got)
	}
}

func TestBadVideoPublishesNothing(t *testing.T) {
	h := newHarness(t)
	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.scan()
	h.mu.Lock()
	h.probeErr = errors.New("not a readable video")
	h.mu.Unlock()
	id, err := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if err != nil {
		t.Fatal(err)
	}
	if j := h.job(id); j.Status != JobFailed || !strings.Contains(j.Error, "readable") {
		t.Fatalf("job: %+v", j)
	}
	if entries, _ := os.ReadDir(h.movies); len(entries) != 0 {
		t.Errorf("library touched: %v", entries)
	}
	h.noStaging()
}

func TestCancelPublishesNothing(t *testing.T) {
	h := newHarness(t)
	copyRate = 2 << 20 // slow enough to cancel mid-copy
	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.scan()
	id, err := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if err != nil {
		t.Fatal(err)
	}
	h.wait("copying", func() bool {
		for _, j := range h.s.Jobs(h.ctx) {
			if j.ID == id && strings.HasPrefix(j.Stage, "Copying") && j.Done > 0 {
				return true
			}
		}
		return false
	})
	if err := h.s.CancelJob(h.ctx, id); err != nil {
		t.Fatal(err)
	}
	if j := h.job(id); j.Status != JobCancelled {
		t.Fatalf("job: %+v", j)
	}
	if entries, _ := os.ReadDir(h.movies); len(entries) != 0 {
		t.Errorf("library touched: %v", entries)
	}
	h.noStaging()
}

func TestCopyMatchesAndKeepsTheOriginal(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	data := []byte(strings.Repeat("video", 200000))
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var seen int64
	if err := copyFile(context.Background(), src, dst, func(n int64) { seen += n }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if string(got) != string(data) || seen != int64(len(data)) {
		t.Errorf("copied %d bytes, reported %d", len(got), seen)
	}
	if err := copyFile(context.Background(), src, dst, func(int64) {}); err == nil {
		t.Error("overwrote an existing file")
	}
}

func TestUnsafeArchiveNamesRefused(t *testing.T) {
	for _, name := range []string{"../evil.mkv", "a/../../evil.mkv", "/etc/evil.mkv"} {
		if err := safeInner(name); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := safeInner("sub/film.mkv"); err != nil {
		t.Error(err)
	}
}

func TestMultiEpisodeNFOHasOneDocumentPerEpisode(t *testing.T) {
	svc := &Service{}
	a := svc.episodeDoc(t.Context(), "Show", tmdbEpisode{ID: 1, Name: "A"}, 1, 1, tmdbExternal{}, "f.mkv")
	b := svc.episodeDoc(t.Context(), "Show", tmdbEpisode{ID: 2, Name: "B"}, 1, 2, tmdbExternal{}, "f.mkv")
	data, err := renderNFO(a, b)
	if err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	n := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "episodedetails" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d documents", n)
	}
}

func TestPreviewHasStoryAndCast(t *testing.T) {
	h := newHarness(t)
	h.useIMDb()
	m, err := h.s.Preview(h.ctx, "movie", 10)
	if err != nil {
		t.Fatal(err)
	}
	if m.Rating != 7.7 || m.Overview != "Plot" || m.Runtime != 115 || len(m.Directors) != 1 || len(m.Cast) != 1 || m.Cast[0].Role != "Lena" || m.Cast[0].Image != "/a.jpg" {
		t.Errorf("movie: %+v", m)
	}
	tv, err := h.s.Preview(h.ctx, "tv", 20)
	if err != nil {
		t.Fatal(err)
	}
	if tv.Rating != 8.3 || tv.Overview != "Show plot" || len(tv.Cast) != 2 {
		t.Errorf("show: %+v", tv)
	}
	if _, err := h.s.Preview(h.ctx, "person", 1); err == nil {
		t.Error("accepted an unknown kind")
	}
}

func TestImportToChosenMovieLibrary(t *testing.T) {
	h := newHarness(t)
	kidsDir := filepath.Join(filepath.Dir(h.movies), "Kids Movies")
	if err := os.MkdirAll(kidsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var scannedLibs []string
	h.s.mu.Lock()
	h.s.scanPaths = func(lib config.Library, paths []string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		scannedLibs = append(scannedLibs, lib.ID)
		h.scanned = append(h.scanned, paths...)
	}
	h.s.libs = []config.Library{
		{ID: "movies", Name: "Movies", Type: "movies", Path: h.movies},
		{ID: "kids", Name: "Kids Movies", Type: "movies", Path: kidsDir},
		{ID: "tv", Name: "TV Shows", Type: "tv", Path: h.shows},
	}
	h.s.mu.Unlock()

	h.video("Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH/rh-a.mkv")
	h.scan()

	st := h.s.State()
	if len(st.Libraries) != 3 {
		t.Fatalf("State.Libraries = %d, want 3", len(st.Libraries))
	}

	r := h.release("Ausloeschung")
	d, err := h.s.Detail(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Plan.LibraryID != "movies" || d.Plan.Root != h.movies {
		t.Fatalf("default target = (%q, %q), want (movies, %q)", d.Plan.LibraryID, d.Plan.Root, h.movies)
	}

	// Switch destination library to "kids".
	if err := h.s.SetChoice(h.ctx, r.ID, &Choice{LibraryID: "kids"}); err != nil {
		t.Fatalf("SetChoice kids: %v", err)
	}
	d, err = h.s.Detail(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Plan.LibraryID != "kids" || d.Plan.Root != kidsDir {
		t.Fatalf("chosen target = (%q, %q), want (kids, %q)", d.Plan.LibraryID, d.Plan.Root, kidsDir)
	}

	j, err := h.s.Import(h.ctx, r.ID)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	done := h.job(j)
	if done.Status != JobDone {
		t.Fatalf("job status = %s (%s)", done.Status, done.Error)
	}

	wantVideo := filepath.Join(kidsDir, "Ausloeschung (2018)", "Ausloeschung (2018).mkv")
	if !exists(wantVideo) {
		t.Fatalf("expected movie in kids library at %s", wantVideo)
	}
	if exists(filepath.Join(h.movies, "Ausloeschung (2018)")) {
		t.Fatalf("movie should not have been written to default movies library")
	}
	h.mu.Lock()
	gotLibs := append([]string(nil), scannedLibs...)
	h.mu.Unlock()
	if len(gotLibs) != 1 || gotLibs[0] != "kids" {
		t.Fatalf("scanned libraries = %v, want [kids]", gotLibs)
	}
}

func TestPlanShowInSecondaryTVLibrary(t *testing.T) {
	h := newHarness(t)
	animeDir := filepath.Join(filepath.Dir(h.shows), "Anime")
	showDir := filepath.Join(animeDir, "Stilles Wasser (2022)")
	ep1 := filepath.Join(showDir, "Season 1", "Stilles Wasser - S01E01 - Anfang.mkv")
	if err := os.MkdirAll(filepath.Dir(ep1), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(ep1, []byte("ep1"), 0o644)
	_ = os.WriteFile(filepath.Join(showDir, "tvshow.nfo"), []byte(`<tvshow><uniqueid type="tmdb">20</uniqueid></tvshow>`), 0o644)

	h.s.mu.Lock()
	h.s.showTMDbID = func(_ context.Context, libraryID, show string) string {
		if libraryID == "anime" && show == "Stilles Wasser" {
			return "20"
		}
		return ""
	}
	h.s.libs = []config.Library{
		{ID: "movies", Name: "Movies", Type: "movies", Path: h.movies},
		{ID: "tv", Name: "TV Shows", Type: "tv", Path: h.shows},
		{ID: "anime", Name: "Anime", Type: "tv", Path: animeDir},
	}
	h.s.mu.Unlock()
	h.items = []media.Item{
		{Kind: "episode", LibraryID: "anime", ShowTitle: "Stilles Wasser", SeasonNumber: 1, EpisodeNumber: 1, Path: ep1},
	}

	h.video("Stilles.Wasser.S01E02.720p.WEB-DL-X/s01e02.mkv")
	h.scan()
	r := h.release("Stilles")
	d, err := h.s.Detail(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Plan.LibraryID != "anime" || d.Plan.Root != animeDir {
		t.Fatalf("existing show target = (%q, %q), want (anime, %q)", d.Plan.LibraryID, d.Plan.Root, animeDir)
	}
	if d.Plan.Folder != "Stilles Wasser (2022)" {
		t.Fatalf("Plan.Folder = %q, want relative folder without ../", d.Plan.Folder)
	}
	if !d.Plan.Ready {
		t.Fatalf("expected plan ready, blockers=%v", d.Plan.Blockers)
	}
}

func TestDeliveryRetryAfterImport(t *testing.T) {
	h := newHarness(t)
	root := h.s.IncomingDir()
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "Ausloeschung.2018.1080p.mkv")
	if err := os.WriteFile(path, []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, minVideoBytes); err != nil {
		t.Fatal(err)
	}
	choice := &Choice{Kind: "movie", LibraryID: "movies", TMDbID: 10}
	link := filepath.Join(root, "symlink.mkv")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{link, filepath.Join(t.TempDir(), "outside.mkv")} {
		if _, _, err := h.s.AcceptDelivery(h.ctx, bad, "invalid", choice, true); err == nil {
			t.Fatal("unexpected delivery", bad)
		}
	}
	id, job, err := h.s.AcceptDelivery(h.ctx, path, "delivery-1", choice, true)
	if err != nil || job == 0 {
		t.Fatal(id, job, err)
	}
	if j := h.job(job); j.Status != JobDone {
		t.Fatal(j)
	}
	again, repeat, err := h.s.AcceptDelivery(h.ctx, path, "delivery-1", choice, true)
	if err != nil || again != id || repeat != job {
		t.Fatal(again, repeat, err)
	}
}
