# popcornd and Cinnamon roadmap for performance and an open API

**Status** — Implemented in stages on `database-first-metadata` in both
repositories. Release qualification is still open. See [upgrade and recovery](METADATA.md)
and [the client API](API.md). The checklist below describes the full target.
A partially completed item stays open.

## Current implementation and evidence

| Area | Implemented | Remaining work |
| --- | --- | --- |
| Local metadata | Indexed source ratings and series IDs, background Studio snapshots, cached Trakt matching and asynchronous provider refresh | Finish first-use coverage, verify season and episode fields and test real migration interruptions |
| Editing | Movie, show and episode exports, ratings and hygiene edits, missing NFO creation, conflict review and per-library pause | Test concurrent renames and unmounts on a real library and verify external editor reconciliation |
| Artwork | Local versioned hits, 400 px poster and 1280 px backdrop preparation during hashing, hourly 2 GiB and age sweep | Existing hashed artwork warms on demand. Missing sizes and originals can still require storage |
| API | Offline v1 schemas and explorer, scoped tokens, tested mpv example, replayable library, metadata, playback, request and import events, web and Android adoption | Test historical client binaries and document remaining legacy operations |
| Acquisition | Indexed monitored episodes, cached translations, isolated schedules, durable arrival retries and receipts, optional signed notifications | Exercise real transfers and manual review under failure, measure whole HTTP requests and reconciliation costs |
| NAS | Optional inventory hints and persistent NAS agent or SSH publication of NFOs | Compare mounted and SSH writes on real NFS and SMB, including reconnects and partial listings |

The independent client test checks request examples and successful responses
against the bundled schemas. A real mpv smoke test saves and resumes a local
fixture. The Android builds verify compilation. Testing older installed
clients and real transfers remains part of release qualification.

Reconciliation reads outstanding requests independently of the 200-row
history page. A regression test places a pending release behind 205 finished
requests. The bridge reads all active requests. Background release date
lookups are limited to four concurrent calls and deduplicated per request.

Automated coverage includes SQLite-backed restart with storage disconnected,
offline edits and reconnect, stale inventory and conflict decisions, scoped
event replay, rollback, access revocation, artwork without its source,
delivery retries and matching a series independently of its episode IDs.
A temporary SQLite backup test restores a pending export after a simulated
lost acknowledgement and verifies the already published file keeps its inode.
Other fixtures cover offline episode rescrapes and ratings, multi-episode
XML preservation, exclusive creation and the persistent library pause switch.
Run `./scripts/check`, `go vet ./...` and `go test -race ./...` in the
server checkout. Run both Go commands in popcorn-fetch too.

### Local measurements

Linux amd64, Ryzen 7 9700X, synthetic data on local storage. These are Go
benchmark means. They do not measure screen latency, network storage or
whole HTTP endpoints.

| Benchmark | Mean | Allocations per operation |
| --- | ---: | ---: |
| Direct sidecar lookup | 10.46 µs | 59 |
| Per-scan directory index | 2.51 µs | 23 |
| Valid watcher inventory | 2.27 µs | 23 |
| One monitored show with 100 episodes | 105.3 µs | 532 |
| Same show plus 10,000 unrelated episodes | 104.6 µs | 532 |

The larger wanted fixture took 1.45 ms before selecting the two series
indexes explicitly. Reproduce with the commands below.

```sh
go test ./internal/media -run '^$' -bench BenchmarkSidecarLookup -benchmem
go test ./internal/server -run '^$' -bench BenchmarkWantedEpisodes -benchmem
```

The next release check is a backup and restore rehearsal on a copy of a
representative library, followed by cold, warm and concurrent scan measurements
on mounted storage and both Cinnamon clients.

After initial import, `popcornd` keeps authoritative library metadata in SQLite.
Opening a title in Cinnamon, editing its plot and seeing the change on another
client should work even if the NAS is asleep. NFO files remain useful for
import, interoperability and recovery.
A successful save means the database committed the edit. Studio shows export
progress separately.

**The NAS helper is optional.** Every phase must work with ordinary local,
NFS and SMB paths. Keep existing playback paths and client APIs. A library
must be able to enable or disable the helper without reimporting anything.

**A developer should be able to build a client from the published API alone.**
Cinnamon is the reference client. Keep `popcornd` usable headlessly as one
Go binary with SQLite. Core library, account and playback operations must work
on the local network without a cloud account, external metadata provider,
container runtime, separate message broker or acquisition service.

