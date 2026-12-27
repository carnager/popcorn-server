package dev.popcorn.tv

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONObject

data class FilmPerson(val id: Int, val name: String)

internal fun titleCast(row: JSONObject): List<FilmPerson> {
    val cast = row.optJSONObject("credits")?.optJSONArray("cast") ?: return emptyList()
    return (0 until cast.length()).mapNotNull { i ->
        val entry = cast.optJSONObject(i) ?: return@mapNotNull null
        val id = entry.optInt("id")
        val name = entry.optString("name")
        if (id > 0 && name.isNotBlank() && !entry.optBoolean("adult")) FilmPerson(id, name) else null
    }.distinctBy { it.id }
}

internal enum class CreditJob(val label: String) {
    Acting("Acting"), Directing("Directing"), Writing("Writing")
}

internal data class FilmCredit(val title: DiscoverTitle, val roles: Map<CreditJob, String>) {
    val key = "${title.kind}/${title.tmdbId}"
}

private fun JSONObject.stringOrEmpty(key: String) = if (isNull(key)) "" else optString(key).trim()

internal fun parseCredits(combined: JSONObject): List<FilmCredit> {
    val titles = linkedMapOf<Pair<String, Int>, DiscoverTitle>()
    val roles = mutableMapOf<Pair<String, Int>, MutableMap<CreditJob, MutableSet<String>>>()
    for (group in listOf("cast", "crew")) {
        val entries = combined.optJSONArray(group) ?: continue
        for (i in 0 until entries.length()) {
            val row = entries.optJSONObject(i) ?: continue
            val kind = row.optString("media_type")
            val id = row.optInt("id")
            if (id !in 1..999999999 || kind !in listOf("movie", "tv") || row.optBoolean("adult")) continue
            val job = when {
                group == "cast" -> CreditJob.Acting
                row.optString("job") == "Director" -> CreditJob.Directing
                row.optString("department") == "Writing" -> CreditJob.Writing
                else -> continue
            }
            val key = kind to id
            val name = row.stringOrEmpty(if (kind == "tv") "name" else "title")
            if (name.isBlank()) continue
            titles.getOrPut(key) {
                val date = row.stringOrEmpty(if (kind == "tv") "first_air_date" else "release_date")
                val poster = row.stringOrEmpty("poster_path")
                discoverTitle(JSONObject().put("kind", kind).put("tmdbId", id).put("title", name)
                    .put("releaseDate", date).put("year", date.take(4).toIntOrNull() ?: 0)
                    .put("overview", row.stringOrEmpty("overview")).put("rating", row.optDouble("vote_average", 0.0))
                    .put("posterUrl", if (poster.startsWith("/")) "https://image.tmdb.org/t/p/w500$poster" else ""))
            }
            val role = row.stringOrEmpty(if (group == "cast") "character" else "job")
            roles.getOrPut(key) { linkedMapOf() }.getOrPut(job) { linkedSetOf() }.add(role.ifBlank { job.label })
        }
    }
    return titles.map { (key, title) ->
        val jobs = roles.getValue(key).mapValues { it.value.joinToString(" / ") }
        FilmCredit(title.copy(reason = jobs.values.joinToString(" · ")), jobs)
    }.sortedWith(compareByDescending<FilmCredit> { it.title.releaseDate }.thenBy { it.title.title })
}

internal fun DiscoverTitle.withRequest(request: DiscoverTitle): DiscoverTitle {
    // A request for a particular season must not block other seasons.
    if (kind == "tv" && request.requestedPart.isNotBlank()) {
        return copy(statusMessage = listOf(request.requestedPart, request.stage).joinToString(" · "))
    }
    return copy(requestId = request.requestId, status = request.status,
        statusMessage = request.statusMessage, progress = request.progress)
}

internal enum class CreditScope(val label: String) {
    All("All"), Library("In library"), Upcoming("Upcoming")
}

internal class CreditSelection {
    var scope by mutableStateOf(CreditScope.All)
    var kind by mutableStateOf(BrowseKind.All)
    var job by mutableStateOf<CreditJob?>(null)
    var focused: String? = null
    var opened by mutableStateOf<String?>(null)
}
