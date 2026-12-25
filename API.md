# Building a client for popcornd

Point a browser at the running server's `/api/v1/docs` to try read requests
using a Cinnamon session. The machine-readable description lives at
`/api/v1/openapi.json`. Both ship in the binary and work on a LAN without
internet access. Use HTTPS outside a trusted local connection.

Start with `GET /api/v1/capabilities` to discover the server version. The v1
routes coexist with the original endpoints. Clients should ignore additional
fields and unfamiliar event names. Breaking changes require a new API version
and a documented migration. No legacy routes are scheduled for removal.

Cinnamon web and Studio use v1 for catalog browsing, scans and metadata
editing. Android TV uses v1 directly wherever a versioned route is available.
Discover uses v1 for recent releases, ratings and availability. Trakt lists,
request search, the queue and request submission still use the original routes.
The companion app uses the `Popcornd-API: v1` response header to select
versioned reads after its first ordinary request. For example, migrate a library
query by changing `/api/items?libraryId=movies` to
`/api/v1/items?libraryId=movies`. Use `limit` and `offset` for paging.
Permissions are applied before paging. Item IDs are unique within a server.
The server caps a page at 2,000 items, 1,000 shows or 500 search hits.

For an actor page, load `GET /api/actors?name=…` first. If `info.tmdbId` is
present, `GET /api/actors/filmography?id=…` returns the person's TMDb movie
and TV credits in the viewer's metadata language, newest first. Each title
appears once per `kind` and `tmdbId`, with character or job names grouped in
`roles` under `Acting`, `Directing` and `Writing`. For `inLibrary` entries,
use `libraryId` with `libraryItemId` for movies or `libraryTitle` for shows.
Keep the local actor results available when TMDb is unavailable.

Send `Accept: application/json, application/problem+json` to opt into errors
with `status`, `code`, `title` and `detail`. Check the status before parsing a
successful response. A stale metadata revision returns HTTP 409 with code
`conflict`. Plain text errors remain the default.

## Standalone playback

Run `python3 scripts/play-example.py http://localhost:8097` with Python 3 and
mpv installed on a Unix system. Pick a movie you can play directly. The example uses only HTTP,
prompts for credentials, resumes from saved progress and ends its session on
exit. It passes the session header through a temporary private mpv configuration. The server may discard progress reports until playback is established.
Send actual uninterrupted playback time in `continuousMs` when available.
Never count a seek as watched time. To exercise playback locally with a
generated clip and two separate sign-ins, install ffmpeg and run
`POPCORN_TEST_MPV=1 go test ./internal/server -run TestStandalonePlayback -count=1`.
The first run stops after 32 seconds. The second reads the saved position.

## External text subtitles

When capabilities include `externalSubtitles`, use a session or a token
with play scope. `GET /api/v1/items/{id}/external-subtitles` returns an
array of tracks with `id`, `label` and `format`. Fetch the selected track
as original bytes with `GET /api/v1/items/{id}/external-subtitles/{track}`,
using the returned opaque ID. Send the same authorization header on both
requests. The server checks library access and enumerates available files
again for the download. A missing or renamed track returns 404.

For `Movie.mkv` the server matches `Movie.srt`, `Movie.de.forced.ass`
and similar dot-separated names in the same directory. SRT, WebVTT
(`.vtt`), ASS and SSA are supported. Symbolic links are skipped. Embedded
subtitle tracks remain in the direct-play stream.

## Integration credentials

Sign in with `POST /api/v1/auth/login` and a JSON object with `username` and
`password`. Use the returned `token` in the Authorization header as a Bearer
token. An administrator can issue an integration credential by posting JSON
to `/api/v1/tokens`.

```json
{"libraryId":"movies","scope":"scan"}
```

Record the returned numeric ID for revocation and store the token securely.
Only its digest is stored. Revoke with `DELETE /api/v1/tokens/{id}` using an
admin session. A disabled owner or loss of admin rights also stops access.

| Scope | Allowed operations in the selected library |
| --- | --- |
| read | Browse and search movies and TV, read artwork, ratings, streams and scan status, subscribe to library events |
| play | Read access plus streaming and the owner's playback progress |
| scan | Submit paths to POST /api/v1/scan/path and check GET /api/v1/scan |

Use a normal session for Studio. Fetch `/api/v1/studio/title?id=m:7`, edit
the returned `nfo` object and send the full object to
`PUT /api/v1/studio/title/nfo?id=m:7&revision=0` using the returned revision.
On HTTP 409, fetch the new version and reconcile the edits. A successful save
commits locally. Check `exportState` for `pending`, `paused`, `synced` or `conflict`.
Each changed episode in `seasons[].episodes[]` can report its own
`exportState` and `exportError`. A show and its episodes export independently. When
a file changes externally, compare it against the Studio version before
reconciling. Retain both copies until the desired result is clear.

