package server

import (
	"encoding/json"
	"strings"
)

func apiSpec(ops []v1Operation) []byte {
	type obj = map[string]any
	paths := map[string]obj{}
	for _, op := range ops {
		status := "200"
		if op.path == "/tokens" {
			status = "201"
		}
		if op.method == "DELETE" || op.path == "/auth/logout" {
			status = "204"
		}
		if op.path == "/scan/path" {
			status = "202"
		}
		responses := obj{status: obj{"description": "Success"}, "default": obj{"description": "Request failed. See HTTP status and message."}}
		if op.path == "/scan/path" {
			responses["204"] = obj{"description": "No matching paths"}
		}
		if strings.HasSuffix(op.path, "/stream") {
			responses["206"] = obj{"description": "Requested byte range"}
		}
		spec := obj{"summary": op.description, "responses": responses, "x-scope": op.scope}
		if op.scope == "public" {
			spec["security"] = []obj{}
		}
		var params []obj
		for _, name := range []string{"id", "kind"} {
			if strings.Contains(op.path, "{"+name+"}") {
				params = append(params, obj{"name": name, "in": "path", "required": true, "schema": obj{"type": "string"}})
			}
		}
		var query []string
		switch op.path {
		case "/items":
			query = []string{"libraryId", "q", "genre", "decades", "sort", "seen", "minRating", "limit", "offset"}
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
			case "limit", "offset", "revision", "w":
				typ = "integer"
			case "minRating":
				typ = "number"
			}
			params = append(params, obj{"name": name, "in": "query", "required": name == "id" || name == "revision", "schema": obj{"type": typ}})
		}
		if len(params) > 0 {
			spec["parameters"] = params
		}
		var example obj
		if op.path == "/studio/title/export" && op.method == "POST" {
			example = obj{"revision": 1, "fingerprint": "from review", "choice": "saved"}
		}
		switch op.path {
		case "/auth/login":
			example = obj{"username": "sam", "password": "your password"}
		case "/tokens":
			example = obj{"scope": "scan", "libraryId": "movies"}
		case "/scan/path":
			example = obj{"paths": []string{"/media/movies/Example"}}
		case "/studio/title/nfo":
			spec["description"] = "Send the complete nfo object from GET /studio/title, with its revision as a query parameter. A stale revision returns 409."
			example = obj{}
		case "/items/{id}/progress":
			if op.method == "PUT" {
				example = obj{"positionMs": 180000, "durationMs": 7200000, "state": "paused", "continuousMs": 180000}
			}
		}
		if example != nil {
			props := obj{}
			for k, v := range example {
				switch v.(type) {
				case int:
					props[k] = obj{"type": "integer"}
				case []string:
					props[k] = obj{"type": "array", "items": obj{"type": "string"}}
				default:
					props[k] = obj{"type": "string"}
				}
			}
			spec["requestBody"] = obj{"required": true, "content": obj{"application/json": obj{"schema": obj{"type": "object", "properties": props}, "example": example}}}
		}
		if paths[op.path] == nil {
			paths[op.path] = obj{}
		}
		paths[op.path][strings.ToLower(op.method)] = spec
	}
	data, err := json.Marshal(obj{"openapi": "3.1.0", "info": obj{"title": "popcornd", "version": "1.0.0"}, "servers": []obj{{"url": "/api/v1"}}, "paths": paths, "components": obj{"securitySchemes": obj{"bearer": obj{"type": "http", "scheme": "bearer"}}}, "security": []obj{{"bearer": []string{}}}})
	if err != nil {
		panic(err)
	}
	return data
}
