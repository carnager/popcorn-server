package organizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"popcorn/internal/media"
)

// Extras are nice to have: a missing logo is a warning, never a failed import.

const (
	actorImageSize = "h632"
	maxActorImages = 40
	maxThemeBytes  = 30 << 20
	organizerUA    = "Popcorn/0.1"
)

var (
	themerrBase     = "https://themerr.lizardbyte.dev/ThemerrDB"
	themeCooldown   = 2 * time.Second
	trailerCooldown = 4 * time.Second
)

// saveLogo stores the best PNG logo. TMDb also offers SVGs, which nothing here
// can display.
func (s *Service) saveLogo(ctx context.Context, dir string, logos []tmdbImage, original string, warnings *[]string) {
	var png []tmdbImage
	for _, l := range logos {
		if strings.EqualFold(filepath.Ext(l.Path), ".png") {
			png = append(png, l)
		}
	}
	if path := pickImage(png, "en", "de", "", original); path != "" {
		s.saveArtwork(ctx, dir, "clearlogo.png", path, warnings)
	}
}

// saveActors stores portraits in the shared actors directory (or per-title .actors
// when no shared directory is configured), falling back to Wikidata/Wikimedia
// Commons when TMDb has no profile photo.
func (s *Service) saveActors(ctx context.Context, dir string, c tmdbCredits, warnings *[]string) {
	type job struct {
		name    string
		id      int
		profile string
	}
	var jobs []job
	seen := map[string]bool{}
	shared := s.sharedActorsDir()
	for _, a := range c.Cast {
		if len(jobs) >= maxActorImages {
			break
		}
		name := media.ActorImageFile(a.Name)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		if a.Profile == "" && s.fetchWikidata == nil {
			continue
		}
		seen[strings.ToLower(name)] = true
		if shared != "" && media.FindActorThumb(a.Name, shared) != "" {
			continue
		}
		jobs = append(jobs, job{a.Name, a.ID, a.Profile})
	}
	if len(jobs) == 0 {
		return
	}
	actors := shared
	if actors == "" {
		actors = filepath.Join(dir, ".actors")
	}
	if err := os.MkdirAll(actors, 0o755); err != nil {
		*warnings = append(*warnings, "Could not save actor images: "+err.Error())
		return
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := 0
	limit := make(chan struct{}, 4)
	for _, j := range jobs {
		wg.Add(1)
		limit <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-limit }()
			var data []byte
			var err error
			if j.profile != "" {
				imgPath := j.profile
				if !strings.HasPrefix(imgPath, "https://") && !strings.HasPrefix(imgPath, "http://") {
					imgPath = actorImageSize + imgPath
				}
				data, err = s.fetchImage(ctx, imgPath)
			}
			if len(data) == 0 && s.fetchWikidata != nil {
				if wb, werr := s.fetchWikidata(ctx, j.name, j.id); werr == nil && len(wb) > 0 {
					data, err = wb, nil
				}
			}
			if len(data) == 0 {
				if j.profile != "" && err != nil {
					mu.Lock()
					failed++
					mu.Unlock()
				}
				return
			}
			if shared != "" {
				_, err = writeActorPortrait(actors, j.name, data, false)
			} else {
				err = writeNew(filepath.Join(actors, media.ActorImageFile(j.name)), data)
			}
			if err != nil {
				mu.Lock()
				failed++
				mu.Unlock()
			}
		}(j)
	}
	wg.Wait()
	if failed > 0 && ctx.Err() == nil {
		*warnings = append(*warnings, fmt.Sprintf("%d of %d actor images could not be saved", failed, len(jobs)))
	}
}

type themerrEntry struct {
	URL string `json:"url"`
}

func isYouTubeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be":
		return true
	}
	return false
}

