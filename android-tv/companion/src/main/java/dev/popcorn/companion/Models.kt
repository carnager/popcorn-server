package dev.popcorn.companion

import dev.popcorn.api.TvTarget

import dev.popcorn.api.Requests

data class Session(
    val server: String,
    val token: String,
    val username: String = "",
    val isAdmin: Boolean = false,
    val userId: Long = 0,
    val avatar: String = "",
    val displayName: String = "",
    val metadataLanguage: String = "",
)
data class Library(val id: String, val name: String, val type: String)
data class Device(val id: String, val name: String, val kind: String, val lastSeenAt: String = "") {
    // The TV polls every two seconds. Allow a few missed polls and small clock differences.
    fun offline(now: java.time.Instant = java.time.Instant.now()): Boolean {
        val seen = runCatching { java.time.Instant.parse(lastSeenAt.replace(' ', 'T').let {
            if (it.endsWith("Z")) it else it + "Z"
        }) }.getOrNull() ?: return false
        return seen.isBefore(now.minusSeconds(30))
    }
}
data class PlayerState(val itemId: Long, val title: String, val state: String, val positionMs: Long, val durationMs: Long)
data class PlaybackProgress(val itemId: Long, val positionMs: Long, val durationMs: Long, val completed: Boolean)
data class ShowProgress(val libraryId: String, val showTitle: String, val episodeCount: Int, val completedCount: Int, val completed: Boolean)
data class Watchlist(val items: List<PopItem>, val shows: List<ShowSummary>)
data class Recommendation(val key: String, val reason: String, val source: String, val item: PopItem?, val show: ShowSummary?)
data class RecommendationExclusion(
    val key: String,
    val kind: String,
    val item: PopItem?,
    val show: ShowSummary?,
    val path: String,
    val sizeBytes: Long,
)
data class WatchHistoryEntry(
    val id: String,
    val item: PopItem?,
    val kind: String,
    val title: String,
    val subtitle: String,
    val year: Int,
    val watchedAt: String,
    val source: String,
)
data class WatchHistory(val items: List<WatchHistoryEntry>, val source: String, val traktLinked: Boolean)
// A home shelf as composed by the server. The client switches on layout, never
// on type, so section types added server-side render without an app change and
// unknown layouts are skipped.
data class HomeSection(
    val id: String,
    val type: String,
    val layout: String,
    val kind: String,
    val title: String,
    val subtitle: String,
    val more: String,
    val items: List<PopItem>,
    val shows: List<ShowSummary>,
    val entries: List<Recommendation>,
)

data class HomeContent(
    val libraries: List<Library>,
    val sections: List<HomeSection>,
    // The raw sections array, kept verbatim so the offline cache replays the
    // payload through the same parser instead of a second serializer.
    val sectionsJson: String,
    val progress: List<PlaybackProgress>,
    val showProgress: List<ShowProgress>,
    val watchlist: Watchlist,
    val excludedRecommendationKeys: Set<String>,
) {
    val resume: Map<Long, Float>
        get() = progress
            .filter { !it.completed && it.durationMs > 0 && it.positionMs > 0 }
            .associate { it.itemId to resumeFraction(it.positionMs, it.durationMs) }
}
data class AppUpdateInfo(
    val configured: Boolean,
    val available: Boolean,
    val versionCode: Int,
    val versionName: String,
    val notes: String,
    val apkUrl: String,
    val sha256: String,
    val sizeBytes: Long,
    val error: String,
)

enum class PlaybackTarget { Shield, Phone }
enum class MediaPreference { Unwatched, Seen, NotInterested }

data class PhonePlaybackState(
    val item: PopItem? = null,
    val state: String = "idle",
    val positionMs: Long = 0,
    val durationMs: Long = 0,
    val bandwidthKbps: Int? = null,
)

data class PlaybackPlan(
    val planId: String,
    val mode: String,
    val playable: Boolean,
    val url: String,
    val sessionId: String,
    val startPositionMs: Long,
    val durationMs: Long,
    val selectedAudioIndex: Int?,
    val selectedSubtitleIndex: Int?,
) {
    val usesHls: Boolean get() = mode != "direct"
}

