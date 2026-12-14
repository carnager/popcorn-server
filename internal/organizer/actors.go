package organizer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"popcorn/internal/media"
)

const (
	maxActorPortraitBytes = 10 << 20
	wikidataUA            = "PopcornMediaServer/1.0 (https://github.com/carnager/popcorn-server)"
)

var wikidataBase = "https://www.wikidata.org/w/api.php"

func sniffImageExt(data []byte) (string, bool) {
	if len(data) < 12 {
		return "", false
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return ".jpg", true
	}
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
		return ".png", true
	}
	if bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return ".webp", true
	}
	return "", false
}

// writeActorPortrait writes an actor portrait atomically to dir using the
// canonical filename expected by media.FindActorThumb. When overwrite is false,
// existing portraits for this actor in dir are preserved.
func writeActorPortrait(dir, actorName string, data []byte, overwrite bool) (string, error) {
	ext, ok := sniffImageExt(data)
	if !ok {
		return "", fmt.Errorf("unsupported image format (expected JPEG, PNG, or WebP)")
	}
	baseName := media.ActorImageFile(actorName)
	if baseName == "" {
		return "", fmt.Errorf("invalid actor name %q", actorName)
	}
	stemName := strings.TrimSuffix(baseName, filepath.Ext(baseName))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if !overwrite && media.FindActorThumb(actorName, dir) != "" {
		return "", nil
	}
	dest := filepath.Join(dir, stemName+ext)
	tmp, err := os.CreateTemp(dir, ".actor-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	// Remove any older file with a different image extension when overwriting.
	if overwrite {
		for _, otherExt := range []string{".jpg", ".jpeg", ".png", ".webp"} {
			if otherExt == ext {
				continue
			}
			_ = os.Remove(filepath.Join(dir, stemName+otherExt))
		}
	}
	media.InvalidateActorDirCache(dir)
	return dest, nil
}

type wikidataPortraitCache struct {
	URL string `json:"url"`
}

var actorOccupationQIDs = map[string]bool{
	"Q33999":    true, // actor
	"Q10800557": true, // film actor
	"Q10798782": true, // television actor
	"Q2405480":  true, // voice actor
	"Q2259451":  true, // stage actor
	"Q2526255":  true, // film director
	"Q245068":   true, // comedian
	"Q177220":   true, // singer
}

// lookupWikidataPortrait resolves a Wikimedia Commons portrait URL for an actor
// via Wikidata (preferring exact TMDb person ID P4985 match, then exact name +
// actor occupation check). Results (including misses) are cached for 30 days.
func (s *Service) lookupWikidataPortrait(ctx context.Context, name string, tmdbPersonID int) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	key := "wikidata:actor:name:" + foldName(name)
	if tmdbPersonID > 0 {
		key = fmt.Sprintf("wikidata:actor:tmdb:%d", tmdbPersonID)
	}
	var entry wikidataPortraitCache
	err := s.cachedFor(ctx, key, 30, &entry, func() (any, error) {
		qid, err := findWikidataActorQID(ctx, name, tmdbPersonID)
		if err != nil || qid == "" {
			return wikidataPortraitCache{}, err
		}
		imgName, err := fetchWikidataP18(ctx, qid, tmdbPersonID == 0)
		if err != nil || imgName == "" {
			return wikidataPortraitCache{}, err
		}
		u := "https://commons.wikimedia.org/wiki/Special:FilePath/" + url.PathEscape(strings.ReplaceAll(imgName, " ", "_")) + "?width=632"
		return wikidataPortraitCache{URL: u}, nil
	})
	return entry.URL, err
}

func wikidataGetJSON(ctx context.Context, params url.Values, dst any) error {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	params.Set("format", "json")
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, wikidataBase+"?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", wikidataUA)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("wikidata HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dst)
}

