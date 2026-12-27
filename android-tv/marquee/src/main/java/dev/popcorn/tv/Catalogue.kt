package dev.popcorn.tv

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext

fun showFocusKey(show: ShowSummary) = "${show.libraryId}\n${show.title}"

sealed class Title {
    data class Film(val item: PopItem) : Title()
    data class Series(val show: ShowSummary) : Title()

    val name get() = when (this) {
        is Film -> item.showTitle.ifBlank { item.title }
        is Series -> show.title
    }
    val id get() = when (this) {
        is Film -> item.id.toString()
        is Series -> showFocusKey(show)
    }
    val synopsis get() = when (this) {
        is Film -> item.overview.ifBlank { item.tagline }
        is Series -> show.overview
    }
    val metadata get() = when (this) {
        is Film -> listOf(
            if (item.kind == "episode") item.episodeLabel else item.year.takeIf { it > 0 }?.toString(),
            fmtDuration(item.durationMs), item.officialRating,
            when {
                item.width >= 3800 -> "4K"
                item.width >= 1280 -> "HD"
                else -> ""
            },
            item.genres, score(item.rating)
        )
        is Series -> listOf(show.yearsLabel(), when (show.seasonCount) {
            0 -> "Series"
            1 -> "1 season"
            else -> "${show.seasonCount} seasons"
        }, show.genres, score(show.rating))
    }.filterNotNull().filter(String::isNotBlank).joinToString("   ·   ")

    fun art(session: Session, wide: Boolean): String {
        val (key, version) = when (this) {
            is Film -> if (wide) item.id to item.backdropMtimeUnix else item.id to item.posterMtimeUnix
            is Series -> if (wide) show.backdropItemId to show.backdropMtimeUnix else show.posterItemId to show.posterMtimeUnix
        }
        return imageUrl(session, key, if (wide) "backdrop" else "poster", version, if (wide) 1280 else 400)
    }

    private fun score(value: Double) = if (value > 0) "★ %.1f".format(value) else ""
}

val PopItem.episodeLabel get() = "S${seasonNumber} E${episodeNumber}   ${episodeTitle.ifBlank { title }}"
data class Shelf(val label: String, val titles: List<Title>)

fun Watchlist.titles() = items.map(Title::Film) + shows.map(Title::Series)

fun HomePayload.shelves(): List<Shelf> = buildList {
    for (row in sections) {
        val entries = row.entries.mapNotNull { it.item?.let(Title::Film) ?: it.show?.let(Title::Series) }
        val titles = entries + row.items.map(Title::Film) + row.shows.map(Title::Series)
        if (titles.isNotEmpty()) add(Shelf(row.title.ifBlank { "Spotlight" }, titles.distinctBy { it.id }))
    }
    if (isEmpty()) {
        add(Shelf("Continue watching", (continueMovies + continueEpisodes).map(Title::Film)))
        add(Shelf("Films", (recentMovies + homeMovies).distinctBy { it.id }.map(Title::Film)))
        add(Shelf("Series", (recentShows + homeShows).distinctBy(::showFocusKey).map(Title::Series)))
        add(Shelf("My list", watchlist.titles()))
    }
}.filter { it.titles.isNotEmpty() }

suspend fun Api.findTitles(term: String): List<Title> = coroutineScope {
    val films = async { searchMovies(term).map(Title::Film) }
    val shows = async { searchShows(term).map(Title::Series) }
    films.await() + shows.await()
}

const val columns = 8
const val pageSize = 8 * columns
suspend fun Api.page(library: Library, page: Int): List<Title> = withContext(Dispatchers.IO) {
    val query = LibraryQuery(library)
    val rows = libraryRows(query, libraryPage(query, page * pageSize, pageSize + 1))
    rows.items.map(Title::Film) + rows.shows.map(Title::Series)
}

fun PlaybackProgress?.resumeAt() = if (this != null && progressResumable(positionMs, durationMs)) positionMs else 0L

fun nextEpisode(episodes: List<PopItem>, progress: Map<Long, PlaybackProgress>): PopItem? =
    episodes.firstOrNull { progress[it.id].resumeAt() > 0 }
        ?: episodes.firstOrNull { progress[it.id]?.completed != true }
        ?: episodes.firstOrNull()

data class GridPosition(val page: Int, val index: Int)

// Up from the very first row returns to the menu. Keep the column across
// server pages and clamp it only for the final, partially filled row.
fun verticalStep(index: Int, direction: Int, size: Int, page: Int, more: Boolean): GridPosition? {
    val destination = index + direction * columns
    return when {
        destination < 0 && page == 0 -> null
        destination < 0 -> GridPosition(page - 1, pageSize + destination)
        destination < size -> GridPosition(page, destination)
        more -> GridPosition(page + 1, index % columns)
        index / columns < (size - 1) / columns -> GridPosition(page, size - 1)
        else -> GridPosition(page, index)
    }
}
