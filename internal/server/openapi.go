package server

import (
	"encoding/json"
	"strings"

	"popcorn/internal/organizer"
)

func apiSpec(ops []v1Operation) []byte {
	schemas := apiSchemas{}
	paths := map[string]obj{}
	for _, op := range ops {
		status := "200"
		if op.path == "/tokens" {
			status = "201"
		}
		if op.path == "/acquisition/recent" || op.method == "DELETE" || op.path == "/auth/logout" || op.path == "/inbox/jobs/{id}/cancel" {
			status = "204"
		}
		if op.path == "/scan/path" || op.path == "/acquisition/arrived" || op.path == "/scan" && op.method == "POST" {
			status = "202"
		}
		success := obj{"description": "Success"}
		if content := schemas.response(op); content != nil {
			success["content"] = content
		}
		responses := obj{status: success, "default": obj{"description": "Request failed. Request application/problem+json for structured errors.", "content": obj{"text/plain": obj{"schema": obj{"type": "string"}}, "application/problem+json": obj{"schema": schemas.shape(problemDetails{})}}}}
		if op.path == "/studio/title/rescrape" {
			responses["202"] = obj{"description": "Batch queued", "content": obj{"application/json": obj{"schema": schemas.shape(obj{"queued": true, "total": 0})}}}
		}
		if op.path == "/scan/path" {
			responses["204"] = obj{"description": "No matching paths"}
		}
		if strings.HasSuffix(op.path, "/stream") {
			responses["206"] = obj{"description": "Requested byte range", "content": success["content"]}
		}
		spec := obj{"summary": op.description, "responses": responses, "x-scope": op.scope}
		if op.scope == "public" {
			spec["security"] = []obj{}
		}
		if op.scope == "acquisition" {
			spec["security"] = []obj{{"bridge": []string{}}, {"bearer": []string{}}, {"session": []string{}}}
		}
		var params []obj
		if op.path == "/events" {
			params = append(params, obj{"name": "Last-Event-ID", "in": "header", "schema": obj{"type": "string"}})
		}
		for _, name := range []string{"id", "kind", "track"} {
			if strings.Contains(op.path, "{"+name+"}") {
				params = append(params, obj{"name": name, "in": "path", "required": true, "schema": obj{"type": "string"}})
			}
		}
		var query []string
		switch op.path {
		case "/requests/ratings":
			query = []string{"kind", "tmdbId"}
		case "/search":
			query = []string{"libraryId", "q", "kind", "genre", "sort", "fields", "minRating", "limit", "offset"}
		case "/tv/seasons", "/tv/episodes":
			query = []string{"libraryId", "showTitle"}
			if op.path == "/tv/episodes" {
				query = append(query, "season")
			}
		case "/scan":
			if op.method == "POST" {
				query = []string{"libraryId"}
			}
		case "/studio/playback":
			query = []string{"q", "before"}
		case "/studio/titles":
			query = []string{"fresh"}
		case "/items", "/tv/shows":
			query = []string{"libraryId", "q", "genre", "decades", "sort", "seen", "minRating", "limit", "offset"}
			if op.path == "/tv/shows" {
				query = append(query, "fields", "showTitle")
			}
		case "/items/{id}/image/{kind}":
			query = []string{"w"}
		case "/studio/title", "/studio/title/export":
			query = []string{"id"}
		case "/studio/title/nfo":
			query = []string{"id", "revision"}
		}
		for _, name := range query {
			typ := "string"
			switch name {
			case "before", "tmdbId", "limit", "offset", "revision", "w", "season", "fresh":
				typ = "integer"
			case "minRating":
				typ = "number"
			}
			schema := obj{"type": typ}
			if name == "offset" {
				schema["minimum"] = 0
			}
			if name == "limit" {
				schema["minimum"] = 1
				schema["description"] = "Larger page sizes are clamped."
				schema["maximum"] = map[string]int{"/items": 2000, "/tv/shows": 1000, "/search": 500}[op.path]
			}
			required := op.path == "/requests/ratings" || name == "id" || name == "revision" || (name == "showTitle" || name == "libraryId") && (op.path == "/tv/seasons" || op.path == "/tv/episodes")
			params = append(params, obj{"name": name, "in": "query", "required": required, "schema": schema})
		}
		if len(params) > 0 {
			spec["parameters"] = params
		}
		var example any
		if op.path == "/studio/title/export" && op.method == "POST" {
			example = obj{"revision": 1, "fingerprint": "from review", "choice": "saved"}
		}
		switch op.path {
		case "/studio/title/rescrape", "/studio/title/rescrape/preview":
			example = obj{"id": "m:7", "sections": []string{"metadata", "ratings"}, "tmdbId": 42}
		case "/acquisition/recent":
			example = []recentTitle{{Kind: "movie", TMDbID: 42, Added: 1797299048}}
		case "/requests/availability":
			example = obj{"kind": "movie", "tmdbId": 42}
		case "/acquisition/status":
			example = obj{"requestId": 1, "status": "downloading", "progress": 42.5, "message": "Downloading", "externalId": "release-id"}
		case "/acquisition/arrived":
			example = obj{"requestId": 1, "deliveryId": "stable-delivery-id", "path": "/media/Inbox/Release", "kind": "movie", "tmdbId": 42, "libraryId": "movies", "autoImport": false}
		case "/auth/login":
			example = obj{"username": "sam", "password": "your password"}
		case "/tokens":
			example = obj{"scope": "scan", "libraryId": "movies"}
		case "/scan/path":
			example = obj{"paths": []string{"/media/movies/Example"}}
		case "/studio/title/nfo":
			spec["description"] = "Send the complete nfo object from GET /studio/title, with its revision as a query parameter. A stale revision returns 409."
			example = obj{"title": "Example", "originalTitle": "", "sortTitle": "Example", "year": 2024, "premiered": "", "runtime": 90, "tagline": "", "plot": "Example plot", "officialRating": "", "set": "", "tmdbId": "42", "imdbId": "", "genres": []string{}, "studios": []string{}, "countries": []string{}, "directors": []string{}, "writers": []string{}}
		case "/items/{id}/progress":
			if op.method == "PUT" {
				example = obj{"positionMs": 180000, "durationMs": 7200000, "state": "paused", "continuousMs": 180000}
			}
		}
		if example != nil {
			schema := schemas.shape(example)
			switch op.path {
			case "/studio/title/nfo":
				schema = schemas.shape(organizer.StudioNFO{})
			case "/studio/title/rescrape":
				schema["properties"].(obj)["ids"] = schemas.shape([]string{})
			case "/items/{id}/progress":
				schema["properties"].(obj)["completed"] = obj{"type": "boolean"}
			case "/auth/login":
				schema["required"] = []string{"username", "password"}
			case "/tokens":
				schema["required"] = []string{"scope", "libraryId"}
			case "/studio/title/export":
				schema["required"] = []string{"choice", "revision", "fingerprint"}
			}
			spec["requestBody"] = obj{"required": true, "content": obj{"application/json": obj{"schema": schema, "example": example}}}
		}
		if paths[op.path] == nil {
			paths[op.path] = obj{}
		}
		paths[op.path][strings.ToLower(op.method)] = spec
	}
	data, err := json.Marshal(obj{"openapi": "3.1.0", "info": obj{"title": "popcornd", "version": "1.0.0"}, "servers": []obj{{"url": "/api/v1"}}, "paths": paths, "components": obj{"schemas": schemas, "securitySchemes": obj{"session": obj{"type": "apiKey", "in": "cookie", "name": "popcorn_token"}, "bridge": obj{"type": "apiKey", "in": "header", "name": "X-Api-Key"}, "bearer": obj{"type": "http", "scheme": "bearer"}}}, "security": []obj{{"bearer": []string{}}, {"session": []string{}}}})
	if err != nil {
		panic(err)
	}
	return data
}
