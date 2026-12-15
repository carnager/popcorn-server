package caramel

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"popcorn/internal/caramel/server"
	"popcorn/internal/database"
)

func checkCount(t *testing.T, db *sql.DB, query string, want int) {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil || n != want {
		t.Fatalf("%s: got %d want %d: %v", query, n, want, err)
	}
}

func TestMigrateProfiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old #1.db")
	db, err := database.Open(filepath.Join(dir, "popcorn.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`INSERT INTO users(id,username,display_name,password_hash,created_at) VALUES(5,'a','A','x','one'),(6,'b','B','x','two');
 PRAGMA user_version=42`); err != nil {
		t.Fatal(err)
	}
	old, err := server.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`INSERT INTO accounts VALUES(1,'one',x'00',x'00'),(2,'two',x'00',x'00');
 CREATE TABLE popcorn_profiles(identity TEXT PRIMARY KEY,account INTEGER UNIQUE);
 INSERT INTO popcorn_profiles VALUES('5:one',2);
 INSERT INTO wishlist VALUES('user-2','movie/22');
 INSERT INTO summaries VALUES('user-2','movie/22','Film','','2000',unixepoch());
 INSERT INTO ratings VALUES('user-2','movie/22',8);
 INSERT INTO episode_saves VALUES('user-2','tv/3/1/2','Episode');
 INSERT INTO plays VALUES(71,'user-2','movie/22','2026-01-02T03:04:05Z','first');
 INSERT INTO play_info VALUES('user-2','movie/22','Film','',unixepoch());
 INSERT INTO preferences VALUES('user-2','de','de-DE','DE','Europe/Berlin');
 INSERT INTO genre_preferences VALUES('user-2',4,-1);
 INSERT INTO hidden_titles VALUES('user-2','tv/2','Hidden');
 INSERT INTO trakt_links(user,external,name,tokens) VALUES('user-2','external','name',x'ABCD');
 INSERT INTO trakt_stage(user,source,rkey) VALUES('user-2','history','key');
 INSERT INTO trakt_seen VALUES('user-2','external','history','key');
 INSERT INTO trakt_queue(id,user,target,wanted) VALUES(12,'user-2','movie/22',1);`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.Exec("INSERT INTO wishlist VALUES(?,'tv/33')", Identity{ID: 6, CreatedAt: "two"}.Profile()); err != nil {
		t.Fatal(err)
	}
	old.Close()
	for _, bad := range []map[string]int64{{"5": 1}, {"6": 2}, {"8": 1}, {"6": 99}, {"6": 1}} {
		if err := Migrate(t.Context(), db, path, true, bad); err == nil {
			t.Fatalf("accepted conflicting or incomplete mapping %v", bad)
		}
		checkCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('wishlist','discovery_migrations')", 0)
		checkCount(t, db, "SELECT count(*) FROM pragma_database_list WHERE name='legacy'", 0)
	}
	if err := Migrate(t.Context(), db, path, true, nil); err != nil {
		t.Fatal(err)
	}
	checkCount(t, db, "PRAGMA user_version", 42)
	checkCount(t, db, "SELECT count(*) FROM sqlite_schema WHERE name IN ('sessions','accounts','popcorn_links','popcorn_profiles')", 0)
	checkCount(t, db, "SELECT count(*) FROM wishlist WHERE user=6 AND title='tv/33'", 1)
	checkCount(t, db, "SELECT count(*) FROM plays WHERE user=5 AND id=71", 1)
	checkCount(t, db, "SELECT count(*) FROM trakt_links WHERE user=5 AND length(tokens)=0", 1)
	checkCount(t, db, "SELECT count(*) FROM trakt_queue WHERE user=5 AND id=12", 1)
	checkCount(t, db, "SELECT count(*) FROM pragma_foreign_key_check", 0)
	if _, err = db.Exec("DELETE FROM users WHERE id=5"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = database.Open(filepath.Join(dir, "popcorn.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = os.Rename(path, path+".archive"); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(t.Context(), db, path, true, map[string]int64{"5": 2}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"plays", "ratings", "trakt_queue", "trakt_links", "trakt_stage", "trakt_seen", "genre_preferences", "hidden_titles", "episode_saves", "summaries", "play_info", "preferences", "wishlist"} {
		checkCount(t, db, "SELECT count(*) FROM "+table+" WHERE user=5", 0)
	}
	checkCount(t, db, "SELECT count(*) FROM wishlist WHERE user=6", 1)
}

func TestFreshDiscovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "popcorn.db")
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = Migrate(t.Context(), db, path, true, nil); err == nil {
		t.Fatal("accepted primary as legacy")
	}
	if err = Migrate(t.Context(), db, path+".caramel.db", true, nil); err == nil {
		t.Fatal("accepted missing configured legacy database")
	}
	if err = Migrate(t.Context(), db, path+".caramel.db", false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path + ".caramel.db"); !os.IsNotExist(err) {
		t.Fatal("created a second database")
	}
}
