package dev.popcorn.tv

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.*
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

internal data class NovaShelf(val section: HomeSection, val titles: List<NovaTitle>) {
    val hasMore = section.layout != "hero" && titles.size > HomeShelfLimit
    val slots = if (hasMore) HomeShelfLimit + 1 else titles.size
    fun index(key: Any?) = if (key == MoreKey && hasMore) HomeShelfLimit
        else titles.indexOfFirst { it.id == key }.coerceIn(0, slots - 1)
    companion object { const val MoreKey = "open-more" }
}

internal fun novaShelves(sections: List<HomeSection>) = sections.mapNotNull { section ->
    val titles = buildList {
        section.entries.forEach { entry ->
            if (entry.item != null || entry.show != null) add(NovaTitle(entry.item, entry.show, entry.reason))
        }
        section.items.forEach { add(NovaTitle(item = it)) }
        section.shows.forEach { add(NovaTitle(show = it)) }
    }.distinctBy { it.id }
    if (titles.isEmpty()) null else NovaShelf(section, titles)
}

@Composable
internal fun NovaHome(
    session: Session?, sections: List<HomeSection>,
    completedItems: Set<Long>, completedShows: Set<String>, watchlistItems: Set<Long>, watchlistShows: Set<String>,
    onPlayItem: (PopItem) -> Unit, onPlayShow: (ShowSummary) -> Unit,
    onItem: (PopItem) -> Unit, onShow: (ShowSummary) -> Unit, onMore: (HomeSection) -> Unit,
    onItemMenu: (PopItem, FocusRequester?) -> Unit, onShowMenu: (ShowSummary, FocusRequester?) -> Unit,
    onContentFocus: (FocusRequester) -> Unit, toRail: () -> Boolean, arrangeFocus: FocusRequester,
) {
    val memory = LocalBrowseMemory.current
    val shelves = remember(sections) { novaShelves(sections) }
    if (shelves.isEmpty()) {
        LaunchedEffect(Unit) { toRail() }
        EmptyState("No media found")
        return
    }
    var sectionId by remember { mutableStateOf(memory.sectionId) }
    val row = shelves.indexOfFirst { it.section.id == sectionId }.coerceAtLeast(0)
    val shelf = shelves[row]
    val section = shelf.section
    val hero = section.layout == "hero"
    val play = remember { FocusRequester() }
    val info = remember { FocusRequester() }
    var initial by remember { mutableStateOf(memory.sectionId == null && hero) }
    var actionsFocused by remember { mutableStateOf(false) }

    fun moveRow(target: Int): Boolean {
        if (target < 0) return runCatching { play.requestFocus() }.getOrDefault(false)
        if (target in shelves.indices) sectionId = shelves[target].section.id
        return true
    }

    key(section.id) {
        val start = remember { shelf.index(memory.shelfKeys[section.id]) }
        var position by remember { mutableIntStateOf(start) }
        val index = position.coerceIn(0, shelf.slots - 1)
        val more = shelf.hasMore && index == HomeShelfLimit
        val title = shelf.titles[if (more) HomeShelfLimit - 1 else index]
        val list = rememberLazyListState((start - 1).coerceAtLeast(0))
        val anchor = remember { FocusRequester() }
        var placeFocus by remember { mutableStateOf(!initial) }
        fun playTitle() { title.item?.let(onPlayItem) ?: title.show?.let(onPlayShow) }
        fun details() { title.item?.let(onItem) ?: title.show?.let(onShow) }
        fun select(i: Int) {
            position = i
            val id = if (shelf.hasMore && i == HomeShelfLimit) NovaShelf.MoreKey else shelf.titles[i].id
            memory.shelfKeys[section.id] = id
            memory.remember(section.id, id)
        }
        LaunchedEffect(Unit) {
            if (initial) {
                initial = false
                play.requestFocus()
            }
        }
        Box(Modifier.fillMaxSize()) {
            NovaScene(session, title)
            Column(Modifier.fillMaxSize().padding(top = 68.dp, bottom = 16.dp)) {
                Column(Modifier.weight(1f).fillMaxWidth(.65f).padding(start = 40.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically)) {
                    NovaCopy(title, Modifier.weight(1f, fill = false))
                    Row(Modifier.onFocusChanged { actionsFocused = it.hasFocus }
                        .onPreviewKeyEvent {
                            if (it.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                            when (it.key) {
                                Key.DirectionUp -> arrangeFocus.requestFocus()
                                Key.DirectionDown -> runCatching { anchor.requestFocus() }.getOrDefault(false)
                                else -> false
                            }
                        }.focusGroup(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        val resume = (LocalResumeProgress.current[title.item?.id] ?: 0f) > 0
                        FocusButton(if (resume) "▶   Resume" else "▶   Play", false,
                            Modifier.focusRequester(play).onPreviewKeyEvent {
                                it.type == KeyEventType.KeyDown && it.key == Key.DirectionLeft && toRail()
                            }.onFocusChanged { if (it.hasFocus) onContentFocus(play) }, ::playTitle)
                        FocusButton("More info", false, Modifier.focusRequester(info)
                            .onFocusChanged { if (it.hasFocus) onContentFocus(info) }, ::details)
                    }
                }
                Row(Modifier.fillMaxWidth().padding(start = 40.dp, end = 40.dp, top = 14.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(section.title.ifBlank { "Featured" }, color = TextColor, fontSize = 19.sp,
                        fontWeight = FontWeight.Black, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.widthIn(max = 510.dp))
                    Spacer(Modifier.weight(1f))
                    NovaLabel(if (more) "All titles" else "${index + 1}  /  ${shelf.titles.size}", Muted)
                }
                LazyRow(Modifier.fillMaxWidth().height(162.dp).onPreviewKeyEvent {
                    if (it.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (it.key) {
                        Key.DirectionUp -> moveRow(row - 1)
                        Key.DirectionDown -> moveRow(row + 1)
                        Key.DirectionLeft -> if (index == 0) toRail() else false
                        Key.MediaPlay, Key.MediaPlayPause -> { if (!more && it.nativeKeyEvent.repeatCount == 0) playTitle(); true }
                        else -> false
                    }
                }, state = list, horizontalArrangement = Arrangement.spacedBy(10.dp),
                    contentPadding = PaddingValues(horizontal = 37.dp, vertical = 7.dp)) {
                    items(shelf.slots, key = { if (shelf.hasMore && it == HomeShelfLimit) NovaShelf.MoreKey else shelf.titles[it].id }) { i ->
                        val entry = shelf.titles[i]
                        val link = shelf.hasMore && i == HomeShelfLimit
                        val local = remember { FocusRequester() }
                        val requester = local
                        val watched = entry.item?.id in completedItems || entry.show?.let(::showFocusKey) in completedShows
                        val saved = entry.item?.id in watchlistItems || entry.show?.let(::showFocusKey) in watchlistShows
                        CardShell(modifier = Modifier.width(100.dp).fillMaxHeight().then(if (i == index) Modifier.focusRequester(anchor) else Modifier),
                            autoFocus = placeFocus && i == start, focusRequester = requester,
                            onFocus = {
                                placeFocus = false
                                onContentFocus(requester)
                                select(i)
                            },
                            onClick = {
                                if (link) onMore(section) else entry.item?.let(onItem) ?: entry.show?.let(onShow)
                            },
                            onLongClick = if (link) null else { focus ->
                                entry.item?.let { onItemMenu(it, focus) } ?: entry.show?.let { onShowMenu(it, focus) }
                            }) {
                            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                                if (link) Text("View all  →", color = Accent, fontSize = 14.sp, fontWeight = FontWeight.Bold)
                                else {
                                    Poster(session, entry.poster, Modifier.fillMaxWidth(), entry.version, entry.name)
                                    PosterCornerMarks(watched, saved, 0.0,
                                        (entry.item?.let(::notInterestedKey) ?: entry.show?.let(::notInterestedKey)) in LocalNotInterested.current)
                                    val progress = LocalResumeProgress.current[entry.item?.id] ?: 0f
                                    if (progress > 0f) PosterProgressBar(progress)
                                    val count = entry.show?.let { LocalNewEpisodes.current[newEpisodesKey(it)] } ?: 0
                                    if (count > 0) Text("$count NEW", color = Bg, fontSize = 10.sp, fontWeight = FontWeight.Black,
                                        modifier = Modifier.align(Alignment.BottomStart).padding(5.dp)
                                            .background(Accent, CircleShape).padding(horizontal = 6.dp, vertical = 2.dp))
                                    if (actionsFocused && index == i) Box(Modifier.matchParentSize()
                                        .border(2.dp, TextColor, CardShape))
                                }
                            }
                        }
                    }
                }
                Row(Modifier.padding(horizontal = 40.dp).fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    NovaLabel(shelves.getOrNull(row + 1)?.let { "↓   ${it.section.title}" } ?: "↑   Previous", Muted)
                    Text("Shelf  ${row + 1}  /  ${shelves.size}", color = Muted, fontSize = 12.sp)
                }
            }
        }
    }
}
