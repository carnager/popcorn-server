package tmdb

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

var titleKey = regexp.MustCompile(`^(movie|tv)/[1-9][0-9]{0,8}$`)

func ValidTitle(key string) bool { return titleKey.MatchString(key) }

var detail = regexp.MustCompile(`^(person|collection)/[1-9][0-9]{0,8}$|^tv/[1-9][0-9]{0,8}/season/[0-9]{1,4}$`)
var poster = regexp.MustCompile(`^image/(w500|w1280)/[a-zA-Z0-9_-]{1,100}\.(jpg|png|webp)$`)

func (c *Client) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/tmdb/")
	if poster.MatchString(path) {
		c.image(w, r, strings.TrimPrefix(path, "image/"))
		return
	}
	args := r.URL.Query()
	lang, region, zone := args.Get("language"), args.Get("region"), args.Get("zone")
	if lang == "" {
		lang = "en-US"
	}
	if region == "" {
		region = "DE"
	}
	if zone == "" {
		zone = "Europe/Berlin"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" || (lang != "en-US" && lang != "de-DE") || (region != "DE" && region != "US" && region != "GB" && region != "AT" && region != "CH") {
		c.reply(w, result{status: 400})
		return
	}
	q := url.Values{"language": {lang}}
	if args.Has("page") {
		page, ok := number(args, "page", 1, 500)
		if !ok {
			c.reply(w, result{status: 400})
			return
		}
		q.Set("page", strconv.Itoa(page))
	}
	switch {
	case path == "browse":
		var ok bool
		path, ok = browse(args, q, region, zone, c.now().In(loc))
		if !ok {
			c.reply(w, result{status: 400})
			return
		}
	case path == "genres/movie" || path == "genres/tv":
		path = "genre/" + strings.TrimPrefix(path, "genres/") + "/list"
	case path == "search":
		term := strings.TrimSpace(args.Get("q"))
		if term == "" || len(term) > 400 {
			c.reply(w, result{status: 400})
			return
		}
		kind := args.Get("kind")
		switch kind {
		case "":
			kind = "multi"
		case "movie", "tv", "person":
		default:
			c.reply(w, result{status: 400})
			return
		}
		path = "search/" + kind
		q.Set("query", term)
		q.Set("include_adult", "false")
		if args.Get("bilingual") == "1" {
			c.reply(w, c.bilingual(r.Context(), path, q))
			return
		}
	case path == "digital" || path == "cinema" || path == "premieres":
		kind := "movie"
		if path == "premieres" {
			kind = "tv"
		}
		path, _ = browse(url.Values{"kind": {kind}, "list": {path}}, q, region, zone, c.now().In(loc))
	case path == "returns":
		now := c.now().In(loc)
		start, end := now.AddDate(0, 0, -13).Format(time.DateOnly), now.Format(time.DateOnly)
		q.Set("sort_by", "popularity.desc")
		q.Set("timezone", zone)
		q.Set("air_date.gte", start)
		q.Set("air_date.lte", end)
		q.Set("first_air_date.lte", start)
		c.returns(w, r, q, start, end)
		return
	case path == "trending":
		path = "trending/all/week"
	case strings.HasPrefix(path, "poster/") && ValidTitle(strings.TrimPrefix(path, "poster/")):
		// Imported plays identify the movie or series but have no artwork path.
		v := c.get(r.Context(), strings.TrimPrefix(path, "poster/"), q)
		if v.status != 200 {
			c.reply(w, v)
			return
		}
		var title struct {
			Poster string `json:"poster_path"`
		}
		if json.Unmarshal(v.body, &title) != nil || !poster.MatchString("image/w500"+title.Poster) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
		// Keep the browser's mount prefix when the proxy strips it upstream.
		// http.Redirect would expand this relative path against the stripped URL.
		w.Header().Set("Location", "../../image/w500"+title.Poster)
		w.WriteHeader(http.StatusFound)
		return
	case strings.HasPrefix(path, "trailer/") && ValidTitle(strings.TrimPrefix(path, "trailer/")):
		c.reply(w, c.trailer(r.Context(), strings.TrimPrefix(path, "trailer/"), lang))
		return
	case ValidTitle(path):
		q.Set("append_to_response", "credits,recommendations,external_ids")
	case detail.MatchString(path):
		if strings.HasPrefix(path, "person/") {
			q.Set("append_to_response", "combined_credits")
		}
	default:
		c.reply(w, result{status: 404})
		return
	}
	c.reply(w, c.get(r.Context(), path, q))
}

// Airing episodes are only candidates. A return needs a dated season premiere.
func (c *Client) returns(w http.ResponseWriter, r *http.Request, q url.Values, start, end string) {
	v := c.get(r.Context(), "discover/tv", q)
	if v.status != 200 {
		c.reply(w, v)
		return
	}
	var list struct {
		Results []struct {
			ID json.Number `json:"id"`
		}
	}
	if err := json.Unmarshal(v.body, &list); err != nil || list.Results == nil {
		c.reply(w, result{status: 502})
		return
	}
	rows := []map[string]any{}
	var failure result
	for _, show := range list.Results[:min(6, len(list.Results))] {
		key := "tv/" + show.ID.String()
		if !ValidTitle(key) {
			continue
		}
		entry := c.get(r.Context(), key, url.Values{"language": {q.Get("language")}})
		if entry.status != 200 {
			failure = entry
			continue
		}
		v.stale = v.stale || entry.stale
		var data struct {
			Seasons []struct {
				Number int    `json:"season_number"`
				Date   string `json:"air_date"`
			}
		}
		if json.Unmarshal(entry.body, &data) != nil {
			failure = result{status: 502}
			continue
		}
		for _, season := range data.Seasons {
			if _, err := time.Parse(time.DateOnly, season.Date); err != nil {
				continue
			}
			if season.Number > 1 && season.Date >= start && season.Date <= end {
				rows = append(rows, map[string]any{"show": json.RawMessage(entry.body), "season": season.Number, "date": season.Date})
			}
		}
	}
	if failure.status != 0 && len(rows) == 0 {
		c.reply(w, failure)
		return
	}
	v.body, _ = json.Marshal(map[string]any{"results": rows, "partial": failure.status != 0})
	c.reply(w, v)
}
func (c *Client) image(w http.ResponseWriter, r *http.Request, path string) {
	req, _ := http.NewRequestWithContext(r.Context(), "GET", "https://image.tmdb.org/t/p/"+path, nil)
	resp, err := c.http.Do(req)
	if err != nil {
		w.WriteHeader(502)
		return
	}
	defer resp.Body.Close()
	kind := resp.Header.Get("Content-Type")
	if resp.StatusCode != 200 || (kind != "image/jpeg" && kind != "image/png" && kind != "image/webp") {
		w.WriteHeader(404)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	io.Copy(w, io.LimitReader(resp.Body, 10<<20))
}
