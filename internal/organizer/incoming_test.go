package organizer

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"popcorn/internal/config"
)

const incomingMovie = "Ausloeschung.2018.German.DL.1080p.BluRay.x264-RH"

func (h *harness) incomingDir() string {
	return filepath.Join(filepath.Dir(h.movies), IncomingName)
}

func (h *harness) incomingVideo(rel string) string {
	h.t.Helper()
	h.scan() // creates the folder
	real := h.downloads
	h.downloads = h.incomingDir()
	h.video(rel)
	h.downloads = real
	return filepath.Join(h.incomingDir(), rel)
}

func (h *harness) incomingZip(names ...string) string {
	h.t.Helper()
	h.scan()
	dir := filepath.Join(h.incomingDir(), incomingMovie)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}
	p := filepath.Join(dir, "a.zip")
	f, _ := os.Create(p)
	w := zip.NewWriter(f)
	for _, n := range names {
		inner, _ := w.Create(n)
		_, _ = inner.Write([]byte(strings.Repeat(n, 4096)))
	}
	_ = w.Close()
	_ = f.Close()
	return p
}

func TestIncomingMovesIntoLibrary(t *testing.T) {
	h := newHarness(t)
	src := h.incomingVideo(incomingMovie + "/rh-a.mkv")
	want, _ := os.ReadFile(src)
	extra := filepath.Join(filepath.Dir(src), "notes.txt")
	_ = os.WriteFile(extra, []byte("keep"), 0o644)
	h.scan()
	r := h.release("Ausloeschung")
	if !r.Incoming {
		t.Fatalf("not incoming: %+v", r)
	}
	id, err := h.s.Import(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	got, err := os.ReadFile(filepath.Join(h.movies, "Ausloeschung (2018)", "Ausloeschung (2018).mkv"))
	if err != nil || string(got) != string(want) {
		t.Fatalf("library copy differs (%v)", err)
	}
	if exists(src) {
		t.Error("original still in _incoming")
	}
	if !exists(extra) {
		t.Error("an unknown leftover was deleted")
	}
	h.noStaging()
}

func TestIncomingFolderIsRemovedWhenEmpty(t *testing.T) {
	h := newHarness(t)
	src := h.incomingVideo(incomingMovie + "/rh-a.mkv")
	h.scan()
	id, _ := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	if exists(filepath.Dir(src)) {
		t.Error("empty release folder left behind")
	}
	if !exists(h.incomingDir()) {
		t.Error("_incoming itself was removed")
	}
}

func TestIncomingFailureKeepsOriginal(t *testing.T) {
	h := newHarness(t)
	src := h.incomingVideo(incomingMovie + "/rh-a.mkv")
	want, _ := os.ReadFile(src)
	h.scan()
	h.mu.Lock()
	h.probeErr = errors.New("not a readable video")
	h.mu.Unlock()
	id, _ := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if j := h.job(id); j.Status != JobFailed {
		t.Fatalf("job: %+v", j)
	}
	if got, err := os.ReadFile(src); err != nil || string(got) != string(want) {
		t.Fatalf("original damaged: %v", err)
	}
	if entries, _ := os.ReadDir(h.movies); len(entries) != 0 {
		t.Errorf("library touched: %v", entries)
	}
	h.noStaging()
}

func TestIncomingNeverOverwrites(t *testing.T) {
	h := newHarness(t)
	src := h.incomingVideo(incomingMovie + "/rh-a.mkv")
	mine := filepath.Join(h.movies, "Ausloeschung (2018)", "Ausloeschung (2018).mkv")
	_ = os.MkdirAll(filepath.Dir(mine), 0o755)
	_ = os.WriteFile(mine, []byte("mine"), 0o644)
	h.scan()
	if _, err := h.s.Import(h.ctx, h.release("Ausloeschung").ID); err == nil {
		t.Fatal("import of an existing title was accepted")
	}
	if got, _ := os.ReadFile(mine); string(got) != "mine" {
		t.Error("library file changed")
	}
	if !exists(src) {
		t.Error("original removed")
	}
}

func TestIncomingArchiveDeletedAfterSuccess(t *testing.T) {
	h := newHarness(t)
	p := h.incomingZip("rh-a.mkv")
	h.scan()
	r := h.release("Ausloeschung")
	if !r.Archived {
		t.Fatalf("not archived: %+v", r)
	}
	id, _ := h.s.Import(h.ctx, r.ID)
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	if !exists(filepath.Join(h.movies, "Ausloeschung (2018)", "Ausloeschung (2018).mkv")) {
		t.Fatal("not published")
	}
	if exists(p) {
		t.Error("archive still there")
	}
}

func TestIncomingArchiveStaysWhenAVideoWasLeftOut(t *testing.T) {
	h := newHarness(t)
	p := h.incomingZip("rh-a.mkv", "rh-b.mkv")
	h.scan()
	r := h.release("Ausloeschung")
	left := filepath.Join(incomingMovie, "rh-b.mkv")
	if err := h.s.SetChoice(h.ctx, r.ID, &Choice{Kind: "movie", TMDbID: 10, Files: map[string]FileChoice{left: {Excluded: true}}}); err != nil {
		t.Fatal(err)
	}
	id, err := h.s.Import(h.ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	j := h.job(id)
	if j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	if !exists(p) {
		t.Error("archive deleted although one video was not imported")
	}
	if !strings.Contains(strings.Join(j.Warnings, " "), "Kept archive") {
		t.Errorf("warnings: %v", j.Warnings)
	}
}

func TestDownloadFoldersAreNeverEmptied(t *testing.T) {
	h := newHarness(t)
	h.video(incomingMovie + "/rh-a.mkv")
	h.scan()
	before := snapshot(t, h.downloads)
	id, _ := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	sameSnapshot(t, "downloads", before, snapshot(t, h.downloads))
}

func TestArchiveVolumes(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.part1.rar", "a.part2.rar", "b.part1.rar", "c.rar", "c.r00", "c.r01", "cc.r00", "d.zip", "a.nfo"} {
		_ = os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	for head, want := range map[string]int{"a.part1.rar": 2, "b.part1.rar": 1, "c.rar": 3, "d.zip": 1} {
		got, err := archiveVolumes(filepath.Join(dir, head))
		if err != nil || len(got) != want {
			t.Errorf("%s: %v %v", head, got, err)
		}
	}
}

func TestPulseNoticesNewFiles(t *testing.T) {
	h := newHarness(t)
	h.scan()
	h.s.Pulse(h.ctx)
	before := h.s.revision.Load()
	h.s.pulseAt = h.s.pulseAt.Add(-pulseEvery)
	if h.s.Pulse(h.ctx) != before {
		t.Fatal("rescanned without a change")
	}
	hidden := filepath.Join(h.incomingDir(), ".transcode.x")
	_ = os.Mkdir(hidden, 0o755)
	_ = os.WriteFile(filepath.Join(hidden, "out.mkv"), []byte("half"), 0o644)
	h.s.pulseAt = h.s.pulseAt.Add(-pulseEvery)
	h.s.Pulse(h.ctx)
	if h.s.State().Scanning {
		t.Fatal("a hidden transcode triggered a scan")
	}
	h.video("unrelated/x.mkv")
	h.downloads = h.incomingDir()
	h.video(incomingMovie + "/rh-a.mkv")
	h.s.pulseAt = h.s.pulseAt.Add(-pulseEvery)
	h.s.Pulse(h.ctx)
	h.wait("rescan", func() bool { return h.s.revision.Load() > before })
	found := false
	for _, r := range h.s.State().Releases {
		found = found || r.Incoming
	}
	if !found {
		t.Error("new file not listed")
	}
}

func TestIncomingFolderWithLeftoverNFOIsRemovedAfterImport(t *testing.T) {
	h := newHarness(t)
	src := h.incomingVideo(incomingMovie + "/rh-a.mkv")
	_ = os.WriteFile(filepath.Join(filepath.Dir(src), "release.nfo"), []byte("scene nfo"), 0o644)
	h.scan()
	id, _ := h.s.Import(h.ctx, h.release("Ausloeschung").ID)
	if j := h.job(id); j.Status != JobDone {
		t.Fatalf("job: %+v", j)
	}
	if exists(filepath.Dir(src)) {
		t.Error("leftover metadata-only release folder was left behind in _incoming")
	}
	if !exists(h.incomingDir()) {
		t.Error("_incoming itself was removed")
	}
}

func TestDeleteIncomingOnlyDeletesIncomingEntries(t *testing.T) {
	h := newHarness(t)
	// External watched download folder entry must never be deleted.
	h.video(incomingMovie + "/rh-a.mkv")
	extPath := filepath.Join(h.downloads, incomingMovie, "rh-a.mkv")
	// Incoming leftover folder with no videos (ignored) can be deleted.
	ignDir := filepath.Join(h.incomingDir(), "Tenet.2020.German.1080p")
	_ = os.MkdirAll(ignDir, 0o755)
	_ = os.WriteFile(filepath.Join(ignDir, "tenet.nfo"), []byte("nfo"), 0o644)
	h.scan()

	ext := h.release("Ausloeschung")
	if err := h.s.DeleteIncoming(h.ctx, ext.ID); err == nil {
		t.Fatal("expected DeleteIncoming to refuse external download folder entry")
	}
	if !exists(extPath) {
		t.Fatal("external download file was deleted")
	}

	var ignID string
	for _, r := range h.s.State().Releases {
		if r.Entry == "Tenet.2020.German.1080p" {
			ignID = r.ID
			break
		}
	}
	if ignID == "" {
		t.Fatal("ignored incoming folder not detected")
	}
	if err := h.s.DeleteIncoming(h.ctx, ignID); err != nil {
		t.Fatalf("DeleteIncoming failed: %v", err)
	}
	if exists(ignDir) {
		t.Fatal("ignored incoming folder still exists on disk")
	}
}

func TestDefaultIncomingCommonParentAndOverride(t *testing.T) {
	// Nested Kids library listed first must NOT hijack _incoming away from /Volumes/media/Videos/_incoming.
	libs := []config.Library{
		{ID: "kids", Name: "Kids", Path: "/Volumes/media/Videos/Kids/Movies", Type: "movies"},
		{ID: "movies", Name: "Movies", Path: "/Volumes/media/Videos/Movies", Type: "movies"},
		{ID: "tv", Name: "TV", Path: "/Volumes/media/Videos/TV", Type: "tv"},
	}
	want := filepath.FromSlash("/Volumes/media/Videos/_incoming")
	if got := defaultIncomingFolderForLibs(libs); got != want {
		t.Fatalf("defaultIncomingFolderForLibs = %q, want %q", got, want)
	}

	// SetIncoming lets the user override, disable, and reset to default.
	h := newHarness(t)
	custom := filepath.Join(t.TempDir(), "custom_inbox")
	if err := h.s.SetIncoming(h.ctx, custom, false); err != nil {
		t.Fatalf("SetIncoming custom: %v", err)
	}
	if got := h.s.IncomingDir(); got != custom || !h.s.IncomingCustom() {
		t.Fatalf("after custom: dir=%q custom=%v", got, h.s.IncomingCustom())
	}

	// Disabling clears active incoming so scanFolders no longer includes it.
	if err := h.s.SetIncoming(h.ctx, "", false); err != nil {
		t.Fatalf("SetIncoming disable: %v", err)
	}
	if got := h.s.IncomingDir(); got != "" || !h.s.IncomingCustom() {
		t.Fatalf("after disable: dir=%q custom=%v", got, h.s.IncomingCustom())
	}
	for _, f := range h.s.scanFolders() {
		if strings.HasSuffix(f, IncomingName) {
			t.Fatalf("disabled incoming still present in scanFolders: %v", h.s.scanFolders())
		}
	}

	// Resetting restores the auto-detected default.
	if err := h.s.SetIncoming(h.ctx, "", true); err != nil {
		t.Fatalf("SetIncoming reset: %v", err)
	}
	if got := h.s.IncomingDir(); got != h.incomingDir() || h.s.IncomingCustom() {
		t.Fatalf("after reset: dir=%q want=%q custom=%v", got, h.incomingDir(), h.s.IncomingCustom())
	}
}
