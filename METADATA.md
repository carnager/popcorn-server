# Upgrading and recovering popcornd

SQLite holds the current Studio metadata, watch history, account data and
pending movie, show and episode NFO exports. Keep it on reliable local storage.
Cinnamon can be closed while the server writes the files. A separate NAS
helper is optional.

## Before the first upgrade

1. Stop popcornd and keep the previous binary and configuration. Identify
   the configured database path. Store backups in a private directory on
   another volume. The database contains credentials and personal data.
2. Use the SQLite backup command to capture a consistent database. Supply
   real paths and choose a new destination for every backup. With WAL
   enabled, copying a live main file alone can lose transactions.

   ```sh
   umask 077
   sqlite3 /path/to/popcorn.db ".backup '/backup/pre-upgrade.db'"
   sqlite3 /backup/pre-upgrade.db 'PRAGMA quick_check;'
   ```

   Expect `ok`. Test opening a copy with the matching server version in
   isolation, without writable production media or outbound integrations.
   Keep the configuration and any separate popcorn-fetch state alongside
   the backup. Schedule regular backups after upgrading.
3. Start the new popcornd with the media mounted. Run a full library scan
   once for existing installations. It fills in series IDs and ratings and
   queues Studio inventories. A completed scan can still have outstanding
   background work. Opening an unindexed detail can read the original NFO.
4. Upgrade popcorn-fetch after the server. Check that the release path it
   sends is visible directly under a configured Inbox folder on popcornd.
   Enable [webhook signatures](API.md#optional-acquisition-webhook-signatures)
   only when both services support them. The [watcher](packaging/popcorn-watch.md)
   is independent.

## Inspecting work

Run these read-only queries against the upgraded database.

```sql
SELECT count(*) AS inventory_remaining FROM studio_inventory_queue;
SELECT state, count(*) FROM studio_metadata GROUP BY state;
SELECT title_id, revision, attempts, message
FROM studio_metadata WHERE state <> 'synced';
```

A successful Studio save commits the edit locally. Pending exports retry
after storage reconnects. For conflicts, open the title in Studio and compare
both versions before choosing one. Episode conflicts appear beside the episode
in Files & Episodes. Check moved or missing paths first. A show rescrape
commits each document independently. If a later episode fails, earlier changes
remain saved. Review the error and preview again before retrying.

## Pausing exports for one library

In Cinnamon Studio, edit the library under Settings and select **Pause NFO
exports**. For a file-configured library set `pauseNfoExports = true` in its
TOML entry. Libraries saved through Studio take precedence over file settings.
The default is off. A write already in progress may finish.

While paused, edited documents remain in SQLite. The queries above count
them as pending. The API reports `paused` and the worker skips the library.
Resume by clearing the switch. The latest saved version for each document
will be checked against the file on disk before publishing. Resolve conflicts
and drain pending exports before moving a show or deleting managed titles.

This setting covers metadata export. It does not make the entire library
read-only. New imports can create files. Explicit storage inspections, backups,
artwork, actor downloads and missing-asset checks still access the filesystem.
Provider rescrapes and ratings refreshes still need their data providers.

## Metadata health and file synchronization

In Studio, open **Maintenance → Metadata health**. popcornd checks saved XML
in small batches, including after an import or edit. The report counts stored
documents, including multi-episode files, and shows how many are still pending.
It cannot discover a file that has never been imported. Reading this report
works offline. It flags structural problems, missing titles, legacy actor links
and missing or shared movie and show IDs. Two editions can share an ID.

Filter before confirming repairs. They apply to all matching titles, including
those beyond the first page. Provider lookups need network access. Saved
changes enter the same export queue as editor changes. For leftover release
notes, artwork and old actor folders, use **Storage cleanup**. Inspection
and cleanup access mounted storage. Only removed release NFOs are archived.

Open **Activity → NFO synchronization** to review retries and conflicts.
The server stores the global speed limit in SQLite (1–32 files per second,
default 32). **Sync now** makes pending retries eligible immediately. It
keeps the speed limit, library pauses and conflict checks. Ordinary mounted
exports need no extra setup. An [optional persistent NAS agent](packaging/popcorn-watch.md#persistent-nas-agent)
can publish files directly on the storage host.

## Restore or rollback

Stop the server. Preserve the current database, any matching WAL and SHM
files and the configuration together in a separate directory. Restore a
verified backup into a clean directory under the service account, with no
leftover WAL or SHM files. Restore matching configuration, library IDs and
paths. Start with the matching binary and verify account access, item
counts, watch history and pending exports before enabling other writers.
Inspect conflicts if files changed since the backup.

Before a downgrade, drain exports and resolve conflicts or preserve a backup
of the upgraded database so that version can resume them later. A pre-upgrade
backup loses subsequent changes. Rebuilding from NFOs recovers only exported
fields and cannot recover accounts, viewing history or queued changes.