// lookupThemerr returns a show's YouTube theme URL from ThemerrDB, or "" when
// ThemerrDB has no entry for this TMDb id. Results (including misses) are
// cached for 7 days so repeated upkeep runs don't re-query missing shows.
func (s *Service) lookupThemerr(ctx context.Context, tmdb int) (string, error) {
	var entry themerrEntry
	key := fmt.Sprintf("themerr:tv:%d", tmdb)
	err := s.cachedFor(ctx, key, 7, &entry, func() (any, error) {
		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		link := fmt.Sprintf("%s/tv_shows/themoviedb/%d.json", strings.TrimRight(themerrBase, "/"), tmdb)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, link, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", organizerUA)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return themerrEntry{}, nil
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("ThemerrDB HTTP %d", resp.StatusCode)
		}
		var doc struct {
			YouTubeURL string `json:"youtube_theme_url"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
			return nil, fmt.Errorf("ThemerrDB JSON: %w", err)
		}
		u := strings.TrimSpace(doc.YouTubeURL)
		if u == "" {
			return themerrEntry{}, nil
		}
		if !isYouTubeURL(u) {
			return nil, fmt.Errorf("unexpected theme URL %q", u)
		}
		return themerrEntry{URL: u}, nil
	})
	return entry.URL, err
}

func ytdlpError(out []byte, err error) error {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "ERROR:") {
			return errors.New(strings.TrimSpace(strings.TrimPrefix(line, "ERROR:")))
		}
	}
	return fmt.Errorf("yt-dlp failed: %w", err)
}

func resolveCookiesFile(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", nil
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p = filepath.Join(home, p[2:])
		}
	}
	info, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("yt-dlp cookies file not found: %s", p)
	}
	if info.IsDir() {
		return "", fmt.Errorf("yt-dlp cookies path is a directory: %s", p)
	}
	return p, nil
}

// isYouTubeBotCheck reports whether a yt-dlp error indicates YouTube's
// IP/session-level bot verification or rate-limit rather than a per-video issue.
func isYouTubeBotCheck(msg string) bool {
	s := strings.ToLower(msg)
	if strings.Contains(s, "not a bot") && strings.Contains(s, "confirm you") {
		return true
	}
	return strings.Contains(s, "http error 429") || strings.Contains(s, "too many requests")
}

func resolveTool(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	if !strings.ContainsRune(name, filepath.Separator) {
		if exe, err := os.Executable(); err == nil {
			cand := filepath.Join(filepath.Dir(exe), name)
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				return cand, nil
			}
		}
	}
	return "", fmt.Errorf("yt-dlp not found (%s)", name)
}

// downloadTheme looks up a show's theme in ThemerrDB and extracts theme.mp3
// via yt-dlp and ffmpeg. Returns nil, nil when ThemerrDB has no theme.
func (s *Service) downloadTheme(ctx context.Context, tmdb int) ([]byte, error) {
	link, err := s.lookupThemerr(ctx, tmdb)
	if err != nil || link == "" {
		return nil, err
	}
	ytdlpPath, ffmpegPath, rawCookies := s.ytdlpTools()
	ytdlpBin, err := resolveTool(ytdlpPath)
	if err != nil {
		return nil, err
	}
	cookiesPath, err := resolveCookiesFile(rawCookies)
	if err != nil {
		return nil, err
	}
	s.themeMu.Lock()
	defer s.themeMu.Unlock()
	if themeCooldown > 0 && !s.lastThemeAt.IsZero() {
		if wait := themeCooldown - time.Since(s.lastThemeAt); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			}
		}
	}
	defer func() { s.lastThemeAt = time.Now() }()

	tmp, err := os.MkdirTemp("", "popcorn-theme-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	dlCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := []string{
		"--no-playlist",
		"--no-progress",
		"--no-cache-dir",
		"--max-filesize", "30m",
		"-f", "bestaudio[ext=m4a]/bestaudio",
		"-x",
		"--audio-format", "mp3",
		"--audio-quality", "192K",
		"-o", filepath.Join(tmp, "theme.%(ext)s"),
	}
	if cookiesPath != "" {
		args = append(args, "--cookies", cookiesPath)
	}
	if ffmpegBin, err := exec.LookPath(ffmpegPath); err == nil {
		args = append(args, "--ffmpeg-location", ffmpegBin)
	}
	args = append(args, "--", link)

	out, err := exec.CommandContext(dlCtx, ytdlpBin, args...).CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ytdlpError(out, err)
	}
	mp3Path := filepath.Join(tmp, "theme.mp3")
	info, err := os.Stat(mp3Path)
	if err != nil {
		if strings.Contains(string(out), "max-filesize") {
			return nil, fmt.Errorf("theme audio exceeds 30 MB limit")
		}
		return nil, fmt.Errorf("yt-dlp produced no theme.mp3")
	}
	if info.Size() > maxThemeBytes {
		return nil, fmt.Errorf("theme audio exceeds 30 MB limit")
	}
	return os.ReadFile(mp3Path)
}

func isMP3(b []byte) bool {
	return bytes.HasPrefix(b, []byte("ID3")) || (len(b) > 1 && b[0] == 0xFF && b[1]&0xE0 == 0xE0)
}

func (s *Service) saveTheme(ctx context.Context, dir string, tmdb int, warnings *[]string) {
	if tmdb <= 0 || !s.themesEnabled() {
		return
	}
	data, err := s.fetchTheme(ctx, tmdb)
	if err == nil && data != nil && !isMP3(data) {
		err = fmt.Errorf("not an MP3")
	}
	if err == nil && data != nil {
		err = writeNew(filepath.Join(dir, "theme.mp3"), data)
	}
	if err != nil && ctx.Err() == nil {
		*warnings = append(*warnings, "Could not save theme music: "+err.Error())
	}
}

var trailerExts = []string{".mp4", ".mkv", ".mov", ".webm"}

// findTrailerPath returns an existing local trailer file for a movie folder.
func findTrailerPath(dir, videoPath string) string {
	base := ""
	if videoPath != "" {
		base = stem(videoPath)
	}
	for _, ext := range trailerExts {
		candidates := []string{"trailer" + ext}
		if base != "" {
			candidates = append(candidates, base+"-trailer"+ext, base+".trailer"+ext)
		}
		for _, name := range candidates {
			p := filepath.Join(dir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

type tmdbVideo struct {
	Site     string `json:"site"`
	Key      string `json:"key"`
	Type     string `json:"type"`
	Official bool   `json:"official"`
	Lang     string `json:"iso_639_1"`
}

func pickTrailerKey(videos []tmdbVideo, prefLang string) string {
	bestScore := -1
	bestKey := ""
	for _, v := range videos {
		if !strings.EqualFold(v.Site, "YouTube") || strings.TrimSpace(v.Key) == "" {
			continue
		}
		typ := strings.ToLower(v.Type)
		if typ != "trailer" && typ != "teaser" {
			continue
		}
		score := 0
		if typ == "trailer" {
			score += 20
		}
		if v.Official {
			score += 10
		}
		if prefLang != "" && strings.EqualFold(v.Lang, prefLang) {
			score += 5
		}
		if score > bestScore {
			bestScore = score
			bestKey = strings.TrimSpace(v.Key)
		}
	}
	return bestKey
}

// lookupMovieTrailer resolves a movie's official YouTube trailer URL via TMDb
// /3/movie/{id}/videos (preferring the configured NFO primary language, then fallback).
func (s *Service) lookupMovieTrailer(ctx context.Context, tmdb int) (string, error) {
	if s.tmdb == nil || tmdb <= 0 {
		return "", nil
	}
	primary, fallback := s.nfoLanguages()
	langs := []string{primary}
	if fallback != "" && !strings.EqualFold(fallback, primary) {
		langs = append(langs, fallback)
	}
	var entry themerrEntry
	key := fmt.Sprintf("trailer:movie:%s:%s:%d", primary, fallback, tmdb)
	err := s.cachedFor(ctx, key, 14, &entry, func() (any, error) {
		for _, lang := range langs {
			var res struct {
				Results []tmdbVideo `json:"results"`
			}
			if err := s.tmdb.Get(ctx, fmt.Sprintf("/3/movie/%d/videos", tmdb), url.Values{"language": {lang}}, &res); err != nil {
				return nil, err
			}
			iso := lang
			if len(iso) > 2 {
				iso = iso[:2]
			}
			if k := pickTrailerKey(res.Results, iso); k != "" {
				return themerrEntry{URL: "https://www.youtube.com/watch?v=" + k}, nil
			}
		}
		return themerrEntry{}, nil
	})
	return entry.URL, err
}

// downloadTrailer fetches a movie's trailer as an H.264/AAC MP4 (up to 1080p)
// into dest using yt-dlp and ffmpeg. Returns (false, nil) when TMDb has no trailer.
func (s *Service) downloadTrailer(ctx context.Context, tmdb int, dest string) (bool, error) {
	link, err := s.lookupMovieTrailer(ctx, tmdb)
	if err != nil || link == "" {
		return false, err
	}
	ytdlpPath, ffmpegPath, rawCookies := s.ytdlpTools()
	ytdlpBin, err := resolveTool(ytdlpPath)
	if err != nil {
		return false, err
	}
	cookiesPath, err := resolveCookiesFile(rawCookies)
	if err != nil {
		return false, err
	}
	s.themeMu.Lock()
	defer s.themeMu.Unlock()
	if trailerCooldown > 0 && !s.lastThemeAt.IsZero() {
		if wait := trailerCooldown - time.Since(s.lastThemeAt); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return false, ctx.Err()
			}
		}
	}
	defer func() { s.lastThemeAt = time.Now() }()

	tmp, err := os.MkdirTemp("", "popcorn-trailer-*")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(tmp)

	dlCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	args := []string{
		"--no-playlist",
		"--no-progress",
		"--no-cache-dir",
		"--max-filesize", "120m",
		"-f", "bv*[height<=1080][vcodec^=avc1]+ba[acodec^=mp4a]/bv*[height<=1080][ext=mp4]+ba[ext=m4a]/b[height<=1080][ext=mp4]/b[height<=1080]",
		"--merge-output-format", "mp4",
		"-o", filepath.Join(tmp, "trailer.%(ext)s"),
	}
	if cookiesPath != "" {
		args = append(args, "--cookies", cookiesPath)
	}
	if ffmpegBin, err := exec.LookPath(ffmpegPath); err == nil {
		args = append(args, "--ffmpeg-location", ffmpegBin)
	}
	args = append(args, "--", link)

	out, err := exec.CommandContext(dlCtx, ytdlpBin, args...).CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, ytdlpError(out, err)
	}
	mp4Path := filepath.Join(tmp, "trailer.mp4")
	info, err := os.Stat(mp4Path)
	if err != nil || info.Size() == 0 {
		return false, fmt.Errorf("yt-dlp produced no trailer.mp4")
	}
	data, err := os.ReadFile(mp4Path)
	if err != nil {
		return false, err
	}
	if err := writeNew(dest, data); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) saveTrailer(ctx context.Context, dir string, tmdb int, warnings *[]string) {
	if tmdb <= 0 || s.fetchTrailer == nil || !s.trailersEnabled() {
		return
	}
	_, err := s.fetchTrailer(ctx, tmdb, filepath.Join(dir, "trailer.mp4"))
	if err != nil && ctx.Err() == nil {
		*warnings = append(*warnings, "Could not save trailer: "+err.Error())
	}
}

func (s *Service) seasonPoster(ctx context.Context, show, season int, original string) string {
	var out tmdbImages
	err := s.cached(ctx, fmt.Sprintf("images:season:%d:%d:%s", show, season, original), &out, func() (any, error) {
		var m tmdbImages
		err := s.tmdb.Get(ctx, fmt.Sprintf("/3/tv/%d/season/%d/images", show, season), url.Values{"include_image_language": {imageLanguages(original)}}, &m)
		return m, err
	})
	if err != nil {
		return ""
	}
	return pickImage(out.Posters, "en", "de", "", original)
}

func seasonPosterName(season int) string {
	if season == 0 {
		return "season-specials-poster.jpg"
	}
	return fmt.Sprintf("season%02d-poster.jpg", season)
}

// hasSeasonArt looks wherever the library keeps a season's poster.
func hasSeasonArt(showDir, seasonDir string, season int) bool {
	for _, p := range []string{
		filepath.Join(seasonDir, seasonPosterName(season)),
		filepath.Join(showDir, seasonPosterName(season)),
		filepath.Join(seasonDir, "poster.jpg"),
	} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// writeSeasonPosters adds posters for seasons that lack one. In an existing
// show they travel as sidecars of the season's first new episode.
func (s *Service) writeSeasonPosters(ctx context.Context, showID int, original string, done []stagedFile, staging string, plan *Plan, warnings *[]string) {
	handled := map[int]bool{}
	for i := range done {
		f := &done[i]
		season := f.plan.Season
		if handled[season] {
			continue
		}
		handled[season] = true
		rel := filepath.Dir(f.plan.Target)
		dir := filepath.Join(staging, rel)
		if season == 0 {
			// Specials keep their poster in the show folder, which an
			// existing show doesn't get new files in.
			if plan.ExistsAs != "" {
				continue
			}
			dir = filepath.Join(staging, plan.Folder)
		} else if plan.ExistsAs != "" && hasSeasonArt(filepath.Join(plan.Root, plan.Folder), filepath.Join(plan.Root, rel), season) {
			continue
		}
		path := s.seasonPoster(ctx, showID, season, original)
		if path == "" {
			continue
		}
		name := seasonPosterName(season)
		s.saveArtwork(ctx, dir, name, path, warnings)
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil && season != 0 {
			f.sidecars = append(f.sidecars, name)
		}
	}
}