Start the API inventory with phase 1. Deliver each public operation alongside
the corresponding server change in phases 2–5. Add events once the relevant
transaction boundaries are in place. Phase 6 can ship independently.

## Component names and responsibilities

| Component | Responsibility |
| --- | --- |
| `popcornd` | Media server. Owns SQLite, the API, imports, NFO exports, artwork processing and playback delivery. |
| Cinnamon | Client software for browsing, editing and playback. The Cinnamon web client includes Studio and ships inside `popcornd`. |
| `popcorn-fetch` | Optional acquisition service that exchanges wanted lists and delivery notifications with `popcornd`. |
| `popcorn-watch` | Optional storage watcher that reports changed directories to `popcornd`. Phase 6 explores additional NAS operations. |

Apply these names in each phase as affected surfaces change.

- [ ] Correct the README introduction and distinguish installing or upgrading
  `popcornd` from connecting or updating a Cinnamon client in deployment guides.
- [ ] In setup, About and diagnostics, label the server address and report
  the Cinnamon client version separately from the connected `popcornd` version.
  Make errors identify which component failed and where to retry.
- [ ] Keep existing executable names, config paths, environment variables,
  package IDs and API routes compatible. Check that existing clients still
  connect after a server upgrade.
- [ ] Report `popcornd` request duration separately from Cinnamon's time to
  display a usable screen. Measure both for the same browse and edit flows.

## Public API and independent clients

- [ ] Inventory routes in `internal/server/server.go` and their consumers,
  permissions and response formats. Capture compatibility tests for existing
  Cinnamon, mpv, `popcorn-watch` and `popcorn-fetch` releases before changes.
- [x] Publish a versioned OpenAPI document and interactive documentation
  bundled with `popcornd` for offline use. Start with server capabilities,
  authentication, libraries, search, item details, artwork, playback and
  resume progress. Then cover Studio edits, scan jobs and acquisition.
- [ ] Introduce `/api/v1` incrementally. Keep existing routes as adapters to
  the same operations. Define stable IDs, bounded pagination, deterministic
  sorting, filters, machine-readable errors and job status. Use revisions
  for edits so two clients cannot silently overwrite one another.
- [ ] Keep changes within v1 additive. Document supported versions, feature
  discovery, deprecation notices and migration examples before retiring any
  route. Validate examples and actual responses against OpenAPI in CI.
- [ ] Offer revocable tokens limited by operation and library, alongside
  existing user sessions. Apply the same user and library access rules to
  lists, individual resources, streams and notifications. Give the watcher
  and acquisition service separate permissions without requiring admin logins.
- [x] Move Cinnamon clients to the documented operations as coverage grows.
  Include a small standalone example that signs in, lists and plays a title,
  saves progress and resumes it without importing Cinnamon or server code.

**Exit check** — Run the example against a fresh server with internet access
blocked and no Cinnamon client running. Test restricted and revoked tokens,
old clients against the upgraded server and conflicting edits from two clients.

## Events and integrations

- [x] Begin with library additions, updates and removals, metadata saves,
  import completion and request fulfillment. Add playback start and stop
  for authorized subscribers. Document event IDs, resource IDs, revisions,
  payloads and ordering. Distinguish a saved edit from a completed NFO export.
- [x] Record durable changes in the same SQLite transaction as the mutation.
  Deliver after commit. Bound retention and subscriber queues so a slow
  consumer cannot stall a save or grow the database indefinitely.
- [x] Offer Server-Sent Events to clients. Support reconnect by event ID,
  signal when a fresh snapshot is required and recheck permissions on replay.
  Replace repeated Cinnamon polling where events cover the same changes.
- [x] Build on `dispatchAcquisitionWebhook` in `internal/server/requests.go`.
  Preserve existing payloads and authentication for `popcorn-fetch`. Offer
  opt-in signed webhooks with bounded retries and stable IDs for deduplication.
  Keep periodic reconciliation for missed notifications and scheduled searches.

**Exit check** — Disconnect and reconnect a client during an import. Verify
it catches up without duplicate UI entries. Test expired history, revoked
access, a rolled-back edit and an unreachable webhook. Compare idle request
counts and save latency before and after enabling events.

## Internal boundaries

