package tmdb

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
)

var youtubeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func (c *Client) trailer(ctx context.Context, title, language string) result {
	for {
		v := c.get(ctx, title+"/videos", url.Values{"language": {language}})
		if v.status != 200 {
			return v
		}
		var data struct {
			Results []struct {
				Site, Type, Key string
				Official        bool
			}
		}
		if json.Unmarshal(v.body, &data) != nil {
			return result{status: 502}
		}
		key := ""
		for _, video := range data.Results {
			if video.Site != "YouTube" || video.Type != "Trailer" || !youtubeID.MatchString(video.Key) {
				continue
			}
			if key == "" || video.Official {
				key = video.Key
			}
			if video.Official {
				break
			}
		}
		if key == "" && language != "en-US" {
			language = "en-US"
			continue
		}
		v.body, _ = json.Marshal(map[string]string{"key": key})
		return v
	}
}
