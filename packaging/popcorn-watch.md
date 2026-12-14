# popcorn-watch

`popcorn-watch` runs on the storage host (e.g. TrueNAS SCALE) and watches the
media datasets with local filesystem events (`inotify`). When something changes
it tells the popcorn server to incrementally scan only the directory that
changed — no polling of a network mount, so new files appear within seconds
regardless of library size.

```
storage host (local fs events)              popcorn server
  popcorn-watch ──debounce──► POST /api/scan/path ──► scan just that folder
```

For batched notifications and NFO writes over one connection, see the
[persistent NAS agent](#persistent-nas-agent).

## Configuration

For a single library, create a `scan` token with the [popcornd API](../API.md)
and set `POPCORN_WATCH_TOKEN` in the watcher environment. This replaces the
admin username and password. Run a separate watcher for each library scope.
The existing username/password login remains available for older servers.

Flags (or the matching environment variables):

| flag         | env                       | description                                                        |
|--------------|---------------------------|--------------------------------------------------------------------|
| `-token` | `POPCORN_WATCH_TOKEN` | Library-scoped scan credential |
| `-server`    | `POPCORN_WATCH_SERVER`    | popcorn base URL, e.g. `http://gemenon:8097`                        |
| `-user`      | `POPCORN_WATCH_USER`      | popcorn **admin** username                                          |
| `-password`  | `POPCORN_WATCH_PASSWORD`  | popcorn admin password                                             |
| `-watch`     | `POPCORN_WATCH_DIRS`      | comma-separated **local** directories to watch                     |
| `-map`       | `POPCORN_WATCH_MAP`       | comma-separated `local=popcorn` path-prefix maps                   |
| `-debounce`  | `POPCORN_WATCH_DEBOUNCE`  | coalesce window (default `2s`)                                      |

`-map` translates the local path the watcher sees into the path the popcorn
server uses for its libraries. Example: the dataset is `/mnt/tank/media/movies`
on TrueNAS but popcorn's library `path` is `/nas/movies`, so:

```
-map "/mnt/tank/media/movies=/nas/movies,/mnt/tank/media/tv=/nas/tv"
```

If the watcher and server see identical paths, omit `-map`.

## Running on TrueNAS SCALE (Docker / custom app)

> TrueNAS SCALE mounts `/usr` (and `/usr/local/bin`) **read-only**, so keep the
> binary on a **dataset** (e.g. `/mnt/<pool>/.../popcorn-watch`, `chmod +x` it),
> not in `/usr/local/bin`. From there you can run it via a host systemd unit if
> `/etc/systemd/system` is writable on your install (point `ExecStart` at the
> dataset path — see the systemd section), or via a container/app for the most
> upgrade-safe setup. The static build runs as-is from `scratch`/`alpine` too.

A minimal compose service (bind-mount the datasets **read-only**). The watch
dirs use the in-container paths, and `-map` translates those to popcorn's paths:

```yaml
services:
  popcorn-watch:
    image: golang:1-alpine        # or any image containing the static binary
    command: /popcorn-watch
    restart: unless-stopped
    environment:
      POPCORN_WATCH_SERVER: http://gemenon:8097
      POPCORN_WATCH_USER: admin
      POPCORN_WATCH_PASSWORD: "..."
      POPCORN_WATCH_DIRS: /media/movies,/media/tv
      POPCORN_WATCH_MAP: /media/movies=/nas/movies,/media/tv=/nas/tv
    volumes:
      - /host/popcorn-watch:/popcorn-watch:ro   # the built binary
      - /mnt/tank/media/movies:/media/movies:ro
      - /mnt/tank/media/tv:/media/tv:ro
```

`inotify` events propagate through Linux bind mounts, so watching `/media/...`
inside the container sees host writes. Note the `-map` here translates the
in-container path to the popcorn library path.

## Running as a systemd service

Works on a generic Linux host and on TrueNAS SCALE when `/etc/systemd/system` is
writable — keep the binary on a dataset and point `ExecStart` at it (do not copy
to the read-only `/usr/local/bin`). On SCALE, `/etc/systemd` may be cleared by a
major OS upgrade; re-add the unit if so.

IMPORTANT: systemd's `Environment=` splits on whitespace, so any value that
contains a space (e.g. a path like `.../TV Shows`) MUST be wrapped in double
quotes around the whole `KEY=value`, or it gets truncated at the space.

```ini
[Unit]
Description=popcorn filesystem watcher
After=network-online.target

[Service]
ExecStart=/mnt/pool/apps/popcorn-watch   # a dataset path; /usr/local/bin is read-only on SCALE
Environment=POPCORN_WATCH_SERVER=http://gemenon:8097
Environment=POPCORN_WATCH_USER=admin
Environment=POPCORN_WATCH_PASSWORD=...
# Quote values that contain spaces (whole KEY=value inside the quotes):
Environment="POPCORN_WATCH_DIRS=/mnt/tank/media/movies,/mnt/tank/media/TV Shows"
Environment="POPCORN_WATCH_MAP=/mnt/tank/media/movies=/nas/movies,/mnt/tank/media/TV Shows=/nas/tv"
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

## Note on inotify watch limits

One watch is used per directory. Large libraries can exceed the kernel default
(`fs.inotify.max_user_watches`, often 8192). Raise it if the watcher logs
"no space left on device" when adding watches:

```
sysctl -w fs.inotify.max_user_watches=524288
```

## Optional sidecar inventory

Add `-inventory` to send NFO and artwork names for up to 64 changed
directories per batch. The watcher lists files locally and includes the
directory modification timestamp. It sends no file contents. The server
checks that the directory version matches before using the hint to skip
lookups for absent files. Oversized, stale and incomplete batches fall back
to normal mounted storage. The server still checks files it opens and owns
all metadata decisions, playback and decisions about removals.

## Persistent NAS agent

This optional mode connects from popcorn-watch to popcornd on its existing
HTTP(S) port at `/api/agent/v1`. No listener is required on the NAS. A
WebSocket carries a mutually authenticated TLS 1.3 connection. Separate
streams handle batched scan notifications with optional inventory hints
and checked NFO exports. The server still owns the queue and conflict
decisions. Use one watcher for all configured roots. Only one agent session
is active per server. A new authenticated session replaces the old one.

### Pair the two services

Run the following separately on both machines as the service account.
Keep each private key on its own host. Use an empty, persistent directory
with permissions restricted to that account.

```sh
umask 077
mkdir -p "$HOME/.config/popcorn-agent"
cd "$HOME/.config/popcorn-agent"
openssl req -x509 -newkey ed25519 -nodes -days 1095 \
  -subj /CN=popcorn-agent -addext subjectAltName=DNS:popcorn-agent \
  -addext basicConstraints=critical,CA:FALSE \
  -keyout key.pem -out cert.pem
openssl x509 -in cert.pem -noout -fingerprint -sha256 -enddate
```

Transfer each public cert.pem securely to the other host as peer.pem.
Verify fingerprints. Renew before expiration by replacing the certificates
and peer copies together, then restarting both services. To revoke access,
disable the agent on the server and restart it.

Create libraries.json in both directories using matching library IDs.
For example, the server might use

```json
{"movies":"/nas/movies","tv_shows":"/nas/tv"}
```

The watcher uses its local paths to the same content.

```json
{"movies":"/mnt/pool/movies","tv_shows":"/mnt/pool/tv"}
```

Set `POPCORN_AGENT_DIR` on popcornd to the absolute configuration directory
and restart it. The paths must match the configured library roots. On the
NAS run the watcher as the media owner, for example

```sh
popcorn-watch -server http://gemenon:8097 -inventory \
  -agent-dir "$HOME/.config/popcorn-agent"
```

Agent mode replaces the watch paths, path maps and login options. Remove
old login credentials from the active service. Keep the server mount for
library scans, playback, conflict review and other file operations.

### Operations and rollback

Check **Studio → Activity → NFO synchronization** for connection status.
The watcher reconnects automatically with delays up to 30 seconds. On
reconnect popcornd retries queued exports for enabled agent libraries.
Paused libraries and unresolved conflicts stay untouched. Each write
compares the old digest, records intent in SQLite, then stages and rechecks
on the NAS. Replaying a completed write skips uploading identical content.
The agent uses the same 32 MiB limit and hard-link requirement for new files
as the SSH publisher.

Agent libraries take precedence over SSH and mounted exports, even during
an outage. To roll back, restore the previous watcher settings and remove
`POPCORN_AGENT_DIR` from popcornd, then restart both services. A configured
SSH mapping resumes for those libraries. Otherwise exports use the mount.
Review the queue after changing backends.

## Optional NFO publication

By default popcornd writes NFOs through the mount. To try NAS-local
publication, install the matching popcorn-watch binary on the NAS. This
mode runs once per SSH request, independently of the inventory watcher.
It needs no extra listening port. Imports, playback, conflict review and
storage cleanup still need the mount.

Use a separate SSH key and host alias for each library. Give the NAS account
write access only where needed. Restrict its key in authorized_keys to the
corresponding root, replacing the example path and public key.

```text
restrict,command="/usr/local/bin/popcorn-watch -nfo-root /media/movies" ssh-ed25519 PUBLIC_KEY
```

Configure the alias in the popcornd service account's SSH config with the NAS
host, user, IdentityFile and IdentitiesOnly yes. Verify the host key and add
it to known_hosts first. Batch mode uses strict host key checking. Set the
library ID to alias mapping in the popcornd user service override, for example

```ini
[Service]
Environment='POPCORN_NFO_HELPERS={"movies":"nas-movies"}'
```

Restart popcornd after changing the mapping. Each export checks the media
and destination under the configured root. The helper compares file hashes,
stages changed content in the destination directory and rechecks before
publication. The limit is 32 MiB per NFO. New files require hard link support.
A failed connection leaves the revision queued. There is no automatic switch
to the mount after an uncertain write. Remove the mapping and restart to
resume mounted exports. Benchmark both modes on your own storage. SSH
connection setup can dominate small writes.
