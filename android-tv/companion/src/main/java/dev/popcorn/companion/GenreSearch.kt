package dev.popcorn.companion

import org.json.JSONObject

internal data class GenreChoice(val name: String, val ids: Map<String, Int>) {
    fun supports(kind: String) = kind == "all" || kind in ids
}

internal fun genreChoices(dictionaries: Map<String, Map<Int, String>>): List<GenreChoice> =
    dictionaries.flatMap { (kind, names) -> names.map { (id, name) -> name to (kind to id) } }
        .groupBy({ it.first }, { it.second })
        .map { (name, keys) -> GenreChoice(name, keys.toMap()) }
        .sortedBy { it.name.lowercase() }

internal fun List<GenreChoice>.suggestions(query: String, kind: String): List<GenreChoice> {
    val term = query.trim()
    return filter { it.supports(kind) && it.name.contains(term, ignoreCase = true) }
        .sortedByDescending { it.name.startsWith(term, ignoreCase = true) }
}

internal data class GenrePage(val hits: List<RequestSearchHit>, val hasMore: Boolean)

internal fun genreRows(response: JSONObject, kind: String, names: Map<Int, String>): List<JSONObject> {
    val rows = response.optJSONArray("results") ?: return emptyList()
    val tv = kind == "tv"
    return (0 until rows.length()).mapNotNull { i ->
        val row = rows.optJSONObject(i) ?: return@mapNotNull null
        val id = row.optInt("id")
        val title = row.optString(if (tv) "name" else "title", "").trim()
        if (row.optBoolean("adult") || id <= 0 || title.isBlank()) return@mapNotNull null
        val date = row.optString(if (tv) "first_air_date" else "release_date", "")
        val poster = row.optString("poster_path", "")
        JSONObject().put("kind", kind).put("tmdbId", id).put("title", title)
            .put("releaseDate", date).put("year", date.take(4).toIntOrNull() ?: 0)
            .put("overview", row.optString("overview", "")).put("rating", row.optDouble("vote_average", 0.0))
            .put("genres", feedGenres(row.optJSONArray("genre_ids"), names))
            .put("posterUrl", if (poster.startsWith("/")) "https://image.tmdb.org/t/p/w500$poster" else "")
    }
}
