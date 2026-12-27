package dev.popcorn.tv

import androidx.compose.ui.platform.LocalContext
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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.Icon
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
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
    var mixSearch by mutableStateOf("")
    var mix by mutableStateOf<List<DiscoverTitle>>(emptyList())
    var index = 0
    var restore = false
}

@Composable
internal fun DiscoverView(
    session: Session, state: DiscoverState, visible: Boolean, requestsRevision: Long,
    onPerson: (FilmPerson) -> Unit, onWatchlistChanged: () -> Unit, onOpenShow: (ShowSummary) -> Unit, onOpen: (PopItem) -> Unit,
) {
    val api = remember(session) { Api(session) }
    val tab = state.tab
    val alternate = state.alternate
    val browseKind = if (tab == DiscoverTab.Browse) state.browseKind else BrowseKind.All
    val mixing = tab == DiscoverTab.Mixer
    val mix = if (mixing) state.mix else emptyList()
    val search = if (mixing) state.mixSearch else state.search
    val query = if (mixing || tab == DiscoverTab.Browse) search.trim() else ""
    var refresh by remember(tab, alternate, query, mix) { mutableIntStateOf(0) }
    var titles by remember(tab, alternate, query, mix) { mutableStateOf<List<DiscoverTitle>?>(null) }
    var error by remember(tab, alternate, query, mix) { mutableStateOf("") }
    var selected by remember { mutableStateOf<DiscoverTitle?>(null) }
    val first = remember { FocusRequester() }
    val returning = remember { state.restore }
    var restore by remember { mutableStateOf(returning) }
    LaunchedEffect(Unit) {
        state.restore = false
        first.requestFocus()
    }
    LaunchedEffect(api, tab, alternate, query, mix, refresh, visible, requestsRevision) {
        if (!visible) return@LaunchedEffect
        error = ""
        if (query.length == 1) return@LaunchedEffect
        if (query.isNotEmpty()) delay(350)
        try {
            do {
                val loaded = api.discover(tab, query, alternate, refresh = refresh > 0, mix = mix.map { it.tmdbId })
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
        if (mixing) state.mixSearch = text else state.search = text
    }
    Column(Modifier.fillMaxSize().padding(horizontal = 28.dp), verticalArrangement = Arrangement.spacedBy(9.dp)) {
        if (novaEdition) {
            CaramelToolbar(state, first, onReset = ::resetPosition, onRefresh = { refresh++ })
        } else {
            Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                DiscoverTab.entries.forEach { entry ->
                    val modifier = if (tab == entry) Modifier.focusRequester(first) else Modifier
                    val change: () -> Unit = {
                        if (tab == entry) refresh++ else {
                            resetPosition()
                            state.alternate = false
                            state.tab = entry
                        }
                    }
                    Pill(entry.label, tab == entry, modifier = modifier, onClick = change)
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                if (mixing) {
                    if (mix.size < 4) {
                        TvTextField(search, "Add a movie · ${mix.size}/4", modifier = Modifier.width(240.dp), onChange = ::searchFor)
                        VoiceSearch(::searchFor)
                        if (search.isNotEmpty()) Pill("Clear", false) { searchFor(""); first.requestFocus() }
                    }
                    Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        mix.forEach { movie ->
                            Pill("${movie.title}  ×", true) {
                                first.requestFocus()
                                resetPosition()
                                state.mix = mix - movie
                            }
                        }
                    }
                } else if (tab == DiscoverTab.Browse) {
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
                if (!mixing) Spacer(Modifier.weight(1f))
                Pill("Refresh", false) { refresh++ }
            }
        }
        val rows = remember(titles, browseKind, mixing, mix, query) {
            if (mixing && query.isNotBlank()) titles?.filter { hit ->
                hit.kind == "movie" && hit.tmdbId > 0 && mix.none { it.tmdbId == hit.tmdbId }
            }?.distinctBy { it.tmdbId }
            else if (browseKind == BrowseKind.All) titles else titles?.filter { it.kind == browseKind.kind }
        }
        val message = when {
            error.isNotBlank() -> error
            query.length == 1 -> "Type at least two characters to search."
            rows == null -> "Loading…"
            mixing && query.isNotEmpty() && rows.isNotEmpty() -> "Select a movie to add it to your mix."
            mixing && query.isEmpty() && mix.isEmpty() -> "Choose up to four movies. Shared suggestions appear first."
            rows.isNotEmpty() -> ""
            query.isNotEmpty() -> "No results for “$query”"
            tab == DiscoverTab.Browse -> "No recent releases. Search above to find a movie or series."
            tab == DiscoverTab.Requests -> "No requests yet"
            tab == DiscoverTab.Upcoming -> "Nothing coming up"
            else -> "No suggestions right now"
        }
        if (message.isNotBlank()) {
            if (nova && rows.isNullOrEmpty()) {
                Column(Modifier.fillMaxWidth().weight(1f).clip(RoundedCornerShape(20.dp)).background(SurfaceColor)
                    .padding(32.dp), verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically)) {
                    NovaLabel(if (tab == DiscoverTab.Browse) "New this week" else tab.label)
                    Text(message, color = TextColor, fontWeight = FontWeight.Bold,
                        fontSize = 22.sp, maxLines = 4, overflow = TextOverflow.Ellipsis)
                    if (error.isNotBlank()) FocusButton("Try again", false) { refresh++ }
                }
            } else Text(message, color = Muted, fontSize = 15.sp, maxLines = 2)
        }
        if (!rows.isNullOrEmpty()) key(tab, alternate, query, browseKind, mix) {
            val start = remember {
                if (tab == DiscoverTab.Browse && query.isEmpty() && !restore) {
                    rows.indexOfFirst { it.kind == "movie" }.coerceAtLeast(0)
                } else state.index.coerceIn(rows.indices)
            }
            val cursor = remember { mutableIntStateOf(start) }
            fun activate(title: DiscoverTitle) {
                if (mixing && query.isNotBlank()) {
                    first.requestFocus()
                    state.mix = mix + title
                    searchFor("")
                } else selected = title
            }
            if (nova) {
                CaramelList(session, rows, start, restore, tab, cursor, first, {
                    state.index = it
                    restore = false
                }, ::activate)
            } else {
                var index by cursor
                val current = rows[index.coerceIn(rows.indices)]
                val cardFocus = remember { FocusRequester() }
                val cards = @Composable { position: Int, title: DiscoverTitle ->
                    val target = restore && position == start
                    DiscoverCard(session, title, if (target) Modifier.focusRequester(cardFocus) else Modifier,
                        onFocus = { index = position; state.index = position },
                        onClick = { activate(title) })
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
                    DiscoverPreview(session, current, Modifier.weight(1f), mixing)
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
    }
    selected?.let { title ->
        DiscoverDialog(api, session, tab, title, onDismiss = { selected = null },
            onPerson = if (novaEdition) ({ person -> state.restore = true; onPerson(person) }) else null,
            onOpen = { state.restore = true; onOpen(it) },
            onOpenShow = { state.restore = true; onOpenShow(it) },
            onWatchlist = { listed ->
                selected = title.copy(saved = listed)
                titles = titles?.map { if (it.identity() == title.identity()) it.copy(saved = listed) else it }
                onWatchlistChanged()
            },
            onAction = { _ ->
                selected = null
                if (tab == DiscoverTab.Requests) refresh++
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
private fun DiscoverPreview(session: Session, title: DiscoverTitle, modifier: Modifier, mixing: Boolean = false) {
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
            Text(if (mixing) title.reason else title.overview.ifBlank { title.reason }, color = TextColor, fontSize = 14.sp, lineHeight = 18.sp,
                maxLines = 3, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
internal fun DiscoverCard(session: Session, title: DiscoverTitle, modifier: Modifier, onFocus: () -> Unit, onClick: () -> Unit) {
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
internal fun DiscoverPoster(session: Session, title: DiscoverTitle, modifier: Modifier, thumbnail: Boolean = false) {
    Box(modifier.aspectRatio(2f / 3).clip(RoundedCornerShape(8.dp)).background(Surface2), contentAlignment = Alignment.Center) {
        if (!nova || title.posterUrl.isBlank()) Text(title.title, color = Muted, modifier = Modifier.padding(8.dp), maxLines = 4, overflow = TextOverflow.Ellipsis)
        if (title.posterUrl.startsWith("https://") || title.posterUrl.startsWith("http://")) {
            SizedAsyncImage(title.posterUrl, title.title, Modifier.fillMaxSize(), ContentScale.Crop,
                if (thumbnail) 96 else 342, if (thumbnail) 144 else 513, authToken = session.posterToken(title.posterUrl))
        }
    }
}

@Composable
private fun DetailButton(
    label: String, primary: Boolean, modifier: Modifier = Modifier,
    icon: ImageVector? = null, active: Boolean = false, onClick: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    val shape = RoundedCornerShape(9.dp)
    val color = if (focused) Bg else if (active) Teal else if (primary) Accent else TextColor
    Row(
        modifier.clip(shape)
            .background(if (focused) Accent else if (primary) Accent.copy(alpha = .14f) else Surface3)
            .border(if (focused) 2.dp else 1.dp, if (focused) FocusGlow else if (active) Teal else if (primary) Accent else Line, shape)
            .onFocusChanged { focused = it.hasFocus }.tvActivate(onClick)
            .padding(horizontal = 11.dp, vertical = 9.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) Icon(icon, null, Modifier.size(17.dp), tint = color)
        Text(label, color = color, fontSize = 13.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

private val DiscoverAction.shortLabel: String get() = when (this) {
    DiscoverAction.Hide -> "Hide"
    else -> label
}

private val DiscoverAction.icon: ImageVector get() = when (this) {
    DiscoverAction.Hide -> Icons.Filled.VisibilityOff
    DiscoverAction.Approve -> Icons.Filled.Check
    DiscoverAction.Decline, DiscoverAction.Cancel -> Icons.Filled.Close
}

@Composable
private fun DiscoverSynopsis(title: DiscoverTitle) {
    var clipped by remember(title.overview) { mutableStateOf(false) }
    var expanded by remember { mutableStateOf(false) }
    var focused by remember { mutableStateOf(false) }
    val shape = RoundedCornerShape(6.dp)
    Column(
        if (clipped) Modifier.clip(shape)
            .background(if (focused) Surface3 else Color.Transparent)
            .border(1.dp, if (focused) Accent else Color.Transparent, shape)
            .onFocusChanged { focused = it.hasFocus }
            .tvActivate { expanded = true }
            .padding(horizontal = 8.dp, vertical = 5.dp)
        else Modifier,
    ) {
        Text(title.overview, color = TextColor, fontSize = 14.sp, lineHeight = 19.sp,
            maxLines = 4, overflow = TextOverflow.Ellipsis,
            onTextLayout = { clipped = it.hasVisualOverflow })
        if (clipped) Text("More", color = Accent, fontSize = 13.sp, fontWeight = FontWeight.Bold,
            modifier = Modifier.padding(vertical = 3.dp))
    }
    if (expanded) {
        ShowFullTextDialog(title.title, title.metadata, title.overview, emptyList()) { expanded = false }
    }
}

@Composable
internal fun DiscoverDialog(
    api: Api, session: Session, tab: DiscoverTab?, title: DiscoverTitle, onDismiss: () -> Unit,
    onOpen: (PopItem) -> Unit, onOpenShow: (ShowSummary) -> Unit,
    onWatchlist: (Boolean) -> Unit, onAction: (DiscoverAction) -> Unit,
    onPerson: ((FilmPerson) -> Unit)? = null, onSent: (DiscoverTitle) -> Unit,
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
    var sending by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val close = remember { FocusRequester() }
    val trailer = remember { FocusRequester() }
    val showBookmark = title.tmdbId > 0 && title.episode.isBlank() && tab != DiscoverTab.Requests
    var listed by remember(title.kind, title.tmdbId) { mutableStateOf<Boolean?>(if (title.saved) true else null) }
    LaunchedEffect(title.kind, title.tmdbId) {
        if (showBookmark && listed == null) listed = runCatching { api.onWatchlist(title) }.getOrNull()
    }
    val details by produceState(title, title.kind, title.tmdbId) {
        if (title.tmdbId > 0) {
            try {
                value = api.discoverDetails(title)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Keep the shelf metadata when the catalogue is unavailable.
            }
        }
    }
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
        LaunchedEffect(Unit) { trailer.requestFocus() }
        val shape = RoundedCornerShape(16.dp)
        Column(
            Modifier.width(if (nova) 880.dp else 800.dp).heightIn(max = 480.dp).clip(shape).background(SurfaceColor)
                .border(1.dp, Line, shape).padding(22.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            val availability = check
            Row(Modifier.weight(1f, fill = false), horizontalArrangement = Arrangement.spacedBy(22.dp)) {
                DiscoverPoster(session, details, Modifier.width(174.dp))
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(9.dp)) {
                    Text(details.title, color = TextColor, fontSize = if (nova) 30.sp else 23.sp, fontWeight = FontWeight.Bold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Text(title.metadata, color = Accent, fontSize = 14.sp)
                    if (details.genres.isNotEmpty()) {
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            details.genres.forEach { genre ->
                                Text(genre, color = Teal, fontSize = 12.sp, fontWeight = FontWeight.Medium,
                                    modifier = Modifier.background(Teal.copy(alpha = .12f), RoundedCornerShape(6.dp))
                                        .padding(horizontal = 8.dp, vertical = 3.dp))
                            }
                        }
                    }
                    val scores = listOfNotNull(
                        (ratings?.imdbRating?.takeIf { it > 0 } ?: title.imdbRating).takeIf { it > 0 }?.let { "IMDb ${formatRating(it)}" },
                        (ratings?.tmdbRating?.takeIf { it > 0 } ?: title.rating).takeIf { it > 0 }?.let { "TMDb ${formatRating(it)}" },
                        ratings?.rottenTomatoesRating?.takeIf { it > 0 }?.let { "Rotten Tomatoes $it%" },
                        ratings?.metacriticRating?.takeIf { it > 0 }?.let { "Metacritic $it" },
                    )
                    if (scores.isNotEmpty()) Text(scores.joinToString("   "), color = TextColor, fontSize = 13.sp)
                    if (onPerson != null && details.cast.isNotEmpty()) {
                        LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(details.cast.size, key = { details.cast[it].id }) { i ->
                                val person = details.cast[i]
                                Pill(person.name, false) { if (!sending) onPerson(person) }
                            }
                        }
                    }
                    if (details.overview.isNotBlank()) DiscoverSynopsis(details)
                    if (title.reason.isNotBlank()) Text(title.reason, color = Muted, fontSize = 13.sp)
                    if (title.statusMessage.isNotBlank()) Text(title.statusMessage, color = Muted, fontSize = 13.sp)
                    if (canMonitor && monitoring != null && confirmMonitor) {
                        val enable = monitoring == false
                        Text(if (enable) "Automatically download new episodes for everyone. With an empty library for this show, this includes uploads from the last 14 days."
                            else "Stop automatically downloading new episodes for everyone?", color = Muted, fontSize = 13.sp)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            val cancel = remember { FocusRequester() }
                            LaunchedEffect(Unit) { cancel.requestFocus() }
                            DetailButton("Cancel", false, Modifier.focusRequester(cancel)) {
                                if (!sending) { close.requestFocus(); confirmMonitor = false }
                            }
                            DetailButton("Confirm", true) {
                                runAction {
                                    monitoring = api.setMonitoring(title.tmdbId, title.title, enable)
                                    close.requestFocus()
                                    confirmMonitor = false
                                }
                            }
                        }
                    }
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
                                LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    groups.keys.forEach { number ->
                                        item(key = number) {
                                            DetailButton("Season $number", season == number) {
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
                                            else DetailButton(option.description, target?.label == option.label) {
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
                    }
                    if (error.isNotBlank()) Text(error, color = Accent, fontSize = 13.sp)
                }
            }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(7.dp), verticalArrangement = Arrangement.spacedBy(7.dp)) {
                if (title.libraryItemId > 0 || (title.inLibrary && title.kind == "tv" && title.episode.isBlank())) {
                    DetailButton("Library", true, icon = Icons.Filled.VideoLibrary) {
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
                DetailButton("Trailer", false, Modifier.focusRequester(trailer), Icons.Filled.PlayArrow) {
                    dev.popcorn.api.openTrailer(context, scope, session.server, session.token,
                        title.kind, title.tmdbId.toString(), details.title, title.year, german = true)
                }
                if (showBookmark) {
                    DetailButton("Watchlist", false, icon = if (listed == true) Icons.Filled.Bookmark else Icons.Filled.BookmarkBorder,
                        active = listed == true) {
                        runAction {
                            val next = !(listed ?: api.onWatchlist(title))
                            api.setWatchlisted(details, next)
                            listed = next
                            onWatchlist(next)
                        }
                    }
                }
                val actions = title.actions(tab, session)
                if (actions.isNotEmpty()) {
                    val pending = confirm
                    if (pending == null) {
                        actions.forEach { action ->
                            DetailButton(action.shortLabel, false, icon = action.icon) { if (!sending) confirm = action }
                        }
                    } else {
                        val cancel = remember { FocusRequester() }
                        LaunchedEffect(pending) { cancel.requestFocus() }
                        DetailButton("Back", false, Modifier.focusRequester(cancel)) {
                            if (!sending) { close.requestFocus(); confirm = null }
                        }
                        DetailButton(if (sending) "Saving…" else "Confirm · ${pending.label}", true) {
                            runAction {
                                api.discoverAction(title, pending)
                                onAction(pending)
                            }
                        }
                    }
                }
                if (canMonitor && monitoring != null && !confirmMonitor) {
                    DetailButton(if (monitoring == true) "Stop monitoring" else "Monitor", monitoring == true) {
                        if (!sending) confirmMonitor = true
                    }
                }
                if (title.canRequest) {
                    if (attempt == 0 || availability?.state in listOf("busy", "unreachable", "guide_error")) {
                        DetailButton(if (attempt > 0) "Retry check" else if (tv) "Seasons & episodes" else "Check availability", false) {
                            if (!sending) { close.requestFocus(); attempt++ }
                        }
                    }
                    val label = if (tv) target?.let { "Request ${it.label}" } else when (availability?.state) {
                        null -> if (attempt == 0) "Request" else "Request without waiting"
                        "available" -> "Send request"
                        "missing", "filtered" -> "Request for later"
                        else -> "Request anyway"
                    }
                    if (label != null && (selection == null || availability != null)) {
                        val submit = remember { FocusRequester() }
                        LaunchedEffect(target) {
                            if (target != null && manual.isEmpty()) submit.requestFocus()
                        }
                        DetailButton(if (sending) "Sending…" else label, true, Modifier.focusRequester(submit)) {
                            val part = target
                            runAction { onSent(api.createRequest(details, listOfNotNull(part?.season), "", part?.episode)) }
                        }
                    }
                }
                DetailButton("Close", false, Modifier.focusRequester(close), Icons.Filled.Close) { if (!sending) onDismiss() }
            }
        }
    }
}


private fun Session.posterToken(url: String) =
    if (url.startsWith(server.trimEnd('/') + "/caramel/api/v1/tmdb/poster/")) token else ""

// Keep the list live during key repeats. Only the large preview waits for focus to settle.
@Composable
private fun CaramelSelection(session: Session, rows: List<DiscoverTitle>, cursor: State<Int>,
                             tab: DiscoverTab, modifier: Modifier) {
    val index = cursor.value.coerceIn(rows.indices)
    val hit = rows[index]
    val score = hit.imdbRating.takeIf { it > 0 } ?: hit.rating
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(19.dp), verticalAlignment = Alignment.CenterVertically) {
        var artwork by remember { mutableStateOf(hit) }
        LaunchedEffect(hit) {
            delay(140)
            artwork = hit
        }
        DiscoverPoster(session, artwork, Modifier.fillMaxWidth(.39f))
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            NovaLabel(when {
                tab == DiscoverTab.Requests -> hit.stage.ifBlank { "Request" }
                tab == DiscoverTab.Mixer && hit.reason.isNotBlank() -> hit.reason
                hit.inLibrary -> "In library"
                hit.saved -> "On your list"
                tab == DiscoverTab.Browse -> "New this week"
                else -> tab.label
            })
            Text(hit.title, color = TextColor, fontSize = 26.sp, lineHeight = 28.sp,
                fontWeight = FontWeight.Black, maxLines = 3, overflow = TextOverflow.Ellipsis)
            if (score > 0) Text("★ ${formatRating(score)}", color = Gold, fontWeight = FontWeight.Bold, fontSize = 14.sp)
            Text(hit.metadata, color = Muted, fontSize = 13.sp, lineHeight = 17.sp, maxLines = 2,
                overflow = TextOverflow.Ellipsis)
            val summary = hit.statusMessage.ifBlank { hit.overview.ifBlank { hit.reason } }
            if (summary.isNotBlank()) Text(summary, color = TextColor.copy(.90f), fontSize = 14.sp,
                lineHeight = 19.sp, maxLines = 6, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun CaramelList(session: Session, rows: List<DiscoverTitle>, start: Int, restore: Boolean,
                        tab: DiscoverTab, cursor: MutableIntState, tabs: FocusRequester, onPosition: (Int) -> Unit,
                        onActivate: (DiscoverTitle) -> Unit) {
    val list = rememberLazyListState(start)
    val returned = remember { FocusRequester() }
    Row(Modifier.fillMaxSize().padding(top = 4.dp, bottom = 22.dp),
        horizontalArrangement = Arrangement.spacedBy(24.dp)) {
        CaramelSelection(session, rows, cursor, tab, Modifier.weight(1.25f).fillMaxHeight())
        androidx.compose.foundation.lazy.LazyColumn(modifier = Modifier.weight(1f).fillMaxHeight(),
            state = list, contentPadding = PaddingValues(4.dp), verticalArrangement = Arrangement.spacedBy(7.dp)) {
            items(rows.size, key = if (tab == DiscoverTab.Requests) { i -> rows[i].requestId } else null) { i ->
                val title = rows[i]
                var focused by remember { mutableStateOf(false) }
                val highlighted = cursor.intValue == i
                Row(Modifier.fillMaxWidth().height(72.dp).clip(RoundedCornerShape(12.dp))
                    .background(if (focused) TextColor else if (highlighted) Surface3 else SurfaceColor)
                    .focusProperties { left = tabs }
                    .then(if (i == start) Modifier.focusRequester(returned) else Modifier)
                    .onFocusChanged {
                        focused = it.hasFocus
                        if (focused) {
                            cursor.intValue = i
                            onPosition(i)
                        }
                    }.tvActivate { onActivate(title) }.padding(horizontal = 12.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text((i + 1).toString().padStart(2, '0'), color = if (focused) Bg else Accent,
                        fontSize = 13.sp, fontWeight = FontWeight.Bold, modifier = Modifier.width(30.dp))
                    DiscoverPoster(session, title, Modifier.width(38.dp), thumbnail = true)
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        Text(title.title, color = if (focused) Bg else TextColor, fontWeight = FontWeight.Bold,
                            fontSize = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(title.metadata, color = if (focused) Surface3 else Muted, fontSize = 12.sp,
                            maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (title.progress > 0 && title.status in listOf("downloading", "copying")) {
                            Box(Modifier.fillMaxWidth().height(3.dp).background(Line)) {
                                Box(Modifier.fillMaxWidth((title.progress / 100f).coerceIn(0f, 1f))
                                    .fillMaxHeight().background(Accent))
                            }
                        }
                    }
                    if (title.saved) Icon(Icons.Filled.Bookmark, "Saved", Modifier.size(16.dp), if (focused) Bg else Teal)
                }
                if (restore && i == start) LaunchedEffect(Unit) { returned.requestFocus() }
            }
        }
    }
}
