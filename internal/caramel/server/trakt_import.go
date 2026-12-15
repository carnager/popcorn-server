package server

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"
)

const traktSchema = `
CREATE TABLE IF NOT EXISTS trakt_links(
 ` + ownerColumn + ` PRIMARY KEY,external TEXT NOT NULL,name TEXT NOT NULL,tokens BLOB NOT NULL,
 phase TEXT DEFAULT '',page INTEGER DEFAULT 1,skipped INTEGER DEFAULT 0,last INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS trakt_stage(
 user INTEGER REFERENCES trakt_links(user) ON DELETE CASCADE,source TEXT,rkey TEXT,target TEXT,
 stamp TEXT,name TEXT,year TEXT,score INTEGER,PRIMARY KEY(user,source,rkey));
CREATE TABLE IF NOT EXISTS trakt_seen(` + ownerColumn + `,external TEXT,source TEXT,rkey TEXT,
 PRIMARY KEY(user,external,source,rkey));
CREATE TABLE IF NOT EXISTS trakt_queue(
 id INTEGER PRIMARY KEY AUTOINCREMENT,user INTEGER REFERENCES trakt_links(user) ON DELETE CASCADE,
 target TEXT,wanted INTEGER,due INTEGER DEFAULT 0,UNIQUE(user,target));
CREATE VIEW IF NOT EXISTS trakt_new AS
 SELECT s.*,s.rowid AS position FROM trakt_stage s JOIN trakt_links l ON l.user=s.user
 WHERE NOT EXISTS(SELECT 1 FROM trakt_seen x WHERE x.user=s.user AND x.external=l.external AND x.source=s.source AND x.rkey=s.rkey)
 AND (s.source!='watchlist' OR NOT EXISTS(SELECT 1 FROM trakt_queue q WHERE q.user=s.user AND q.target=s.target));
`

type traktTitle struct {
	Title                string
	Year, Season, Number int
	IDs                  struct{ TMDB int }
}
type traktItem struct {
	ID                   int64
	Type                 string
	Movie, Show, Episode traktTitle
	Watched              time.Time `json:"watched_at"`
	Rating               int
}

func (i traktItem) fields(source, external string) (key, target, name, year string, ok bool) {
	title := i.Show
	switch i.Type {
	case "movie":
		title = i.Movie
		target = fmt.Sprintf("movie/%d", title.IDs.TMDB)
	case "show":
		if source == "history" {
			return
		}
		target = fmt.Sprintf("tv/%d", title.IDs.TMDB)
	case "episode":
		if source == "watchlist" {
			return
		}
		target = fmt.Sprintf("tv/%d/%d/%d", title.IDs.TMDB, i.Episode.Season, i.Episode.Number)
	default:
		return
	}
	if !targetRE.MatchString(target) {
		return
	}
	name = title.Title
	if title.Year > 0 {
		year = strconv.Itoa(title.Year)
	}
	key = target
	switch source {
	case "history":
		if i.ID <= 0 || i.Watched.IsZero() {
			return
		}
		key = fmt.Sprintf("trakt:%s:%d", external, i.ID)
	case "ratings":
		if i.Rating < 1 || i.Rating > 10 {
			return
		}
	}
	ok = true
	return
}

