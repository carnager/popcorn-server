package tmdb

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

type searchPage struct {
	Results []map[string]any `json:"results"`
	Page    int              `json:"page"`
	Total   int              `json:"total_pages"`
}

func displayName(item map[string]any) string {
	for _, key := range []string{"title", "name"} {
		if s, ok := item[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// Prefer the configured language. Retain the alternate title and never
// collapse a movie, a show and a person that happen to share a numeric ID.
func (c *Client) bilingual(ctx context.Context, path string, q url.Values) result {
	other := url.Values{}
	for k, v := range q {
		other[k] = v
	}
	if q.Get("language") == "de-DE" {
		other.Set("language", "en-US")
	} else {
		other.Set("language", "de-DE")
	}
	ready := make(chan result, 1)
	go func() { ready <- c.get(ctx, path, other) }()
	primary := c.get(ctx, path, q)
	secondary := <-ready
	var first, second searchPage
	decode := func(v result, p *searchPage) bool {
		return v.status == 200 && json.Unmarshal(v.body, p) == nil && p.Results != nil
	}
	if !decode(primary, &first) {
		if decode(secondary, &second) {
			return secondary
		}
		if primary.status == 200 {
			return result{status: 502}
		}
		return primary
	}
	if !decode(secondary, &second) {
		return primary
	}
	type key struct {
		kind string
		id   float64
	}
	seen := map[key]map[string]any{}
	merged := []map[string]any{}
	for _, page := range []searchPage{first, second} {
		for _, item := range page.Results {
			id, _ := item["id"].(float64)
			kind, _ := item["media_type"].(string)
			k := key{kind, id}
			if id < 1 {
				continue
			}
			if old := seen[k]; old != nil {
				if alt := displayName(item); alt != "" && !strings.EqualFold(alt, displayName(old)) {
					old["alternate_title"] = alt
				}
				continue
			}
			seen[k] = item
			merged = append(merged, item)
		}
	}
	term := q.Get("query")
	exact := func(x map[string]any) bool {
		alt, _ := x["alternate_title"].(string)
		return strings.EqualFold(displayName(x), term) || strings.EqualFold(alt, term)
	}
	sort.SliceStable(merged, func(i, j int) bool { return exact(merged[i]) && !exact(merged[j]) })
	first.Results = merged
	first.Total = max(first.Total, second.Total)
	primary.body, _ = json.Marshal(first)
	primary.stale = primary.stale || secondary.stale
	return primary
}
