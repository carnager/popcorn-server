package dev.popcorn.tv

import dev.popcorn.api.Requests

import org.json.JSONArray
import org.json.JSONObject

enum class DiscoverTab(val label: String) {
    Browse("Browse"), Requests("Requests"), Upcoming("Upcoming"), ForYou("For you"), Wanted("Watchlist")
}

data class Availability(val state: String, val message: String, val autoApprove: Boolean?)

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
    val inLibrary: Boolean,
    val librarySeasons: List<Int>,
    val episode: String,
    val requestId: Long,
    val status: String,
    val statusMessage: String,
    val progress: Int,
    val reason: String,
) {
    val canRequest: Boolean get() = tmdbId > 0 && episode.isBlank() &&
        (!inLibrary || kind == "tv") && status in listOf("", "failed", "declined")

    val stage: String get() {
        val stage = Requests.stage(status, statusMessage)
        val name = if (stage == "ocr") "Subtitle OCR" else stage.replaceFirstChar { it.uppercase() }
        return if (progress > 0 && status in listOf("downloading", "copying")) "$name $progress%" else name
    }

    val metadata: String get() = listOfNotNull(
        episode.ifBlank { if (kind == "movie") "Movie" else "TV" },
        releaseDate.take(10).ifBlank { year.takeIf { it > 0 }?.toString() },
        if (inLibrary) "In library" else null,
        stage.takeIf { it.isNotBlank() },
    ).joinToString(" · ")

    fun identity() = Requests.identity(kind, tmdbId)

    fun requestBody(seasons: List<Int>, note: String): JSONObject =
        Requests.body(kind, tmdbId, title, year, releaseDate, posterUrl, overview, imdbId, seasons, note)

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
        inLibrary = row.optBoolean("inLibrary"),
        librarySeasons = (0 until seasons.length()).map { seasons.optInt(it) }.filter { it > 0 },
        episode = if (episode) "S${row.optInt("season")} E${row.optInt("episode")}" else "",
        requestId = row.optLong("id", row.optLong("requestId")),
        status = row.optString("status").ifBlank { row.optString("requestStatus") },
        statusMessage = row.optString("statusMessage"),
        progress = row.optDouble("progress", 0.0).toInt().coerceIn(0, 100),
        reason = row.optString("reason"),
    )
}

internal fun parseSeasons(input: String): List<Int>? {
    if (input.isBlank()) return emptyList()
    val numbers = input.split(',', ' ', ';').filter { it.isNotBlank() }.map {
        it.removePrefix("S").removePrefix("s").toIntOrNull()?.takeIf { n -> n > 0 } ?: return null
    }
    return numbers.distinct().sorted().takeIf { it.isNotEmpty() }
}

internal enum class DiscoverAction(val label: String) {
    Add("Add to Trakt"), Remove("Remove from Trakt"), Hide("Hide suggestion"),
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
        add(if (tab == DiscoverTab.Wanted) DiscoverAction.Remove else DiscoverAction.Add)
        if (tab == DiscoverTab.ForYou) add(DiscoverAction.Hide)
    }
}
