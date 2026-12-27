package dev.popcorn.api

import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL

enum class Shelf { Trending, ForYou, Mixer, Saved, History }

// Shared by phone and TV. Use the existing Popcorn session only on the server.
// Do not forward credentials to a redirect or the image CDN.
class Caramel(private val server: String, private val token: String) {
    private val base = server.trimEnd('/') + "/caramel/api/v1/"
    private val keyPattern = Regex("(movie|tv)/[1-9][0-9]{0,8}")
    private val artPattern = Regex("/[a-zA-Z0-9_-]+[.](jpg|png|webp)")
    private fun call(path: String, method: String = "GET", data: JSONObject? = null): String {
        val endpoint = if (path == "library") server.trimEnd('/') + "/api/caramel/library" else base + path
        val conn = URL(endpoint).openConnection() as HttpURLConnection
        try {
            conn.instanceFollowRedirects = false
            conn.connectTimeout = 8000
            conn.readTimeout = 20000
            conn.requestMethod = method
            conn.setRequestProperty("Authorization", "Bearer $token")
            if (data != null) {
                conn.setRequestProperty("Content-Type", "application/json")
                conn.doOutput = true
                conn.outputStream.use { it.write(data.toString().toByteArray()) }
            }
            if (conn.responseCode == 401) error("Sign in to Popcorn again.")
            if (conn.responseCode !in 200..299 || conn.contentType.orEmpty().startsWith("text/html"))
                throw java.io.IOException("Caramel unavailable (HTTP ${conn.responseCode})")
            return conn.inputStream.bufferedReader().use { it.readText() }
        } finally { conn.disconnect() }
    }

    private fun read(path: String) = JSONObject(call(path))
    private fun JSONArray.rows() = (0 until length()).map { getJSONObject(it) }
    private fun JSONObject.text(key: String) = if (isNull(key)) "" else optString(key)
    private fun String.titleKey() = split('/').take(2).joinToString("/")
    private fun poster(key: String, art: String, language: String) =
        if (artPattern.matches(art)) "https://image.tmdb.org/t/p/w500$art"
        else "${base}tmdb/poster/$key?language=$language"

    fun trailerUrl(kind: String, id: String, title: String, year: Int, german: Boolean): String {
        val key = "$kind/$id"
        if (keyPattern.matches(key)) {
            val language = if (german) "de-DE" else "en-US"
            val video = runCatching { read("tmdb/trailer/$key?language=$language").optString("key") }.getOrNull()
            if (video != null && Regex("[a-zA-Z0-9_-]{11}").matches(video))
                return "https://www.youtube.com/watch?v=$video"
        }
        val query = listOfNotNull(title, year.takeIf { it > 0 }?.toString(),
            if (kind == "tv") "TV series" else null, if (german) "german" else null, "trailer").joinToString(" ")
        return "https://www.youtube.com/results?search_query=" + java.net.URLEncoder.encode(query, "UTF-8")
    }

    fun saved(): Set<String> {
        val keys = JSONArray(call("wishlist"))
        return (0 until keys.length()).map { keys.getString(it) }.filter(keyPattern::matches).toSet()
    }

    fun save(kind: String, id: Int, name: String, year: Int, image: String, wanted: Boolean) {
        val key = "$kind/$id"
        require(keyPattern.matches(key))
        if (!wanted) call("wishlist/$key", "DELETE")
        else {
            val art = "/" + image.substringAfterLast('/')
            call("wishlist/$key", "PUT", JSONObject().put("name", name)
                .put("year", if (year > 0) year.toString() else "")
                .put("poster", art.takeIf(artPattern::matches).orEmpty()))
        }
    }

    fun hide(kind: String, id: Int, name: String) {
        require(keyPattern.matches("$kind/$id"))
        call("taste", "PUT", JSONObject().put("title", "$kind/$id").put("name", name).put("hide", true))
    }

    fun feed(shelf: Shelf, tv: Boolean, mix: List<Int> = emptyList()): JSONArray {
        if (shelf == Shelf.Mixer) {
            require(!tv && mix.size <= 4 && mix.distinct() == mix && mix.all { it in 1..999999999 })
            if (mix.isEmpty()) return JSONArray()
        }
        val cards = load(shelf, tv, mix)
        matchLibrary(cards.rows(), tv)
        return cards
    }

    fun matchLibrary(rows: List<JSONObject>, tv: Boolean) {
        for (group in rows.chunked(500)) {
            val ids = group.map { it.getInt("tmdbId") }.distinct()
            val body = JSONObject().put("kind", if (tv) "tv" else "movie").put("ids", JSONArray(ids))
            val matches = JSONObject(call("library", "POST", body))
            for (row in group) {
                val match = matches.optJSONObject(row.getInt("tmdbId").toString()) ?: continue
                row.put("inLibrary", true).put("libraryId", match.getString("libraryId"))
                    .put("libraryItemId", match.optLong("libraryItemId")).put("libraryTitle", match.optString("libraryTitle"))
            }
        }
    }

    fun missingWatchlist(): List<JSONObject> {
        val keys = saved()
        if (keys.isEmpty()) return emptyList()
        val cards = savedCards(keys, catalogueLanguage())
        for ((kind, rows) in cards.groupBy { it.getString("kind") }) {
            matchLibrary(rows, kind == "tv")
        }
        return cards.filterNot { it.optBoolean("inLibrary") }
    }

    private fun savedCards(keys: Collection<String>, language: String): List<JSONObject> {
        val summaries = read("tmdb/saved")
        return keys.map { key ->
            val row = summaries.optJSONObject(key) ?: JSONObject()
            JSONObject().put("kind", key.substringBefore('/')).put("tmdbId", key.substringAfter('/').toInt())
                .put("title", row.text("name").ifBlank { key }).put("year", row.optInt("year"))
                .put("posterUrl", poster(key, row.text("poster"), language)).put("saved", true)
        }
    }

