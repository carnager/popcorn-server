package organizer

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestIMDbCacheKeepsLastGoodExport(t *testing.T) {
	h := newHarness(t)
	h.useIMDb()
	if score, votes := h.s.IMDbScore(h.ctx, "tt2798920"); score != 7.7 || votes != 1234 {
		t.Fatalf("score %v votes %d", score, votes)
	}
	cache := &h.s.imdb
	before, err := os.ReadFile(cache.path)
	if err != nil {
		t.Fatal(err)
	}
	h.s.fetchIMDb = func(context.Context) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("broken download")), nil
	}
	cache.mu.Lock()
	cache.next = time.Time{}
	cache.mu.Unlock()
	if score, _ := h.s.IMDbScore(h.ctx, "tt777"); score != 8.3 {
		t.Fatal("lost cached score during refresh")
	}
	cache.mu.Lock()
	done := cache.loading
	cache.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("refresh did not finish")
		}
	}
	after, err := os.ReadFile(cache.path)
	if err != nil || string(before) != string(after) {
		t.Fatal("bad download replaced cached export")
	}
	if score, _ := h.s.IMDbScore(h.ctx, "tt777"); score != 8.3 {
		t.Fatal("lost cached score after failed refresh")
	}
}
