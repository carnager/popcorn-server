# Deploying popcornd and Cinnamon

Install `popcornd` on the host that owns the SQLite database and can access
the media. Keep the database and thumbnail cache on local storage. Open the
server URL to use the bundled Cinnamon web client and Studio. Install the
Cinnamon phone and TV clients separately and connect them to that same URL.
Use `GET /api/v1/capabilities` to identify the running server independently
of the installed client version.

Before upgrading, stop the server and back up the database together with its
WAL files, or use SQLite's online backup facility. Run a full library scan
after upgrading to index missing show IDs and source ratings. Unreadable
sidecars are retried on later scans. Inspect pending exports in Studio before
downgrading. Keep a database backup even when NFO files are up to date.
Only SQLite contains accounts, history, pending edits and delivery receipts.

Upgrade the server before popcorn-fetch so delivery retries can use the
server's receipt records. Older acquisition clients remain supported.

## Release Bundle

Build a release bundle from the repo root:

```sh
scripts/release
```

For a server/desktop-only bundle that does not require Android tooling:

```sh
scripts/release --server
```

Use `--phone` or `--androidtv` to build just one Android app. Component flags
can be combined; without any component flags the script builds everything.

Use `scripts/release --help` for all build flags.

Android builds use the checked-in Gradle wrapper at `android-tv/gradlew`.
The release and check scripts automatically select `/usr/lib/jvm/java-21-openjdk`
when `JAVA_HOME` is unset. Keep using Java 21 for Android builds; Java 26
currently trips Android's JDK image transform during APK builds.

The Android TV release APK plays through libmpv (`dev.jdtech.mpv:libmpv`) by
default, with ExoPlayer/media3 selectable as a fallback in the user menu
("Player engine"). Native libraries are limited to `armeabi-v7a`: both the
Shield and the Google TV Streamer run a 32-bit userspace (`ro.zygote=zygote32`,
empty `abilist64`), so a 64-bit `.so` can never load there. The build uses
release shrinking/R8. `scripts/release` fails if the TV APK accidentally
contains a different native ABI set.

The script writes everything to:

```text
dist/<git-version>/
```

The Android version defaults are:

- `versionCode`: `date -u +%s / 60`
- `versionName`: `<git-version>`

Override them only when needed:

```sh
POPCORN_ANDROID_VERSION_CODE=29676778 \
POPCORN_ANDROID_VERSION_NAME=v0.1.0-39-g6ce8f7d-dirty \
scripts/release
```

## Cinnamon Nova on Google TV

Nova uses the Cinnamon TV app module, player, remote protocol and server API.
It installs as `dev.popcorn.tv.nova` with its own preferences and login. The
local build is optimized with R8 and signed with the Android debug key. Use
the same key for subsequent installs to retain the session.

From the repository root with JDK 21 selected, build and install on a paired
Streamer using its ADB serial.

```sh
cd android-tv
./gradlew :app:assembleNova :app:testNovaUnitTest
adb -s "$STREAMER_SERIAL" install -r app/build/outputs/apk/nova/app-nova.apk
```

Nova defaults to the classic Cinnamon layout with a compact Caramel toolbar
and illustrated History rows. Press Up from a Caramel tab to reach Search.
To build the alternate poster wall and Home layout, add `-PnovaModern=true`
to the Gradle command. Both layouts use the same Nova package and preferences.

Open Cinnamon Nova and sign in manually or pair with Cinnamon Remote.
The server may advertise the production TV APK. Nova checks the downloaded
package name before starting the installer. Use the command above for Nova
updates when the server publishes only Cinnamon.

## Android Release Signing

Android release builds require a real signing key. Debug keys are not used for
release APKs.

By default Gradle and `scripts/release` read:

```text
~/.local/android/release-keys/popcorn.properties
```

with these keys:

```text
POPCORN_ANDROID_STORE_FILE=/home/user/.local/android/release-keys/release.keystore
POPCORN_ANDROID_STORE_PASSWORD=...
POPCORN_ANDROID_KEY_ALIAS=popcorn
POPCORN_ANDROID_KEY_PASSWORD=...
```

You can override the properties file with
`POPCORN_ANDROID_SIGNING_PROPERTIES=/path/to/signing.properties`, or set the
four `POPCORN_ANDROID_*` signing variables directly in the environment.

The keystore and properties file must stay out of git.

## Release File Names

The release script always creates:

```text
dist/<git-version>/popcornd
dist/<git-version>/popcorn-mpv
dist/<git-version>/config.example.toml
dist/<git-version>/config.package.toml
dist/<git-version>/popcornd.service
dist/<git-version>/popcorn.sysusers
dist/<git-version>/popcorn.tmpfiles
dist/<git-version>/PKGBUILD
dist/<git-version>/ARCH.md
dist/<git-version>/SHA256SUMS
```

Full Android releases also create:

