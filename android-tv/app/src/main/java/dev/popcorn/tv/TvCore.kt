package dev.popcorn.tv

import android.content.Context
import android.os.Build
import android.view.KeyEvent as AndroidKeyEvent
import androidx.compose.foundation.clickable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.unit.dp
import java.time.LocalTime
import java.time.format.DateTimeFormatter
import java.util.Locale

// Shared by the two Cinnamon editions. R8 can strip the other edition's UI.
internal val novaEdition = BuildConfig.BUILD_TYPE == "nova"
internal val nova = novaEdition && BuildConfig.MODERN_LAYOUT

private fun tone(classic: Long, modern: Long) = Color(if (nova) modern else classic)
val Bg = tone(0xFF050B0F, 0xFF100F19)
val SurfaceColor = tone(0xFF0C141A, 0xFF181622)
val Surface2 = tone(0xFF111B22, 0xFF242132)
val Surface3 = tone(0xFF19262E, 0xFF363044)
val Line = tone(0xFF2B3942, 0xFF473E53)
val TextColor = tone(0xFFF3F1EF, 0xFFFFF6ED)
val Muted = tone(0xFF99A5AD, 0xFFC1BBCC)
val Accent = tone(0xFFF47B35, 0xFFFF996F)
val AccentDim = tone(0xFFB95525, 0xFFBD5739)
val Teal = tone(0xFF42C7BD, 0xFF7DDCCF)
val Gold = tone(0xFFF28A2E, 0xFFFFCC80)
val ErrorRed = Color(0xFFFF6B6B)
val FocusGlow = Color(0xFFFFFFFF)
val CardShape = RoundedCornerShape(if (nova) 10.dp else 6.dp)
val TvPageMaxWidth = 1200.dp
val TvDetailMaxWidth = 880.dp

object PlayerOsdBridge {
    var handler: ((AndroidKeyEvent) -> Boolean)? = null

    fun dispatch(event: AndroidKeyEvent): Boolean = handler?.invoke(event) == true
}

object PlayerBackBridge {
    var handler: ((AndroidKeyEvent) -> Boolean)? = null

    fun dispatch(event: AndroidKeyEvent): Boolean = handler?.invoke(event) == true
}

object BrowseBackBridge {
    var handler: ((AndroidKeyEvent) -> Boolean)? = null
    private var consumeNextBackUp = false

    fun consumeNextBackUp() {
        consumeNextBackUp = true
    }

    fun dispatch(event: AndroidKeyEvent): Boolean {
        if (handler?.invoke(event) == true) return true
        if (
            consumeNextBackUp &&
            event.keyCode == AndroidKeyEvent.KEYCODE_BACK &&
            event.action == AndroidKeyEvent.ACTION_UP
        ) {
            consumeNextBackUp = false
            return true
        }
        return false
    }
}

fun isActivationKey(key: Key): Boolean {
    return key == Key.DirectionCenter || key == Key.Enter || key == Key.NumPadEnter
}

fun Modifier.tvActivate(onClick: () -> Unit): Modifier = onKeyEvent {
    if (it.type == KeyEventType.KeyUp && isActivationKey(it.key)) {
        onClick()
        true
    } else {
        false
    }
}.clickable(onClick = onClick)

fun fmtDuration(ms: Long): String {
    if (ms <= 0) return ""
    val total = (ms / 1000).toInt()
    val h = total / 3600
    val m = (total % 3600) / 60
    return if (h > 0) "${h}h ${m}m" else "${m}m"
}

fun fmtEndsAround(ms: Long): String {
    if (ms <= 0) return ""
    val endTime = LocalTime.now().plusSeconds(ms / 1000)
    return "Ends around ${endTime.format(DateTimeFormatter.ofPattern("HH:mm"))}"
}

fun fmtClock(ms: Long): String {
    val total = (ms / 1000).coerceAtLeast(0)
    val h = total / 3600
    val m = (total % 3600) / 60
    val s = total % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, s) else "%d:%02d".format(m, s)
}

// ── Playback progress helpers ──
//
// The server keeps the "completed" flag sticky (completed = MAX(old, new)) so a
// finished show stays "seen" even when you start re-watching it. That means we
// can't use the completed flag to decide whether to offer resume — a re-watch
// resets the position but leaves completed = true. Instead we look only at the
// saved position: near the end means finished, a meaningful mid-point means
// resume.

// progressFinished mirrors the server's isFinished and the player's
// progressCompleted: at/near the end of the file.
fun progressFinished(positionMs: Long, durationMs: Long): Boolean {
    if (durationMs <= 0 || positionMs <= 0) return false
    return durationMs - positionMs <= 90_000 || positionMs.toDouble() / durationMs.toDouble() >= 0.85
}

// progressResumable is true when there is a mid-file position worth resuming,
// regardless of the sticky completed flag.
fun progressResumable(positionMs: Long, durationMs: Long): Boolean {
    if (durationMs <= 0 || positionMs < 30_000) return false
    return !progressFinished(positionMs, durationMs)
}

fun resumeFraction(positionMs: Long, durationMs: Long): Float {
    if (durationMs <= 0) return 0f
    return (positionMs.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f)
}

// resumeFractionMap builds itemId -> watched fraction for everything currently
// resumable, used to draw the progress bar on posters.
fun resumeFractionMap(progress: List<PlaybackProgress>): Map<Long, Float> {
    val out = HashMap<Long, Float>()
    for (p in progress) {
        if (!progressResumable(p.positionMs, p.durationMs)) continue
        out[p.itemId] = resumeFraction(p.positionMs, p.durationMs)
    }
    return out
}

