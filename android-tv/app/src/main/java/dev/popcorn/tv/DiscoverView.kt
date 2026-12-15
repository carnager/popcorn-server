package dev.popcorn.tv

import dev.popcorn.api.TvTarget

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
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
    var tab by mutableStateOf(DiscoverTab.Trending)
    var alternate by mutableStateOf(false)
    var browseKind by mutableStateOf(BrowseKind.All)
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
    val browseKind = if (tab == DiscoverTab.Browse) state.browseKind else BrowseKind.All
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
            Text("Caramel", fontWeight = FontWeight.Bold, color = TextColor, fontSize = 23.sp)
            Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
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
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (tab == DiscoverTab.Browse) {
                TvTextField(search, "Search movies and TV shows", modifier = Modifier.width(262.dp), onChange = ::searchFor)
                VoiceSearch(::searchFor)
                if (search.isNotEmpty()) Pill("Clear", false) { searchFor(""); first.requestFocus() }
                BrowseKind.entries.forEach { kind ->
                    Pill(kind.label, browseKind == kind) { resetPosition(); state.browseKind = kind }
                }
            } else {
                val filters = when (tab) {
                    DiscoverTab.Requests -> "All requests" to "Mine"
                    DiscoverTab.Upcoming -> "Airing soon" to "Upcoming picks"
                    else -> "Movies" to "Shows"
                }
                Pill(filters.first, !alternate) { resetPosition(); state.alternate = false }
                Pill(filters.second, alternate) { resetPosition(); state.alternate = true }
                if (tab == DiscoverTab.Upcoming) Text("Trakt", color = Muted, fontSize = 13.sp)
            }
            Spacer(Modifier.weight(1f))
            Pill("Refresh", false) { refresh++ }
        }
        val rows = remember(titles, browseKind) {
            if (browseKind == BrowseKind.All) titles else titles?.filter { it.kind == browseKind.kind }
        }
        val message = when {
            error.isNotBlank() -> error
            notice.isNotBlank() -> notice
            query.length == 1 -> "Type at least two characters to search."
            rows == null -> "Loading…"
            rows.isNotEmpty() -> ""
            query.isNotEmpty() -> "No results for “$query”"
            tab == DiscoverTab.Browse -> "No recent releases. Search above to find a movie or series."
            tab == DiscoverTab.Requests -> "No requests yet"
            tab == DiscoverTab.Wanted -> "No saved titles yet"
            tab == DiscoverTab.History -> "No plays yet"
            tab == DiscoverTab.Upcoming -> "Nothing coming up"
            else -> "No suggestions right now"
        }
        if (message.isNotBlank()) Text(message, color = Muted, fontSize = 15.sp, maxLines = 2)
        if (!rows.isNullOrEmpty()) key(tab, alternate, query, browseKind) {
            val start = remember {
                if (tab == DiscoverTab.Browse && query.isEmpty() && !restore) {
                    rows.indexOfFirst { it.kind == "movie" }.coerceAtLeast(0)
                } else state.index.coerceIn(rows.indices)
            }
            var index by remember { mutableIntStateOf(start) }
            val current = rows[index.coerceIn(rows.indices)]
            val cardFocus = remember { FocusRequester() }
            val cards = @Composable { position: Int, title: DiscoverTitle ->
                val target = restore && position == start
                DiscoverCard(session, title, if (target) Modifier.focusRequester(cardFocus) else Modifier,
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
            } else if (tab == DiscoverTab.Browse) {
                DiscoverPreview(session, current, Modifier.height(112.dp))
                val sections = remember(rows) { recentSections(rows) }
                val scroll = rememberScrollState()
                Column(Modifier.weight(1f).verticalScroll(scroll), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    sections.forEach { (kind, positions) ->
                        key(kind) {
                            val rowStart = positions.indexOf(start).coerceAtLeast(0)
                            val section = remember { BringIntoViewRequester() }
                            var focused by remember { mutableStateOf(false) }
                            LaunchedEffect(focused) { if (focused) section.bringIntoView() }
                            Column(Modifier.bringIntoViewRequester(section)
                                .onFocusChanged { focused = it.hasFocus }.focusGroup(),
                                verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text("${kind.label} · Last 7 days", color = TextColor, fontSize = 16.sp,
                                    fontWeight = FontWeight.SemiBold)
                                LazyRow(state = rememberLazyListState(rowStart),
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    contentPadding = PaddingValues(bottom = 12.dp)) {
                                    items(positions.size) { i ->
                                        val position = positions[i]
                                        Box(Modifier.width(100.dp)) { cards(position, rows[position]) }
                                    }
                                }
                            }
                        }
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
                else if (action == DiscoverAction.Add || (action == DiscoverAction.Remove && tab != DiscoverTab.Wanted)) {
                    val saved = action == DiscoverAction.Add
                    titles = titles?.map { if (it.kind == title.kind && it.tmdbId == title.tmdbId) it.copy(saved = saved) else it }
                    notice = if (saved) "Saved in Caramel" else "Removed from Saved"
                }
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
                ContentScale.Crop, 600, 360, authToken = if (local) session.token else session.posterToken(artwork))
        }
        Box(Modifier.matchParentSize().background(Brush.horizontalGradient(
            0f to Surface2, .58f to Surface2, 1f to Color.Transparent)))
        Column(Modifier.fillMaxWidth(.68f).padding(horizontal = 16.dp, vertical = 10.dp)) {
            Text(title.title, color = TextColor, fontSize = 22.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val score = when {
                title.imdbRating > 0 -> "   IMDb ${formatRating(title.imdbRating)}"
                title.rating > 0 -> "   ★ ${formatRating(title.rating)}"
                else -> ""
            }
            Text(title.metadata + score, color = Accent, fontSize = 13.sp, maxLines = 1)
            Text(title.overview.ifBlank { title.reason }, color = TextColor, fontSize = 14.sp, lineHeight = 18.sp,
                maxLines = 3, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun DiscoverCard(session: Session, title: DiscoverTitle, modifier: Modifier, onFocus: () -> Unit, onClick: () -> Unit) {
    var focused by remember { mutableStateOf(false) }
    Column(modifier.onFocusChanged {
        focused = it.hasFocus
        if (it.hasFocus) onFocus()
    }.tvActivate(onClick)) {
        Box {
            DiscoverPoster(session, title, Modifier.fillMaxWidth().then(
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
private fun DiscoverPoster(session: Session, title: DiscoverTitle, modifier: Modifier) {
    Box(modifier.aspectRatio(2f / 3).clip(RoundedCornerShape(8.dp)).background(Surface2), contentAlignment = Alignment.Center) {
        Text(title.title, color = Muted, modifier = Modifier.padding(12.dp), maxLines = 4)
        if (title.posterUrl.startsWith("https://") || title.posterUrl.startsWith("http://")) {
            SizedAsyncImage(title.posterUrl, title.title, Modifier.fillMaxSize(), ContentScale.Crop, 342, 513, authToken = session.posterToken(title.posterUrl))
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
    var guide by remember { mutableStateOf<Availability?>(null) }
    val tv = title.kind == "tv"
    var attempt by remember { mutableIntStateOf(if (tv) 1 else 0) }
    var target by remember { mutableStateOf<TvTarget?>(null) }
    var manual by remember { mutableStateOf("") }
    var monitoring by remember { mutableStateOf<Boolean?>(null) }
    var confirmMonitor by remember { mutableStateOf(false) }
    val canMonitor = session.isAdmin && tv && title.tmdbId > 0 && title.episode.isBlank()
    LaunchedEffect(canMonitor, title.tmdbId) {
        if (canMonitor) monitoring = runCatching { api.monitoring(title.tmdbId) }.getOrNull()
    }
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
    val selection = target.takeIf { manual.isEmpty() }
    var check by remember(selection, attempt) { mutableStateOf<Availability?>(null) }
    LaunchedEffect(title.canRequest, attempt, selection) {
        if (title.canRequest && attempt > 0) {
            val next = if (tv && selection == null && guide?.state == "guide") guide else try {
                api.availability(title, selection)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                Availability("unreachable", "Couldn’t check availability.", null)
            }
            if (tv && selection == null) guide = next
            check = next
        }
    }
    Dialog(onDismissRequest = { if (!sending) onDismiss() }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        LaunchedEffect(title.canRequest) { close.requestFocus() }
        Row(Modifier.width(740.dp).clip(RoundedCornerShape(16.dp)).background(SurfaceColor).padding(24.dp),
            horizontalArrangement = Arrangement.spacedBy(22.dp)) {
            DiscoverPoster(session, title, Modifier.width(184.dp))
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(9.dp)) {
                Text(title.title, color = TextColor, fontSize = 23.sp, fontWeight = FontWeight.Bold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(title.metadata, color = Accent, fontSize = 14.sp)
                val scores = listOfNotNull(
                    (ratings?.imdbRating?.takeIf { it > 0 } ?: title.imdbRating).takeIf { it > 0 }?.let { "IMDb ${formatRating(it)}" },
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
                                val localName = title.libraryTitle.ifBlank { title.title }
                                val show = api.searchShows(localName).singleOrNull {
                                    it.title.equals(localName, ignoreCase = true) && (title.libraryId.isBlank() || it.libraryId == title.libraryId) &&
                                        (title.libraryId.isNotBlank() || title.year == 0 || it.year == 0 || title.year == it.year)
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
                if (canMonitor && monitoring != null) {
                    val enable = monitoring == false
                    if (confirmMonitor) {
                        Text(if (enable) "Automatically download new episodes for everyone. With an empty library for this show, this includes uploads from the last 14 days."
                            else "Stop automatically downloading new episodes for everyone?", color = Muted, fontSize = 13.sp)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            val cancel = remember { FocusRequester() }
                            LaunchedEffect(Unit) { cancel.requestFocus() }
                            FocusButton("Cancel", false, Modifier.focusRequester(cancel)) {
                                if (!sending) { close.requestFocus(); confirmMonitor = false }
                            }
                            FocusButton("Confirm", true) {
                                runAction {
                                    monitoring = api.setMonitoring(title.tmdbId, title.title, enable)
                                    close.requestFocus()
                                    confirmMonitor = false
                                }
                            }
                        }
                    } else {
                        Pill(if (enable) "Monitor new episodes" else "Monitoring · Stop", !enable) {
                            if (!sending) confirmMonitor = true
                        }
                    }
                }
                val availability = check
                if (title.canRequest) {
                    if (attempt > 0) {
                        Text(availability?.message ?: if (tv && selection == null) "Loading seasons…" else "Checking availability…", color = TextColor, fontSize = 14.sp)
                    }
                    availability?.autoApprove?.let {
                        Text(if (it) "Requests are approved automatically." else "An admin will review your request.", color = Muted, fontSize = 13.sp)
                    }
                    if (title.kind == "tv") {
                        if (title.librarySeasons.isNotEmpty()) Text("In library · Seasons ${title.librarySeasons.joinToString()}", color = Muted, fontSize = 13.sp)
                        val groups = remember(guide) { guide?.options.orEmpty().groupBy { it.season } }
                        var season by remember(groups.isEmpty()) { mutableStateOf(groups.keys.firstOrNull()) }
                        if (groups.isNotEmpty()) {
                            val seasons = remember { FocusRequester() }
                            LaunchedEffect(Unit) { seasons.requestFocus() }
                            LazyRow(Modifier.focusRequester(seasons), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                groups.keys.forEach { number ->
                                    item(key = number) {
                                        Pill("Season $number", season == number) {
                                            season = number
                                            target = null
                                            manual = ""
                                        }
                                    }
                                }
                            }
                            val choices = groups[season].orEmpty()
                            key(season) {
                                LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    items(choices.size) { i ->
                                        val option = choices[i]
                                        if (option.owned) Text(option.description, color = Muted, fontSize = 13.sp)
                                        else Pill(option.description, target?.label == option.label) {
                                            manual = ""
                                            target = option
                                        }
                                    }
                                }
                            }
                        }
                        TvTextField(manual, "Request for later · e.g. 2 or S02E03") {
                            manual = it
                            target = TvTarget.parse(it)
                            error = ""
                        }
                        if (manual.isNotBlank() && target == null) Text("Enter a season or episode.", color = Accent, fontSize = 13.sp)
                    }
                    TvTextField(note, "Note (optional)") { note = it }
                }
                if (error.isNotBlank()) Text(error, color = Accent, fontSize = 13.sp)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FocusButton("Close", false, Modifier.focusRequester(close)) { if (!sending) onDismiss() }
                    if (title.canRequest) {
                        if (attempt == 0 || availability?.state in listOf("busy", "unreachable", "guide_error")) {
                            FocusButton(if (attempt > 0) "Retry check" else if (tv) "Seasons & episodes" else "Check availability", false) {
                                if (!sending) { close.requestFocus(); attempt++ }
                            }
                        }
                        val label = if (tv) target?.let { "Request ${it.label}" } else when (availability?.state) {
                            null -> if (attempt == 0) "Send request" else "Request without waiting"
                            "available" -> "Send request"
                            "missing", "filtered" -> "Request for later"
                            else -> "Request anyway"
                        }
                        if (label != null && (selection == null || availability != null)) {
                            val submit = remember { FocusRequester() }
                            LaunchedEffect(target) {
                                if (target != null && manual.isEmpty()) submit.requestFocus()
                            }
                            FocusButton(if (sending) "Sending…" else label, true, Modifier.focusRequester(submit)) {
                                val part = target
                                runAction { onSent(api.createRequest(title, listOfNotNull(part?.season), note, part?.episode)) }
                            }
                        }
                    }
                }
            }
        }
    }
}


private fun Session.posterToken(url: String) =
    if (url.startsWith(server.trimEnd('/') + "/caramel/api/v1/tmdb/poster/")) token else ""
