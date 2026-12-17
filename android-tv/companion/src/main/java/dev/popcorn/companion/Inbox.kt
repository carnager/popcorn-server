package dev.popcorn.companion

import org.json.JSONArray
import org.json.JSONObject

internal fun <T> JSONArray?.objects(parse: (JSONObject) -> T): List<T> {
    val array = this ?: return emptyList()
    return List(array.length()) { parse(array.getJSONObject(it)) }
}

internal class InboxMatch(json: JSONObject) {
    val id = json.getInt("id")
    val kind = json.getString("kind")
    val title = json.getString("title") + json.optInt("year").let { if (it > 0) " ($it)" else "" }
    val poster = json.optString("poster")
}

internal class InboxRelease(json: JSONObject) {
    val id = json.getString("id")
    val entry = json.getString("entry")
    val title = json.optString("title").ifBlank { entry }
    val match = json.optJSONObject("match")?.let(::InboxMatch)
    val kind = match?.kind ?: json.optString("kind")
    val status = json.getString("status")
    val summary = listOf(json.optString("statusText").ifBlank { status }, json.optString("episodeLabel"),
        json.optString("quality")).filter { it.isNotBlank() }.joinToString(" · ")
}

internal class InboxJob(json: JSONObject) {
    val id = json.getLong("id")
    val title = json.getString("title")
    val status = json.getString("status")
    val active = status == "queued" || status == "running"
    val message = json.optString("error").ifBlank { json.optString("stage").ifBlank { status } }
    val progress = json.optLong("total").takeIf { it > 0 }?.let { json.optLong("done").toFloat() / it }
}

internal class InboxState(json: JSONObject) {
    val releases = json.optJSONArray("releases").objects(::InboxRelease)
        .filter { it.status !in setOf("ignored", "skipped", "in_library") }
        .sortedByDescending { it.status == "review" }
    val jobs = json.optJSONArray("jobs").objects(::InboxJob)
    val scanning = json.optBoolean("scanning") || json.optBoolean("matching")
    val error = json.optString("error")
}

internal class InboxDetail(json: JSONObject) {
    val release = InboxRelease(json)
    private val plan = json.getJSONObject("plan")
    val ready = plan.optBoolean("ready") && release.match != null && release.status in setOf("new", "partial", "review")
    val destination = plan.optString("folder").ifBlank { plan.optString("libraryId") }
    val counts = buildList {
        val added = plan.optInt("new")
        if (added > 0) add(if (added == 1) "1 new file" else "$added new files")
        plan.optInt("existing").takeIf { it > 0 }?.let { add("$it already in library") }
        plan.optInt("unresolved").takeIf { it > 0 }?.let { add("$it unresolved") }
    }.joinToString(" · ").ifEmpty { "No new files" }
    val blockers = plan.optJSONArray("blockers")?.let { list ->
        (0 until list.length()).joinToString("\n") { list.getString(it) }
    }.orEmpty()
    val candidates = json.optJSONArray("candidates").objects(::InboxMatch)
    private val choice = json.optJSONObject("choice")

    fun withMatch(match: InboxMatch): JSONObject {
        val updated = JSONObject(choice?.toString() ?: "{}")
        if (release.kind != match.kind) updated.remove("libraryId")
        return updated.put("kind", match.kind).put("tmdbId", match.id).put("skip", false)
    }
}