// Provides per-item resume fractions to poster cards without threading the map
// through every screen composable.
val LocalResumeProgress = compositionLocalOf { emptyMap<Long, Float>() }

// Recommendation exclusion keys ("item:<id>", "show:<library>:<title>") so a
// poster can mark what was set to Not Interested, the same way as above.
val LocalNotInterested = compositionLocalOf { emptySet<String>() }

// Shows with episodes added since the viewer last watched them, keyed like
// showKey ("<libraryId>\n<title lowercased>") with the count: the "N NEW"
// badge on show cards.
val LocalNewEpisodes = compositionLocalOf { emptyMap<String, Int>() }

fun newEpisodesKey(show: ShowSummary): String = "${show.libraryId}\n${show.title.lowercase()}"

fun notInterestedKey(item: PopItem): String? = if (item.kind == "movie") "item:${item.id}" else null

fun notInterestedKey(show: ShowSummary): String = "show:${show.libraryId.trim().lowercase()}:${show.title.trim().lowercase()}"

// Artwork width the server will generate for card-sized images (see
// internal/server/thumbs.go — requests snap up to the nearest bucket, 400 or
// 800, 1280). Source posters are routinely 1000x1500, so a shelf of cards
// otherwise pulls megabytes per row.
const val ArtworkCard = 400

// Full-screen backdrops. Originals are often 3840x2160: an 8MB+ bitmap to
// fetch and decode on a 32-bit TV box, evicting posters from the memory cache,
// and invisible as such behind the gradients they sit under.
const val ArtworkBackdrop = 1280

// Dimmed, blurred-looking page backgrounds (library grid) need even less.
const val ArtworkBackground = 800

fun imageUrl(session: Session?, itemId: Long, kind: String, version: Long = 0, width: Int = 0): String {
    if (session == null || itemId <= 0) return ""
    val params = buildList {
        if (version > 0) add("v=$version")
        if (width > 0) add("w=$width")
    }
    val suffix = if (params.isEmpty()) "" else "?" + params.joinToString("&")
    return "${session.server}/api/v1/items/$itemId/image/$kind$suffix"
}

fun avatarUrl(session: Session?): String {
    if (session == null || session.userId <= 0 || session.avatar.isBlank()) return ""
    return "${session.server}/api/users/${session.userId}/avatar?v=${session.avatar}"
}

fun actorImageUrl(session: Session?, thumb: String): String {
    val value = thumb.trim()
    if (value.isBlank()) return ""
    if (value.startsWith("http://") || value.startsWith("https://")) return value
    if (session != null && value.startsWith("/")) return "${session.server}$value"
    return ""
}

fun shieldDeviceName(model: String = Build.MODEL): String {
    val cleaned = model
        .trim()
        .replace(Regex("\\s+"), " ")
        .replace(Regex("(?i)\\bshield\\b"), "Shield")
    if (cleaned.isBlank()) return "Shield"
    return if (Regex("(?i)\\bshield\\b").containsMatchIn(cleaned)) cleaned else "Shield $cleaned"
}

fun playbackUrl(
    session: Session?,
    itemId: Long,
    bandwidthKbps: Int?,
    hlsSessionId: String?,
    startSeconds: Double,
    audioIndex: Int? = null,
    subtitleIndex: Int? = null,
): String {
    val server = session?.server.orEmpty()
    if (bandwidthKbps == null || hlsSessionId == null) {
        return "$server/api/v1/items/$itemId/stream"
    }
    val params = mutableListOf(
        "bandwidth=$bandwidthKbps",
        "start=${"%.3f".format(Locale.US, startSeconds)}",
    )
    if (audioIndex != null) params.add("audio=$audioIndex")
    if (subtitleIndex != null) params.add("subtitle=$subtitleIndex")
    return "$server/api/items/$itemId/hls/$hlsSessionId/index.m3u8?${params.joinToString("&")}"
}

fun trailerUrl(session: Session?, itemId: Long): String {
    return "${session?.server.orEmpty()}/api/items/$itemId/trailer"
}

fun themeUrl(session: Session?, libraryId: String, showTitle: String): String {
    val server = session?.server.orEmpty()
    return "$server/api/tv/theme?libraryId=${urlEncode(libraryId)}&showTitle=${urlEncode(showTitle)}&stream=1"
}


private fun urlEncode(value: String): String = java.net.URLEncoder.encode(value, "UTF-8")

fun dp(context: Context, value: Int): Int = (value * context.resources.displayMetrics.density).toInt()

// Alphabet rail letters, exactly as the server buckets them
// (media.alphabetLetter on media.sortKey): the first character of the sort
// key if it is a-z, otherwise "#". Using the grid's own sort key keeps rail
// letters and grid order in step — German articles are not stripped there,
// so "Das Boot" sorts and files under D.
fun alphabetRailLetter(title: String, sortTitle: String): String {
    var key = sortTitle.ifBlank { title }.trim().lowercase()
    if (sortTitle.isBlank()) {
        for (prefix in listOf("the ", "a ", "an ")) key = key.removePrefix(prefix)
    }
    val ch = key.firstOrNull() ?: return "#"
    return if (ch in 'a'..'z') ch.uppercaseChar().toString() else "#"
}
