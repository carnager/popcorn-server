package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/draw"

	"popcorn/internal/media"
)

// thumbWidths lists the only sizes the server will generate. Requests snap up
// to the nearest bucket so arbitrary ?w= values cannot blow up the cache.
// 1280 serves full-screen backdrops: behind the TV app's gradients it is
// indistinguishable from a 4K original at a fraction of the decode cost.
var thumbWidths = []int{200, 400, 800, 1280}

// thumbMaxAge bounds cache growth: artwork churn leaves orphaned entries
// behind (the cache key includes the source mtime), so anything this old is
// swept on startup. Live thumbnails regenerate lazily on the next request.
const thumbMaxAge = 180 * 24 * time.Hour

func normalizeThumbWidth(raw string) int {
	if raw == "" {
		return 0
	}
	width, err := strconv.Atoi(raw)
	if err != nil || width <= 0 {
		return 0
	}
	for _, bucket := range thumbWidths {
		if width <= bucket {
			return bucket
		}
	}
	return thumbWidths[len(thumbWidths)-1]
}

// thumbCacheDir returns the directory for resized artwork. Like the HLS
// scratch dir it lives next to the database on real disk so thumbnails
// survive reboots instead of vanishing with a RAM-backed /tmp.
func (a *App) thumbCacheDir() string {
	dbPath := a.config().DatabasePath
	if dbPath == "" {
		return ""
	}
	dir := filepath.Join(filepath.Dir(dbPath), "thumb-cache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.log.Warn("thumb cache dir unavailable, serving full-size images", "dir", dir, "error", err)
		return ""
	}
	return dir
}

// thumbnail returns a cached reduced copy of src at the given width,
// generating it with ffmpeg on first use. It returns "" whenever the original
// should be served instead (no cache dir, ffmpeg failure, source vanished).
func (a *App) thumbnail(ctx context.Context, src string, width int, version int64) string {
	dir := a.thumbCacheDir()
	if dir == "" {
		return ""
	}
	// Prefer the scanned version so a warm hit never needs the media mount.
	var size int64
	if version == 0 {
		info, err := os.Stat(src)
		if err != nil {
			return ""
		}
		version, size = info.ModTime().Unix(), info.Size()
	}
	name := thumbCacheName(src, version, size, width)
	dst := filepath.Join(dir, name)
	if _, err := os.Stat(dst); err == nil {
		return dst
	}
	lock := &a.thumbLocks[int(name[0])%len(a.thumbLocks)]
	lock.Lock()
	defer lock.Unlock()
	if _, err := os.Stat(dst); err == nil {
		return dst
	}
	// Generate into a temp file and rename so concurrent requests for the
	// same image never observe a half-written thumbnail; the losing writer
	// just overwrites the winner's identical output.
	tmp, err := os.CreateTemp(dir, "gen-*"+filepath.Ext(dst))
	if err != nil {
		return ""
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	genCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(genCtx, a.config().FFmpegPath,
		"-y", "-loglevel", "error",
		"-i", src,
		"-frames:v", "1",
		"-vf", fmt.Sprintf("scale=min(%d\\,iw):-2", width),
		"-q:v", "4",
		tmp.Name(),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		a.log.Warn("thumbnail generation failed, serving original",
			"src", src, "error", err, "output", strings.TrimSpace(string(out)))
		return ""
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return ""
	}
	return dst
}

// thumbCacheName keys on path, mtime, size and width so a replaced poster
// gets a fresh thumbnail. PNG stays PNG to keep transparency; everything
// else becomes JPEG.
func thumbCacheName(src string, version, size int64, width int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d|%d", src, version, size, width))
	ext := ".jpg"
	if strings.EqualFold(filepath.Ext(src), ".png") {
		ext = ".png"
	}
	return hex.EncodeToString(sum[:8]) + "-w" + strconv.Itoa(width) + ext
}

func (a *App) cleanThumbCache() {
	dbPath := a.config().DatabasePath
	if dbPath == "" {
		return
	}
	dir := filepath.Join(filepath.Dir(dbPath), "thumb-cache")
	trimThumbCache(dir, 2<<30)
}

func trimThumbCache(dir string, budget int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-thumbMaxAge)
	var files []os.FileInfo
	var total int64
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
			continue
		}
		if strings.HasPrefix(entry.Name(), "gen-") {
			continue
		}
		total += info.Size()
		files = append(files, info)
	}
	if total <= budget {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().Before(files[j].ModTime()) })
	for _, f := range files {
		if os.Remove(filepath.Join(dir, f.Name())) == nil {
			total -= f.Size()
		}
		if total <= budget {
			break
		}
	}
}

// Reuse the hash worker's decoded pixels without another NAS read or ffmpeg process.
func (a *App) warmThumbnail(t media.ArtworkHashTarget, src image.Image) {
	if t.MTimeUnix == 0 {
		return
	}
	dir := a.thumbCacheDir()
	if dir == "" {
		return
	}
	width := 400
	if t.Kind == "backdrop" {
		width = 1280
	}
	name := thumbCacheName(t.Path, t.MTimeUnix, 0, width)
	dst := filepath.Join(dir, name)
	lock := &a.thumbLocks[int(name[0])%len(a.thumbLocks)]
	if !lock.TryLock() {
		return
	}
	defer lock.Unlock()
	if _, err := os.Stat(dst); err == nil {
		return
	}
	b := src.Bounds()
	if b.Dx() > width {
		height := max(1, int(int64(width)*int64(b.Dy())/int64(b.Dx())))
		if height > 4096 {
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.ApproxBiLinear.Scale(img, img.Bounds(), src, b, draw.Src, nil)
		src = img
	}
	f, err := os.CreateTemp(dir, "gen-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	if filepath.Ext(name) == ".png" {
		err = png.Encode(f, src)
	} else {
		err = jpeg.Encode(f, src, &jpeg.Options{Quality: 85})
	}
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), dst)
	}
}
