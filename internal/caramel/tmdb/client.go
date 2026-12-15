// Package tmdb provides a bounded, read-only catalogue client.
package tmdb

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

type result struct {
	body    []byte
	status  int
	fetched time.Time
	stale   bool
}
type flight struct {
	done  chan struct{}
	value result
}
type Client struct {
	token   string
	http    *http.Client
	base    string
	now     func() time.Time
	slots   chan struct{}
	mu      sync.Mutex
	cache   map[string]result
	pending map[string]*flight
	retry   time.Time
}

func New(token string) *Client {
	return &Client{token: token, base: "https://api.themoviedb.org/3/", now: time.Now,
		http:  &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		slots: make(chan struct{}, 5), cache: map[string]result{}, pending: map[string]*flight{}}
}
func (c *Client) get(ctx context.Context, path string, q url.Values) result {
	key := path + "?" + q.Encode()
	c.mu.Lock()
	now := c.now()
	for k, entry := range c.cache {
		if now.Sub(entry.fetched) >= 24*time.Hour {
			delete(c.cache, k)
		}
	}
	old := c.cache[key]
	if old.body != nil && now.Sub(old.fetched) < 15*time.Minute {
		c.mu.Unlock()
		return old
	}
	f := c.pending[key]
	if f == nil {
		if len(c.pending) >= 24 {
			c.mu.Unlock()
			return result{status: 503}
		}
		f = &flight{done: make(chan struct{})}
		c.pending[key] = f
		// A cancelled search must not abort another reader's request.
		go c.fill(key, old, f)
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return result{status: 503}
	case <-f.done:
		return f.value
	}
}
func (c *Client) fill(key string, old result, f *flight) {
	v := c.fetch(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	if v.status == 200 {
		if len(c.cache) >= 128 {
			var earliest string
			for k, item := range c.cache {
				if earliest == "" || item.fetched.Before(c.cache[earliest].fetched) {
					earliest = k
				}
			}
			delete(c.cache, earliest)
		}
		c.cache[key] = v
	} else if (v.status >= 500 || v.status == 429) && old.body != nil && c.now().Sub(old.fetched) < 24*time.Hour {
		v = old
		v.stale = true
	} else if v.status == 404 || v.status == 401 || v.status == 403 {
		delete(c.cache, key)
	}
	f.value = v
	delete(c.pending, key)
	close(f.done)
}
func (c *Client) fetch(key string) result {
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-time.After(5 * time.Second):
		return result{status: 503}
	}
	c.mu.Lock()
	blocked := c.now().Before(c.retry)
	c.mu.Unlock()
	if blocked {
		return result{status: 429}
	}
	req, err := http.NewRequest("GET", c.base+key, nil)
	if err != nil {
		return result{status: 502}
	}
	req.Header.Set("User-Agent", "Caramel/0.2")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return result{status: 502}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		const limit = 2 << 20
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		body = bytes.TrimSpace(body)
		if err == nil && len(body) <= limit && json.Valid(body) && len(body) > 0 && body[0] == '{' {
			return result{body: body, status: 200, fetched: c.now()}
		}
	case 429:
		value := resp.Header.Get("Retry-After")
		until, err := http.ParseTime(value)
		if err != nil {
			seconds, err := strconv.ParseUint(value, 10, 32)
			if err != nil || seconds == 0 {
				seconds = 30
			}
			until = c.now().Add(time.Duration(seconds) * time.Second)
		}
		c.mu.Lock()
		if until.After(c.retry) {
			c.retry = until
		}
		c.mu.Unlock()
		return result{status: 429}
	case 404, 401, 403:
		return result{status: resp.StatusCode}
	}
	return result{status: 502}
}
func (c *Client) reply(w http.ResponseWriter, v result) {
	if v.stale {
		w.Header().Set("X-Caramel-Stale", "true")
	}
	if v.status == 429 {
		c.mu.Lock()
		seconds := max(1, int(c.retry.Sub(c.now()).Seconds()+0.999))
		c.mu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
	}
	w.WriteHeader(v.status)
	if v.body == nil {
		w.Write([]byte(`{"error":"catalogue unavailable"}`))
		return
	}
	w.Write(v.body)
}