// Mirrors progressFinished/progressResumable in the TV app (TvCore.kt) and the
// server's isFinished. The completed flag can't decide this on its own: a
// re-watch resets the position but leaves completed = true, so only the saved
// position is consulted — near the end means finished, a meaningful mid-point
// means offer to resume.
fun progressFinished(positionMs: Long, durationMs: Long): Boolean {
    if (durationMs <= 0 || positionMs <= 0) return false
    return durationMs - positionMs <= 90_000 || positionMs.toDouble() / durationMs.toDouble() >= 0.85
}

fun progressResumable(positionMs: Long, durationMs: Long): Boolean {
    if (durationMs <= 0 || positionMs < 30_000) return false
    return !progressFinished(positionMs, durationMs)
}

fun resumeFraction(positionMs: Long, durationMs: Long): Float {
    if (durationMs <= 0) return 0f
    return (positionMs.toFloat() / durationMs.toFloat()).coerceIn(0f, 1f)
}

fun PlayerState.isActivePlayback(): Boolean {
    val normalized = state.lowercase()
    return itemId > 0 && normalized != "idle" && normalized != "stopped"
}

data class PopItem(
    val id: Long,
    val libraryId: String,
    val kind: String,
    val title: String,
    val year: Int,
    val durationMs: Long,
    val posterMtimeUnix: Long,
    val backdropMtimeUnix: Long,
    val overview: String,
    val genres: String,
    val rating: Double,
    val imdbId: String,
    val tmdbId: String,
    val showTitle: String,
    val seasonNumber: Int,
    val episodeNumber: Int,
    val episodeTitle: String,
    val actors: List<Actor> = emptyList(),
    val originalTitle: String = "",
    val videoCodec: String = "",
    val audioCodec: String = "",
    val tvdbId: String = "",
    val width: Int = 0,
    val height: Int = 0,
    val posterPath: String = "",
    val backdropPath: String = "",
    val tagline: String = "",
    val officialRating: String = "",
    val tags: String = "",
    val studios: String = "",
    val directors: String = "",
    val writers: String = "",
    val countries: String = "",
    val premiered: String = "",
)

data class Actor(val name: String, val role: String, val thumb: String)
data class ActorInfo(
    val biography: String,
    val birthday: String,
    val placeOfBirth: String,
    val knownForDepartment: String,
)
data class ActorDetail(
    val actor: Actor,
    val info: ActorInfo,
    val profileUrl: String,
    val movies: List<PopItem>,
    val shows: List<ShowSummary>,
)
data class SidecarStatus(val trailer: Boolean = false, val theme: Boolean = false)

data class ShowSummary(
    val libraryId: String,
    val title: String,
    val episodeCount: Int,
    val seasonCount: Int,
    val posterItemId: Long,
    val posterMtimeUnix: Long,
    val overview: String,
    val genres: String,
    val rating: Double,
    val year: Int = 0,
    val endYear: Int = 0,
    val backdropItemId: Long = 0,
    val backdropMtimeUnix: Long = 0,
    val tmdbId: String = "",
)

// yearsLabel renders a show's run as "2019" or "2009–2012"; empty when unknown.
fun ShowSummary.yearsLabel(): String = when {
    year <= 0 -> ""
    endYear > year -> "$year–$endYear"
    else -> "$year"
}

data class LibraryFilters(
    val genre: String = "",
    val minRating: Double = 0.0,
    val sort: String = "",
    val seenStatus: String = "",
    val decades: String = "",
)

// Whether a library view should reserve the gutter for the alphabet rail.
// This has to be answerable before the alphabet itself arrives: deciding from
// the loaded list instead re-flows the grid mid-load (three columns across,
// then two) as the widened padding squeezes out an adaptive column. The
// condition mirrors the one MainActivity uses to decide whether to request an
// alphabet at all, so it is known from the first frame.
fun LibraryFilters.reservesAlphabetRail(): Boolean =
    sort.isBlank() && seenStatus.isBlank() && minRating <= 0

