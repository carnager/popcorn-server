package dev.popcorn.api

import org.json.JSONArray
import org.json.JSONObject
import java.net.URLEncoder

// The two Android clients own their transports and UI models. Keep the
// request contract, optional fields and queue stage interpretation together.
object Requests {
    const val queue = "/api/requests"
    const val monitored = "/api/requests/monitored"
    const val recent = "/api/v1/requests/recent"
    const val availability = "/api/v1/requests/availability"
    fun list(mine: Boolean) = if (mine) "$queue?mine=1" else queue
    fun search(query: String, kind: String = "all") = "$queue/search?q=${encode(query)}&kind=${encode(kind)}"
    fun ratings(kind: String, id: Int) = "/api/v1/requests/ratings?kind=${encode(kind)}&tmdbId=$id"
    private fun encode(text: String) = URLEncoder.encode(text, "UTF-8")

    fun identity(kind: String, id: Int) = JSONObject().put("kind", kind).put("tmdbId", id)

    fun availabilityBody(kind: String, id: Int, target: TvTarget? = null) = identity(kind, id).apply {
        if (target != null) {
            require(kind == "tv" && target.season > 0 && target.episode >= 0)
            put("season", target.season)
            put("episode", target.episode)
        }
    }

    fun body(
        kind: String, tmdbId: Int, title: String, year: Int, releaseDate: String,
        posterUrl: String, overview: String, imdbId: String, seasons: List<Int>, note: String, episode: Int? = null,
    ) = identity(kind, tmdbId).put("title", title).apply {
        if (year > 0) put("year", year)
        if (releaseDate.isNotBlank()) put("releaseDate", releaseDate)
        if (posterUrl.isNotBlank()) put("posterUrl", posterUrl)
        if (overview.isNotBlank()) put("overview", overview)
        if (imdbId.isNotBlank()) put("imdbId", imdbId)
        if (kind == "tv" && seasons.isNotEmpty()) put("seasons", JSONArray(seasons))
        if (episode != null) {
            require(kind == "tv" && seasons.size == 1 && seasons.first() > 0 && episode >= 0)
            put("episode", episode)
        }
        if (note.isNotBlank()) put("note", note.trim())
    }

    fun stage(status: String, statusMessage: String): String {
        if (status != "copying") return status
        val message = statusMessage.lowercase()
        return when {
            "ocr" in message || "subtitle" in message -> "ocr"
            message.startsWith("staging") -> "staging"
            message.startsWith("queued") || message.startsWith("waiting for desktop") -> "queued"
            message.startsWith("analy") -> "analyzing"
            "transcod" in message -> "transcoding"
            else -> status
        }
    }
}

// Episode zero denotes a season pack. No selection is represented by null.
data class TvTarget(val season: Int, val episode: Int = 0, val resolution: String = "", val owned: Boolean = false) {
    val label: String get() = if (episode == 0) "Season $season pack" else "S%02dE%02d".format(java.util.Locale.ROOT, season, episode)
    val description: String get() = listOf(label, resolution, if (owned) "In library" else "").filter { it.isNotBlank() }.joinToString(" · ")

    companion object {
        fun options(response: JSONObject): List<TvTarget> {
            val rows = response.optJSONArray("tvOptions") ?: return emptyList()
            return (0 until rows.length()).mapNotNull { i ->
                val row = rows.optJSONObject(i) ?: return@mapNotNull null
                TvTarget(row.optInt("season"), row.optInt("episode"), row.optString("resolution"), row.optBoolean("inLibrary"))
                    .takeIf { it.season > 0 && it.episode >= 0 }
            }.distinctBy { it.season to it.episode }.sortedWith(compareBy({ it.season }, { it.episode }))
        }

        fun parse(input: String): TvTarget? {
            val match = Regex("""[Ss]?(\d{1,2})(?:[Ee](\d{1,3}))?""").matchEntire(input.trim()) ?: return null
            val season = match.groupValues[1].toInt()
            val episode = match.groups[2]?.value?.toInt()
            return if (season == 0 || episode == 0) null else TvTarget(season, episode ?: 0)
        }
    }
}