## Seerr

These endpoints require a signed-in user. Search and discovery return
`{"configured":false,"results":[]}` when Seerr is disabled. Title and request
return HTTP 503 in that case.

- `GET /api/seerr/search?q=Arrival` searches Seerr.
- `GET /api/seerr/discover?section=trending&page=1` returns a page of results.
  Sections include `trending`, `popular-movies`, `popular-tv`, `upcoming-movies`,
  `upcoming-tv`, `recent` and the shared `requests` feed.
- `GET /api/seerr/title?mediaType=tv&tmdbId=1396` returns title details,
  including season availability for TV shows.
- `POST /api/seerr/request` accepts `{"mediaType":"movie","tmdbId":329865}`
  or `{"mediaType":"tv","tmdbId":1396,"seasons":[1,2]}`. Omit seasons or
  send an empty array for all seasons. Success returns `requestId` and
  the numeric Seerr media `status`.

popcornd derives `userId` from the signed-in username and omits it when no
Seerr username matches. A failed user lookup or rejected submission returns
HTTP 502. popcornd never retries a rejection as the API key owner.

## Acquisition settings

Administrators use `GET` and `PUT /api/admin/acquisition`. Omit `providers`
to preserve the current selection. Its `provider` value is `disabled`, `fetch`,
`bridge` or `arr`. Both `fetch` and `bridge` use the HTTP bridge below. In
`arr` mode include the desired services together. For example, to enable
only Sonarr, send the following body with your own URL and key.

```json
{
  "providers": {
    "provider": "arr",
    "sonarr": {
      "url": "http://localhost:8989",
      "apiKey": "replace-me",
      "qualityProfileId": 3,
      "rootFolder": "/media/tv"
    },
    "syncMonitored": false
  }
}
```

The optional `radarr` object accepts the same fields. A blank or omitted key
reuses the stored key only for the same service and URL. Responses expose
`keySet` instead of the key. Keys are stored in the local SQLite database.
Switching away retains configuration, while omitting a service on an
`arr` save removes its settings. To discover choices without starting work,
send `service` (`sonarr` or `radarr`), `url` and `apiKey` to
`POST /api/admin/acquisition/options`. It returns `profiles` and `roots`.

## Imports and popcorn-fetch

Administrator sessions can list the 30 most recent import jobs, with active
jobs first, using `GET /api/v1/inbox/jobs`. To cancel a queued job, use
`POST /api/v1/inbox/jobs/{id}/cancel`. The jobs list reads server state
without requesting a new inventory of the Inbox.

The bridge uses its own credential for `GET /api/v1/acquisition/wanted`,
`POST /api/v1/acquisition/status` and `POST /api/v1/acquisition/arrived`.
Keep the same delivery ID on retries. popcorn-fetch learns v1 support from
the wanted response. It never retries a failed write on a different route.

## Recent releases and availability

The wanted response advertises `recentReleases` when TMDb is configured.
With the acquisition credential, send up to 100 entries to
`POST /api/v1/acquisition/recent` as a JSON array, each with `kind`
(`movie` or `tv`), `tmdbId` and `added` (Unix seconds). A 204 acknowledges
the batch. Metadata loads in the background. Signed-in clients can read
all matching titles outside the library from the last seven days at
`GET /api/v1/requests/recent`, newest upload first. For details, call
`GET /api/v1/requests/ratings?kind=movie&tmdbId=42` with `movie` or `tv`.
Missing scores are omitted. Results are cached for six hours.

Send `{"kind":"movie","tmdbId":42}` with a user session to
`POST /api/v1/requests/availability`. The response contains `state`,
`message`, `matches`, `total`, `partial`, optional `quality`, and `autoApprove`.
A result can be `available`, `filtered`, `missing`, `unreachable`, `unsupported`
or `busy`. A rate-limited response may include `retryAfter` in seconds.
Only explicit request submission adds a title to the queue.

For TV, send `{"kind":"tv","tmdbId":88}` to load the TMDb guide without
contacting the tracker. The response has state `guide` or `guide_error`.
Each `tvOptions` entry contains a regular season number, an optional episode
number (omitted for season packs) and an optional `inLibrary` flag. Episode
numbers use TMDb's season counts. A listed target does not imply availability.

To check one target, add both `season` and `episode` to the same payload.
Use episode zero for a pack. Results are cached separately for each target
for three minutes. A missing target leaves Browse visibility unchanged.

To select one target, send `POST /api/requests` with `kind: "tv"`, `tmdbId`,
one number in `seasons` and an explicit `episode`. Use zero for a pack, or
a positive number for an individual episode. A different active request
for the show returns 409. An incompatible bridge returns 503. Approval
and wanted-list delivery preserve the selected episode. The fetcher waits
for the selected coverage when no matching release is available.

