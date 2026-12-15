package server

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"
)

// Run serializes remote writes. A newer local edit replaces the queued row
// with a new id, so a late response can never acknowledge the newer edit.
func (t *Trakt) Run(db *sql.DB) {
	t.RunContext(context.Background(), db)
}
func (t *Trakt) RunContext(ctx context.Context, db *sql.DB) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1100 * time.Millisecond):
		}
		t.sendOne(ctx, db)
	}
}
func (t *Trakt) sendOne(ctx context.Context, db *sql.DB) {
	if t.retryAt.Load() > time.Now().Unix() {
		return
	}
	var id int64
	var user, target string
	var wanted bool
	if db.QueryRow("SELECT id,user,target,wanted FROM trakt_queue WHERE due<=unixepoch() ORDER BY due,id LIMIT 1").Scan(&id, &user, &target, &wanted) != nil {
		return
	}
	entry, _ := t.users.LoadOrStore(user, &device{})
	d := entry.(*device)
	if !d.TryLock() {
		return
	}
	defer d.Unlock()
	var external string
	if db.QueryRow("SELECT external FROM trakt_links JOIN trakt_queue USING(user) WHERE id=?", id).Scan(&external) != nil {
		return
	}
	kind, num, _ := strings.Cut(target, "/")
	group := "movies"
	if kind == "tv" {
		group = "shows"
	}
	tmdb, _ := strconv.Atoi(num)
	path := "/sync/watchlist"
	if !wanted {
		path += "/remove"
	}
	body := payload{group: []payload{{"ids": payload{"tmdb": tmdb}}}}
	var reply struct {
		Added, Existing, Deleted map[string]int
		NotFound                 map[string][]any `json:"not_found"`
	}
	_, h, err := t.fetch(ctx, db, user, path, body, &reply)
	if ctx.Err() != nil {
		return
	}
	_, deleted := reply.Deleted[group]
	success := wanted && (reply.Added[group]+reply.Existing[group] > 0) || !wanted && deleted
	if err != nil || !success || len(reply.NotFound[group]) > 0 {
		wait, _ := strconv.Atoi(h.Get("Retry-After"))
		db.Exec("UPDATE trakt_queue SET due=unixepoch()+? WHERE id=?", max(60, wait), id)
		return
	}
	tx, err := db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT OR IGNORE INTO trakt_seen VALUES(?,?,'watchlist',?)", user, external, target); err != nil {
		return
	}
	if _, err = tx.Exec("DELETE FROM trakt_queue WHERE id=?", id); err != nil {
		return
	}
	tx.Commit()
}