Refactor one workflow at a time as the phases below touch it. Start with
Studio saves and acquisition arrivals. Keep HTTP parsing and response formatting
in `internal/server`. Give library metadata, playback, imports and acquisition
clear owners for validation and state changes. Reuse those operations from
legacy routes, v1 and background jobs. Isolate storage access and provider
calls so tests can substitute slow, unavailable or read-only dependencies.

**Exit check** — Exercise each migrated operation without HTTP, then verify
that both route versions enforce identical permissions and produce the same
state changes. Keep the existing single-binary deployment.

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

- [x] Replace the read, patch, write and rescan cycle in `StudioSaveNFO`.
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
  review. Offer scheduled reconciliation and a per-library pause switch. Never silently overwrite pending edits during a scan.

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
- [x] Document backup and restore, including pending exports. Rebuilding
  from NFOs recovers only exported metadata. Keep SQLite backups for recent
  changes, watch history and other server-only state.

**Exit check** — Adding one episode inspects the affected folder without
rereading unrelated titles. Disconnecting a mount removes no library entries.
Repeat the baseline during bulk imports and verify playback remains responsive.

## 5. Integrate popcorn-fetch with the same database and import paths

Start the `popcornd` changes alongside phases 2 and 4. Keep the existing
acquisition API usable by older versions of `popcorn-fetch`. Changes to the
separate `popcorn-fetch` repository can ship after `popcornd` supports them.

### Wanted list (popcornd)

Before this branch, with any monitored show, `acquisitionWanted` in `internal/server/requests.go`
loaded all media items and built a Trakt scope that can populate the Studio
catalog from disk. Each title also had separate translation lookups and a
cache miss could wait on TMDb.

- [x] Query only monitored shows and their season and episode numbers. Use
  show IDs, distinguish episode IDs and keep a fallback for unambiguous
  legacy titles. Preserve sorted, unique `haveEpisodes` values. If inventory
  lookup fails, return a retryable error instead of implying nothing is owned.
- [ ] Batch cached alternate titles by kind and language. Fill gaps in the
  background. Update fulfillment on library changes and reconcile active
  requests periodically so polls need no full request history.
- [ ] Measure payload size before adding conditional requests. If implemented,
  exclude `generatedAt` from the revision and keep evaluating due searches
  on the last valid snapshot. New releases can appear at an indexer while
  the wanted list stays unchanged.

### Arrival and import (popcornd first, then popcorn-fetch)

Before this branch the arrival handler called `AddManual`, which rejected paths already under
the configured Incoming directory. The fallback refresh skipped the supplied
choice and auto-import branch, yet could still return success. On the direct
transfer path, fetch recorded arrival before notification and only logged a
failed callback.

- [ ] Accept a completed release through a scoped Inbox operation. Validate
  the path, persist the request, kind, TMDb ID, library and auto-import
  preference together, then acknowledge. Use the supplied match before
  attempting discovery. Keep manual review available when auto-import is off.
- [ ] Merge watcher events and repeated callbacks for the same delivery into
  one release and at most one import job. Support a stable delivery ID in
  `popcorn-fetch` and recognize existing releases from older versions. A request
  can span multiple episodes. Never deduplicate by request ID alone.
- [ ] Separate transfer completion from callback acknowledgement in fetch.
  Persist pending notifications and retry transient failures after restart
  without repeating the transfer. Keep staging files out of discovery.
  Mark fulfillment once the library transaction commits, independently of
  background NFO export.
- [ ] In fetch's `internal/engine/engine.go`, measure whether slow wanted
  searches delay download polling in the shared ticker loop. If so, separate
  the schedules, prevent overlapping runs of each and retain indexer limits,
  search cooldowns and existing progress throttling.

**Exit check** — With one monitored show, grow only the unrelated library and
compare cold and repeated poll latency, rows read and allocations. Require
zero media or provider calls on the request path. Test different show and
episode IDs, a delayed indexer, watcher-first and callback-first delivery,
a lost acknowledgement, restart, manual review and a multi-episode release.
Verify one import per delivery, correct matching and no full Inbox refresh.
Run with the helper disabled first.

## 6. Optional NAS acceleration

Measure mounted exports first. The [optional SSH publisher](packaging/popcorn-watch.md#optional-nfo-publication)
currently uses one SSH invocation per changed document. Compare connection
reuse with the [persistent NAS agent](packaging/popcorn-watch.md#persistent-nas-agent), which carries batched changes and individual checked writes over one connection. Inventory remains optional.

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