data class AlphabetEntry(
    val letter: String,
    val offset: Int,
    val count: Int,
)

data class ExternalRatings(
    val imdbId: String,
    val tmdbId: String,
    val imdbRating: Double,
    val tmdbRating: Double,
    val rottenTomatoesRating: Int,
    val metacriticRating: Int,
)

data class SeasonSummary(
    val libraryId: String,
    val showTitle: String,
    val seasonNumber: Int,
    val title: String,
    val episodeCount: Int,
    val posterItemId: Long,
    val posterMtimeUnix: Long,
    val overview: String,
)

data class ScannedQr(val type: String, val server: String = "", val code: String = "", val callback: String = "")
data class BandwidthOption(val label: String, val kbps: Int?)

val BandwidthOptions = listOf(
    BandwidthOption("Direct", null),
    BandwidthOption("1.5 mbit", 1500),
    BandwidthOption("3 mbit", 3000),
    BandwidthOption("5 mbit", 5000),
    BandwidthOption("8 mbit", 8000),
    BandwidthOption("10 mbit", 10000),
    BandwidthOption("15 mbit", 15000),
)

data class StreamInfo(
    val index: Int,
    val type: String,
    val codec: String,
    val language: String,
    val title: String,
    val default: Boolean,
    val forced: Boolean,
) {
    // Track titles usually already name the language ("German", "Deutsch
    // 5.1"), so a naive title + language + codec join reads "German · GER ·
    // eac3". Drop any part the earlier ones already say.
    fun label(): String {
        val parts = mutableListOf<String>()
        if (title.isNotBlank()) parts.add(title.trim())
        val lang = language.trim()
        if (lang.isNotBlank() && parts.none { it.contains(lang, ignoreCase = true) }) parts.add(lang.uppercase())
        val audioCodec = codec.trim()
        if (audioCodec.isNotBlank() && parts.none { it.contains(audioCodec, ignoreCase = true) }) parts.add(audioCodec.uppercase())
        if (forced) parts.add("forced")
        return parts.joinToString(" · ").ifBlank { "Track $index" }
    }
}

// Native Caramel cards and upcoming airings use the same presentation model.
data class TraktEntry(
    val kind: String,
    val title: String,
    val year: Int,
    val showTitle: String,
    val season: Int,
    val episode: Int,
    val imdbId: String,
    val tmdbId: Int,
    val posterUrl: String,
    val overview: String,
    val rating: Double,
    val imdbRating: Double,
    val rottenTomatoes: Int,
    val runtime: Int,
    val genres: String,
    val listedAt: String,
    val watchedAt: String,
    val airedAt: String,
    val inLibrary: Boolean,
    val item: PopItem?,
    val reason: String = "",
    val source: String = "",
    val saved: Boolean = false,
    val playId: Long = 0,
    val libraryId: String = "",
    val libraryTitle: String = "",
    val libraryItemId: Long = 0,
    val requestStatus: String = "",
    val requestId: Long = 0,
    val showTmdbId: Int = 0,
) {
    val displayTitle: String get() = if (kind == "episode") showTitle.ifBlank { title } else title
    val requestKind: String get() = if (kind == "movie") "movie" else "tv"
    val mediaRequestKey: String get() = if (tmdbId > 0) "$requestKind:$tmdbId" else ""

    // IMDb is the number people recognise; TMDb stands in when OMDb has not
    // been configured or has nothing on this title.
    val scoreLabel: String?
        get() = when {
            imdbRating > 0 -> "IMDb %.1f".format(imdbRating)
            rating > 0 -> "TMDb %.1f".format(rating)
            else -> null
        }
    val key: String get() = listOfNotNull(
        playId.takeIf { it > 0 }?.toString(), kind, imdbId.ifBlank { null }, tmdbId.takeIf { it > 0 }?.toString(),
        displayTitle, season.takeIf { it > 0 }?.toString(), episode.takeIf { it > 0 }?.toString(),
    ).joinToString(":")
}