```text
dist/<git-version>/popcorn-tv-<git-version>.apk
dist/<git-version>/popcorn-companion-<git-version>.apk
```

Example:

```text
dist/v0.1.0-39-g6ce8f7d-dirty/popcorn-tv-v0.1.0-39-g6ce8f7d-dirty.apk
dist/v0.1.0-39-g6ce8f7d-dirty/popcorn-companion-v0.1.0-39-g6ce8f7d-dirty.apk
```

## Arch Package

Build and install from the checkout:

```sh
cd packaging/arch
makepkg -si
sudoedit /etc/popcorn/config.toml
sudo systemctl enable --now popcornd
```

The package installs:

```text
/usr/bin/popcornd
/usr/bin/popcorn-mpv
/etc/popcorn/config.toml
/usr/lib/systemd/system/popcornd.service
```

## APK Updates

By default, `scripts/release` only builds APKs and prints the local paths.

Upload APKs manually in the web admin settings, App Updates section:

- Android TV: upload `dist/<git-version>/popcorn-tv-<git-version>.apk`
- Phone Companion: upload `dist/<git-version>/popcorn-companion-<git-version>.apk`

Or publish APKs from the command line through the same admin upload API:

```sh
POPCORN_UPLOAD_SERVER=https://popcorn.example \
POPCORN_UPLOAD_USER=admin \
POPCORN_UPLOAD_PASSWORD='...' \
scripts/upload-app-update tv dist/<git-version>/popcorn-tv-<git-version>.apk "release notes"

POPCORN_UPLOAD_SERVER=https://popcorn.example \
POPCORN_UPLOAD_USER=admin \
POPCORN_UPLOAD_PASSWORD='...' \
scripts/upload-app-update companion dist/<git-version>/popcorn-companion-<git-version>.apk "release notes"
```

Set `POPCORN_RELEASE_UPLOAD=1` while running `scripts/release` to upload both
APKs automatically after the build:

```sh
POPCORN_RELEASE_UPLOAD=1 \
POPCORN_UPLOAD_SERVER=https://popcorn.example \
POPCORN_UPLOAD_USER=admin \
POPCORN_UPLOAD_PASSWORD='...' \
POPCORN_RELEASE_NOTES='Short release notes' \
JAVA_HOME=/usr/lib/jvm/java-21-openjdk scripts/release
```

For convenience, setting `POPCORN_UPLOAD_SERVER` without
`POPCORN_RELEASE_UPLOAD` also enables upload. Set `POPCORN_RELEASE_UPLOAD=0`
to force build-only mode.

Use app-specific notes if needed:

```sh
POPCORN_RELEASE_UPLOAD=1 \
POPCORN_TV_RELEASE_NOTES='TV changes' \
POPCORN_COMPANION_RELEASE_NOTES='Phone changes' \
POPCORN_UPLOAD_SERVER=https://popcorn.example \
POPCORN_UPLOAD_USER=admin \
POPCORN_UPLOAD_PASSWORD='...' \
scripts/release
```

On the server, uploaded APKs are stored next to the database under:

```text
<database-dir>/updates/
```

For the `gemenon` deployment this is:

```text
/home/carnager/.local/share/popcorn/updates/
```

This directory is storage for the web admin upload handler only. Do not copy
APKs there manually as a release step. A copied file will not be offered to
clients unless an app update record/config entry also points at it.

Uploaded APKs are renamed by the server to:

```text
popcorn-tv-<versionCode>.apk
popcorn-companion-<versionCode>.apk
```

The upload handler also writes the active update metadata back into:

```text
/home/carnager/.config/popcorn/popcornd.toml
```

Clients discover updates through:

```text
/api/app/tv/update?versionCode=<installed-code>
/api/app/companion/update?versionCode=<installed-code>
```

The TV app checks on startup/resume and periodically. The phone companion checks
on startup and periodically, and opens the update dialog once for each newly
published version.

## Server Deployment On Gemenon

The user service runs:

```text
/usr/bin/popcornd -config /home/carnager/.config/popcorn/popcornd.toml
```

Runtime paths:

```text
config:   /home/carnager/.config/popcorn/popcornd.toml
database: /home/carnager/.local/share/popcorn/database.db
updates:  /home/carnager/.local/share/popcorn/updates/
service:  /home/carnager/.config/systemd/user/popcornd.service
binary:   /usr/bin/popcornd
```

After upgrading the system package `popcorn-media`, restart the user service
and verify the running executable.

```sh
ssh gemenon 'set -e
systemctl --user restart popcornd
sleep 1
readlink /proc/$(systemctl --user show popcornd -p MainPID --value)/exe
systemctl --user --no-pager --full status popcornd | sed -n "1,12p"'
```

Check logs:

```sh
ssh gemenon 'journalctl --user -u popcornd -n 80 --no-pager'
```
