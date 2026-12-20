package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/media"
)

func TestSubtitleRetimeOnlyTouchesTimings(t *testing.T) {
	for format, raw := range map[string]string{
		"srt": "\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:03,000\r\n<i>\xff</i>\r\n",
		"vtt": "WEBVTT\n\n00:01.000 --> 00:03.000 align:start\nHello\n",
		"ass": "[Events]\nDialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,{\\i1}Hello\n",
		"ssa": "[Events]\nDialogue: Marked=0,0:00:01.00,0:00:03.00,Default,,0,0,0,,Hello\n",
	} {
		t.Run(format, func(t *testing.T) {
			timings, err := parseTimings([]byte(raw), format)
			if err != nil {
				t.Fatal(err)
			}
			output := []byte("1\n00:00:02,000 --> 00:00:04,000\n1\n")
			fixed, report, err := timings.retime([]byte(raw), output, format, nil)
			want := strings.NewReplacer(":01", ":02", ":03", ":04").Replace(raw)
			if err != nil || string(fixed) != want || report.MinMS != 1000 || report.Changed != 1 {
				t.Fatalf("got %q %+v %v", fixed, report, err)
			}
			output[len(output)-2] = '2'
			if _, _, err := timings.retime([]byte(raw), output, format, nil); err == nil {
				t.Fatal("accepted wrong cue ID")
			}
		})
	}
}

