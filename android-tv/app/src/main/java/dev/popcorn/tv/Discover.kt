package dev.popcorn.tv

import dev.popcorn.api.TvTarget

import dev.popcorn.api.Requests

import org.json.JSONArray
import org.json.JSONObject

enum class DiscoverTab(val label: String, val shelf: dev.popcorn.api.Shelf? = null) {
    Trending("Trending", dev.popcorn.api.Shelf.Trending),
    ForYou("For you", dev.popcorn.api.Shelf.ForYou),
    Wanted("Saved", dev.popcorn.api.Shelf.Saved),
    History("History", dev.popcorn.api.Shelf.History),
    Browse("Search"),
    Upcoming("Upcoming"),
    Requests("Requests"),
}

data class Availability(val state: String, val message: String, val autoApprove: Boolean?, val options: List<TvTarget> = emptyList())

data class DiscoverTitle(
    val kind: String,
    val tmdbId: Int,
    val imdbId: String,
    val libraryItemId: Long,
    val ownerId: Long,
    val title: String,
    val year: Int,
    val posterUrl: String,
    val overview: String,
    val releaseDate: String,
    val rating: Double,
    val imdbRating: Double,
    val inLibrary: Boolean,
    val librarySeasons: List<Int>,
    val episode: String,
    val requestId: Long,
    val status: String,
    val statusMessage: String,
    val progress: Int,
    val reason: String,
    val requestedPart: String = "",
    val saved: Boolean = false,
    val libraryTitle: String = "",
    val libraryId: String = "",
) {
    val canRequest: Boolean get() = tmdbId > 0 && episode.isBlank() &&
        (!inLibrary || kind == "tv") && (status in listOf("", "failed", "declined") || (kind == "tv" && status == "available"))

    val stage: String get() {
        val stage = Requests.stage(status, statusMessage)
        val name = if (stage == "ocr") "Subtitle OCR" else stage.replaceFirstChar { it.uppercase() }
        return if (progress > 0 && status in listOf("downloading", "copying")) "$name $progress%" else name
    }

    val metadata: String get() = listOfNotNull(
        episode.ifBlank { if (kind == "movie") "Movie" else "TV" },
        releaseDate.take(10).ifBlank { year.takeIf { it > 0 }?.toString() },
        if (inLibrary) "In library" else null,
        requestedPart.takeIf { it.isNotBlank() },
        stage.takeIf { it.isNotBlank() },
    ).joinToString(" · ")

    fun identity() = Requests.identity(kind, tmdbId)

    fun requestBody(seasons: List<Int>, note: String, episode: Int? = null): JSONObject =
        Requests.body(kind, tmdbId, title, year, releaseDate, posterUrl, overview, imdbId, seasons, note, episode)

}

// Trakt's calendar carries episode IDs. Ratings use the series ID and an
// airing is informational, never an implicit request for the entire show.
internal fun discoverTitle(row: JSONObject): DiscoverTitle {
    val episode = row.optString("kind") == "episode"
    val seasons = row.optJSONArray("librarySeasons") ?: JSONArray()
    return DiscoverTitle(
        kind = if (row.optString("kind") == "movie") "movie" else "tv",
        imdbId = if (episode) "" else row.optString("imdbId"),
        libraryItemId = row.optLong("libraryItemId", row.optJSONObject("item")?.optLong("id") ?: 0L),
        ownerId = row.optLong("userId"),
        tmdbId = row.optInt(if (episode) "showTmdbId" else "tmdbId"),
        title = row.optString("showTitle").ifBlank { row.optString("title") },
        year = row.optInt("year"),
        posterUrl = row.optString("posterUrl"),
        overview = row.optString("overview"),
        releaseDate = row.optString("releaseDate").ifBlank { row.optString("airedAt").take(10) },
        rating = row.optDouble("rating", 0.0),
        imdbRating = if (episode) 0.0 else row.optDouble("imdbRating", 0.0),
        inLibrary = row.optBoolean("inLibrary"),
        librarySeasons = (0 until seasons.length()).map { seasons.optInt(it) }.filter { it > 0 },
        episode = if (episode) "S${row.optInt("season")} E${row.optInt("episode")}" else "",
        requestId = row.optLong("id", row.optLong("requestId")),
        status = row.optString("status").ifBlank { row.optString("requestStatus") },
        statusMessage = row.optString("statusMessage"),
        progress = row.optDouble("progress", 0.0).toInt().coerceIn(0, 100),
        reason = row.optString("reason"),
        saved = row.optBoolean("saved"),
        libraryTitle = row.optString("libraryTitle"),
        libraryId = row.optString("libraryId"),
        requestedPart = row.optJSONArray("seasons")?.let { parts ->
            (0 until parts.length()).joinToString(", ") { TvTarget(parts.getInt(it), row.optInt("episode")).label }
        }.orEmpty(),
    )
}

internal enum class DiscoverAction(val label: String) {
    Add("Save"), Remove("Remove from Saved"), Hide("Hide suggestion"),
    Approve("Approve"), Decline("Decline"), Cancel("Cancel request")
}

internal fun DiscoverTitle.actions(tab: DiscoverTab, session: Session) = buildList {
    if (tab == DiscoverTab.Requests) {
        if (requestId > 0 && status == "pending") {
            if (session.isAdmin) {
                add(DiscoverAction.Approve)
                add(DiscoverAction.Decline)
            }
            if (ownerId == session.userId) add(DiscoverAction.Cancel)
        }
    } else if (episode.isBlank() && (tmdbId > 0 || imdbId.isNotBlank())) {
        add(if (saved || tab == DiscoverTab.Wanted) DiscoverAction.Remove else DiscoverAction.Add)
        if (tab == DiscoverTab.ForYou) add(DiscoverAction.Hide)
    }
}

internal enum class BrowseKind(val label: String, val kind: String) {
    All("All", ""), Movies("Movies", "movie"), Shows("TV shows", "tv")
}

internal fun recentSections(rows: List<DiscoverTitle>) =
    listOf(BrowseKind.Movies, BrowseKind.Shows).mapNotNull { section ->
        val positions = rows.indices.filter { rows[it].kind == section.kind }
        if (positions.isEmpty()) null else section to positions
    }