For an approved whole-show request with no season or episode selection,
Popcorn checks for a multi-episode premiere after the first library import.
This requires TMDb and a popcorn-fetch bridge that supports episode selection.
The wanted poll starts the check in the background for premieres dated today
or the previous six days in UTC. If episodes are missing, the original request
identifies an imported episode and each missing season-one episode from the
same premiere date gets its own request ID with the original approval.
Use `requestId` for progress updates because several episodes can be active
for one show.

Administrators can read `GET /api/requests/monitored` and send
`POST /api/requests/monitored` with `tmdbId`, `title` and `enabled` to
control ongoing monitoring independently of the one-time request.

## Caramel movie mixer

With Caramel enabled, use the Popcorn session to call
`GET /caramel/api/v1/tmdb/mix?ids=157336,329865&language=en-US`.
Pass one to four distinct positive TMDb movie IDs separated by commas.
The language defaults to `en-US` and also accepts `de-DE`.
The response contains up to 30 ranked movies in `results`. Each includes
TMDb movie fields and a localized `reason` naming the inputs that suggested
it. This read uses the current profile’s history and preferences. It does
not add to Saved, submit requests or change the profile.

## Library events

Use `GET /api/v1/events` with a session cookie or Bearer header. Events use
the Server-Sent Events format. The event names are `library.item.added`,
`library.item.updated`, `library.item.removed`, `metadata.updated` and
`metadata.exported`. Each data object has a libraryId and a resourceId
identifying a media item. For TV metadata this is a representative episode.
Refresh affected data from the API. Multiple changes can refer to one item.
Read the current Studio revision from the detail endpoint before editing.
An event ID orders changes across the server and cannot serve as a revision.

| Additional event | Meaning of resourceId | Audience |
| --- | --- | --- |
| `import.completed` | Organizer job ID | Administrator sessions |
| `request.fulfilled` | Request ID | Requester and administrator sessions |
| `playback.started`, `playback.stopped` | Item ID, with libraryId | The same user's sessions and play keys with library access |

Playback events reflect reported state per user and item. A start requires
settled playback. A short play may produce no events. Pausing keeps the
session active. An explicit stop closes it even after a seek. A disconnected
player may never report a stop. Another report after five idle minutes can
start a new session. Import and request events omit libraryId.

A new subscription starts at the latest committed change. Reconnect with
`Last-Event-ID` to replay later changes, in order, within the retained window
of roughly 10,000 events. Treat IDs as opaque positions with gaps. Reload
your snapshot after a `reset` event. Clients without streaming support can
still poll scan status. Android TV closes its event stream when the app
leaves the foreground, resumes from the last cursor and falls back to scan
status on connection errors. It refreshes the visible catalog after a burst
of changes settles. Remote commands and request transfer percentages still
use their dedicated endpoints.

## Local Studio artwork

With an administrator session, send raw JPEG, PNG or WebP bytes to
`PUT /api/studio/title/artwork?id=m:7&kind=poster`. Valid kinds are `poster`,
`fanart` (backdrop), `logo` (clearlogo) and `season` (include `season=1`
or `season=0` for specials). The limit is 16 MiB, 24 megapixels and 16,384
pixels per side. The server validates the image, chooses the filename and
replaces that artwork in the mounted title folder. No provider ID is needed.
A successful response contains the saved file name, size and modification time.

## Studio maintenance

These routes require an administrator session. `GET /api/studio/metadata/health`
returns cached findings in `items`, the checked document count in `scannedNfos`
and a `pending` count. Results can be partial during indexing. Pass title
`ids` and `fixDeadThumbs` or `fillTmdbIds` to `POST /api/studio/hygiene/apply`
for targeted repairs. Omitting IDs selects all matching titles.
`POST /api/studio/hygiene/scan` explicitly inspects storage. Include its
`fingerprint` when applying storage cleanup to reject a changed candidate list.

For storage inspection and cleanup, append `?background=1` to either POST.
A 202 response includes the accepted job's `id`. Poll
`GET /api/studio/hygiene/progress` for `running`, `applying`, and the current
`progress` stage, folder or file, and counts (`done`, `total`). A zero total
means the count is unknown. On completion check `error` and the inspection
`report` or cleanup `result`, including any per-file errors. The server keeps
only the latest job in memory until another starts or popcornd restarts.
The endpoint returns `null` when empty or when `?active=1` excludes a finished job.

Jobs continue after disconnect with a 30-minute context deadline. Concurrent
storage requests and expired inspection fingerprints return 409. Background
cleanup rechecks the reviewed candidate folders before making changes.
The journal records request receipt, HTTP status, acceptance, progress every
30 seconds during work, and the final outcome under the same job ID.

