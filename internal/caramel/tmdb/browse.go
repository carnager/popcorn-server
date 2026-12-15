package tmdb

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

func number(args url.Values, key string, min, max int) (int, bool) {
	n, err := strconv.Atoi(args.Get(key))
	return n, err == nil && n >= min && n <= max
}

// Browse translates Caramel's filters into TMDB parameters. Only discovery
// supports arbitrary filters. Trending follows the provider's weekly ranking.
func browse(args, q url.Values, region, zone string, now time.Time) (string, bool) {
	kind := args.Get("kind")
	if kind != "movie" && kind != "tv" {
		return "", false
	}
	list := args.Get("list")
	if list == "trending" {
		return "trending/" + kind + "/week", true
	}
	date := "primary_release_date"
	if kind == "tv" {
		date = "first_air_date"
		q.Set("timezone", zone)
	}
	today := now.Format(time.DateOnly)
	q.Set("include_adult", "false")
	q.Set("sort_by", "popularity.desc")
	q.Set(date+".lte", today)
	switch list {
	case "popular", "":
	case "rated":
		q.Set("sort_by", "vote_average.desc")
		q.Set("vote_count.gte", "300")
	case "latest":
		q.Set("sort_by", date+".desc")
		q.Set("vote_count.gte", "10")
	case "digital", "cinema", "upcoming":
		if kind != "movie" {
			return "", false
		}
		q.Del(date + ".lte")
		q.Set("region", region)
		q.Set("with_release_type", "3")
		if list == "digital" {
			q.Set("with_release_type", "4")
		}
		start, end := now.AddDate(0, 0, -13), now
		if list == "upcoming" {
			start, end = now.AddDate(0, 0, 1), now.AddDate(0, 0, 60)
		}
		q.Set("release_date.gte", start.Format(time.DateOnly))
		q.Set("release_date.lte", end.Format(time.DateOnly))
	case "premieres", "airing":
		if kind != "tv" {
			return "", false
		}
		if list == "airing" {
			date = "air_date"
		}
		q.Set(date+".gte", now.AddDate(0, 0, -13).Format(time.DateOnly))
		q.Set(date+".lte", today)
	default:
		return "", false
	}
	if args.Has("decade") {
		n, ok := number(args, "decade", 1900, now.Year())
		if !ok || n%10 != 0 || (list != "popular" && list != "rated" && list != "latest") {
			return "", false
		}
		q.Set(date+".gte", strconv.Itoa(n)+"-01-01")
		q.Set(date+".lte", min(today, strconv.Itoa(n+9)+"-12-31"))
	}
	for _, filter := range []struct {
		name, param string
		min, max    int
	}{
		{"genre", "with_genres", 1, 999999}, {"score", "vote_average.gte", 1, 10}, {"minutes", "with_runtime.lte", 1, 600},
	} {
		if args.Has(filter.name) {
			n, ok := number(args, filter.name, filter.min, filter.max)
			if !ok {
				return "", false
			}
			q.Set(filter.param, strconv.Itoa(n))
		}
	}
	if args.Has("favorites") {
		ids := strings.Split(args.Get("favorites"), ",")
		if len(ids) > 40 || args.Has("genre") {
			return "", false
		}
		for _, id := range ids {
			n, err := strconv.Atoi(id)
			if err != nil || n < 1 || n > 999999 || strconv.Itoa(n) != id {
				return "", false
			}
		}
		q.Set("with_genres", strings.Join(ids, "|"))
	}
	if args.Has("minutes") {
		q.Set("with_runtime.gte", "1")
	}
	if args.Has("score") && list != "rated" {
		q.Set("vote_count.gte", "20")
	}
	return "discover/" + kind, true
}
