package dev.popcorn.tv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.*
import androidx.compose.ui.graphics.*
import androidx.compose.ui.input.key.*
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.*
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*

class BrowseState {
    var tab by mutableIntStateOf(0)
    var menu by mutableStateOf(false)
    var shelf by mutableIntStateOf(0)
    var column by mutableIntStateOf(0)
    var page by mutableIntStateOf(0)
    var query by mutableStateOf("")
    var editing by mutableStateOf(false)
    var settings by mutableStateOf(false)

    fun select(index: Int) {
        if (tab == index) return
        tab = index
        shelf = 0
        column = 0
        page = 0
    }
}

@Composable
fun Browse(session: Session, api: Api, home: HomePayload, state: BrowseState,
           open: (Title) -> Unit, refresh: () -> Unit, signOut: () -> Unit) {
    val libraries = home.libraries
    val tabs = listOf("Home") + libraries.map { it.name.ifBlank { it.id } } + listOf("My list", "Search", "Settings")
    val library = libraries.getOrNull(state.tab - 1)
    val search = state.tab == tabs.lastIndex - 1
    val shelves = remember(home) { home.shelves() }
    val saved = remember(home) { home.watchlist.titles() }
    val progress = remember(home) { home.progress.associateBy { it.itemId } }
    var results by remember(library, search, state.page, state.query, home) { mutableStateOf<List<Title>?>(null) }
    var error by remember(library, search, state.page, state.query, home) { mutableStateOf(false) }
    var retry by remember { mutableIntStateOf(0) }
    val input = remember { FocusRequester() }
    val remote = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(library, search, state.page, state.query, retry, home) {
        error = false
        try {
            results = when {
                library != null -> api.page(library, state.page)
                search && state.query.isNotBlank() -> {
                    delay(300)
                    api.findTitles(state.query.trim())
                }
                else -> emptyList()
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) { error = true }
    }
    BackHandler(state.settings || state.editing || !state.menu || state.tab != 0) {
        when {
            state.settings -> state.settings = false
            state.editing -> { state.editing = false; state.menu = true }
            !state.menu -> state.menu = true
            else -> state.select(0)
        }
    }
    if (state.settings) {
        Settings(session, home.user, { state.settings = false; state.select(0); refresh() }, signOut)
        return
    }
    val homeTab = state.tab == 0
    val row = state.shelf.coerceIn(0, shelves.lastIndex.coerceAtLeast(0))
    val shelf = shelves.getOrNull(row)
    val titles = when {
        homeTab -> shelf?.titles.orEmpty()
        library != null -> results.orEmpty().take(pageSize)
        search -> results.orEmpty()
        state.tab == tabs.lastIndex -> emptyList()
        else -> saved
    }
    val index = state.column.coerceIn(0, titles.lastIndex.coerceAtLeast(0))
    val title = titles.getOrNull(index)
    val grid = library != null || state.tab == tabs.lastIndex - 2
    val loading = results == null && (library != null || search)
    fun enter() {
        when {
            state.tab == tabs.lastIndex -> state.settings = true
            search -> state.editing = true
            error -> retry++
            title != null -> state.menu = false
        }
    }
    fun activate() {
        when {
            state.menu -> enter()
            error -> retry++
            title != null -> open(title)
            else -> state.menu = true
        }
    }
    fun move(key: Key) {
        val delta = if (key == Key.DirectionLeft || key == Key.DirectionUp) -1 else 1
        val horizontal = key == Key.DirectionLeft || key == Key.DirectionRight
        when {
            state.menu && horizontal -> state.select((state.tab + delta).coerceIn(0, tabs.lastIndex))
            state.menu -> if (delta > 0) enter()
            horizontal && library != null && index == pageSize - 1 && delta > 0 && results.orEmpty().size > pageSize -> {
                state.page++; state.column = 0
            }
            horizontal && library != null && index == 0 && delta < 0 && state.page > 0 -> {
                state.page--; state.column = pageSize - 1
            }
            horizontal -> if (title != null) state.column = (index + delta).coerceIn(0, titles.lastIndex)
            grid && title != null -> {
                val next = verticalStep(index, delta, titles.size, state.page,
                    library != null && results.orEmpty().size > pageSize)
                if (next == null) state.menu = true
                else {
                    state.page = next.page
                    state.column = next.index
                }
            }
            homeTab && row + delta in shelves.indices -> { state.shelf = row + delta; state.column = 0 }
            search && delta < 0 -> state.editing = true
            delta < 0 -> state.menu = true

        }
    }
    LaunchedEffect(state.editing) {
        if (state.editing) input.requestFocus() else remote.requestFocus()
    }
    Box(Modifier.fillMaxSize().focusRequester(remote).onKeyEvent {
        if (state.editing || it.type != KeyEventType.KeyDown) return@onKeyEvent false
        when (it.key) {
            Key.DirectionRight, Key.DirectionLeft, Key.DirectionUp, Key.DirectionDown -> move(it.key)
            Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> if (it.nativeKeyEvent.repeatCount == 0) activate()
            else -> return@onKeyEvent false
        }
        true
    }.focusable().semantics {
        contentDescription = if (state.menu) tabs[state.tab] else title?.name.orEmpty()
        onClick { activate(); true }
    }) {
        Stage(session, title)
        Column(Modifier.fillMaxSize().padding(top = 22.dp, bottom = 17.dp)) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 42.dp), verticalAlignment = Alignment.CenterVertically) {
                Brand()
                Spacer(Modifier.width(32.dp))
                val scroll = rememberScrollState()
                Row(Modifier.weight(1f).horizontalScroll(scroll), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                    tabs.forEachIndexed { i, label ->
                        val active = state.tab == i
                        val focus = state.menu && active && !state.editing
                        val tint = if (focus) Night else if (active) Peach else Paper
                        val bring = remember { androidx.compose.foundation.relocation.BringIntoViewRequester() }
                        LaunchedEffect(active) { if (active) bring.bringIntoView() }
                        Box(Modifier.bringIntoViewRequester(bring).clip(CircleShape)
                            .background(if (focus) Peach else if (active) Night.copy(.7f) else Color.Transparent)
                            .padding(horizontal = 15.dp, vertical = 8.dp)) {
                            if (i >= tabs.lastIndex - 1)
                                Icon(if (i == tabs.lastIndex) Icons.Rounded.Settings else Icons.Rounded.Search,
                                    label, Modifier.size(19.dp), tint)
                            else Text(label, color = tint, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }
                }
            }
            if (search) {
                OutlinedTextField(state.query, { state.query = it; state.column = 0 },
                    Modifier.padding(start = 42.dp, top = 8.dp).width(420.dp).focusRequester(input)
                        .onPreviewKeyEvent {
                            if (it.type == KeyEventType.KeyDown && it.key in listOf(Key.DirectionDown, Key.DirectionUp)) {
                                state.menu = it.key == Key.DirectionUp || title == null
                                state.editing = false
                                keyboard?.hide()
                                true
                            } else false
                        }, singleLine = true, placeholder = { Text("Search films and series") },
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                    keyboardActions = KeyboardActions(onSearch = {
                        keyboard?.hide(); state.editing = false; state.menu = false
                    }))
            }
            if (grid && title != null) {
                Collection(session, titles, index, state.page, !state.menu, progress)
                return@Column
            }
            Box(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 42.dp), contentAlignment = Alignment.CenterStart) {
                when {
                    error -> Text("Couldn’t load titles. Press OK to retry.", color = Peach)
                    loading -> CircularProgressIndicator(color = Peach)
                    title != null -> Summary(title, Modifier.fillMaxWidth(.6f))
                    else -> Text(when {
                        search && state.query.isBlank() -> "Find a title in your library"
                        search -> "No matches for “${state.query}”"
                        state.tab == tabs.lastIndex -> "Playback & account"
                        state.tab == tabs.lastIndex - 2 -> "Save films and series here from their details."
                        else -> "No titles here yet"
                    }, color = Paper, fontSize = 25.sp)
                }
            }
            if (title != null) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 42.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(if (homeTab) shelf!!.label else if (search) "Matches" else tabs[state.tab],
                        Modifier.weight(1f), color = Paper, fontSize = 19.sp, fontWeight = FontWeight.Bold,
                        maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Caption("${index + 1}  /  ${titles.size}", Haze)
                }
                Strip(session, titles, index, !state.menu && !state.editing, progress)
                Row(Modifier.padding(start = 42.dp), verticalAlignment = Alignment.CenterVertically) {
                    when {
                        homeTab && row < shelves.lastIndex -> Caption("↓    ${shelves[row + 1].label}", Haze)
                        else -> Caption("↑    Menu", Haze)
                    }
                }
            }
        }
    }
}

