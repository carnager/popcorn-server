package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithGzipCompressesJSONAndSkipsMediaAndTiny(t *testing.T) {
	bigPayload := `{"data":"` + strings.Repeat("popcorn-fast-ui-", 100) + `"}`
	h := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/requests":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(bigPayload))
		case "/api/tiny":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		case "/api/items/1/stream":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(bigPayload))
		}
	}))

	// 1. Large JSON with Accept-Encoding: gzip should be compressed.
	req := httptest.NewRequest(http.MethodGet, "/api/requests", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected Content-Encoding=gzip, got %q", got)
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	decoded, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		t.Fatalf("read gzip: %v", err)
	}
	if string(decoded) != bigPayload {
		t.Fatalf("decoded payload mismatch")
	}

	// 2. Tiny JSON should stay uncompressed.
	req = httptest.NewRequest(http.MethodGet, "/api/tiny", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected tiny response uncompressed, got %q", got)
	}
	if rec.Body.String() != "[]" {
		t.Fatalf("unexpected tiny body: %q", rec.Body.String())
	}

	// 3. Stream path should never be compressed.
	req = httptest.NewRequest(http.MethodGet, "/api/items/1/stream", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected stream path uncompressed, got %q", got)
	}

	// 4. Range requests should never be compressed.
	req = httptest.NewRequest(http.MethodGet, "/api/requests", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Range", "bytes=0-10")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected Range request uncompressed, got %q", got)
	}
}
