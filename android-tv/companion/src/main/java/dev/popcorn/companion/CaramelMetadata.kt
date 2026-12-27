package dev.popcorn.companion

import android.util.LruCache
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.sync.withPermit
import org.json.JSONObject

internal data class CaramelFacts(
    val genres: String = "",
    val countries: String = "",
    val overview: String = "",
    val runtime: Int = 0,
    val year: Int = 0,
    val rating: Double = 0.0,
) {
    val scoreLabel: String get() = if (rating > 0) "TMDb %.1f".format(rating) else ""
}

internal fun parseCaramelFacts(row: JSONObject, locale: Locale = Locale.getDefault()): CaramelFacts {
    fun names(key: String, field: String? = null): List<String> {
        val array = row.optJSONArray(key) ?: return emptyList()
        return (0 until array.length()).mapNotNull { i ->
            val text = if (field == null) array.opt(i) else array.optJSONObject(i)?.opt(field)
            (text as? String)?.trim()?.takeIf { it.isNotEmpty() }
        }.distinct()
    }
    val origins = names("origin_country").ifEmpty { names("production_countries", "iso_3166_1") }
    val countries = origins.filter { it.matches(Regex("[A-Za-z]{2}")) }.map {
        Locale.Builder().setRegion(it).build().getDisplayCountry(locale)
    }.ifEmpty { names("production_countries", "name") }
    val date = row.optString("release_date", "").ifBlank { row.optString("first_air_date", "") }
    return CaramelFacts(
        genres = names("genres", "name").joinToString(" · "),
        countries = countries.joinToString(" · "),
        overview = if (row.isNull("overview")) "" else row.optString("overview").trim(),
        runtime = row.optInt("runtime").takeIf { it > 0 } ?: row.optJSONArray("episode_run_time")?.optInt(0) ?: 0,
        year = date.take(4).toIntOrNull() ?: 0,
        rating = row.optDouble("vote_average", 0.0),
    )
}

// Scope the cache to this visit and session. A fast fling should not issue a
// detail request for every poster that briefly crossed the viewport.
internal class CaramelMetadata(session: Session) {
    private val api = Api(session)
    private val cache = LruCache<String, CaramelFacts>(100)
    private val slots = Semaphore(3)
    private val locks = mutableMapOf<String, Mutex>()

    var revision by mutableStateOf(0)
        private set

    fun cachedGenres(kind: String, id: Int) = genreTags(cache.get("$kind/$id")?.genres.orEmpty())

    fun cachedGenres(entry: TraktEntry): List<String> {
        val id = if (entry.kind == "episode") entry.showTmdbId else entry.tmdbId
        return genreTags(entry.genres.ifBlank {
            cache.get("${entry.requestKind}/$id")?.genres.orEmpty().ifBlank { entry.item?.genres.orEmpty() }
        })
    }

    @Composable
    fun facts(kind: String, id: Int, immediate: Boolean = false): CaramelFacts {
        val key = "$kind/$id"
        var value by remember(this, key) { mutableStateOf(cache.get(key)) }
        LaunchedEffect(this, key) {
            if (value != null || id <= 0) return@LaunchedEffect
            if (!immediate) delay(220)
            val lock = locks.getOrPut(key) { Mutex() }
            try {
                lock.withLock {
                    value = cache.get(key) ?: slots.withPermit {
                        api.caramelFacts(kind, id).also {
                            cache.put(key, it)
                            revision++
                        }
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Keep the original feed data available offline.
            } finally {
                if (!lock.isLocked) locks.remove(key)
            }
        }
        return value ?: CaramelFacts()
    }
}
