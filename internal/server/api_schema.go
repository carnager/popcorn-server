package server

import (
	"reflect"
	"strings"

	"popcorn/internal/auth"
	"popcorn/internal/config"
	"popcorn/internal/media"
	"popcorn/internal/organizer"
)

type obj = map[string]any

// Generate component schemas from the same JSON tags used by the handlers.
type apiSchemas map[string]obj

func (s apiSchemas) schema(t reflect.Type) obj {
	switch t.Kind() {
	case reflect.Pointer:
		return obj{"anyOf": []obj{s.schema(t.Elem()), {"type": "null"}}}
	case reflect.Slice:
		return obj{"type": []string{"array", "null"}, "items": s.schema(t.Elem())}
	case reflect.Map:
		return obj{"type": []string{"object", "null"}, "additionalProperties": s.schema(t.Elem())}
	case reflect.Bool:
		return obj{"type": "boolean"}
	case reflect.Float32, reflect.Float64:
		return obj{"type": "number"}
	case reflect.Int, reflect.Int64, reflect.Int32, reflect.Uint, reflect.Uint64:
		return obj{"type": "integer"}
	case reflect.String:
		return obj{"type": "string"}
	case reflect.Struct:
		name := t.Name()
		ref := obj{"$ref": "#/components/schemas/" + name}
		if _, ok := s[name]; ok {
			return ref
		}
		props := obj{}
		s[name] = obj{"type": "object", "properties": props}
		var required []string
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			key, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !f.IsExported() || key == "-" {
				continue
			}
			if key == "" {
				key = f.Name
			}
			props[key] = s.schema(f.Type)
			if !strings.Contains(opts, "omitempty") {
				required = append(required, key)
			}
		}
		if len(required) > 0 {
			s[name]["required"] = required
		}
		return ref
	}
	return obj{}
}

func (s apiSchemas) shape(v any) obj {
	if fields, ok := v.(obj); ok {
		props := obj{}
		for k, field := range fields {
			props[k] = s.shape(field)
		}
		return obj{"type": "object", "properties": props}
	}
	return s.schema(reflect.TypeOf(v))
}

func (s apiSchemas) response(op v1Operation) obj {
	var model any
	switch op.path {
	case "/capabilities":
		model = obj{"server": "", "version": "", "api": "", "openapi": "", "features": []string{}}
	case "/auth/login":
		model = obj{"token": "", "user": auth.User{}}
	case "/auth/me":
		model = auth.User{}
	case "/libraries":
		model = []config.Library{}
	case "/items", "/tv/episodes":
		model = []media.Item{}
	case "/search":
		model = obj{"query": "", "items": []media.Item{}, "limit": 0, "offset": 0}
	case "/tv/shows":
		model = []media.ShowSummary{}
	case "/tv/seasons":
		model = []media.SeasonSummary{}
	case "/items/{id}":
		model = media.Item{}
	case "/items/{id}/ratings", "/requests/ratings":
		model = externalRatings{}
	case "/items/{id}/streams":
		model = []media.MediaStream{}
	case "/playback/active":
		model = []activePlayback{}
	case "/items/{id}/progress":
		model = media.PlaybackProgress{}
	case "/scan":
		if op.method == "GET" {
			model = []media.ScanStatus{}
		}
	case "/studio/titles":
		model = organizer.StudioCatalog{}
	case "/studio/title", "/studio/title/nfo", "/studio/title/rescrape":
		model = organizer.StudioTitleDetail{}
	case "/studio/title/rescrape/preview":
		model = organizer.StudioRescrapePreviewResult{}
	case "/studio/playback":
		model = playbackPage{}
	case "/studio/exports":
		model = organizer.ExportQueue{}
	case "/studio/title/export":
		model = organizer.StudioTitleDetail{}
		if op.method == "GET" {
			model = organizer.ExportReview{}
		}
	case "/tokens":
		model = obj{"id": 0, "token": ""}
	case "/inbox/jobs":
		model = []organizer.JobView{}
	case "/requests/recent":
		model = []RequestSearchHit{}
	case "/requests/availability":
		model = Availability{}
	case "/acquisition/wanted":
		model = obj{"recentReleases": false, "requests": []MediaRequest{}, "monitoredShows": []MonitoredShow{}, "generatedAt": ""}
	case "/acquisition/status":
		model = MediaRequest{}
	case "/acquisition/arrived":
		model = obj{"ok": true, "releaseId": "", "jobId": 0}
	case "/events":
		return obj{"text/event-stream": obj{"schema": obj{"type": "string"}}}
	case "/items/{id}/external-subtitles":
		model = []externalTrack{}
	case "/items/{id}/stream", "/items/{id}/external-subtitles/{track}":
		return obj{"*/*": obj{"schema": obj{"type": "string", "format": "binary"}}}
	case "/items/{id}/image/{kind}":
		return obj{"image/*": obj{"schema": obj{"type": "string", "format": "binary"}}}
	}
	if model == nil {
		return nil
	}
	return obj{"application/json": obj{"schema": s.shape(model)}}
}