func TestStudioSubtitleRepair(t *testing.T) {
	dir := t.TempDir()
	app, id := newSubtitleTestApp(t, dir)
	defer app.Close()
	app.cfgMu.Lock()
	app.cfg.Libraries = []config.Library{{ID: "movies", Path: dir}}
	app.cfgMu.Unlock()
	original := "1\n00:00:01,000 --> 00:00:03,000\nhello\n"
	name := filepath.Join(dir, "movie.en.srt")
	save := func(data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0640); err != nil {
			t.Fatal(err)
		}
	}
	save(original)
	assertFile := func(want string) {
		t.Helper()
		got, err := os.ReadFile(name)
		if err != nil || string(got) != want {
			t.Fatalf("got %q %v", got, err)
		}
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	var track string
	call := func(admin bool, action, token string, status int) []byte {
		t.Helper()
		method := "POST"
		if action == "" {
			method = "GET"
		}
		req := httptest.NewRequest(method, "/", strings.NewReader(fmt.Sprintf(`{"token":%q}`, token)))
		req.SetPathValue("id", id)
		req.SetPathValue("track", track)
		req.SetPathValue("action", action)
		req = req.WithContext(context.WithValue(req.Context(), authUserContextKey{}, auth.User{ID: 1, IsAdmin: admin}))
		w := httptest.NewRecorder()
		app.studioSubtitles(w, req)
		if w.Code != status {
			t.Fatalf("%s got %d: %s", action, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	call(false, "", "", 403)
	var list struct {
		Available bool
		Tracks    []struct {
			ID     string
			Backup bool
		}
	}
	if err := json.Unmarshal(call(true, "", "", 200), &list); err != nil || len(list.Tracks) != 1 || list.Available {
		t.Fatalf("%+v %v", list, err)
	}
	track = list.Tracks[0].ID
	call(true, "analyze", "", 503)
	if err := os.WriteFile(filepath.Join(bin, "alass"), []byte(`#!/bin/sh
[ "$1" = "$MOVIE" ] || exit 1
printf '1\n00:00:02,000 --> 00:00:04,000\n1\n' > "$3"
`), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOVIE", filepath.Join(dir, "movie.mkv"))
	if !bytes.Contains(call(true, "analyze", "", 200), []byte("needsAudio")) {
		t.Fatal("expected audio opt-in")
	}
	var report syncReport
	if err := json.Unmarshal(call(true, "audio", "", 200), &report); err != nil || report.Token == "" {
		t.Fatalf("%+v %v", report, err)
	}
	assertFile(original)
	call(true, "apply", "wrong", 409)
	save("edited")
	call(true, "apply", report.Token, 409)
	assertFile("edited")
	save(original)
	call(true, "apply", report.Token, 204)
	fixed := "1\n00:00:02,000 --> 00:00:04,000\nhello\n"
	assertFile(fixed)
	if err := json.Unmarshal(call(true, "", "", 200), &list); err != nil || !list.Tracks[0].Backup {
		t.Fatal("backup missing")
	}
	call(true, "apply", report.Token, 409)
	save("manual edit")
	call(true, "undo", "", 409)
	assertFile("manual edit")
	save(fixed)
	call(true, "undo", "", 204)
	assertFile(original)
	call(true, "undo", "", 409)
	if err := json.Unmarshal(call(true, "audio", "", 200), &report); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("new edition"), 0644); err != nil {
		t.Fatal(err)
	}
	call(true, "apply", report.Token, 409)
	assertFile(original)
}

func TestSubtitleSyncRealAlass(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil || alassPath() == "" {
		t.Skip("requires ffmpeg and alass")
	}
	dir := t.TempDir()
	var cues []subtitleCue
	for i := int64(1); i <= 32; i++ {
		start := i*5000 + i*i*3
		cues = append(cues, subtitleCue{StartMS: start, EndMS: start + 1500})
	}
	ref, video, input := filepath.Join(dir, "ref.srt"), filepath.Join(dir, "movie.mkv"), filepath.Join(dir, "late.srt")
	if err := writeTimingSRT(ref, cues); err != nil {
		t.Fatal(err)
	}
	for i := range cues {
		cues[i].StartMS += 1200
		cues[i].EndMS += 1200
	}
	if err := writeTimingSRT(input, cues); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(ffmpeg, "-v", "error", "-i", ref, "-map", "0:s", "-c", "copy", video).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	app, item := newThumbTestApp(t, config.Config{FFmpegPath: ffmpeg, FFprobePath: "ffprobe"}, media.Item{LibraryID: "movies", Path: video, Kind: "movie", Title: "Test"})
	defer app.Close()
	if err := app.store.ReplaceMediaStreams(t.Context(), item.ID, []media.MediaStream{{Index: 0, Type: "subtitle", Codec: "subrip"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(input)
	want, _ := os.ReadFile(ref)
	fixed, report, err := app.analyzeSubtitle(t.Context(), item, video, "srt", raw, false)
	if err != nil || !bytes.Equal(fixed, want) || report.MinMS != -1200 || report.MaxMS != -1200 || report.Agreement == nil || report.Agreement.Before != 0 || report.Agreement.After != 32 {
		t.Fatalf("report %+v: %v", report, err)
	}
}

func TestSubtitleSyncRealAudio(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	ffprobe, probeErr := exec.LookPath("ffprobe")
	if err != nil || probeErr != nil || alassPath() == "" {
		t.Skip("requires ffmpeg, ffprobe and alass")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "tone.mkv")
	// Short bursts separated by silence exercise the real audio pipeline
	// without reading any library content. VAD timing varies between builds.
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=300:duration=65", "-af", "volume='if(lt(mod(t,5),1.5),1,0)':eval=frame", "-c:a", "flac", video).CombinedOutput()
	if err != nil {
		t.Skipf("cannot synthesize test audio: %s", out)
	}
	var cues []subtitleCue
	for i := int64(1); i <= 11; i++ {
		cues = append(cues, subtitleCue{StartMS: i*5000 + 1000, EndMS: i*5000 + 2500})
	}
	input := filepath.Join(dir, "tone.srt")
	if err := writeTimingSRT(input, cues); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{cfg: config.Config{FFmpegPath: ffmpeg, FFprobePath: ffprobe}}
	fixed, report, err := app.analyzeSubtitle(t.Context(), media.Item{}, video, "srt", raw, true)
	if err != nil || report.Reference != "Movie audio" || report.Total != len(cues) || len(fixed) == 0 || report.Agreement != nil {
		t.Fatalf("report %+v: %v", report, err)
	}
}
