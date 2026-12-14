package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Preserve ordinary responses (including range requests and SSE) and legacy
// plain-text errors. Clients can request structured HTTP problem details.
type problemDetails struct {
	Status int    `json:"status"`
	Code   string `json:"code"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

type problemWriter struct {
	http.ResponseWriter
	sent       bool
	status     int
	detail     strings.Builder
	structured bool
}

func (p *problemWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }
func (p *problemWriter) WriteHeader(status int) {
	if p.sent {
		return
	}
	p.sent = true
	if status >= 400 {
		p.Header().Set("Cache-Control", "no-store")
		p.Header().Add("Vary", "Accept")
		if p.structured {
			p.status = status
			return
		}
	}
	p.ResponseWriter.WriteHeader(status)
}
func (p *problemWriter) Write(data []byte) (int, error) {
	if p.status != 0 {
		if left := 4096 - p.detail.Len(); left > 0 {
			p.detail.Write(data[:min(len(data), left)])
		}
		return len(data), nil
	}
	p.sent = true
	return p.ResponseWriter.Write(data)
}
func (p *problemWriter) Flush() {
	if p.status == 0 {
		p.sent = true
		_ = http.NewResponseController(p.ResponseWriter).Flush()
	}
}
func v1Errors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Popcornd-API", "v1")
		p := &problemWriter{ResponseWriter: w, structured: strings.Contains(r.Header.Get("Accept"), "application/problem+json")}
		next.ServeHTTP(p, r)
		if p.status == 0 {
			return
		}
		title := http.StatusText(p.status)
		detail := strings.TrimSpace(p.detail.String())
		if p.status >= 500 || detail == "" {
			detail = title
		}
		code := strings.ReplaceAll(strings.ToLower(title), " ", "_")
		w.Header().Del("Content-Length")
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(p.status)
		_ = json.NewEncoder(w).Encode(problemDetails{p.status, code, title, detail})
	})
}
