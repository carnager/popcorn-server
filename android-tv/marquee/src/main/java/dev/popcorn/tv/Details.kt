package dev.popcorn.tv

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*

@Composable
fun Details(session: Session, api: Api, home: HomePayload, target: Title, lastPlayed: Long?,
            play: (PopItem, Long) -> Unit, update: (HomePayload) -> Unit) {
    val scope = rememberCoroutineScope()
    val progress = remember(home) { home.progress.associateBy { it.itemId } }
    val listed = remember(home, target) { home.watchlist.titles().any { it.id == target.id } }
    val first = remember { FocusRequester() }
    var episodes by remember { mutableStateOf<List<PopItem>>(emptyList()) }
    var current by remember { mutableStateOf<PopItem?>(null) }
    var failure by remember { mutableStateOf<String?>(null) }
    var retry by remember { mutableIntStateOf(0) }
    var busy by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }

    LaunchedEffect(retry) {
        failure = null
        try {
            when (target) {
                is Title.Film -> {
                    val film = target.item
                    if (film.kind == "episode") episodes = api.episodes(film.libraryId, film.showTitle)
                    current = episodes.find { it.id == lastPlayed } ?: film
                }
                is Title.Series -> {
                    episodes = api.episodes(target.show.libraryId, target.show.title)
                    current = episodes.find { it.id == lastPlayed } ?: nextEpisode(episodes, progress)
                }
            }
            if (current == null) failure = "No episodes are available."
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) { failure = "Unable to load episodes." }
    }

    fun save(action: suspend () -> Unit) {
        if (busy) return
        busy = true
        message = ""
        scope.launch {
            try {
                action()
                update(api.home())
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                message = "Couldn’t sync changes. Refresh the library to check."
            } finally { busy = false }
        }
    }

    Stage(session, target)
    val item = current
    if (item == null) {
        if (failure != null) Status(failure.orEmpty(), { retry++ }) else Status("Finding episodes…")
        return
    }
    val picked = Title.Film(item)
    val resume = progress[item.id].resumeAt()
    val watched = progress[item.id]?.completed == true
    LaunchedEffect(Unit) { first.requestFocus() }
    Row(Modifier.fillMaxSize().padding(horizontal = 42.dp, vertical = 32.dp),
        horizontalArrangement = Arrangement.spacedBy(24.dp)) {
        Column(Modifier.weight(1f).fillMaxHeight(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Brand()
            Column(Modifier.weight(1f).fillMaxWidth(.94f).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically)) {
                Summary(picked, Modifier.widthIn(max = 510.dp), details = true)
                val cast = item.actors.take(4).joinToString("   ·   ") { it.name }
                val credits = listOf(item.directors, cast).filter(String::isNotBlank).joinToString("\n")
                if (credits.isNotEmpty()) Text(credits, color = Haze, fontSize = 13.sp, maxLines = 3,
                    overflow = TextOverflow.Ellipsis)
            }
            if (message.isNotBlank() || busy) Text(if (busy) "Saving…" else message, color = Peach, fontSize = 13.sp)
            Row(horizontalArrangement = Arrangement.spacedBy(9.dp)) {
                FocusButton(if (resume > 0) "▶   Resume  ${fmtClock(resume)}" else "▶   Play",
                    true, Modifier.focusRequester(first)) { play(item, resume) }
                if (resume > 0) FocusButton("Start over", false) { play(item, 0) }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(9.dp)) {
                FocusButton(if (listed) "✓   In my list" else "＋   My list", false) {
                    save {
                        when (target) {
                            is Title.Film -> if (listed) api.removeItemWatchlist(target.item.id)
                                else api.addItemWatchlist(target.item.id)
                            is Title.Series -> with(target.show) {
                                if (listed) api.removeShowWatchlist(libraryId, title)
                                else api.addShowWatchlist(libraryId, title)
                            }
                        }
                    }
                }
                FocusButton(if (watched) "Mark unwatched" else "Mark watched", false) {
                    save { if (watched) api.unmarkItemWatched(item.id) else api.markItemWatched(item) }
                }
            }
        }
        if (episodes.isNotEmpty()) {
            EpisodePanel(episodes, item, progress) {
                current = it
                first.requestFocus()
            }
        }
    }
}

@Composable
private fun EpisodePanel(episodes: List<PopItem>, current: PopItem,
                         progress: Map<Long, PlaybackProgress>, pick: (PopItem) -> Unit) {
    val seasons = remember(episodes) { episodes.map { it.seasonNumber }.distinct().sorted() }
    var season by remember { mutableIntStateOf(current.seasonNumber) }
    val group = remember(season, episodes) { episodes.filter { it.seasonNumber == season } }
    Column(Modifier.width(330.dp).fillMaxHeight().background(Night.copy(.88f), RoundedCornerShape(18.dp))
        .padding(18.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Caption("Episodes")
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween,
            modifier = Modifier.fillMaxWidth()) {
            FocusButton("‹", false) { season = seasons[(seasons.indexOf(season) - 1).mod(seasons.size)] }
            Text(if (season == 0) "Specials" else "Season $season", color = Paper, fontWeight = FontWeight.Bold)
            FocusButton("›", false) { season = seasons[(seasons.indexOf(season) + 1) % seasons.size] }
        }
        key(season) {
            val state = rememberLazyListState(group.indexOfFirst { it.id == current.id }.coerceAtLeast(0))
            LazyColumn(state = state, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                items(group, key = { it.id }) { episode ->
                    var focus by remember { mutableStateOf(false) }
                    val selected = episode.id == current.id
                    val p = progress[episode.id]
                    Row(Modifier.fillMaxWidth().background(when {
                        focus -> Peach
                        selected -> Plum
                        else -> Color.Transparent
                    }, RoundedCornerShape(9.dp)).onFocusChanged { focus = it.isFocused }
                        .clickable { pick(episode) }.padding(12.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Text("%02d".format(episode.episodeNumber), color = if (focus) Night else Peach)
                        Column {
                            Text(episode.episodeTitle.ifBlank { episode.title }, color = if (focus) Night else Paper,
                                fontSize = 14.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Text(when {
                                p.resumeAt() > 0 -> "Resume at ${fmtClock(p.resumeAt())}"
                                p?.completed == true -> "Watched"
                                else -> fmtDuration(episode.durationMs)
                            }, color = if (focus) Night else Haze, fontSize = 12.sp)
                        }
                    }
                }
            }
        }
    }
}
