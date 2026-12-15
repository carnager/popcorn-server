package database

// Discovery bookmarks use stable TMDB keys. Resolve those keys at read time
// so a title becomes playable on import and stays saved if a file disappears.
// Keep local bookmarks without a TMDB ID and preserve episode-level saves.
const watchlistViews = `
CREATE VIEW IF NOT EXISTS library_watchlist AS
 SELECT user_id,kind,item_id,library_id,show_title,created_at,updated_at
 FROM user_watchlist WHERE watch_key NOT LIKE 'tmdb:%'
 UNION ALL
 SELECT w.user_id,'movie',m.id,m.library_id,NULL,w.created_at,w.updated_at
 FROM user_watchlist w JOIN media_items m ON m.kind='movie' AND m.tmdb_id!='' AND m.tmdb_id=substr(w.watch_key,12)
 WHERE w.watch_key LIKE 'tmdb:movie/%' AND NOT EXISTS (
   SELECT 1 FROM user_watchlist local WHERE local.user_id=w.user_id AND local.watch_key='item:'||m.id)
 UNION ALL
 SELECT w.user_id,'show',NULL,s.library_id,s.show_title,w.created_at,w.updated_at
 FROM user_watchlist w JOIN media_shows s ON s.tmdb_id=substr(w.watch_key,9)
 WHERE w.watch_key LIKE 'tmdb:tv/%' AND NOT EXISTS (
   SELECT 1 FROM user_watchlist local WHERE local.user_id=w.user_id AND local.kind='show'
   AND local.library_id=s.library_id AND local.show_title=s.show_title);
`
