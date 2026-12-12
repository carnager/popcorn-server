package organizer

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"popcorn/internal/media"
)

const sampleNFO = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<!--created on 2026-06-08 18:45:32 - tinyMediaManager-->
<movie>
  <title>Test &amp; Film</title>
  <ratings>
    <rating default="true" max="10" name="imdb">
      <value>7.2</value>
      <votes>100</votes>
    </rating>
    <rating default="false" max="100" name="metacritic">
      <value>76.0</value>
      <votes>0</votes>
    </rating>
    <rating default="false" max="10" name="themoviedb">
      <value>7.0</value>
      <votes>50</votes>
    </rating>
  </ratings>
  <userrating>9</userrating>
  <plot>Ein Plot.</plot>
  <uniqueid default="true" type="imdb">tt123</uniqueid>
  <actor><name>Some One</name><thumb>https://image.tmdb.org/t/p/h632/some.jpg</thumb></actor>
</movie>
`

func TestRatingsChangeOnlyTheirLines(t *testing.T) {
	next, changed := rewriteRatings(sampleNFO, func(string) (*ratingValue, *ratingValue) {
		return &ratingValue{7.6, 200}, &ratingValue{6.94, 60}
	})
	if !changed {
		t.Fatal("no change")
	}
	want := strings.NewReplacer("<value>7.2</value>\n      <votes>100</votes>", "<value>7.6</value>\n      <votes>200</votes>",
		"<value>7.0</value>\n      <votes>50</votes>", "<value>6.9</value>\n      <votes>60</votes>").Replace(sampleNFO)
	if next != want {
		t.Errorf("unexpected result:\n%s", next)
	}
}

func TestRatingsLeaveAFileAloneWhenOnlyVotesMoved(t *testing.T) {
	next, changed := rewriteRatings(sampleNFO, func(string) (*ratingValue, *ratingValue) {
		return &ratingValue{7.2, 999}, &ratingValue{7.04, 999}
	})
	if changed || next != sampleNFO {
		t.Error("rewrote a file whose ratings are the same")
	}
	next, changed = rewriteRatings(sampleNFO, func(string) (*ratingValue, *ratingValue) {
		return &ratingValue{0, 0}, nil
	})
	if changed || next != sampleNFO {
		t.Error("an empty rating changed the file")
	}
}

func TestRatingsAreAddedWhenMissing(t *testing.T) {
	doc := strings.Replace(sampleNFO, `name="themoviedb"`, `name="trakt"`, 1)
	next, changed := rewriteRatings(doc, func(string) (*ratingValue, *ratingValue) { return nil, &ratingValue{8.1, 10} })
	if !changed || !strings.Contains(next, `name="themoviedb"`) || !strings.Contains(next, "<value>8.1</value>") || !wellFormedXML(next) {
		t.Errorf("not added:\n%s", next)
	}
	if !strings.Contains(next, `name="trakt"`) {
		t.Error("lost another source")
	}
}

func TestMultiEpisodeNFOGetsEachOwnRating(t *testing.T) {
	ep := func(n, id string) string {
		return "<episodedetails>\n  <season>1</season>\n  <episode>" + n + "</episode>\n  <ratings>\n    <rating default=\"true\" max=\"10\" name=\"imdb\">\n      <value>5.0</value>\n      <votes>1</votes>\n    </rating>\n  </ratings>\n  <uniqueid type=\"imdb\">" + id + "</uniqueid>\n</episodedetails>\n"
	}
	text := "<?xml version=\"1.0\"?>\n" + ep("1", "tt1") + ep("2", "tt2")
	next, _ := rewriteRatings(text, func(doc string) (*ratingValue, *ratingValue) {
		if docIMDb(doc) == "tt1" {
			return &ratingValue{6.0, 9}, nil
		}
		return &ratingValue{8.0, 9}, nil
	})
	if strings.Index(next, "<value>6.0") > strings.Index(next, "<value>8.0") || strings.Count(next, "<value>5.0") != 0 {
		t.Errorf("mixed up:\n%s", next)
	}
}

func imdbFile(t *testing.T, rows string) io.ReadCloser {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte("tconst\taverageRating\tnumVotes\n" + rows))
	_ = w.Close()
	return io.NopCloser(&b)
}

func (h *harness) libraryMovie(t *testing.T) (string, media.Item) {
	dir := filepath.Join(h.movies, "Ausloeschung (2018)")
	_ = os.MkdirAll(dir, 0o755)
	video := filepath.Join(dir, "Ausloeschung (2018).mkv")
	_ = os.WriteFile(video, []byte("video"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "Ausloeschung (2018).nfo"), []byte(sampleNFO), 0o644)
	it := media.Item{ID: 7, Kind: "movie", LibraryID: "movies", Title: "Auslöschung", Year: 2018, TMDbID: "10", IMDbID: "tt123", Path: video}
	h.items = []media.Item{it}
	return dir, it
}

func (h *harness) audit() UpkeepState {
	h.t.Helper()
	if err := h.s.StartAudit(); err != nil {
		h.t.Fatal(err)
	}
	h.wait("audit", func() bool { return !h.s.UpkeepState().Audit.Auditing })
	return h.s.UpkeepState()
}

func (h *harness) taskDone() UpkeepTask {
	h.t.Helper()
	h.wait("task", func() bool {
		st := h.s.UpkeepState()
		return st.Task != nil && !st.Task.Running && !st.Audit.Auditing
	})
	return *h.s.UpkeepState().Task
}

func TestFillAddsOnlyWhatIsMissing(t *testing.T) {
	h := newHarness(t)
	dir, _ := h.libraryMovie(t)
	mine := filepath.Join(dir, "poster.jpg")
	_ = os.WriteFile(mine, []byte("my poster"), 0o644)
	before := snapshot(t, dir)
	st := h.audit()
	if m := st.Audit.Totals; m.Poster != 0 || m.Fanart != 1 || m.Logo != 1 || m.Actors != 1 {
		t.Fatalf("audit: %+v", m)
	}
	if err := h.s.StartFill(nil); err != nil {
		t.Fatal(err)
	}
	task := h.taskDone()
	if task.Added != 3 || task.Failed != 0 {
		t.Fatalf("task: %+v", task)
	}
	after := snapshot(t, dir)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("existing file changed: %s", k)
		}
	}
	for _, f := range []string{"fanart.jpg", "clearlogo.png", ".actors/Some_One.jpg"} {
		if _, ok := after[f]; !ok {
			t.Errorf("missing %s", f)
		}
	}
	if !contains(h.images, "h632/some.jpg") {
		t.Errorf("actor from the NFO not requested: %v", h.images)
	}
	if got := h.s.UpkeepState().Audit.Totals.total(); got != 0 {
		t.Errorf("still missing %d", got)
	}
	h.noStaging()
}

func TestFillOneTitleOnly(t *testing.T) {
	h := newHarness(t)
	dir, it := h.libraryMovie(t)
	other := filepath.Join(h.movies, "Other (2000)")
	_ = os.MkdirAll(other, 0o755)
	h.items = append(h.items, media.Item{ID: 8, Kind: "movie", LibraryID: "movies", Title: "Other", Year: 2000, TMDbID: "10", Path: filepath.Join(other, "Other (2000).mkv")})
	h.audit()
	if err := h.s.StartFill([]string{"m:7"}); err != nil {
		t.Fatal(err)
	}
	h.taskDone()
	_ = it
	if _, err := os.Stat(filepath.Join(dir, "fanart.jpg")); err != nil {
		t.Error("chosen title not filled")
	}
	if entries, _ := os.ReadDir(other); len(entries) != 0 {
		t.Errorf("another title was touched: %v", entries)
	}
}

func TestFillByKindOnlyFetchesRequestedAsset(t *testing.T) {
	h := newHarness(t)
	dir, _ := h.libraryMovie(t)
	h.audit()
	if err := h.s.StartFill(nil, "logo"); err != nil {
		t.Fatal(err)
	}
	task := h.taskDone()
	if task.Added != 1 || task.Failed != 0 {
		t.Fatalf("task: %+v", task)
	}
	if _, err := os.Stat(filepath.Join(dir, "clearlogo.png")); err != nil {
		t.Error("logo not added")
	}
	if _, err := os.Stat(filepath.Join(dir, "fanart.jpg")); err == nil {
		t.Error("fanart should not have been added when filtering by logo")
	}
	totals := h.s.UpkeepState().Audit.Totals
	if totals.Logo != 0 || totals.Fanart != 1 || totals.Poster != 1 {
		t.Errorf("audit totals after logo-only fill: %+v", totals)
	}
}

func TestRatingsTaskDryRunThenUpdate(t *testing.T) {
	h := newHarness(t)
	dir, _ := h.libraryMovie(t)
	nfo := filepath.Join(dir, "Ausloeschung (2018).nfo")
	h.s.fetchIMDb = func(context.Context) (io.ReadCloser, error) {
		return imdbFile(t, "tt123\t8.3\t555\ntt999\t1.0\t1\n"), nil
	}
	if err := h.s.StartRatings(true); err != nil {
		t.Fatal(err)
	}
	if task := h.taskDone(); task.Changed != 1 || !task.Dry {
		t.Fatalf("dry: %+v", task)
	}
	if got, _ := os.ReadFile(nfo); string(got) != sampleNFO {
		t.Fatal("a dry run changed the file")
	}
	if err := h.s.StartRatings(false); err != nil {
		t.Fatal(err)
	}
	if task := h.taskDone(); task.Changed != 1 || task.Failed != 0 {
		t.Fatalf("update: %+v", task)
	}
	got, _ := os.ReadFile(nfo)
	if !strings.Contains(string(got), "<value>8.3</value>\n      <votes>555</votes>") || !strings.Contains(string(got), "<value>6.9</value>") {
		t.Errorf("not updated:\n%s", got)
	}
	for _, keep := range []string{"<userrating>9</userrating>", `name="metacritic"`, "<value>76.0</value>", "Test &amp; Film"} {
		if !strings.Contains(string(got), keep) {
			t.Errorf("lost %s", keep)
		}
	}
	if entries, _ := filepath.Glob(filepath.Join(dir, ".*cinnamon-tmp")); len(entries) != 0 {
		t.Errorf("temp files left: %v", entries)
	}
}
