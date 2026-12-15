package dev.popcorn.tv

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

internal class DiscoverState {
    var tab by mutableStateOf(DiscoverTab.Browse)
    var alternate by mutableStateOf(false)
    var search by mutableStateOf("")
    var index = 0
    var restore = false
}

@Composable
internal fun DiscoverView(
    session: Session, state: DiscoverState, visible: Boolean, requestsRevision: Long,
    onOpenShow: (ShowSummary) -> Unit, onOpen: (PopItem) -> Unit,
) {
    val api = remember(session) { Api(session) }
    val tab = state.tab
    val alternate = state.alternate
    val search = state.search
    val query = if (tab == DiscoverTab.Browse) search.trim() else ""
    var refresh by remember(tab, alternate, query) { mutableIntStateOf(0) }
    var titles by remember(tab, alternate, query) { mutableStateOf<List<DiscoverTitle>?>(null) }
    var error by remember(tab, alternate, query) { mutableStateOf("") }
    var selected by remember { mutableStateOf<DiscoverTitle?>(null) }
    var notice by remember { mutableStateOf("") }
    val first = remember { FocusRequester() }
    val returning = remember { state.restore }
    var restore by remember { mutableStateOf(returning) }
    LaunchedEffect(Unit) {
        state.restore = false
        first.requestFocus()
    }
    LaunchedEffect(notice) { if (notice.isNotBlank()) { delay(3000); notice = "" } }
    LaunchedEffect(api, tab, alternate, query, refresh, visible, requestsRevision) {
        if (!visible) return@LaunchedEffect
        error = ""
        if (query.length == 1) return@LaunchedEffect
        if (query.isNotEmpty()) delay(350)
        try {
            do {
                val loaded = api.discover(tab, query, alternate, refresh = refresh > 0)
                titles = loaded
                if (tab != DiscoverTab.Requests) break
                selected?.let { current ->
                    loaded.firstOrNull { it.requestId == current.requestId }?.let { selected = it }
                }
                delay(15000)
            } while (true)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: "Could not load titles"
        }
    }

    fun resetPosition() {
        restore = false
        state.index = 0
    }
    fun searchFor(text: String) {
        resetPosition()
        state.search = text
    }
    Column(Modifier.fillMaxSize().padding(horizontal = 28.dp), verticalArrangement = Arrangement.spacedBy(9.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Text("Discover", fontWeight = FontWeight.Bold, color = TextColor, fontSize = 23.sp)
            Spacer(Modifier.weight(1f))
            DiscoverTab.entries.forEach { entry ->
                Pill(entry.label, tab == entry, modifier = if (tab == entry) Modifier.focusRequester(first) else Modifier) {
                    if (tab == entry) refresh++ else {
                        resetPosition()
                        state.alternate = false
                        state.tab = entry
                    }
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (tab == DiscoverTab.Browse) {
                TvTextField(search, "Search TMDb for a movie or series", modifier = Modifier.width(310.dp), onChange = ::searchFor)
                VoiceSearch(::searchFor)
                if (search.isNotEmpty()) Pill("Clear", false) { searchFor(""); first.requestFocus() }
                else Text("New releases · Last 7 days", color = Muted, fontSize = 14.sp)
            } else {
                val filters = when (tab) {
                    DiscoverTab.Requests -> "All requests" to "Mine"
                    DiscoverTab.Upcoming -> "Airing soon" to "Upcoming picks"
                    else -> "Movies" to "Shows"
                }
                Pill(filters.first, !alternate) { resetPosition(); state.alternate = false }
                Pill(filters.second, alternate) { resetPosition(); state.alternate = true }
                if (tab != DiscoverTab.Requests) Text("Trakt", color = Muted, fontSize = 13.sp)
            }
            Spacer(Modifier.weight(1f))
            Pill("Refresh", false) { refresh++ }
        }
        val rows = titles
        val message = when {
            error.isNotBlank() -> error
            notice.isNotBlank() -> notice
            query.length == 1 -> "Type at least two characters to search."
            rows == null -> "Loading…"
            rows.isNotEmpty() -> ""
            query.isNotEmpty() -> "No results for “$query”"
            tab == DiscoverTab.Browse -> "No recent releases. Search above to find a movie or series."
            tab == DiscoverTab.Requests -> "No requests yet"
            tab == DiscoverTab.Wanted -> "No titles missing from your Trakt watchlist"
            tab == DiscoverTab.Upcoming -> "Nothing coming up"
            else -> "No suggestions right now"
        }
        if (message.isNotBlank()) Text(message, color = Muted, fontSize = 15.sp, maxLines = 2)
        if (!rows.isNullOrEmpty()) key(tab, alternate, query) {
            val start = remember { state.index.coerceIn(rows.indices) }
            var index by remember { mutableIntStateOf(start) }
            val current = rows[index.coerceIn(rows.indices)]
            val cardFocus = remember { FocusRequester() }
            val cards = @Composable { position: Int, title: DiscoverTitle ->
                val target = restore && position == start
                DiscoverCard(title, if (target) Modifier.focusRequester(cardFocus) else Modifier,
                    onFocus = { index = position; state.index = position },
                    onClick = { selected = title })
                if (target) LaunchedEffect(Unit) {
                    cardFocus.requestFocus()
                    restore = false
                }
            }
            if (tab == DiscoverTab.Requests || query.isNotBlank()) {
                LazyVerticalGrid(
                    columns = GridCells.Adaptive(130.dp), state = rememberLazyGridState(start),
                    contentPadding = PaddingValues(top = 4.dp, bottom = 32.dp),
                    horizontalArrangement = Arrangement.spacedBy(14.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    items(rows.size, key = if (tab == DiscoverTab.Requests) { i -> rows[i].requestId } else null) { i ->
                        cards(i, rows[i])
                    }
                }
            } else {
                DiscoverPreview(session, current, Modifier.weight(1f))
                LazyRow(
                    state = rememberLazyListState(start),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    contentPadding = PaddingValues(bottom = 26.dp),
                ) {
                    items(rows.size) { i -> Box(Modifier.width(110.dp)) { cards(i, rows[i]) } }
                }
            }
        }
    }
    selected?.let { title ->
        DiscoverDialog(api, session, tab, title, onDismiss = { selected = null },
            onOpen = { state.restore = true; onOpen(it) },
            onOpenShow = { state.restore = true; onOpenShow(it) },
            onAction = { action ->
                selected = null
                if (tab == DiscoverTab.Requests) refresh++
                else if (action == DiscoverAction.Add) notice = "Added to Trakt watchlist"
                else {
                    titles = titles.orEmpty() - title
                    if (titles.isNullOrEmpty()) first.requestFocus()
                }
            }) { result ->
            titles = titles?.map {
                if (it == title) it.copy(status = result.status, statusMessage = result.statusMessage) else it
            }
            selected = result
            if (tab == DiscoverTab.Requests) refresh++
        }
    }
}

@Composable
private fun DiscoverPreview(session: Session, title: DiscoverTitle, modifier: Modifier) {
    Box(modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(Surface2)) {
        val local = title.libraryItemId > 0
        val artwork = if (local) imageUrl(session, title.libraryItemId, "backdrop", width = 780) else title.posterUrl
        if (artwork.startsWith("https://") || artwork.startsWith("http://")) {
            SizedAsyncImage(artwork, null, Modifier.align(Alignment.CenterEnd).fillMaxHeight().fillMaxWidth(.42f),
                ContentScale.Crop, 600, 360, authToken = if (local) session.token else "")
        }
        Box(Modifier.matchParentSize().background(Brush.horizontalGradient(
            0f to Surface2, .58f to Surface2, 1f to Color.Transparent)))
        Column(Modifier.fillMaxWidth(.68f).padding(horizontal = 16.dp, vertical = 10.dp)) {
            Text(title.title, color = TextColor, fontSize = 22.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val score = if (title.rating > 0) "   ★ ${formatRating(title.rating)}" else ""
            Text(title.metadata + score, color = Accent, fontSize = 13.sp, maxLines = 1)
            Text(title.overview.ifBlank { title.reason }, color = TextColor, fontSize = 14.sp, lineHeight = 18.sp,
                maxLines = 3, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun DiscoverCard(title: DiscoverTitle, modifier: Modifier, onFocus: () -> Unit, onClick: () -> Unit) {
    var focused by remember { mutableStateOf(false) }
    Column(modifier.onFocusChanged {
        focused = it.hasFocus
        if (it.hasFocus) onFocus()
    }.tvActivate(onClick)) {
        Box {
            DiscoverPoster(title, Modifier.fillMaxWidth().then(
                if (focused) Modifier.border(3.dp, Accent, RoundedCornerShape(8.dp)) else Modifier
            ))
            if (title.status in listOf("downloading", "copying") && title.progress > 0) {
                Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(5.dp).background(Surface3)) {
                    Box(Modifier.fillMaxHeight().fillMaxWidth(title.progress / 100f).background(Accent))
                }
            }
        }
        Text(title.title, color = if (focused) Accent else TextColor, fontSize = 14.sp,
            fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(title.stage.ifBlank { title.metadata }, color = Muted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
private fun DiscoverPoster(title: DiscoverTitle, modifier: Modifier) {
    Box(modifier.aspectRatio(2f / 3).clip(RoundedCornerShape(8.dp)).background(Surface2), contentAlignment = Alignment.Center) {
        Text(title.title, color = Muted, modifier = Modifier.padding(12.dp), maxLines = 4)
        if (title.posterUrl.startsWith("https://") || title.posterUrl.startsWith("http://")) {
            SizedAsyncImage(title.posterUrl, title.title, Modifier.fillMaxSize(), ContentScale.Crop, 342, 513)
        }
    }
}

@Composable
private fun DiscoverDialog(
    api: Api, session: Session, tab: DiscoverTab, title: DiscoverTitle, onDismiss: () -> Unit,
    onOpen: (PopItem) -> Unit, onOpenShow: (ShowSummary) -> Unit,
    onAction: (DiscoverAction) -> Unit, onSent: (DiscoverTitle) -> Unit,
) {
    var confirm by remember(title.requestId, title.status) { mutableStateOf<DiscoverAction?>(null) }
    var ratings by remember { mutableStateOf<ExternalRatings?>(null) }
    var check by remember { mutableStateOf<Availability?>(null) }
    var attempt by remember { mutableIntStateOf(0) }
    var seasons by remember { mutableStateOf("") }
    var note by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    val close = remember { FocusRequester() }
    fun runAction(block: suspend () -> Unit) {
        if (sending) return
        sending = true
        error = ""
        scope.launch {
            try {
                block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.message ?: "Action failed"
            } finally {
                sending = false
            }
        }
    }
    LaunchedEffect(Unit) {
        if (title.tmdbId > 0) ratings = runCatching { api.discoverRatings(title) }.getOrNull()
    }
    LaunchedEffect(title.canRequest, attempt) {
        if (title.canRequest) {
            check = null
            check = runCatching { api.availability(title) }.getOrElse {
                Availability("unreachable", "Couldn’t check availability.", null)
            }
        }
    }
    Dialog(onDismissRequest = { if (!sending) onDismiss() }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        LaunchedEffect(title.canRequest) { close.requestFocus() }
        Row(Modifier.width(740.dp).clip(RoundedCornerShape(16.dp)).background(SurfaceColor).padding(24.dp),
            horizontalArrangement = Arrangement.spacedBy(22.dp)) {
            DiscoverPoster(title, Modifier.width(184.dp))
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(9.dp)) {
                Text(title.title, color = TextColor, fontSize = 23.sp, fontWeight = FontWeight.Bold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(title.metadata, color = Accent, fontSize = 14.sp)
                val scores = listOfNotNull(
                    ratings?.imdbRating?.takeIf { it > 0 }?.let { "IMDb ${formatRating(it)}" },
                    (ratings?.tmdbRating?.takeIf { it > 0 } ?: title.rating).takeIf { it > 0 }?.let { "TMDb ${formatRating(it)}" },
                    ratings?.rottenTomatoesRating?.takeIf { it > 0 }?.let { "Rotten Tomatoes $it%" },
                    ratings?.metacriticRating?.takeIf { it > 0 }?.let { "Metacritic $it" },
                )
                if (scores.isNotEmpty()) Text(scores.joinToString("   "), color = TextColor, fontSize = 13.sp)
                if (title.overview.isNotBlank()) Text(title.overview, color = TextColor, fontSize = 14.sp, lineHeight = 19.sp, maxLines = 4, overflow = TextOverflow.Ellipsis)
                if (title.reason.isNotBlank()) Text(title.reason, color = Muted, fontSize = 13.sp)
                if (title.statusMessage.isNotBlank()) Text(title.statusMessage, color = Muted, fontSize = 13.sp)
                if (title.libraryItemId > 0 || (title.inLibrary && title.kind == "tv" && title.episode.isBlank())) {
                    FocusButton("Open in library", true) {
                        runAction {
                            if (title.libraryItemId > 0) onOpen(api.item(title.libraryItemId))
                            else {
                                val show = api.searchShows(title.title).singleOrNull {
                                    it.title.equals(title.title, ignoreCase = true) &&
                                        (title.year == 0 || it.year == 0 || title.year == it.year)
                                } ?: error("No unique library match. Use library search to choose the series.")
                                onOpenShow(show)
                            }
                        }
                    }
                }
                val actions = title.actions(tab, session)
                if (actions.isNotEmpty()) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        val pending = confirm
                        if (pending == null) {
                            actions.forEach { action ->
                                Pill(action.label, false) { if (!sending) confirm = action }
                            }
                        } else {
                            val cancel = remember { FocusRequester() }
                            LaunchedEffect(pending) { cancel.requestFocus() }
                            FocusButton("Back", false, Modifier.focusRequester(cancel)) {
                                if (!sending) { close.requestFocus(); confirm = null }
                            }
                            FocusButton(if (sending) "Saving…" else "Confirm · ${pending.label}", true) {
                                runAction {
                                    api.discoverAction(title, pending)
                                    onAction(pending)
                                }
                            }
                        }
                    }
                }
                val availability = check
                if (title.canRequest) {
                    Text(availability?.message ?: "Checking availability…", color = TextColor, fontSize = 14.sp)
                    availability?.autoApprove?.let {
                        Text(if (it) "Requests are approved automatically." else "An admin will review your request.", color = Muted, fontSize = 13.sp)
                    }
                    if (title.kind == "tv") {
                        if (title.librarySeasons.isNotEmpty()) Text("In library · Seasons ${title.librarySeasons.joinToString()}", color = Muted, fontSize = 13.sp)
                        TvTextField(seasons, if (title.inLibrary) "Seasons to request (e.g. 2, 3)" else "Seasons (blank for all)") { seasons = it; error = "" }
                    }
                    TvTextField(note, "Note (optional)") { note = it }
                }
                if (error.isNotBlank()) Text(error, color = Accent, fontSize = 13.sp)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FocusButton("Close", false, Modifier.focusRequester(close)) { if (!sending) onDismiss() }
                    if (title.canRequest) {
                        val label = when (availability?.state) {
                            null -> "Request without waiting"
                            "available" -> "Send request"
                            "missing", "filtered" -> "Request for later"
                            else -> "Request anyway"
                        }
                        FocusButton(if (sending) "Sending…" else label, true) {
                            val numbers = parseSeasons(seasons)
                            if (numbers == null || (title.inLibrary && numbers.isEmpty())) {
                                error = "Enter season numbers, for example 2, 3."
                            } else {
                                runAction { onSent(api.createRequest(title, numbers, note)) }
                            }
                        }
                        if (availability?.state in listOf("busy", "unreachable")) {
                            FocusButton("Retry check", false) { if (!sending) { close.requestFocus(); attempt++ } }
                        }
                    }
                }
            }
        }
    }
}