func (t *Trakt) stagePage(ctx context.Context, db *sql.DB, user string) error {
	var phase, external string
	var page int
	if err := db.QueryRow("SELECT phase,page,external FROM trakt_links WHERE user=?", user).Scan(&phase, &page, &external); err != nil {
		return invalidState
	}
	next := map[string]string{"history": "ratings", "ratings": "watchlist", "watchlist": "preview"}[phase]
	if next == "" {
		return invalidState
	}
	items, h, err := t.fetch(ctx, db, user, fmt.Sprintf("/sync/%s?page=%d&limit=100", phase, page), nil, nil)
	if err != nil {
		return err
	}
	pages := 1
	if raw := h.Get("X-Pagination-Page-Count"); raw != "" {
		pages, err = strconv.Atoi(raw)
		if err != nil || pages < 0 || pages > 100000 {
			return unavailable
		}
	}
	if raw := h.Get("X-Pagination-Page"); raw != "" && raw != strconv.Itoa(page) {
		return unavailable
	}
	if page < pages && len(items) == 0 {
		return unavailable
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT OR IGNORE INTO trakt_stage VALUES(?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	skipped := 0
	for _, item := range items {
		key, target, name, year, ok := item.fields(phase, external)
		if !ok {
			skipped++
			continue
		}
		if _, err = stmt.Exec(user, phase, key, target, item.Watched.UTC().Format(time.RFC3339), name, year, item.Rating); err != nil {
			return err
		}
	}
	if page < pages {
		next = phase
		page++
	} else {
		page = 1
	}
	if _, err = tx.Exec("UPDATE trakt_links SET phase=?,page=?,skipped=skipped+? WHERE user=?", next, page, skipped, user); err != nil {
		return err
	}
	return tx.Commit()
}

func mergeTrakt(db *sql.DB, user, action string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var phase string
	if tx.QueryRow("SELECT phase FROM trakt_links WHERE user=?", user).Scan(&phase) != nil {
		return invalidState
	}
	next := ""
	switch action {
	case "start":
		if phase != "" {
			return invalidState
		}
		next = "history"
	case "apply":
		if phase != "preview" {
			return invalidState
		}
		for _, query := range []string{
			`INSERT OR IGNORE INTO plays(user,target,watched,nonce) SELECT user,target,stamp,rkey FROM trakt_new WHERE user=? AND source='history' ORDER BY stamp`,
			`INSERT OR IGNORE INTO play_info SELECT user,target,name,'',unixepoch() FROM trakt_stage WHERE user=? AND source='history'`,
			`INSERT OR IGNORE INTO ratings SELECT user,target,score FROM trakt_new WHERE user=? AND source='ratings'`,
			`INSERT OR IGNORE INTO wishlist(user,title) SELECT user,target FROM trakt_new WHERE user=? AND source='watchlist' ORDER BY position DESC`,
			`INSERT OR IGNORE INTO summaries SELECT s.user,s.target,s.name,'',s.year,unixepoch() FROM trakt_stage s JOIN wishlist w ON w.user=s.user AND w.title=s.target WHERE s.user=? AND source='watchlist'`,
			`INSERT OR IGNORE INTO trakt_seen SELECT s.user,l.external,s.source,s.rkey FROM trakt_stage s JOIN trakt_links l ON l.user=s.user WHERE s.user=?`,
			`UPDATE trakt_links SET last=unixepoch() WHERE user=?`,
		} {
			if _, err = tx.Exec(query, user); err != nil {
				return err
			}
		}
	}
	if _, err = tx.Exec("DELETE FROM trakt_stage WHERE user=?", user); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE trakt_links SET phase=?,page=1,skipped=0 WHERE user=?", next, user); err != nil {
		return err
	}
	return tx.Commit()
}

func traktStatus(db *sql.DB, user string) (map[string]any, error) {
	s := map[string]any{"configured": true}
	var name, phase string
	var page, skipped, last, queued, failed int
	err := db.QueryRow(`SELECT name,phase,page,skipped,last,
 (SELECT count(*) FROM trakt_queue WHERE user=l.user),
 (SELECT count(*) FROM trakt_queue WHERE user=l.user AND due>0)
 FROM trakt_links l WHERE user=?`, user).Scan(&name, &phase, &page, &skipped, &last, &queued, &failed)
	if err == sql.ErrNoRows {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	s["name"], s["phase"], s["page"], s["skipped"], s["last"], s["queued"], s["failed"] = name, phase, page, skipped, last, queued, failed
	if phase == "preview" {
		var plays, ratings, conflicts, saved int
		err = db.QueryRow(`SELECT count(*) FILTER(WHERE source='history'),
 count(*) FILTER(WHERE source='ratings' AND r.score IS NULL),
 count(*) FILTER(WHERE source='ratings' AND r.score!=s.score),
 count(*) FILTER(WHERE source='watchlist' AND w.title IS NULL)
 FROM trakt_new s LEFT JOIN ratings r USING(user,target)
 LEFT JOIN wishlist w ON w.user=s.user AND w.title=s.target WHERE s.user=?`, user).Scan(&plays, &ratings, &conflicts, &saved)
		s["plays"], s["ratings"], s["conflicts"], s["saved"] = plays, ratings, conflicts, saved
	}
	return s, err
}
