package caramel

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"popcorn/internal/caramel/server"
)

// Migrate runs before the discovery HTTP handler and queue worker start.
// All writes, including the completion marker, are in one Popcorn transaction.
// The legacy file is read-only and is never needed again after commit.
func Migrate(ctx context.Context, db *sql.DB, path string, required bool, profiles map[string]int64) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	attached := false
	defer func() {
		if attached {
			if _, err := conn.ExecContext(context.Background(), "DETACH DATABASE legacy"); err != nil {
				// Never return a connection with a legacy attachment to the pool.
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS discovery_migrations(version INTEGER PRIMARY KEY, completed_at TEXT DEFAULT CURRENT_TIMESTAMP)"); err != nil {
		return err
	}
	var version int
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM discovery_migrations").Scan(&version); err != nil {
		return err
	}
	if version == 1 {
		return tx.Commit()
	}
	if version != 0 {
		return fmt.Errorf("unsupported discovery schema %d", version)
	}
	if _, err = tx.ExecContext(ctx, server.DiscoverySchema); err != nil {
		return err
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist) && !required && len(profiles) == 0:
		// Fresh install.
	case err != nil:
		return fmt.Errorf("legacy Caramel database: %w", err)
	default:
		var main string
		if err = tx.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&main); err != nil {
			return err
		}
		if fi, e := os.Stat(main); e == nil && os.SameFile(info, fi) {
			return errors.New("legacy Caramel database must not be the Popcorn database")
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		uri := url.URL{Scheme: "file", Path: abs, RawQuery: "mode=ro"}
		if _, err = tx.ExecContext(ctx, "ATTACH DATABASE ? AS legacy", uri.String()); err != nil {
			return fmt.Errorf("attach legacy Caramel database: %w", err)
		}
		attached = true
		if err = importLegacy(ctx, tx, profiles); err != nil {
			return fmt.Errorf("import Caramel: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO discovery_migrations(version) VALUES(1)"); err != nil {
		return err
	}
	return tx.Commit()
}

func importLegacy(ctx context.Context, tx *sql.Tx, profiles map[string]int64) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA legacy.user_version").Scan(&version); err != nil {
		return err
	}
	if version != 7 {
		return fmt.Errorf("unsupported legacy schema %d (expected 7)", version)
	}
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE discovery_owners(profile TEXT PRIMARY KEY,owner INTEGER UNIQUE NOT NULL)"); err != nil {
		return err
	}
	var hasBindings bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM legacy.sqlite_schema WHERE type='table' AND name='popcorn_profiles')").Scan(&hasBindings); err != nil {
		return err
	}
	members := map[string]Identity{}
	rows, err := tx.QueryContext(ctx, "SELECT id,created_at FROM main.users")
	if err != nil {
		return err
	}
	for rows.Next() {
		var u Identity
		if err := rows.Scan(&u.ID, &u.CreatedAt); err != nil {
			rows.Close()
			return err
		}
		members[strconv.FormatInt(u.ID, 10)] = u
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for id := range profiles {
		if _, ok := members[id]; !ok {
			return fmt.Errorf("unknown Popcorn user %q", id)
		}
	}
	for id, u := range members {
		legacy, explicit := profiles[id]
		if hasBindings {
			var saved int64
			err := tx.QueryRowContext(ctx, "SELECT account FROM legacy.popcorn_profiles WHERE identity=?", u.Key()).Scan(&saved)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil {
				if explicit && legacy != saved {
					return fmt.Errorf("conflicting profile for Popcorn user %s", id)
				}
				legacy = saved
			}
		}
		profile := u.Profile()
		if explicit || legacy != 0 {
			var ok bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM legacy.accounts WHERE id=?)", legacy).Scan(&ok); err != nil {
				return err
			}
			if !ok || legacy < 1 {
				return fmt.Errorf("missing legacy account %d", legacy)
			}
			profile = "user-" + strconv.FormatInt(legacy, 10)
			if hasBindings {
				var conflict bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM legacy.popcorn_profiles WHERE account=? AND identity<>?)", legacy, u.Key()).Scan(&conflict); err != nil {
					return err
				}
				if conflict {
					return fmt.Errorf("legacy account %d belongs to another identity", legacy)
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO discovery_owners VALUES(?,?)", profile, u.ID); err != nil {
			return fmt.Errorf("ambiguous legacy account for user %s: %w", id, err)
		}
	}
	// Keep play and queue IDs, ordering and import deduplication keys. Never
	// copy login sessions, password hashes, Popcorn tokens or Trakt secrets.
	for _, table := range []struct{ name, fields string }{
		{"wishlist", "title"},
		{"summaries", "title,name,poster,year,created"},
		{"plays", "id,target,watched,nonce"},
		{"play_info", "target,name,poster,created"},
		{"episode_saves", "target,name"},
		{"ratings", "target,score"},
		{"genre_preferences", "genre,affinity"},
		{"hidden_titles", "title,name"},
		{"preferences", "ui,language,region,zone"},
		{"trakt_links", "external,name,phase,page,skipped,last"},
		{"trakt_stage", "source,rkey,target,stamp,name,year,score"},
		{"trakt_seen", "external,source,rkey"},
		{"trakt_queue", "id,target,wanted,due"},
	} {
		columns := "user," + table.fields
		source := "SELECT owner," + table.fields
		if table.name == "trakt_links" {
			columns += ",tokens"
			source += ",X''"
		}
		source += " FROM legacy." + table.name + " AS src JOIN discovery_owners ON profile=src.user"
		target := table.name
		if table.name == "wishlist" {
			// Write the canonical Popcorn key directly. The wishlist view also
			// includes local saves, which may overlap the imported catalogue.
			target = "user_watchlist"
			columns = "user_id,watch_key,kind"
			source = `SELECT owner,'tmdb:'||title,CASE WHEN title LIKE 'movie/%' THEN 'movie' ELSE 'show' END
            FROM legacy.wishlist AS src JOIN discovery_owners ON profile=src.user`
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO main."+target+"("+columns+") "+source+" ORDER BY src.rowid")
		if err != nil {
			return fmt.Errorf("%s: %w", table.name, err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		var count int64
		var mismatch bool
		if err = tx.QueryRowContext(ctx, "SELECT count(*), EXISTS("+source+" EXCEPT SELECT "+columns+" FROM main."+target+") FROM legacy."+table.name).Scan(&count, &mismatch); err != nil {
			return err
		}
		if count != n || mismatch {
			return fmt.Errorf("%s: verified %d of %d rows, check legacy profile mappings", table.name, n, count)
		}
	}
	_, err = tx.ExecContext(ctx, "DROP TABLE temp.discovery_owners")
	return err
}