// The list plus when the server last heard it, so the tab can say how fresh it
// is instead of leaving you to guess.
data class TraktList(val entries: List<TraktEntry>, val fetchedAt: String, val stale: Boolean)

data class MediaRequest(
    val id: Long,
    val userId: Long,
    val username: String,
    val kind: String, // "movie" or "tv"
    val tmdbId: Int,
    val imdbId: String,
    val tvdbId: Int,
    val title: String,
    val year: Int,
    val releaseDate: String = "",
    val posterUrl: String,
    val overview: String,
    val seasons: List<Int>,
    val episode: Int = 0,
    val status: String,
    val progress: Double,
    val statusMessage: String,
    val note: String,
    val createdAt: String,
    val updatedAt: String,
) {
    val mediaKey: String get() = "$kind:$tmdbId"
    val isActive: Boolean
        get() = status in setOf("pending", "upcoming", "approved", "searching", "downloading", "copying", "importing")
    // The bridge keeps its broad transfer status while the transcoder reports
    // individual steps in the message. Keep queue actions on the raw status.
    val displayStage: String
        get() = Requests.stage(status, statusMessage)
    val isInFlight: Boolean
        get() = status in setOf("approved", "searching", "downloading", "copying", "importing")
}

data class RequestSearchHit(
    val kind: String, // "movie" or "tv"
    val tmdbId: Int,
    val title: String,
    val originalTitle: String,
    val year: Int,
    val releaseDate: String = "",
    val posterUrl: String,
    val overview: String,
    val rating: Double,
    val inLibrary: Boolean,
    val libraryItemId: Long,
    val librarySeasons: List<Int>,
    val requestStatus: String,
    val requestId: Long,
    val genres: String = "",
) {
    val mediaKey: String get() = "$kind:$tmdbId"
}

enum class DiscoverChip(val label: String, val shelf: dev.popcorn.api.Shelf? = null) {
    Trending("Trending", dev.popcorn.api.Shelf.Trending),
    ForYou("For you", dev.popcorn.api.Shelf.ForYou),
    Mixer("Movie mixer", dev.popcorn.api.Shelf.Mixer),
    Wanted("Saved", dev.popcorn.api.Shelf.Saved),
    History("History", dev.popcorn.api.Shelf.History),
    Search("Search"),
    Upcoming("Upcoming"),
    Requests("Requests"),
}

sealed interface Page {
    data object Home : Page
    data object Discover : Page
    data object Admin : Page
    data object Movies : Page
    data object Shows : Page
    data object Search : Page
    data object Remote : Page
    data object History : Page
    data object Watchlist : Page
    data object NotInterested : Page
    data class Person(val actor: Actor) : Page
    data class Show(val show: ShowSummary) : Page
    data class Detail(val item: PopItem, val from: Page) : Page
    data class LocalPlayer(val item: PopItem, val audioIndex: Int?, val subtitleIndex: Int?, val from: Page) : Page
}

// Identifies a page's saved state. Pages for the same thing share it: going
// back to a show restores where you were on it, whichever way you came.
fun Page.stateKey(): String = when (this) {
    Page.Home -> "home"
    Page.Discover -> "discover"
    Page.Admin -> "admin"
    Page.Movies -> "movies"
    Page.Shows -> "shows"
    Page.Search -> "search"
    Page.Remote -> "remote"
    Page.History -> "history"
    Page.Watchlist -> "watchlist"
    Page.NotInterested -> "not-interested"
    is Page.Person -> "person:${actor.name}"
    is Page.Show -> "show:${show.libraryId}\n${show.title}"
    is Page.Detail -> "detail:${item.id}"
    is Page.LocalPlayer -> "player"
}

// The bottom-navigation destinations (and search), whose state lasts the
// session rather than until the page is left.
fun Page.isTabRoot(): Boolean = this == Page.Home || this == Page.Movies || this == Page.Shows || this == Page.Discover || this == Page.Admin || this == Page.Search

data class ReleaseAvailability(val state: String, val message: String, val autoApprove: Boolean?, val options: List<TvTarget> = emptyList())
