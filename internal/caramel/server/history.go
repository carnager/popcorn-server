package server

// Keep manual plays (including rewatches) separate from the most recent
// position of a library file. Both clients read the same event metadata.
const eventView = `
CREATE VIEW IF NOT EXISTS discovery_events AS
 SELECT p.user,p.id,p.target,p.watched,p.nonce LIKE 'trakt:%' AS imported,
 coalesce(i.name,'') AS name,coalesce(i.poster,'') AS poster
 FROM plays p LEFT JOIN play_info i ON p.user=i.user AND p.target=i.target
 AND i.created>unixepoch()-2592000;
`

// A negative ID denotes a read-only local completion. Episodes use the show's
// TMDB ID and season/episode numbers, not the episode's own TMDB ID.
const progressView = `
CREATE VIEW IF NOT EXISTS discovery_progress AS
 SELECT p.user_id AS user, -i.id AS id,
 CASE i.kind WHEN 'movie' THEN 'movie/'||i.tmdb_id
 ELSE 'tv/'||s.tmdb_id||'/'||i.season_number||'/'||i.episode_number END AS target,
 CASE i.kind WHEN 'movie' THEN i.title ELSE i.show_title END AS name,
 strftime('%Y-%m-%dT%H:%M:%SZ',p.updated_at) AS watched
 FROM playback_progress p JOIN users u ON u.id=p.user_id JOIN media_items i ON i.id=p.item_id
 LEFT JOIN media_shows s ON i.kind='episode' AND s.library_id=i.library_id AND s.show_title=i.show_title
 WHERE p.completed=1 AND i.kind IN ('movie','episode') AND unixepoch(p.updated_at) IS NOT NULL
 AND (u.is_admin OR NOT u.restrict_libraries OR EXISTS (
   SELECT 1 FROM user_libraries l WHERE l.user_id=u.id AND l.library_id=i.library_id));
`
