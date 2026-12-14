package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

const gzipMinBytes = 512

func skipGzipPath(path string) bool {
	if path == "/api/v1/events" {
		return true
	}
	path = strings.Replace(path, "/api/v1/", "/api/", 1)
	if strings.HasPrefix(path, "/api/items/") {
		switch {
		case strings.HasSuffix(path, "/stream"),
			strings.HasSuffix(path, "/transcode"),
			strings.HasSuffix(path, "/download"),
			strings.HasSuffix(path, "/trailer"),
			strings.Contains(path, "/hls/"),
			strings.Contains(path, "/image/"):
			return true
		}
	}
	switch {
	case strings.HasSuffix(path, "/apk"),
		path == "/api/tv/theme",
		path == "/api/studio/title/season-poster",
		path == "/api/inbox/preview":
		return true
	}
	return false
}

func isCompressibleContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	switch {
	case ct == "application/json",
		ct == "application/javascript",
		ct == "application/xml",
		ct == "image/svg+xml",
		strings.HasPrefix(ct, "text/"):
		return true
	default:
		return false
	}
}

type gzipResponseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	decided     bool
	useGzip     bool
	buf         []byte
	gz          *gzip.Writer
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.status = code
	g.wroteHeader = true
	if code == http.StatusNoContent || code == http.StatusNotModified || (code >= 100 && code < 200) {
		g.decided = true
		g.useGzip = false
		g.ResponseWriter.WriteHeader(code)
	}
}

func (g *gzipResponseWriter) decide(final bool) error {
	if g.decided {
		return nil
	}
	h := g.Header()
	if h.Get("Content-Encoding") != "" {
		g.decided = true
		g.useGzip = false
	} else {
		ct := h.Get("Content-Type")
		if ct == "" && len(g.buf) > 0 {
			ct = http.DetectContentType(g.buf)
			h.Set("Content-Type", ct)
		}
		if !isCompressibleContentType(ct) {
			g.decided = true
			g.useGzip = false
		} else if len(g.buf) >= gzipMinBytes {
			g.decided = true
			g.useGzip = true
		} else if final {
			g.decided = true
			g.useGzip = false
		} else {
			return nil
		}
	}

	status := g.status
	if status == 0 {
		status = http.StatusOK
	}
	if g.useGzip {
		h.Del("Content-Length")
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		g.ResponseWriter.WriteHeader(status)
		gz := gzipWriterPool.Get().(*gzip.Writer)
		gz.Reset(g.ResponseWriter)
		g.gz = gz
		if len(g.buf) > 0 {
			_, err := g.gz.Write(g.buf)
			g.buf = nil
			return err
		}
		return nil
	}
	g.ResponseWriter.WriteHeader(status)
	if len(g.buf) > 0 {
		_, err := g.ResponseWriter.Write(g.buf)
		g.buf = nil
		return err
	}
	return nil
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.status = http.StatusOK
		g.wroteHeader = true
	}
	if g.decided {
		if g.useGzip {
			return g.gz.Write(p)
		}
		return g.ResponseWriter.Write(p)
	}
	g.buf = append(g.buf, p...)
	if err := g.decide(false); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (g *gzipResponseWriter) Flush() {
	if !g.decided {
		_ = g.decide(true)
	}
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) Close() {
	if !g.decided {
		_ = g.decide(true)
	}
	if g.gz != nil {
		_ = g.gz.Close()
		g.gz.Reset(io.Discard)
		gzipWriterPool.Put(g.gz)
		g.gz = nil
	}
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			r.Header.Get("Range") != "" ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			skipGzipPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		grw := &gzipResponseWriter{ResponseWriter: w}
		defer grw.Close()
		next.ServeHTTP(grw, r)
	})
}
