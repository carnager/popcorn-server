package organizer

import (
	"context"
	"fmt"
	"net/url"
)

const previewCast = 12

// PreviewPerson is one cast member in the review dialog.
type PreviewPerson struct {
	Name  string `json:"name"`
	Role  string `json:"role,omitempty"`
	Image string `json:"image,omitempty"`
}

// Preview is what a title is about, shown before deciding to import it.
type Preview struct {
	Kind          string          `json:"kind"`
	ID            int             `json:"id"`
	Title         string          `json:"title"`
	OriginalTitle string          `json:"originalTitle,omitempty"`
	Year          int             `json:"year,omitempty"`
	Tagline       string          `json:"tagline,omitempty"`
	Overview      string          `json:"overview,omitempty"`
	Runtime       int             `json:"runtime,omitempty"`
	Rating        float64         `json:"rating,omitempty"`
	Genres        []string        `json:"genres,omitempty"`
	Directors     []string        `json:"directors,omitempty"`
	Cast          []PreviewPerson `json:"cast,omitempty"`
}

func previewPeople(c tmdbCredits) []PreviewPerson {
	out := make([]PreviewPerson, 0, previewCast)
	for _, a := range c.Cast {
		if len(out) == previewCast {
			break
		}
		out = append(out, PreviewPerson{Name: a.Name, Role: a.Character, Image: a.Profile})
	}
	return out
}

// englishOverview fills in for titles without a German description.
func (s *Service) englishOverview(ctx context.Context, kind string, id int) string {
	var out struct {
		Overview string `json:"overview"`
	}
	_ = s.cached(ctx, fmt.Sprintf("overview:en:%s:%d", kind, id), &out, func() (any, error) {
		var m struct {
			Overview string `json:"overview"`
		}
		err := s.tmdb.Get(ctx, fmt.Sprintf("/3/%s/%d", kind, id), url.Values{"language": {"en-US"}}, &m)
		return m, err
	})
	return out.Overview
}

// Preview loads a title's story and cast.
func (s *Service) Preview(ctx context.Context, kind string, id int) (Preview, error) {
	if s.tmdb == nil {
		return Preview{}, fmt.Errorf("TMDb is not configured")
	}
	if id <= 0 {
		return Preview{}, fmt.Errorf("invalid title")
	}
	var p Preview
	var imdbID string
	switch kind {
	case "movie":
		m, err := s.movieFull(ctx, id)
		if err != nil {
			return p, err
		}
		imdbID = firstNonEmpty(m.IMDb, m.External.IMDb)
		_, directors, _ := people(m.Credits)
		p = Preview{Title: m.Title, OriginalTitle: m.OriginalTitle, Year: yearOf(m.ReleaseDate), Tagline: m.Tagline, Overview: m.Overview,
			Runtime: m.Runtime, Rating: m.VoteAverage, Genres: names(m.Genres), Directors: directors, Cast: previewPeople(m.Credits)}
	case "tv":
		m, err := s.showFull(ctx, id)
		if err != nil {
			return p, err
		}
		imdbID = m.External.IMDb
		runtime := 0
		if len(m.RunTimes) > 0 {
			runtime = m.RunTimes[0]
		}
		p = Preview{Title: m.Name, OriginalTitle: m.OriginalName, Year: yearOf(m.FirstAir), Tagline: m.Tagline, Overview: m.Overview,
			Runtime: runtime, Rating: m.VoteAverage, Genres: names(m.Genres), Cast: previewPeople(m.Credits)}
	default:
		return p, fmt.Errorf("invalid kind")
	}
	p.Kind, p.ID = kind, id
	if score, _ := s.IMDbScore(ctx, imdbID); score > 0 {
		p.Rating = score
	}
	if p.Overview == "" {
		p.Overview = s.englishOverview(ctx, kind, id)
	}
	return p, nil
}
