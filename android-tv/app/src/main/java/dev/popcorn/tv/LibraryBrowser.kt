package dev.popcorn.tv

import android.content.Context
import androidx.compose.runtime.*
import kotlinx.coroutines.*
import org.json.JSONArray
import java.io.File

data class LibraryQuery(
    val library: Library,
    val genre: String = "",
    val sort: String = "",
    val minRating: Double = 0.0,
    val seen: String = "",
    val decades: String = "",
) {
    val tv get() = library.type == "tv"
    val supportsAlphabet get() = sort.isBlank() && minRating == 0.0 && seen.isBlank()
}

internal const val LibraryPageSize = 120
internal data class LibraryRows(
    val items: List<PopItem> = emptyList(),
    val shows: List<ShowSummary> = emptyList(),
) {
    val size get() = items.size + shows.size
    fun append(other: LibraryRows) = LibraryRows(
        (items + other.items).distinctBy { it.id },
        (shows + other.shows).distinctBy(::showFocusKey),
    )
}

// Persist only the unfiltered first page. Never let a cached snapshot
// determine a continuation offset until the server has revalidated it.
internal class LibraryRepository(context: Context, session: Session) {
    val api = Api(session)
    private val dir = File(context.cacheDir, "library/${accountCacheKey(session)}")

    private fun cache(query: LibraryQuery, start: Int): File? {
        if (start != 0 || query != LibraryQuery(query.library)) return null
        val id = android.net.Uri.encode(query.library.id)
        return File(dir, "${query.tv}-$id.json")
    }

    suspend fun cached(query: LibraryQuery): LibraryRows? = withContext(Dispatchers.IO) {
        runCatching { cache(query, 0)?.readText()?.let { api.libraryRows(query, JSONArray(it)) } }.getOrNull()
    }

    suspend fun page(query: LibraryQuery, start: Int, limit: Int): LibraryRows = withContext(Dispatchers.IO) {
        val json = api.libraryPage(query, start, limit)
        val rows = api.libraryRows(query, json)
        if (limit == LibraryPageSize) cache(query, start)?.let { file ->
            runCatching {
                dir.mkdirs()
                val tmp = File.createTempFile("page", ".tmp", dir)
                try {
                    tmp.writeText(json.toString())
                    ensureActive()
                    tmp.renameTo(file)
                } finally {
                    tmp.delete()
                }
            }
        }
        rows
    }
}

internal fun nextPage(first: Int, last: Int, size: Int, start: Int, end: Int, more: Boolean): Int? = when {
    first < 24 && start > 0 -> (start - LibraryPageSize).coerceAtLeast(0)
    last >= size - 24 && more -> end
    else -> null
}

// One browser per signed-in composition. New filters replace the request
// scope, so a late response cannot publish rows or facets into another query.
internal class LibraryBrowser(private val scope: CoroutineScope, private val onError: (String) -> Unit) {
    private var work: Job? = null
    private var fetch: Job? = null
    private lateinit var repo: LibraryRepository
    lateinit var query: LibraryQuery
        private set
    var rows by mutableStateOf(LibraryRows())
        private set
    var genres by mutableStateOf(emptyList<String>())
    var decades by mutableStateOf(emptyList<Int>())
    var alphabet by mutableStateOf(emptyList<AlphabetEntry>())
    var loading by mutableStateOf(false)
    var start by mutableIntStateOf(0)
    var jump by mutableStateOf<Int?>(null)
    var more by mutableStateOf(false)
    private var end = 0
    private var anchor = 0

    fun open(repository: LibraryRepository, target: LibraryQuery, refresh: Boolean = false) {
        work?.cancel()
        fetch?.cancel()
        repo = repository
        query = target
        if (!refresh) {
            rows = LibraryRows()
            genres = emptyList()
            decades = emptyList()
            alphabet = emptyList()
            start = 0
            anchor = 0
        }
        jump = null
        more = false
        loading = rows.size == 0
        val api = repo.api
        val kind = if (query.tv) "tv" else "movie"
        val id = query.library.id
        work = scope.launch {
            launch { optional { genres = api.genres(id) } }
            launch { optional { decades = api.decades(id, kind) } }
            if (query.supportsAlphabet) launch {
                optional { alphabet = api.alphabet(id, kind, target.genre, target.decades) }
            }
        }
        val offset = if (refresh && anchor >= LibraryPageSize) (anchor - 48).coerceAtLeast(0) else 0
        load(offset, replace = true, useCache = !refresh)
    }

    private suspend fun optional(block: suspend () -> Unit) {
        try { block() } catch (e: CancellationException) { throw e } catch (_: Exception) {
            // Missing filter choices must not prevent the grid from loading.
        }
    }

    fun jumpTo(offset: Int) {
        load((offset - 48).coerceAtLeast(0), replace = true, target = offset)
    }

    fun visible(first: Int, last: Int) {
        if (loading || jump != null || fetch?.isActive == true || rows.size == 0) return
        anchor = start + first
        nextPage(first, last, rows.size, start, end, more)?.let { load(it) }
    }

    private fun load(offset: Int, replace: Boolean = false, target: Int? = null, useCache: Boolean = false) {
        fetch?.cancel()
        fetch = scope.launch {
            try {
                if (useCache) repo.cached(query)?.takeIf { it.size > 0 }?.let {
                    rows = it
                    loading = false
                }
                val prepend = !replace && offset < start
                val limit = if (prepend) start - offset else LibraryPageSize
                val result = repo.page(query, offset, limit)
                ensureActive()
                when {
                    replace -> {
                        start = offset
                        rows = result
                        jump = target?.minus(start)?.coerceIn(0, (rows.size - 1).coerceAtLeast(0))
                    }
                    prepend -> {
                        start = offset
                        rows = result.append(rows)
                    }
                    else -> rows = rows.append(result)
                }
                if (!prepend) {
                    end = offset + result.size
                    more = result.size == limit
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                onError(e.message ?: "Could not load library")
            } finally {
                if (isActive) loading = false
            }
        }
    }
}