    private fun catalogueLanguage(): String =
        if (read("catalog").optJSONObject("preferences")?.optString("language") == "de-DE") "de-DE" else "en-US"

    /** The server caches person details with combined movie and television credits. */
    fun person(id: Int): JSONObject {
        require(id in 1..999999999)
        return read("tmdb/person/$id?language=${catalogueLanguage()}")
    }

    fun matchTitles(titles: List<JSONObject>) {
        for ((kind, rows) in titles.groupBy { it.getString("kind") }) {
            matchLibrary(rows, kind == "tv")
        }
    }

    fun details(kind: String, id: Int): JSONObject {
        val key = "$kind/$id"
        require(keyPattern.matches(key))
        return read("tmdb/$key?language=${catalogueLanguage()}")
    }

    private fun load(shelf: Shelf, tv: Boolean, mix: List<Int>): JSONArray {
        val kind = if (tv) "tv" else "movie"
        val language = catalogueLanguage()
        val saved = saved()
        fun card(key: String, title: String, art: String, reason: String) = JSONObject()
            .put("kind", kind).put("tmdbId", key.substringAfter('/').toInt())
            .put("title", title.ifBlank { key }).put("posterUrl", poster(key, art, language))
            .put("reason", reason).put("saved", key in saved)

        if (shelf == Shelf.Mixer) {
            val rows = read("tmdb/mix?ids=${mix.joinToString(",")}&language=$language").getJSONArray("results")
            return JSONArray(rows.rows().map { row ->
                val date = row.text("release_date")
                card("movie/${row.getInt("id")}", row.text("title"), row.text("poster_path"), row.text("reason"))
                    .put("genre_ids", row.optJSONArray("genre_ids")).put("genreLanguage", language)
                    .put("releaseDate", date).put("year", date.take(4).toIntOrNull() ?: 0)
                    .put("overview", row.text("overview")).put("rating", row.optDouble("vote_average", 0.0))
            })
        }
        if (shelf == Shelf.Saved) {
            return JSONArray(savedCards(saved.filter { it.startsWith("$kind/") }, language))
        }
        val history = if (shelf == Shelf.Trending) null else read("history")
        val plays = history?.getJSONArray("plays")?.rows().orEmpty()
            .filter { it.text("target").startsWith("$kind/") && keyPattern.matches(it.text("target").titleKey()) }
        if (shelf == Shelf.History) {
            return JSONArray(plays.take(100).map { row ->
                val target = row.text("target").split('/')
                val episode = if (target.size == 4) "S${target[2]} E${target[3]} · " else ""
                card(row.text("target").titleKey(), row.text("name"), row.text("poster"),
                    episode + row.text("watched").take(10)).put("watchedAt", row.text("watched"))
                    .put("playId", row.getLong("id"))
            })
        }
        val pool = linkedMapOf<String, Pair<JSONObject, Int>>()
        val watched = plays.map { it.text("target").titleKey() }.toSet()
        val taste = if (shelf == Shelf.ForYou) read("taste") else JSONObject()
        val hidden = taste.optJSONObject("hidden")
        val genres = taste.optJSONObject("genres")
        val ratings = history?.optJSONObject("ratings") ?: JSONObject()
        fun add(results: JSONArray, reason: String, weight: Int) {
            for (row in results.rows()) {
                val key = "$kind/${row.optInt("id")}"
                if (!keyPattern.matches(key) || hidden?.has(key) == true) continue
                if (shelf == Shelf.ForYou && (key in watched || key in saved || ratings.has(key))) continue
                val ids = row.optJSONArray("genre_ids") ?: JSONArray()
                val affinity = (0 until ids.length()).map { genres?.optInt(ids.optString(it)) ?: 0 }
                if (-1 in affinity) continue
                val date = row.text(if (tv) "first_air_date" else "release_date")
                val item = card(key, row.text(if (tv) "name" else "title"), row.text("poster_path"), reason)
                    .put("genre_ids", row.optJSONArray("genre_ids")).put("genreLanguage", language)
                    .put("releaseDate", date).put("year", date.take(4).toIntOrNull() ?: 0)
                    .put("overview", row.text("overview")).put("rating", row.optDouble("vote_average", 0.0))
                val score = weight + affinity.sum() * 5
                if (score > (pool[key]?.second ?: -1)) pool[key] = item to score
            }
        }
        val list = if (shelf == Shelf.Trending) "trending" else "popular"
        add(read("tmdb/browse?kind=$kind&list=$list&language=$language").getJSONArray("results"),
            if (shelf == Shelf.Trending) "Trending this week" else "Popular", 1)
        if (shelf == Shelf.ForYou) {
            val rated = ratings.keys().asSequence().filter { ratings.optInt(it) >= 8 }.sortedByDescending { ratings.optInt(it) }
            val seeds = (rated.map { it.titleKey() } + saved.asSequence() + watched.asSequence())
                .filter { keyPattern.matches(it) && it.startsWith("$kind/") && ratings.optInt(it, 10) > 5 }.distinct().take(3)
            for (key in seeds) {
                val info = try { read("tmdb/$key?language=$language") } catch (_: java.io.IOException) { continue }
                val results = info.optJSONObject("recommendations")?.optJSONArray("results") ?: continue
                val name = info.text(if (tv) "name" else "title")
                val reason = when {
                    ratings.optInt(key) >= 8 -> "You rated $name ${ratings.optInt(key)}/10"
                    key in saved -> "You saved $name"
                    else -> "You watched $name"
                }
                add(results, reason, 10)
            }
        }
        return JSONArray(pool.values.sortedByDescending { it.second }.map { it.first })
    }
}
