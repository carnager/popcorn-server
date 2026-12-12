package organizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var fanartBase = "https://webservice.fanart.tv"

type fanartImage struct {
	URL   string `json:"url"`
	Lang  string `json:"lang"`
	Likes string `json:"likes"`
}

type fanartArt struct {
	HDMovieLogo     []fanartImage `json:"hdmovielogo"`
	MovieLogo       []fanartImage `json:"movielogo"`
	HDTVLogo        []fanartImage `json:"hdtvlogo"`
	TVLogo          []fanartImage `json:"clearlogo"`
	MoviePoster     []fanartImage `json:"movieposter"`
	TVPoster        []fanartImage `json:"tvposter"`
	MovieBackground []fanartImage `json:"moviebackground"`
	ShowBackground  []fanartImage `json:"showbackground"`
}

// fetchFanart reads a title's art list. kind is "movies" (TMDb id) or "tv"
// (TVDB id). A title fanart.tv doesn't know is an empty result, not an error.
func fetchFanart(ctx context.Context, key, kind string, id int) (fanartArt, error) {
	var out fanartArt
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	u := fmt.Sprintf("%s/v3/%s/%d?%s", fanartBase, kind, id, url.Values{"api_key": {key}}.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return out, errors.New("bad request")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// The URL holds the key and this text ends up on the page.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return out, nil
	}
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out)
	return out, err
}

// fanartLogoURL picks by language first, then HD over SD, then likes.
func fanartLogoURL(a fanartArt, original string) string {
	type option struct {
		url            string
		lang, sd, like int
	}
	langs := []string{"en", "de"}
	if original != "" && original != "en" && original != "de" {
		langs = append(langs, original)
	}
	langs = append(langs, "00", "")
	rank := func(l string) int {
		for i, x := range langs {
			if x == l {
				return i
			}
		}
		return -1
	}
	var opts []option
	add := func(list []fanartImage, sd int) {
		for _, img := range list {
			r := rank(img.Lang)
			u, err := url.Parse(img.URL)
			if r < 0 || err != nil || !(u.Hostname() == "fanart.tv" || strings.HasSuffix(u.Hostname(), ".fanart.tv")) {
				continue
			}
			u.Scheme = "https"
			likes, _ := strconv.Atoi(img.Likes)
			opts = append(opts, option{u.String(), r, sd, likes})
		}
	}
	add(a.HDMovieLogo, 0)
	add(a.HDTVLogo, 0)
	add(a.MovieLogo, 1)
	add(a.TVLogo, 1)
	if len(opts) == 0 {
		return ""
	}
	sort.SliceStable(opts, func(i, j int) bool {
		x, y := opts[i], opts[j]
		if x.lang != y.lang {
			return x.lang < y.lang
		}
		if x.sd != y.sd {
			return x.sd < y.sd
		}
		return x.like > y.like
	})
	return opts[0].url
}

// saveFanartLogo reports whether fanart.tv supplied the logo.
func (s *Service) saveFanartLogo(ctx context.Context, dir, kind string, id int, original string, warnings *[]string) bool {
	if s.fetchFanart == nil || id <= 0 {
		return false
	}
	var art fanartArt
	err := s.cached(ctx, fmt.Sprintf("fanart:%s:%d", kind, id), &art, func() (any, error) {
		return s.fetchFanart(ctx, kind, id)
	})
	if err != nil {
		if ctx.Err() == nil {
			*warnings = append(*warnings, "fanart.tv: "+err.Error())
		}
		return false
	}
	link := fanartLogoURL(art, original)
	if link == "" {
		return false
	}
	data, err := s.fetchImage(ctx, link)
	if err == nil {
		err = writeNew(filepath.Join(dir, "clearlogo.png"), data)
	}
	if err != nil {
		_ = os.Remove(filepath.Join(dir, "clearlogo.png"))
		if ctx.Err() == nil {
			*warnings = append(*warnings, "fanart.tv logo: "+err.Error())
		}
		return false
	}
	return true
}