@Composable
private fun Strip(session: Session, titles: List<Title>, index: Int, focused: Boolean,
                  progress: Map<Long, PlaybackProgress>) {
    BoxWithConstraints(Modifier.fillMaxWidth().height(188.dp)) {
        val count = ((maxWidth.value - 84) / 122).toInt().coerceAtLeast(1)
        val start = (index - 1).coerceIn(0, (titles.size - count).coerceAtLeast(0))
        Row(Modifier.padding(start = 38.dp).align(Alignment.CenterStart).wrapContentWidth(Alignment.Start, unbounded = true), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            titles.subList(start, minOf(titles.size, start + count + 1)).forEachIndexed { offset, entry ->
                key(entry.id, offset + start) {
                    val active = offset + start == index && focused
                    Cover(session, entry, active, progress, Modifier.requiredSize(116.dp, 170.dp))
                }
            }
        }
    }
}

@Composable
private fun Cover(session: Session, entry: Title, active: Boolean, progress: Map<Long, PlaybackProgress>,
                  modifier: Modifier) {
    val p = (entry as? Title.Film)?.let { progress[it.item.id] }
    val tint = listOf(0xff825159, 0xff404777, 0xff326b6b, 0xff794961, 0xff855336)
    val color = Color(tint[entry.id.hashCode().mod(tint.size)])
    Box(modifier.border(2.5.dp, if (active) Peach else Color.Transparent,
        RoundedCornerShape(11.dp)).padding(5.dp).clip(RoundedCornerShape(7.dp))
        .background(Brush.linearGradient(listOf(color, Night)))) {
        Text(entry.name, Modifier.align(Alignment.Center).padding(8.dp), color = Paper,
            textAlign = TextAlign.Center, fontSize = 16.sp, fontWeight = FontWeight.Black,
            maxLines = 5, overflow = TextOverflow.Ellipsis)
        Artwork(entry, session, false, Modifier.fillMaxSize())
        if (p != null && p.resumeAt() > 0) {
            Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(5.dp).background(Plum)) {
                Box(Modifier.fillMaxWidth(resumeFraction(p.positionMs, p.durationMs)).fillMaxHeight().background(Peach))
            }
        } else if (p?.completed == true) {
            Icon(Icons.Rounded.Check, "Watched", Modifier.align(Alignment.TopEnd).padding(6.dp)
                .background(Night, CircleShape).padding(3.dp).size(15.dp), Peach)
        }
    }
}

@Composable
private fun Collection(session: Session, titles: List<Title>, index: Int, page: Int, focused: Boolean,
                       progress: Map<Long, PlaybackProgress>) {
    val title = titles[index]
    val start = ((index / columns - 1).coerceAtLeast(0)) * columns
    Column(Modifier.fillMaxSize().padding(horizontal = 38.dp), verticalArrangement = Arrangement.Center) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 5.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(title.name, Modifier.weight(1f), fontSize = 28.sp, fontWeight = FontWeight.Black,
                color = Paper, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Caption("Nº  ${page * pageSize + index + 1}")
        }
        Text(title.metadata, modifier = Modifier.padding(start = 5.dp), color = Haze, fontSize = 14.sp,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
        Spacer(Modifier.height(14.dp))
        repeat(2) { row ->
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                repeat(columns) { col ->
                    val n = start + columns * row + col
                    val entry = titles.getOrNull(n)
                    val size = Modifier.weight(1f).aspectRatio(.70f)
                    if (entry == null) Spacer(size)
                    else key(entry.id) { Cover(session, entry, focused && n == index, progress, size) }
                }
            }
        }
    }
}
