# Cinnamon performance plan

**Status** — Proposal. The phases below are independently testable milestones.

After initial import, SQLite owns the library metadata. Opening a title, editing
its plot and seeing the change on another client should work even if the NAS
is asleep. NFO files remain useful for import, interoperability and recovery.
A successful save means the database committed the edit. Studio shows export
progress separately.

**The NAS helper is optional.** Every phase must work with ordinary local,
NFS and SMB paths. Keep existing playback paths and client APIs. A library
must be able to enable or disable the helper without reimporting anything.

## 1. Establish a baseline and close metadata gaps

- [ ] Measure cold and warm requests on a representative library including a
  large series. Record library size, storage type, p50 and p95 latency, SQL
  query counts, bytes returned and media filesystem calls. Repeat during a
  scan and with a slow or disconnected mount. Count background work triggered
  by requests separately so moving a full scan off the request is visible.
- [ ] Map every field read by Studio, ratings, Trakt, search and upkeep to its
  stored source. Start with `internal/media/{scanner,store}.go`,
  `internal/organizer/studio*.go` and `internal/server/{ratings,trakt_*}.go`.
  Include show and season IDs, provider ratings and votes, credits, artwork,
  subtitles and stream information. Distinguish unknown from confirmed absent.
- [ ] Extend the existing schema only for gaps. Keep show and season data at
  their own level so editing a show need not rewrite every episode. Track
  source paths and fingerprints independently for each NFO.
- [ ] Back up SQLite before migration. Backfill existing libraries in bounded,
  resumable batches using the scanner. Populate new imports in one pass.
  Record unreadable files for retry, preserve newer edits and never replace
  valid data with empty fields after a failed read.

**Exit check** — Compare existing and migrated results for movies, flat folders,
shows, seasons and episodes. Interrupt and resume the migration. Verify that
IDs, ratings, artwork references, user history and manual edits survive.

## 2. Serve normal requests entirely from local data

- [ ] Use indexed data for Studio lists, title details, file inventories,
  rescrape previews, ratings and Trakt matching. Remove NFO fallbacks even
  when a value is missing. Refresh stale provider data asynchronously.
  Offer an explicit live inspection when a user needs current disk state.
- [ ] Compute upkeep flags when a title or asset changes. Update affected
  summaries and caches after commit. Avoid catalog-wide enrichment on a
  cold start, cache expiry or single metadata edit.
- [ ] Extend the existing thumbnail cache in `internal/server/thumbs.go`.
  Persist artwork versions during discovery so a cache hit needs no source
  stat. Precompute common sizes locally, use versioned URLs and bound cache
  size. Return a placeholder on an offline miss and deduplicate refill jobs.
- [ ] Profile list queries and response sizes. Fetch only visible fields,
  batch related records and check query plans before adding indexes or FTS5.

**Exit check** — Restart with the media mount unavailable. Browse, search,
open Studio and display cached posters. Assert zero media filesystem calls
from these requests, including missing ratings and missing artwork. Explicit
refresh, playback and operations on real files still require storage.

## 3. Commit edits immediately and export NFOs in the background

- [ ] Replace the read, patch, write and rescan cycle in `StudioSaveNFO`.
  Commit validated metadata, a new revision and a durable export job in one
  SQLite transaction. Return the committed detail directly. Route rescrapes,
  bulk edits and other NFO writers through the same mechanism.
- [ ] Key pending work by stable entity ID and destination. Coalesce rapid
  edits, serialize exports per destination and resolve the current path at
  execution time. Coordinate renames and deletions so stale jobs cannot
  recreate removed files. Acknowledge only the revision actually written.
- [ ] In the worker, compare the current file with its last known fingerprint.
  Preserve unknown XML fields using the existing patch logic, validate the
  result and atomically replace the file. Record the exported fingerprint
  so watcher events for that content do not trigger another import.
- [ ] Retry transient failures with backoff across restarts. Recognize a write
  that succeeded before its acknowledgement was lost. Expose pending, failed
  and conflicting exports in Studio with retry and review actions.
- [ ] Default to importing new titles and exporting managed edits. For an
  unexpected external change, keep both versions and pause the affected
  export. Allow explicit reimport or retaining the database version after
  review. Offer scheduled reconciliation and export-disabled libraries as
  follow-ups. Never silently overwrite pending edits during a scan.

**Exit check** — Save while offline, restart, edit again and reconnect.
Confirm the latest revision reaches disk, unrelated XML survives and no
rescan loop occurs. Test concurrent external edits, malformed XML, read-only
storage, rename during export and a crash immediately after file replacement.

## 4. Make background work incremental

- [ ] Separate media discovery from NFO reconciliation. Use existing scoped
  scan notifications and directory inventories to inspect changed folders.
  Reserve full reconciliation for explicit requests, missed events and
  scheduled checks. An incomplete listing or unavailable root cannot
  establish that media was deleted.
- [ ] Batch database writes in short transactions. Bound concurrent I/O per
  storage root and let playback and interactive work take priority over bulk
  scans, thumbnails and maintenance. Track queue age to catch starvation.
- [ ] Document backup and restore, including pending exports. Rebuilding
  from NFOs recovers only exported metadata. Keep SQLite backups for recent
  changes, watch history and other server-only state.

**Exit check** — Adding one episode inspects the affected folder without
rereading unrelated titles. Disconnecting a mount removes no library entries.
Repeat the baseline during bulk imports and verify playback remains responsive.

## 5. Optional NAS acceleration

Start only after measuring the direct backend. The existing `popcorn-watch`
already reports changed directories. Keep that mode compatible.

- [ ] Define operations around batches such as inventorying a directory tree,
  reading changed sidecars and exporting a revision. Implement them directly
  against mounted paths first. Avoid a network request per file or stat.
- [ ] Extend the watcher or add a companion that performs the same operations
  locally on the NAS. Start with read-only inventory and compare results and
  elapsed time against NFS/SMB. Add local probing and writes where useful.
- [ ] Use an authenticated outbound connection, revocable per-library
  credentials, root-relative paths and explicit write permissions. Reject
  traversal and symlink escapes. Keep metadata decisions and the durable
  queue on the server.
- [ ] Fall back to mounted storage for reads when the helper disconnects.
  Verify uncertain writes before replaying them through another backend.
  If neither path is available, retain pending work and serve SQLite data.
- [ ] Consider a local change journal only if catch-up scans remain costly.
  Defer streaming through the helper and replacing mounts.

**Exit check** — Run the same import, edit, export and recovery tests with
the helper disabled, enabled and disconnected mid-operation. Compare the
resulting database and files. No feature may depend on the helper.

## Release criteria

Automate the zero-media-I/O checks and compare each phase with the baseline.
Set latency budgets from measured results on documented hardware. Report
cold starts, steady state and concurrent scans separately. Roll out database
reads and exports independently per library. Before reverting to a file-first
version, drain or preserve pending edits and verify a restorable backup.