func findWikidataActorQID(ctx context.Context, name string, tmdbPersonID int) (string, error) {
	if tmdbPersonID > 0 {
		var res struct {
			Query struct {
				Search []struct {
					Title string `json:"title"`
				} `json:"search"`
			} `json:"query"`
		}
		params := url.Values{
			"action":   {"query"},
			"list":     {"search"},
			"srsearch": {"haswbstatement:P4985=" + strconv.Itoa(tmdbPersonID)},
			"srlimit":  {"1"},
		}
		if err := wikidataGetJSON(ctx, params, &res); err == nil && len(res.Query.Search) > 0 {
			return res.Query.Search[0].Title, nil
		}
	}

	var search struct {
		Search []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"search"`
	}
	params := url.Values{
		"action":   {"wbsearchentities"},
		"search":   {name},
		"language": {"en"},
		"type":     {"item"},
		"limit":    {"5"},
	}
	if err := wikidataGetJSON(ctx, params, &search); err != nil {
		return "", err
	}
	target := foldName(name)
	for _, item := range search.Search {
		if foldName(item.Label) != target {
			continue
		}
		desc := strings.ToLower(item.Description)
		if strings.Contains(desc, "actor") || strings.Contains(desc, "actress") ||
			strings.Contains(desc, "film") || strings.Contains(desc, "television") ||
			strings.Contains(desc, "performer") || strings.Contains(desc, "comedian") ||
			desc == "" {
			return item.ID, nil
		}
	}
	return "", nil
}

func fetchWikidataP18(ctx context.Context, qid string, requireActorOccupation bool) (string, error) {
	var doc struct {
		Entities map[string]struct {
			Claims map[string][]struct {
				Mainsnak struct {
					Datavalue struct {
						Value json.RawMessage `json:"value"`
					} `json:"datavalue"`
				} `json:"mainsnak"`
			} `json:"claims"`
		} `json:"entities"`
	}
	params := url.Values{
		"action": {"wbgetentities"},
		"ids":    {qid},
		"props":  {"claims"},
	}
	if err := wikidataGetJSON(ctx, params, &doc); err != nil {
		return "", err
	}
	ent, ok := doc.Entities[qid]
	if !ok {
		return "", nil
	}
	if requireActorOccupation {
		isActor := false
		for _, cl := range ent.Claims["P106"] {
			var v struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(cl.Mainsnak.Datavalue.Value, &v) == nil && actorOccupationQIDs[v.ID] {
				isActor = true
				break
			}
		}
		if !isActor {
			return "", nil
		}
	}
	for _, cl := range ent.Claims["P18"] {
		var filename string
		if json.Unmarshal(cl.Mainsnak.Datavalue.Value, &filename) == nil && strings.TrimSpace(filename) != "" {
			ext := strings.ToLower(filepath.Ext(filename))
			if ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp" {
				return strings.TrimSpace(filename), nil
			}
		}
	}
	return "", nil
}

func downloadImageURL(ctx context.Context, raw string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid image URL")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", wikidataUA)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image download HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxActorPortraitBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxActorPortraitBytes {
		return nil, fmt.Errorf("image exceeds 10 MB limit")
	}
	if _, ok := sniffImageExt(data); !ok {
		return nil, fmt.Errorf("URL did not return a JPEG, PNG, or WebP image")
	}
	return data, nil
}

func (s *Service) downloadWikidataPortrait(ctx context.Context, name string, tmdbPersonID int) ([]byte, error) {
	wikiURL, err := s.lookupWikidataPortrait(ctx, name, tmdbPersonID)
	if err != nil || wikiURL == "" {
		return nil, err
	}
	return downloadImageURL(ctx, wikiURL)
}

type tmdbPersonInfo struct {
	id      int
	profile string
}

// tmdbCreditsByName fetches a title's TMDb credits (cached for 7 days) so
// upkeep and manual actor fetches can resolve fresh TMDb profile_paths and
// exact TMDb person IDs without re-querying TMDb on every run.
func (s *Service) tmdbCreditsByName(ctx context.Context, kind string, tmdbID int) map[string]tmdbPersonInfo {
	out := map[string]tmdbPersonInfo{}
	if s.tmdb == nil || tmdbID <= 0 {
		return out
	}
	var credits tmdbCredits
	key := fmt.Sprintf("credits:%s:%d", kind, tmdbID)
	err := s.cachedFor(ctx, key, 7, &credits, func() (any, error) {
		var c tmdbCredits
		path := fmt.Sprintf("/3/movie/%d/credits", tmdbID)
		if kind == "tv" {
			path = fmt.Sprintf("/3/tv/%d/credits", tmdbID)
		}
		err := s.tmdb.Get(ctx, path, nil, &c)
		return c, err
	})
	if err != nil {
		return out
	}
	for _, c := range credits.Cast {
		k := foldName(c.Name)
		if k != "" {
			out[k] = tmdbPersonInfo{id: c.ID, profile: c.Profile}
		}
	}
	return out
}

// FetchTitleActorPortraits actively looks up portraits for all missing cast
// members of a title across TMDb credits, existing NFO thumb URLs, and
// Wikidata/Wikimedia Commons, saving them into the shared actors directory.
func (s *Service) FetchTitleActorPortraits(ctx context.Context, titleID string) (added int, checked int, err error) {
	t, _, err := s.resolveStudioTitle(ctx, titleID)
	if err != nil {
		return 0, 0, err
	}
	actors := nfoActors(t.nfo)
	if len(actors) == 0 {
		return 0, 0, nil
	}

	tmdbID, _ := s.resolveTMDb(ctx, t)
	byName := s.tmdbCreditsByName(ctx, t.Kind, tmdbID)

	targetDir := s.sharedActorsDir()
	if targetDir == "" {
		targetDir = filepath.Join(t.dir, ".actors")
	}

	type work struct {
		name        string
		thumb       string
		tmdbID      int
		tmdbProfile string
	}
	var jobs []work
	seen := map[string]bool{}
	for _, a := range actors {
		if len(jobs) >= 30 {
			break
		}
		k := foldName(a.name)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		if s.findLocalActorThumb(a.name, t.dir) != "" {
			continue
		}
		info := byName[k]
		jobs = append(jobs, work{
			name:        a.name,
			thumb:       a.thumb,
			tmdbID:      info.id,
			tmdbProfile: info.profile,
		})
	}
	if len(jobs) == 0 {
		return 0, 0, nil
	}

	wikiFetch := s.fetchWikidata
	if wikiFetch == nil {
		wikiFetch = s.downloadWikidataPortrait
	}

	var addedCount atomic.Int32
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	for _, job := range jobs {
		wg.Add(1)
		limit <- struct{}{}
		go func(j work) {
			defer wg.Done()
			defer func() { <-limit }()
			var data []byte
			if j.tmdbProfile != "" {
				if b, e := s.fetchImage(ctx, actorImageSize+j.tmdbProfile); e == nil && len(b) > 0 {
					data = b
				}
			}
			if len(data) == 0 && j.thumb != "" {
				if link := actorImageURL(j.thumb); link != "" {
					if b, e := s.fetchImage(ctx, link); e == nil && len(b) > 0 {
						data = b
					}
				}
			}
			if len(data) == 0 {
				if b, e := wikiFetch(ctx, j.name, j.tmdbID); e == nil && len(b) > 0 {
					data = b
				}
			}
			if len(data) == 0 {
				return
			}
			if written, e := writeActorPortrait(targetDir, j.name, data, false); e == nil && written != "" {
				addedCount.Add(1)
			}
		}(job)
	}
	wg.Wait()

	added = int(addedCount.Load())
	if added > 0 {
		s.upkeep.mu.Lock()
		existing := s.upkeep.titles[t.ID]
		s.upkeep.mu.Unlock()
		if existing != nil {
			s.refreshAuditTitles(ctx, []*upkeepTitle{existing})
		}
	}
	return added, len(jobs), nil
}

// SaveActorPortrait manually stores a portrait for an actor from uploaded bytes
// or a remote image URL into the shared actors directory (or per-title fallback).
func (s *Service) SaveActorPortrait(ctx context.Context, actorName, titleID string, data []byte, imageURL string) (string, error) {
	actorName = strings.TrimSpace(actorName)
	if media.ActorImageFile(actorName) == "" {
		return "", fmt.Errorf("invalid actor name")
	}
	if len(data) == 0 && strings.TrimSpace(imageURL) != "" {
		var err error
		data, err = downloadImageURL(ctx, imageURL)
		if err != nil {
			return "", err
		}
	}
	if len(data) == 0 {
		return "", fmt.Errorf("no image data provided")
	}
	targetDir := s.sharedActorsDir()
	var resolved *upkeepTitle
	if titleID != "" {
		if t, _, err := s.resolveStudioTitle(ctx, titleID); err == nil && t != nil {
			resolved = t
			if targetDir == "" {
				targetDir = filepath.Join(t.dir, ".actors")
			}
		}
	}
	if targetDir == "" {
		return "", fmt.Errorf("actors directory is not configured")
	}
	dest, err := writeActorPortrait(targetDir, actorName, data, true)
	if err != nil {
		return "", err
	}
	if resolved != nil {
		s.upkeep.mu.Lock()
		existing := s.upkeep.titles[resolved.ID]
		s.upkeep.mu.Unlock()
		if existing != nil {
			s.refreshAuditTitles(ctx, []*upkeepTitle{existing})
		}
	}
	return dest, nil
}
