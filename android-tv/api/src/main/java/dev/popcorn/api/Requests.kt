package dev.popcorn.api

import org.json.JSONArray
import org.json.JSONObject
import java.net.URLEncoder

// The two Android clients own their transports and UI models. Keep the
// request contract, optional fields and queue stage interpretation together.
object Requests {
    const val queue = "/api/requests"
    const val recent = "/api/v1/requests/recent"
    const val availability = "/api/v1/requests/availability"
    fun list(mine: Boolean) = if (mine) "$queue?mine=1" else queue
    fun search(query: String, kind: String = "all") = "$queue/search?q=${encode(query)}&kind=${encode(kind)}"
    fun ratings(kind: String, id: Int) = "/api/v1/requests/ratings?kind=${encode(kind)}&tmdbId=$id"
    private fun encode(text: String) = URLEncoder.encode(text, "UTF-8")

    fun identity(kind: String, id: Int) = JSONObject().put("kind", kind).put("tmdbId", id)

    fun body(
        kind: String, tmdbId: Int, title: String, year: Int, releaseDate: String,
        posterUrl: String, overview: String, imdbId: String, seasons: List<Int>, note: String,
    ) = identity(kind, tmdbId).put("title", title).apply {
        if (year > 0) put("year", year)
        if (releaseDate.isNotBlank()) put("releaseDate", releaseDate)
        if (posterUrl.isNotBlank()) put("posterUrl", posterUrl)
        if (overview.isNotBlank()) put("overview", overview)
        if (imdbId.isNotBlank()) put("imdbId", imdbId)
        if (kind == "tv" && seasons.isNotEmpty()) put("seasons", JSONArray(seasons))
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
