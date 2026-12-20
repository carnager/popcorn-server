package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/media"
)

const maxSyncSize = 4 << 20

func alassPath() string {
	for _, name := range []string{"alass", "alass-cli"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// Feed alass only numbered timings, and splice the result into the original
// bytes. Preserve encoding, styling, cue settings, comments and line endings.
var (
	textTiming = regexp.MustCompile(`(?m)^[ \t]*((?:[0-9]{1,3}:)?[0-5][0-9]:[0-5][0-9][.,][0-9]{3})[ \t]+-->[ \t]+((?:[0-9]{1,3}:)?[0-5][0-9]:[0-5][0-9][.,][0-9]{3})(?:[ \t\r]|$)`)
	assTiming  = regexp.MustCompile(`(?im)^Dialogue:[^,\r\n]*,[ \t]*([0-9]{1,3}:[0-5][0-9]:[0-5][0-9]\.[0-9]{2}),[ \t]*([0-9]{1,3}:[0-5][0-9]:[0-5][0-9]\.[0-9]{2}),`)
)

func syncMillis(stamp []byte) int64 {
	fields := strings.FieldsFunc(string(stamp), func(r rune) bool { return r == ':' || r == '.' || r == ',' })
	var seconds int64
	for _, f := range fields[:len(fields)-1] {
		n, _ := strconv.Atoi(f)
		seconds = seconds*60 + int64(n)
	}
	frac := fields[len(fields)-1]
	n, _ := strconv.Atoi(frac)
	if len(frac) == 2 {
		n *= 10
	}
	return seconds*1000 + int64(n)
}

func syncStamp(ms int64, format string) string {
	if format == "ass" || format == "ssa" {
		return formatASSCentis(assCentis(ms))
	}
	if format == "vtt" {
		return formatVTTTime(ms)
	}
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

type syncTimings struct {
	cues  []subtitleCue
	spans [][]int
}

func parseTimings(data []byte, format string) (syncTimings, error) {
	re := textTiming
	if format == "ass" || format == "ssa" {
		re = assTiming
	}
	spans := re.FindAllSubmatchIndex(data, 30001)
	if len(spans) == 0 || len(spans) > 30000 {
		return syncTimings{}, errors.New("Expected between 1 and 30,000 readable subtitle cues.")
	}
	if re == textTiming && bytes.Count(data, []byte("-->")) != len(spans) || re == assTiming && bytes.Count(bytes.ToLower(data), []byte("dialogue:")) != len(spans) {
		return syncTimings{}, errors.New("Some subtitle timings could not be read.")
	}
	t := syncTimings{spans: spans}
	for _, p := range spans {
		start, end := syncMillis(data[p[2]:p[3]]), syncMillis(data[p[4]:p[5]])
		if end <= start {
			return syncTimings{}, errors.New("Found a cue with invalid duration.")
		}
		t.cues = append(t.cues, subtitleCue{StartMS: start, EndMS: end})
	}
	return t, nil
}

func writeTimingSRT(path string, cues []subtitleCue) error {
	var b bytes.Buffer
	for i, c := range cues {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%d\n\n", i+1, syncStamp(c.StartMS, "srt"), syncStamp(c.EndMS, "srt"), i+1)
	}
	return os.WriteFile(path, b.Bytes(), 0600)
}

type syncSample struct {
	Before string `json:"before"`
	After  string `json:"after"`
}
type syncAgreement struct {
	Before int `json:"before"`
	After  int `json:"after"`
}

// Count starts within half a second of a reference start. This is measurable
// timing agreement, not a probability that the proposed fix is correct.
func matchingStarts(cues []subtitleCue, starts []int64) int {
	count := 0
	for _, c := range cues {
		i, _ := slices.BinarySearch(starts, c.StartMS-500)
		if i < len(starts) && starts[i] <= c.StartMS+500 {
			count++
		}
	}
	return count
}

type syncReport struct {
	Agreement *syncAgreement `json:"agreement,omitempty"`
	Token     string         `json:"token,omitempty"`
	Reference string         `json:"reference"`
	Total     int            `json:"total"`
	Changed   int            `json:"changed"`
	MinMS     int64          `json:"minMs"`
	MaxMS     int64          `json:"maxMs"`
	Samples   []syncSample   `json:"samples"`
}

func (t syncTimings) retime(data, output []byte, format string, reference []subtitleCue) ([]byte, syncReport, error) {
	var b bytes.Buffer
	var report syncReport
	aligned, err := parseTimings(output, "srt")
	if err != nil || len(aligned.cues) != len(t.cues) {
		return nil, report, errors.New("alass returned invalid or missing cues.")
	}
	report.Total = len(t.cues)
	pos := 0
	for i, c := range aligned.cues {
		p := aligned.spans[i]
		// The numeric payload must still identify the same source cue.
		_, tail, ok := bytes.Cut(output[p[5]:], []byte("\n"))
		line, _, _ := bytes.Cut(tail, []byte("\n"))
		if !ok || strings.TrimSpace(string(line)) != strconv.Itoa(i+1) {
			return nil, report, errors.New("alass changed the cue order.")
		}
		old := t.cues[i]
		if format == "ass" || format == "ssa" {
			c.StartMS = assCentis(c.StartMS) * 10
			c.EndMS = assCentis(c.EndMS) * 10
		}
		if c.EndMS <= c.StartMS {
			return nil, report, errors.New("Invalid corrected duration.")
		}
		aligned.cues[i] = c
		delta := c.StartMS - old.StartMS
		if i == 0 || delta < report.MinMS {
			report.MinMS = delta
		}
		if i == 0 || delta > report.MaxMS {
			report.MaxMS = delta
		}
		if i == 0 || i == report.Total/2 || i == report.Total-1 {
			report.Samples = append(report.Samples, syncSample{formatVTTTime(old.StartMS), formatVTTTime(c.StartMS)})
		}
		if delta == 0 && c.EndMS == old.EndMS {
			continue
		}
		report.Changed++
		src := t.spans[i]
		b.Write(data[pos:src[2]])
		b.WriteString(syncStamp(c.StartMS, format))
		b.Write(data[src[3]:src[4]])
		b.WriteString(syncStamp(c.EndMS, format))
		pos = src[5]
	}
	if len(reference) > 0 {
		starts := make([]int64, len(reference))
		for i, c := range reference {
			starts[i] = c.StartMS
		}
		slices.Sort(starts)
		report.Agreement = &syncAgreement{matchingStarts(t.cues, starts), matchingStarts(aligned.cues, starts)}
	}
	b.Write(data[pos:])
	return b.Bytes(), report, nil
}

func readSyncFile(f *os.File) ([]byte, error) {
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSyncSize+1))
	if err == nil && len(data) > maxSyncSize {
		err = errors.New("Subtitle exceeds 4 MiB.")
	}
	return data, err
}

// Prefer indexed Matroska cues. For unindexed containers demux just the
// selected text stream. Never pass the video to alass without explicit opt-in.
func (a *App) syncReference(ctx context.Context, item media.Item, video, dir string) ([]subtitleCue, string, error) {
	streams, err := a.itemStreams(ctx, item)
	if err != nil {
		return nil, "", err
	}
	var fallback *media.MediaStream
	label := func(s media.MediaStream) string {
		return strings.TrimSpace(fmt.Sprintf("Embedded track %d %s", s.Index, s.Language))
	}
	for _, s := range streams {
		if s.Type != "subtitle" || s.Forced || !isTextSubtitleCodec(s.Codec) {
			continue
		}
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		cues, _, err := matroskaSubtitleCues(video, s.Index)
		if err == nil {
			if len(cues) < 10 {
				continue
			}
			valid := true
			for _, c := range cues {
				if c.EndMS <= c.StartMS {
					valid = false
					break
				}
			}
			if valid {
				return cues, label(s), nil
			}
		}
		if fallback == nil || s.Default {
			fallback = &s
		}
	}
	if fallback == nil {
		return nil, "", nil
	}
	// Limit full-file reads to a single stream even on multi-language remuxes.
	ref := filepath.Join(dir, "demux.srt")
	cmd := exec.CommandContext(ctx, a.config().FFmpegPath, "-nostdin", "-v", "error", "-i", video,
		"-map", fmt.Sprintf("0:%d", fallback.Index), "-c:s", "srt", "-fs", strconv.Itoa(maxSyncSize+1), ref)
	if cmd.Run() != nil {
		return nil, "", ctx.Err()
	}
	f, err := os.Open(ref)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	raw, err := readSyncFile(f)
	if err != nil {
		return nil, "", err
	}
	timings, err := parseTimings(raw, "srt")
	if err != nil || len(timings.cues) < 10 {
		return nil, "", nil
	}
	return timings.cues, label(*fallback), nil
}

func (a *App) analyzeSubtitle(ctx context.Context, item media.Item, video, format string, data []byte, audio bool) ([]byte, syncReport, error) {
	var report syncReport
	t, err := parseTimings(data, format)
	if err != nil {
		return nil, report, err
	}
	dir, err := os.MkdirTemp("", "popcorn-sync-*")
	if err != nil {
		return nil, report, err
	}
	defer os.RemoveAll(dir)
	input, output := filepath.Join(dir, "input.srt"), filepath.Join(dir, "aligned.srt")
	if err := writeTimingSRT(input, t.cues); err != nil {
		return nil, report, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	ref, label := video, "Movie audio"
	var reference []subtitleCue
	if !audio {
		reference, label, err = a.syncReference(ctx, item, video, dir)
		if err != nil || len(reference) == 0 {
			return nil, report, err
		}
		ref = filepath.Join(dir, "reference.srt")
		if err := writeTimingSRT(ref, reference); err != nil {
			return nil, report, err
		}
	}
	cmd := exec.CommandContext(ctx, alassPath(), ref, input, output)
	cfg := a.config()
	cmd.Env = append(os.Environ(), "ALASS_FFMPEG_PATH="+cfg.FFmpegPath, "ALASS_FFPROBE_PATH="+cfg.FFprobePath)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, report, ctx.Err()
		}
		return nil, report, errors.New("alass failed. Check the reference track and the server’s FFmpeg and ffprobe configuration.")
	}
	f, err := os.Open(output)
	if err != nil {
		return nil, report, err
	}
	aligned, err := readSyncFile(f)
	if err != nil {
		return nil, report, err
	}
	fixed, report, err := t.retime(data, aligned, format, reference)
	report.Reference = label
	return fixed, report, err
}
