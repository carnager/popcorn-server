package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"popcorn/internal/auth"
)

type personCredit struct {
	ID           int
	MediaType    string `json:"media_type"`
	Title        string
	Name         string
	Overview     string
	Character    string
	Job          string
	Department   string
	Adult        bool
	ReleaseDate  string  `json:"release_date"`
	FirstAirDate string  `json:"first_air_date"`
	PosterPath   string  `json:"poster_path"`
	Rating       float64 `json:"vote_average"`
}

type filmCredit struct {
	RequestSearchHit
	LibraryID    string              `json:"libraryId,omitempty"`
	LibraryTitle string              `json:"libraryTitle,omitempty"`
	Roles        map[string][]string `json:"roles"`
}

func (a *App) actorFilmography(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil || id < 1 || id > 999999999 {
		http.Error(w, "invalid person ID", 400)
		return
	}
	if !a.tmdbConfigured() {
		http.Error(w, "TMDb unavailable", 503)
		return
	}
	lang := recentLanguage(user.MetadataLanguage)
	a.writeCachedJSON(w, r, cacheKey(r, "filmography", id, user.ID, lang, user.IsAdmin, user.RestrictLibraries, user.AllowedLibraries), time.Minute, func() (any, error) {
		return a.filmography(r.Context(), user, id, lang)
	})
}

func (a *App) filmography(ctx context.Context, user auth.User, id int, lang string) ([]filmCredit, error) {
	var raw struct{ Cast, Crew []personCredit }
	if err := a.tmdbGet(ctx, "/3/person/"+strconv.Itoa(id)+"/combined_credits", url.Values{"language": {lang}}, &raw); err != nil {
		return nil, errors.New("TMDb credits unavailable")
	}
	credits := make([]filmCredit, 0)
	index := map[string]int{}
	ids := map[string][]int{}
	add := func(row personCredit, job, role string) {
		kind := row.MediaType
		if row.Adult || row.ID <= 0 || (kind != "tv" && kind != "movie") {
			return
		}
		title := firstNonEmpty(row.Title, row.Name)
		if title == "" {
			return
		}
		key := kind + ":" + strconv.Itoa(row.ID)
		i, exists := index[key]
		if !exists {
			date := firstNonEmpty(row.ReleaseDate, row.FirstAirDate)
			hit := RequestSearchHit{Kind: kind, TMDbID: row.ID, Title: title, ReleaseDate: date, Overview: row.Overview, Rating: row.Rating}
			if len(date) >= 4 {
				hit.Year, _ = strconv.Atoi(date[:4])
			}
			if strings.HasPrefix(row.PosterPath, "/") {
				hit.PosterURL = tmdbPosterBase + row.PosterPath
			}
			i = len(credits)
			index[key] = i
			ids[kind] = append(ids[kind], row.ID)
			credits = append(credits, filmCredit{RequestSearchHit: hit, Roles: map[string][]string{}})
		}
		roles := credits[i].Roles
		role = firstNonEmpty(role, job)
		if !slices.Contains(roles[job], role) {
			roles[job] = append(roles[job], role)
		}
	}
	for _, row := range raw.Cast {
		add(row, "Acting", row.Character)
	}
	for _, row := range raw.Crew {
		switch {
		case row.Job == "Director":
			add(row, "Directing", row.Job)
		case row.Department == "Writing":
			add(row, "Writing", row.Job)
		}
	}
	for kind, group := range ids {
		matches, err := a.matchLibraryTitles(ctx, user, kind, group)
		if err != nil {
			return nil, errors.New("library unavailable")
		}
		for id, m := range matches {
			i, ok := index[kind+":"+id]
			if !ok {
				continue
			}
			c := &credits[i]
			c.InLibrary, c.LibraryID, c.LibraryItemID, c.LibraryTitle = true, m.Library, m.Item, m.Show
		}
	}
	for key, req := range a.currentRequestIndex(ctx) {
		i, ok := index[key]
		if !ok || len(req.Seasons) > 0 || req.Episode > 0 {
			continue
		}
		switch req.Status {
		case "pending", "upcoming", "approved", "searching", "downloading", "copying", "importing":
			credits[i].RequestStatus = req.Status
		}
	}
	slices.SortFunc(credits, func(a, b filmCredit) int {
		if a.ReleaseDate != b.ReleaseDate {
			return strings.Compare(b.ReleaseDate, a.ReleaseDate)
		}
		return strings.Compare(a.Title, b.Title)
	})
	return credits, nil
}
