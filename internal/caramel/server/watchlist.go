package server

// The catalogue can save titles before there is a library item. The library
// client also stores item/show keys, which are visible here only if accessible.
const sharedWishlist = `
CREATE VIEW IF NOT EXISTS discovery_keys AS
 SELECT user_id AS user,substr(watch_key,6) AS title,rowid AS position
 FROM user_watchlist WHERE watch_key LIKE 'tmdb:%'
 UNION ALL
 SELECT w.user_id,CASE w.kind WHEN 'movie' THEN 'movie/'||m.tmdb_id ELSE 'tv/'||s.tmdb_id END,w.rowid
 FROM user_watchlist w JOIN users u ON u.id=w.user_id
 LEFT JOIN media_items m ON w.kind='movie' AND m.id=w.item_id
 LEFT JOIN media_shows s ON w.kind='show' AND s.library_id=w.library_id AND s.show_title=w.show_title
 WHERE w.watch_key NOT LIKE 'tmdb:%' AND coalesce(m.tmdb_id,s.tmdb_id,'')!=''
 AND (u.is_admin OR NOT u.restrict_libraries OR EXISTS (
   SELECT 1 FROM user_libraries l WHERE l.user_id=u.id AND l.library_id=w.library_id));
CREATE VIEW IF NOT EXISTS wishlist AS
 SELECT user,title,max(position) AS rowid FROM discovery_keys GROUP BY user,title;
CREATE TRIGGER IF NOT EXISTS discovery_save INSTEAD OF INSERT ON wishlist BEGIN
 INSERT OR IGNORE INTO user_watchlist(user_id,watch_key,kind)
 VALUES(NEW.user,'tmdb:'||NEW.title,CASE WHEN NEW.title LIKE 'movie/%' THEN 'movie' ELSE 'show' END);
END;
CREATE TRIGGER IF NOT EXISTS discovery_unsave INSTEAD OF DELETE ON wishlist BEGIN
 DELETE FROM user_watchlist WHERE user_id=OLD.user AND rowid IN (
   SELECT position FROM discovery_keys WHERE user=OLD.user AND title=OLD.title);
 DELETE FROM summaries WHERE user=OLD.user AND title=OLD.title;
END;
`
