package tmdb

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"sync"
)

type Movie struct {
	ID       int     `json:"id"`
	Title    string  `json:"title"`
	Adult    bool    `json:"adult"`
	Genres   []int   `json:"genre_ids"`
	Release  string  `json:"release_date"`
	Poster   string  `json:"poster_path"`
	Overview string  `json:"overview"`
	Rating   float64 `json:"vote_average"`
	Votes    int     `json:"vote_count"`
}

type MovieSeed struct {
	ID     int
	Title  string
	Genres []struct {
		ID   int
		Name string
	}
	Recommendations, Similar struct{ Results []Movie }
}

// Fetch one cached detail per input, never a request per recommendation.
// Preserve the user's ordering even if requests finish out of order.
func (c *Client) MovieSeeds(ctx context.Context, ids []int, language string) ([]MovieSeed, int) {
	q := url.Values{"language": {language}, "append_to_response": {"recommendations,similar"}}
	seeds := make([]MovieSeed, len(ids))
	statuses := make([]int, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			v := c.get(ctx, "movie/"+strconv.Itoa(id), q)
			statuses[i] = v.status
			if v.status == 200 && (json.Unmarshal(v.body, &seeds[i]) != nil || seeds[i].ID != id || seeds[i].Title == "") {
				statuses[i] = 502
			}
		})
	}
	wg.Wait()
	for _, status := range statuses {
		if status != 200 {
			return nil, status
		}
	}
	return seeds, 200
}