`GET /api/v1/studio/exports` includes the maximum files per second in `rate`,
`lastSuccess` (Unix seconds, zero until recorded), and per-document `attempts`
and `due` (Unix seconds). Send either `{"rate":4}` (integer from 1 to 32)
or `{"syncNow":true}` to `POST /api/studio/exports/control`. A 202 response
acknowledges the setting or retry request. Poll the queue for completion.
When the NAS agent is configured the queue includes `agentState` with
value `connected` or `offline`.
Paused libraries and conflicted documents remain untouched by sync requests.

## Reviewing an export conflict

Open **Activity → NFO synchronization** in Studio or use
`GET /api/v1/studio/exports` with an administrator session. The response
lists paused library IDs in `paused` and outstanding files in `documents`.
Each file includes an ID, library, path, state and optional error message.
The queue reads from SQLite. It does not check the media folders.

With a Studio admin session, request `GET /api/v1/studio/title/export?id=m:7`
to read the current file. Display `disk` and `saved` as text, then POST to
the same URL with the returned `revision`, `fingerprint` and a `choice` of
`disk` to import the file or `saved` to publish the database copy. A stale
decision returns HTTP 409. Fetch both copies again before asking for a new
decision. This explicit review needs access to storage.
For an episode use `id=e:301` with its numeric media item ID. The review
decision returns the episode document. Reload the parent show to refresh
the episode list. Direct metadata PUT is restricted to movies and shows.

The existing admin library endpoint accepts a partial update such as
`PUT /api/admin/libraries/movies` with `{"pauseNfoExports":true}`.
Send `false` to resume queued exports. Omitting the field preserves the
current policy. See [the upgrade guide](METADATA.md) for its scope.

## Optional acquisition webhook signatures

Upgrade both services before enabling verification. Set the same independent
random secret in `POPCORN_WEBHOOK_SECRET` on popcornd first, then on
popcorn-fetch. Keep the existing acquisition token and use HTTPS across
untrusted networks. Without this setting the original bearer flow still works.

The sender includes `X-Popcorn-Delivery` and, when configured,
`X-Popcorn-Signature`. The latter is lowercase hex HMAC-SHA256 over the
delivery ID, one LF byte and the exact JSON request body. The receiver checks
the signed timestamp within five minutes and suppresses duplicate deliveries
in memory for up to ten minutes. Keep clocks synchronized.

Approval and monitoring notifications get up to three attempts for transport
errors, HTTP 408, 429 and 5xx within a 15-second deadline. Retries reuse the
delivery ID and body. A wanted poll reconciles missed notifications after a
restart. The reverse arrival callback has a separate persistent delivery ID.

## Studio episodes and season scans

In Studio, open a show in Library and select Episodes. Use Details & edit
to open an episode. With an admin session, read `GET /api/v1/studio/title?id=e:42`
using the episode item ID, then send the full `nfo` object to
`PUT /api/v1/studio/title/nfo?id=e:42&revision=0` using the returned revision.
The editor supports title, plot, air date (premiered), runtime in minutes,
directors and writers. Multi-episode documents are read-only.

Rescan season submits `POST /api/inbox/upkeep/season-scan` with the show's
Studio ID and numeric season, for example `{"id":"s:/media/TV/Lost","season":1}`.
Season zero selects specials. The server resolves paths from the index.
Dedicated season folders include new files. For episodes in the show root or
shared folders, only existing indexed paths for the selected season are checked.
The 202 response includes the running task. Follow its ID in
`GET /api/inbox/upkeep` or Studio Activity.

## Current playback

When capabilities include `activePlayback`, use a user session to read
`GET /api/v1/playback/active`. Each entry contains itemId, state, positionMs,
durationMs and an optional showTmdbId for episodes. Fetch the title and
cast with `GET /api/v1/items/{id}`. Results are limited to the caller's
active playback in accessible libraries, newest report first. A paused
session expires after five minutes, other sessions after one minute without a report. Live reports precede resume eligibility and are held in memory. The progress
handler also accepts the short state names `play` and `stop` used by doit.

## Administrator playback history

Studio → Activity → Playback uses `GET /api/v1/studio/playback` with an
administrator session. It lists up to 50 sessions across all accounts,
newest first. Search usernames and titles with `q`. When `more` is true,
pass the last session's numeric `id` as `before` to read the next page.

Each session includes the username, title, library ID, first and last report
times in UTC, state, position and duration in milliseconds, and completion
for that play. The last report time can precede the actual end of playback.
A stop, live session timeout or server restart ends a session. Concurrent
reports for the same account and item share a session. History starts when
the updated server receives playback reports. Manual changes and imported
watch history are excluded. Deleting the account or media item removes its
sessions.
