package organizer

import (
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Keep numeric IDs and tenths of a point in memory, and the original gzip
// beside the database. Readers keep using the previous snapshot during refresh.
type imdbIndex map[uint32]imdbEntry

type imdbEntry struct {
	votes  uint32
	tenths uint8
}

func imdbNumber(id string) uint32 {
	if !strings.HasPrefix(id, "tt") {
		return 0
	}
	n, err := strconv.ParseUint(id[2:], 10, 32)
	if err != nil {
		return 0
	}
	return uint32(n)
}

func (index imdbIndex) lookup(id string) *ratingValue {
	r, ok := index[imdbNumber(id)]
	if !ok {
		return nil
	}
	return &ratingValue{float64(r.tenths) / 10, int(r.votes)}
}

func parseIMDbRatings(r io.Reader) (imdbIndex, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("IMDb file: %w", err)
	}
	defer gz.Close()
	index := make(imdbIndex)
	sc := bufio.NewScanner(gz)
	for sc.Scan() {
		id, rest, _ := strings.Cut(sc.Text(), "\t")
		num := imdbNumber(id)
		if num == 0 {
			continue
		}
		score, votes, _ := strings.Cut(rest, "\t")
		v, err := strconv.ParseFloat(score, 64)
		n, voteErr := strconv.ParseUint(votes, 10, 32)
		if err == nil && voteErr == nil && v >= 1 && v <= 10 && n > 0 {
			index[num] = imdbEntry{uint32(n), uint8(v*10 + 0.5)}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(index) == 0 {
		return nil, fmt.Errorf("IMDb file has no ratings")
	}
	return index, nil
}

type imdbCache struct {
	mu      sync.Mutex
	path    string
	index   imdbIndex
	next    time.Time
	loading chan struct{}
	err     error
}

func (s *Service) loadIMDb(ctx context.Context) (imdbIndex, error) {
	c := &s.imdb
	c.mu.Lock()
	if c.loading == nil && time.Now().After(c.next) {
		c.loading = make(chan struct{})
		go s.refreshIMDb(c.index == nil)
	}
	ready := c.loading
	if ready != nil && c.index == nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ready:
		}
		c.mu.Lock()
	}
	defer c.mu.Unlock()
	return c.index, c.err
}

func (s *Service) refreshIMDb(cold bool) {
	c := &s.imdb
	if cold && c.path != "" {
		if f, err := os.Open(c.path); err == nil {
			info, statErr := f.Stat()
			index, err := parseIMDbRatings(f)
			f.Close()
			if err == nil && statErr == nil {
				c.mu.Lock()
				c.index = index
				c.next = info.ModTime().Add(24 * time.Hour)
				stale := time.Now().After(c.next)
				close(c.loading)
				c.loading = nil
				if stale {
					c.loading = make(chan struct{})
				}
				c.mu.Unlock()
				if !stale {
					return
				}
			}
		}
	}
	index, err := s.downloadIndex()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
	if err == nil {
		c.index = index
		c.next = time.Now().Add(24 * time.Hour)
	} else {
		c.next = time.Now().Add(15 * time.Minute)
		s.log.Warn("IMDb ratings refresh failed", "err", err)
	}
	close(c.loading)
	c.loading = nil
}

func (s *Service) downloadIndex() (imdbIndex, error) {
	body, err := s.fetchIMDb(s.baseCtx)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	if s.imdb.path == "" {
		return parseIMDbRatings(body)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.imdb.path), ".imdb-*")
	if err != nil {
		return parseIMDbRatings(body)
	}
	defer os.Remove(tmp.Name())
	index, err := parseIMDbRatings(io.TeeReader(body, tmp))
	closeErr := tmp.Close()
	if err != nil {
		return nil, err
	}
	if closeErr == nil {
		closeErr = os.Rename(tmp.Name(), s.imdb.path)
	}
	if closeErr != nil {
		s.log.Warn("cannot persist IMDb cache", "err", closeErr)
	}
	return index, nil
}

// IMDbScore is optional enrichment. A cold download may outlive the caller.
func (s *Service) IMDbScore(ctx context.Context, id string) (float64, int) {
	if s.imdb.path == "" || imdbNumber(id) == 0 {
		return 0, 0
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	index, _ := s.loadIMDb(ctx)
	if rating := index.lookup(id); rating != nil {
		return rating.Value, rating.Votes
	}
	return 0, 0
}
