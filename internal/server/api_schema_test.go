package server

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// Exercise the subset of JSON Schema used by popcornd against actual wire
// values. Keep this independent of the Go structs that generated the document.
func checkSchema(spec, schema obj, value any) error {
	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		schema, _ = spec["components"].(obj)["schemas"].(obj)[name].(obj)
		if schema == nil {
			return fmt.Errorf("missing schema %s", name)
		}
	}
	if choices, ok := schema["anyOf"].([]any); ok {
		for _, choice := range choices {
			if checkSchema(spec, choice.(obj), value) == nil {
				return nil
			}
		}
		return fmt.Errorf("no matching alternative for %T", value)
	}
	types, ok := schema["type"].([]any)
	if !ok {
		types = []any{schema["type"]}
	}
	for _, kind := range types {
		switch v := value.(type) {
		case nil:
			if kind == "null" {
				return nil
			}
		case bool:
			if kind == "boolean" {
				return nil
			}
		case string:
			if kind == "string" {
				return nil
			}
		case float64:
			if kind == "number" || kind == "integer" && math.Trunc(v) == v {
				return nil
			}
		case []any:
			if kind != "array" {
				continue
			}
			for i, item := range v {
				if err := checkSchema(spec, schema["items"].(obj), item); err != nil {
					return fmt.Errorf("[%d]: %w", i, err)
				}
			}
			return nil
		case obj:
			if kind != "object" {
				continue
			}
			required, _ := schema["required"].([]any)
			for _, key := range required {
				if _, ok := v[key.(string)]; !ok {
					return fmt.Errorf("missing %s", key)
				}
			}
			props, _ := schema["properties"].(obj)
			for k, x := range v {
				child, ok := props[k].(obj)
				if !ok {
					child, _ = schema["additionalProperties"].(obj)
				}
				if child == nil {
					return fmt.Errorf("undocumented field %s", k)
				}
				if err := checkSchema(spec, child, x); err != nil {
					return fmt.Errorf("%s: %w", k, err)
				}
			}
			return nil
		}
	}
	return fmt.Errorf("expected %v, got %T", types, value)
}

func schemaChecks(t *testing.T, data string) func(*http.Request, int, []byte) {
	t.Helper()
	var spec obj
	if err := json.Unmarshal([]byte(data), &spec); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for path, methods := range spec["paths"].(obj) {
		for method, operation := range methods.(obj) {
			op := operation.(obj)
			if body, ok := op["requestBody"].(obj); ok {
				entry := body["content"].(obj)["application/json"].(obj)
				if err := checkSchema(spec, entry["schema"].(obj), entry["example"]); err != nil {
					t.Errorf("%s %s example: %v", method, path, err)
				}
			}
			mux.HandleFunc(strings.ToUpper(method)+" /api/v1"+path, func(http.ResponseWriter, *http.Request) {})
		}
	}
	return func(r *http.Request, status int, data []byte) {
		t.Helper()
		_, pattern := mux.Handler(r)
		if pattern == "" {
			t.Fatalf("undocumented route %s", r.URL)
		}
		path := strings.TrimPrefix(pattern, r.Method+" /api/v1")
		op := spec["paths"].(obj)[path].(obj)[strings.ToLower(r.Method)].(obj)
		response, ok := op["responses"].(obj)[strconv.Itoa(status)].(obj)
		if !ok {
			t.Fatalf("%s undocumented status %d", pattern, status)
		}
		entry := response["content"].(obj)["application/json"].(obj)
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		if err := checkSchema(spec, entry["schema"].(obj), v); err != nil {
			t.Errorf("%s: %v", pattern, err)
		}
	}
}
