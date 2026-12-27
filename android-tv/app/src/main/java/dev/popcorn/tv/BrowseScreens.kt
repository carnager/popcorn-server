package dev.popcorn.tv

import android.view.KeyEvent as AndroidKeyEvent
import androidx.activity.compose.BackHandler
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed as gridItemsIndexed
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Logout
import androidx.compose.material.icons.automirrored.filled.Sort
import androidx.compose.material.icons.automirrored.filled.VolumeUp
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.Block
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Category
import androidx.compose.material.icons.filled.DateRange
import androidx.compose.material.icons.filled.Explore
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.filled.LiveTv
import androidx.compose.material.icons.filled.Movie
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.QrCode2
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.filled.Subtitles
import androidx.compose.material.icons.filled.SystemUpdate
import androidx.compose.material.icons.filled.Visibility
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import kotlinx.coroutines.delay
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.ui.platform.LocalContext
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.ui.unit.IntOffset
import androidx.compose.foundation.layout.offset
import androidx.compose.ui.zIndex
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.ui.input.key.onPreviewKeyEvent
import android.os.SystemClock
import androidx.compose.runtime.State
import androidx.compose.ui.graphics.CompositingStrategy
import kotlinx.coroutines.launch
import org.json.JSONObject


@Composable
fun HomeView(
    session: Session?,
    libraries: List<Library>,
    sections: List<HomeSection>,
    onArrange: () -> Unit,
    completedItems: Set<Long>,
    completedShows: Set<String>,
    watchlistItems: Set<Long>,
    watchlistShows: Set<String>,
    error: String,
    loading: Boolean,
    showUpdate: Boolean,
    onHome: () -> Unit,
    onLibrary: (Library) -> Unit,
    onWatchlist: () -> Unit,
    onHistory: () -> Unit,
    onDiscover: () -> Unit,
    onSearch: () -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    onPlayItem: (PopItem) -> Unit,
    onPlayShow: (ShowSummary) -> Unit,
    onItem: (PopItem) -> Unit,
    onShow: (ShowSummary) -> Unit,
    onMore: (HomeSection) -> Unit,
    onItemMenu: (PopItem, FocusRequester?) -> Unit,
    onShowMenu: (ShowSummary, FocusRequester?) -> Unit,
) {
    var restoreContentFocus by remember { mutableStateOf<FocusRequester?>(null) }
    val sideNavigationFocus = remember { FocusRequester() }
    val arrangeFocus = remember { FocusRequester() }
    AppChrome(
        session,
        libraries,
        selected = "home",
        showUpdate = showUpdate,
        onHome = onHome,
        onLibrary = onLibrary,
        onWatchlist = onWatchlist,
        onHistory = onHistory,
        onDiscover = onDiscover,
        onSearch = onSearch,
        onUpdates = onUpdates,
        onScan = onScan,
        onLogout = onLogout,
        navFocusRequester = sideNavigationFocus,
        onSideNavigationExit = {
            // The requester belongs to a card that may have left the
            // composition; asking an unattached one for focus throws.
            restoreContentFocus?.let { target -> runCatching { target.requestFocus() }.isSuccess } ?: false
        },
        headerActions = {
            Pill(text = "Arrange", selected = false, modifier = Modifier.focusRequester(arrangeFocus), onClick = onArrange)
        },
    ) {
        if (loading) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(28.dp))
            }
        } else {
            if (nova) {
                NovaHome(session, sections, completedItems, completedShows, watchlistItems, watchlistShows,
                    onPlayItem, onPlayShow, onItem, onShow, onMore, onItemMenu, onShowMenu,
                    { restoreContentFocus = it }, { sideNavigationFocus.requestFocus() }, arrangeFocus)
            } else CuratedLanding(
                session = session,
                sections = sections,
                completedItems = completedItems,
                completedShows = completedShows,
                watchlistItems = watchlistItems,
                watchlistShows = watchlistShows,
                onPlayItem = onPlayItem,
                onPlayShow = onPlayShow,
                onItem = onItem,
                onShow = onShow,
                onMore = onMore,
                onItemMenu = onItemMenu,
                onShowMenu = onShowMenu,
                onContentFocus = { restoreContentFocus = it },
                onHeroLeft = { runCatching { sideNavigationFocus.requestFocus() }.isSuccess },
            )
        }
    }
}

@Composable
fun AppChrome(
    session: Session?,
    libraries: List<Library>,
    selected: String,
    showUpdate: Boolean,
    onHome: () -> Unit,
    onLibrary: (Library) -> Unit,
    onWatchlist: () -> Unit,
    onHistory: () -> Unit,
    onDiscover: () -> Unit,
    onSearch: () -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    navFocusRequester: FocusRequester? = null,
    onSideNavigationExit: (() -> Boolean)? = null,
    suppressSideNavigationExpansion: Boolean = false,
    backShortcutEnabled: Boolean = true,
    headerActions: (@Composable () -> Unit)? = null,
    topBar: (@Composable () -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val fallbackNavFocusRequester = remember { FocusRequester() }
    val resolvedNavFocusRequester = navFocusRequester ?: fallbackNavFocusRequester
    var sideNavigationHasFocus by remember { mutableStateOf(false) }
    // TV convention: Back from content goes to the rail, Back on the rail of
    // another tab goes Home, and Back on Home's rail leaves the app (the
    // handler steps aside). It used to bounce focus between rail and content
    // forever, so the app could only be left with the Home button.
    BackHandler(enabled = backShortcutEnabled && !(sideNavigationHasFocus && selected == "home")) {
        if (sideNavigationHasFocus) {
            onHome()
        } else {
            runCatching { resolvedNavFocusRequester.requestFocus() }
        }
    }
    DisposableEffect(backShortcutEnabled, onSearch) {
        if (backShortcutEnabled) {
            BrowseBackBridge.handler = { event ->
                val longBack = event.keyCode == AndroidKeyEvent.KEYCODE_BACK &&
                    event.action == AndroidKeyEvent.ACTION_DOWN &&
                    (event.repeatCount > 0 || event.isLongPress)
                if (longBack) {
                    BrowseBackBridge.consumeNextBackUp()
                    onSearch()
                    true
                } else {
                    false
                }
            }
        }
        onDispose {
            if (BrowseBackBridge.handler != null) {
                BrowseBackBridge.handler = null
            }
        }
    }
    if (nova) {
        Box(Modifier.fillMaxSize()) {
            NovaRail(libraries, selected, resolvedNavFocusRequester, onHome, onLibrary, onDiscover,
                onWatchlist, onHistory, onSearch, { sideNavigationHasFocus = it }, onSideNavigationExit) {
                UserMenuButton(session, showUpdate, onUpdates, onScan, onLogout)
            }
            Column(Modifier.fillMaxSize().padding(start = NovaRailWidth)) {
                if (selected != "home" && topBar == null) Spacer(Modifier.height(20.dp))
                topBar?.invoke()
                Box(Modifier.weight(1f).fillMaxWidth().clipToBounds()) { content() }
            }
            if (headerActions != null) PageTopActions(headerActions)
        }
        return
    }
    Box(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxSize()) {
            SideNavigation(
                session = session,
                libraries = libraries,
                selected = selected,
                showUpdate = showUpdate,
                onHome = onHome,
                onLibrary = onLibrary,
                onWatchlist = onWatchlist,
                onHistory = onHistory,
                onDiscover = onDiscover,
                onSearch = onSearch,
                onUpdates = onUpdates,
                onScan = onScan,
                onLogout = onLogout,
                firstFocusRequester = resolvedNavFocusRequester,
                onExit = onSideNavigationExit,
                expansionSuppressed = suppressSideNavigationExpansion,
                onFocusChange = { sideNavigationHasFocus = it },
            )
            Column(Modifier.fillMaxSize()) {
                if (novaEdition && selected == "discover") Spacer(Modifier.height(20.dp))
                else PageTopActions(headerActions)
                topBar?.invoke()
                Box(
                    Modifier
                        .fillMaxWidth()
                        .weight(1f)
                        .clipToBounds(),
                ) {
                    content()
                }
            }
        }
        CinnamonBrand(
            modifier = Modifier.align(Alignment.TopStart).padding(start = 26.dp, top = 24.dp),
            showName = !novaEdition || selected != "discover",
            markSize = 42,
            fontSize = 21,
            collapsible = true,
        )
    }
}

@Composable
fun SideNavigation(
    session: Session?,
    libraries: List<Library>,
    selected: String,
    showUpdate: Boolean,
    onHome: () -> Unit,
    onLibrary: (Library) -> Unit,
    onWatchlist: () -> Unit,
    onHistory: () -> Unit,
    onDiscover: () -> Unit,
    onSearch: () -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    firstFocusRequester: FocusRequester,
    onExit: (() -> Boolean)? = null,
    expansionSuppressed: Boolean = false,
    onFocusChange: (Boolean) -> Unit = {},
) {
    if (nova) {
        NovaRail(libraries, selected, firstFocusRequester, onHome, onLibrary, onDiscover, onWatchlist,
            onHistory, onSearch, onFocusChange, onExit) {
            UserMenuButton(session, showUpdate, onUpdates, onScan, onLogout)
        }
        return
    }
    Column(
        Modifier
            // Drawn above the content so a focused item's label can extend
            // past the rail without reflowing the page.
            .zIndex(2f)
            .width(76.dp)
            .fillMaxSize()
            .background(Color.Black.copy(alpha = .12f))
            .onFocusChanged {
                onFocusChange(it.hasFocus)
            }
            // Bottom kept inside the ~27dp TV overscan margin (avatar sat at 18dp).
            .padding(start = 10.dp, end = 10.dp, top = 18.dp, bottom = 30.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Spacer(Modifier.height(64.dp))
        Column(
            Modifier.weight(1f).verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            SideNavigationItem(icon = Icons.Filled.Home, label = "Home", selected = selected == "home", focusRequester = firstFocusRequester, onRight = onExit, onClick = onHome)
            // Every library, not just the first of each type: a second movie or TV
            // library had no way in.
            libraries.forEach { library ->
                val icon = if (library.type == "tv") Icons.Filled.LiveTv else Icons.Filled.Movie
                SideNavigationItem(icon = icon, label = library.name, selected = selected == library.id, onRight = onExit, onClick = { onLibrary(library) })
            }
            SideNavigationItem(icon = Icons.Filled.Explore, label = "Caramel", selected = selected == "discover", onRight = onExit, onClick = onDiscover)
            SideNavigationItem(icon = Icons.Filled.Bookmark, label = "Watchlist", selected = selected == "watchlist", onRight = onExit, onClick = onWatchlist)
            SideNavigationItem(icon = Icons.Filled.History, label = "History", selected = selected == "history", onRight = onExit, onClick = onHistory)
            SideNavigationItem(icon = Icons.Filled.Search, label = "Search", selected = selected == "search", onRight = onExit, onClick = onSearch)
        }
        UserMenuButton(session, showUpdate, onUpdates, onScan, onLogout)
    }
}

@Composable
fun SideNavigationItem(icon: ImageVector, label: String, selected: Boolean, focusRequester: FocusRequester? = null, onRight: (() -> Boolean)? = null, onClick: () -> Unit) {
    var focused by remember { mutableStateOf(false) }
    // Focused = filled pill with a label; selected = accent icon and a bar.
    // The two used to look nearly the same.
    val background = if (focused) Accent.copy(alpha = .22f) else Color.Transparent
    val contentColor = if (focused) Color.White else if (selected) Accent else TextColor.copy(alpha = .82f)
    Box(Modifier.fillMaxWidth().height(44.dp)) {
    if (selected && !focused) {
        Box(Modifier.align(Alignment.CenterStart).offset(x = (-10).dp).width(3.dp).height(22.dp).clip(RoundedCornerShape(2.dp)).background(Accent))
    }
    Row(
        Modifier
            .fillMaxWidth()
            .height(44.dp)
            .clip(RoundedCornerShape(10.dp))
            .background(background)
            .border(if (focused) 2.dp else 0.dp, if (focused) Accent else Color.Transparent, RoundedCornerShape(10.dp))
            .then(if (focusRequester != null) Modifier.focusRequester(focusRequester) else Modifier)
            .onFocusChanged { focused = it.isFocused }
            .focusable()
            .onKeyEvent {
                if (it.type == KeyEventType.KeyDown && it.key == Key.DirectionRight && onRight != null) {
                    onRight()
                } else {
                    false
                }
            }
            .tvActivate(onClick)
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
    ) {
        Icon(
            imageVector = icon,
            contentDescription = label,
            tint = contentColor,
            modifier = Modifier.size(24.dp).width(28.dp),
        )
    }
    if (focused) {
        // The scrollable icon column clips content outside the rail. Anchor
        // the label to the icon in a separate layer without taking D-pad focus.
        Popup(
            alignment = Alignment.CenterStart,
            offset = IntOffset(with(LocalDensity.current) { 64.dp.roundToPx() }, 0),
            properties = PopupProperties(focusable = false),
        ) {
            Text(
                label,
                color = Color.White,
                fontSize = 15.sp,
                fontWeight = FontWeight.Bold,
                maxLines = 1,
                modifier = Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .background(Color(0xFF172029))
                    .padding(horizontal = 12.dp, vertical = 7.dp),
            )
        }
    }
    }
}

@Composable
fun PageTopActions(headerActions: (@Composable () -> Unit)? = null) {
    Row(
        Modifier
            .fillMaxWidth()
            .height(if (nova) 52.dp else 64.dp)
            .padding(start = 26.dp, end = 32.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Spacer(Modifier.weight(1f))
        headerActions?.invoke()
        if (nova) {
            Spacer(Modifier.width(10.dp))
            NovaClock()
        }
    }
}

internal enum class WatchlistFilter(val label: String) {
    All("All"), Library("In library"), Missing("Missing")
}

@Composable
private fun MissingTitleDialog(session: Session, title: DiscoverTitle, dismiss: () -> Unit, onBookmark: (Boolean) -> Unit) {
    var current by remember(title) { mutableStateOf(title) }
    DiscoverDialog(remember(session) { Api(session) }, session, null, current, onDismiss = dismiss,
        onOpen = {}, onOpenShow = {}, onAction = {},
        onWatchlist = { listed ->
            current = current.copy(saved = listed)
            onBookmark(listed)
        },
        onSent = { current = current.copy(status = it.status, statusMessage = it.statusMessage, requestId = it.requestId) })
}

@Composable
fun WatchlistView(
    session: Session?,
    libraries: List<Library>,
    libraryMovies: List<PopItem>,
    libraryShows: List<ShowSummary>,
    completedItems: Set<Long>,
    completedShows: Set<String>,
    watchlistItems: Set<Long>,
    watchlistShows: Set<String>,
    error: String,
    showUpdate: Boolean,
    onHome: () -> Unit,
    onLibrary: (Library) -> Unit,
    onWatchlist: () -> Unit,
    onHistory: () -> Unit,
    onDiscover: () -> Unit,
    onSearch: () -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    onItem: (PopItem) -> Unit,
    onShow: (ShowSummary) -> Unit,
    onItemMenu: (PopItem, FocusRequester?) -> Unit,
    onShowMenu: (ShowSummary, FocusRequester?) -> Unit,
) {
    val memory = LocalBrowseMemory.current
    var filter by remember { mutableStateOf(memory.watchlistFilter) }
    var selected by remember { mutableStateOf<DiscoverTitle?>(null) }
    var remote by remember(session) { mutableStateOf<List<DiscoverTitle>?>(null) }
    var missingError by remember(session) { mutableStateOf(false) }
    var retry by remember { mutableIntStateOf(0) }
    LaunchedEffect(session, retry) {
        if (session != null) {
            missingError = false
            runCatching { Api(session).missingWatchlist() }
                .onSuccess { remote = it }.onFailure { missingError = true }
        }
    }
    val movies = if (filter == WatchlistFilter.Missing) emptyList() else libraryMovies
    val shows = if (filter == WatchlistFilter.Missing) emptyList() else libraryShows
    val missing = if (filter == WatchlistFilter.Library) emptyList() else remote.orEmpty()
    val filters = remember { FocusRequester() }
    var restoreContentFocus by remember { mutableStateOf<FocusRequester?>(null) }
    val movieKeys = remember(movies) { movies.map { "movie:${it.id}" } }
    val showKeys = remember(shows) { shows.map { "show:${it.libraryId}:${it.title}" } }
    val savedSelection = remember(filter, movies, shows, missing) { mutableStateOf<NovaTitle?>(null) }
    val targetKey = remember { memory.watchlistKey }
    var initialFocusPending by remember { mutableStateOf(targetKey != null) }
    val watchlistGridState = remember(filter, movieKeys, showKeys) {
        val movieAt = movieKeys.indexOf(targetKey)
        val showAt = showKeys.indexOf(targetKey)
        val gridIndex = when {
            movieAt >= 0 -> 1 + movieAt
            showAt >= 0 -> (if (movieKeys.isNotEmpty()) 1 + movieKeys.size else 0) + 1 + showAt
            else -> 0
        }
        LazyGridState(firstVisibleItemIndex = gridIndex)
    }
    LaunchedEffect(Unit) {
        if (targetKey !in movieKeys && targetKey !in showKeys) filters.requestFocus()
    }
    if (session != null) selected?.let { title ->
        MissingTitleDialog(session, title, { selected = null }) { listed ->
            if (!listed) {
                remote = remote.orEmpty().filterNot { it.identity() == title.identity() }
                selected = null
                filters.requestFocus()
            }
        }
    }
    AppChrome(
        session,
        libraries,
        selected = "watchlist",
        showUpdate = showUpdate,
        onHome = onHome,
        onLibrary = onLibrary,
        onWatchlist = onWatchlist,
        onHistory = onHistory,
        onDiscover = onDiscover,
        onSearch = onSearch,
        onUpdates = onUpdates,
        onScan = onScan,
        onLogout = onLogout,
        onSideNavigationExit = {
            restoreContentFocus?.let { target -> runCatching { target.requestFocus() }.isSuccess } ?: false
        },
    ) {
        Column(Modifier.fillMaxSize().padding(horizontal = 32.dp)) {
            Row(Modifier.fillMaxWidth().padding(vertical = 12.dp), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(if (nova) "My list" else "Watchlist", color = TextColor, fontSize = if (nova) 30.sp else 22.sp, fontWeight = FontWeight.Black)
                WatchlistFilter.entries.forEach { option ->
                    Pill(option.label, option == filter, modifier = if (option == filter) Modifier.focusRequester(filters) else Modifier) {
                        initialFocusPending = false
                        memory.watchlistKey = null
                        restoreContentFocus = filters
                        filter = option
                        memory.watchlistFilter = option
                    }
                }
                if (missingError && filter != WatchlistFilter.Library) Pill("Retry missing titles", false) { retry++ }
            }
            if (movies.isEmpty() && shows.isEmpty() && missing.isEmpty()) {
                EmptyState(when {
                    filter == WatchlistFilter.Library -> "No saved titles in your library"
                    missingError -> "Couldn’t load missing titles"
                    remote == null -> "Loading watchlist…"
                    filter == WatchlistFilter.Missing -> "No missing titles"
                    else -> "No watchlist items"
                })
            } else Row(Modifier.fillMaxSize()) {
                if (nova) {
                    LaunchedEffect(movies, shows) {
                        if (savedSelection.value == null) savedSelection.value = movies.firstOrNull()?.let { NovaTitle(item = it) }
                            ?: shows.firstOrNull()?.let { NovaTitle(show = it) }
                            ?: missing.firstOrNull()?.let { NovaTitle(missing = it) }
                    }
                    NovaPreview(session, savedSelection, Modifier.fillMaxWidth(.35f).padding(end = 22.dp, bottom = 24.dp))
                }
                LazyVerticalGrid(
                    columns = GridCells.Adaptive(if (nova) 104.dp else 120.dp),
                    state = watchlistGridState,
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(bottom = 28.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    if (movies.isNotEmpty()) {
                        item(span = { GridItemSpan(maxLineSpan) }) {
                            GridSectionHeader("Movies", "${movies.size} saved", compact = true)
                        }
                        gridItemsIndexed(movies, key = { _, item -> "movie:${item.id}" }) { index, item ->
                            val requester = remember { FocusRequester() }
                            val focusNow = initialFocusPending && movieKeys.getOrNull(index) == targetKey
                            ItemCard(
                                session = session,
                                item = item,
                                watched = completedItems.contains(item.id),
                                watchlisted = watchlistItems.contains(item.id),
                                autoFocus = focusNow,
                                focusRequester = requester,
                                onFocus = {
                                    restoreContentFocus = requester
                                    if (focusNow) initialFocusPending = false
                                    if (nova) savedSelection.value = NovaTitle(item = item)
                                    memory.watchlistKey = "movie:${item.id}"
                                },
                                onClick = { onItem(item) },
                                onLongClick = { requester -> onItemMenu(item, requester) },
                            )
                        }
                    }
                    if (shows.isNotEmpty()) {
                        item(span = { GridItemSpan(maxLineSpan) }) {
                            GridSectionHeader("TV Shows", "${shows.size} saved", compact = true)
                        }
                        gridItemsIndexed(shows, key = { _, show -> "show:${show.libraryId}:${show.title}" }) { index, show ->
                            val requester = remember { FocusRequester() }
                            val focusNow = initialFocusPending && showKeys.getOrNull(index) == targetKey
                            ShowCard(
                                session = session,
                                show = show,
                                watched = completedShows.contains("${show.libraryId}\n${show.title.lowercase()}"),
                                watchlisted = watchlistShows.contains("${show.libraryId}\n${show.title.lowercase()}"),
                                autoFocus = focusNow,
                                focusRequester = requester,
                                onFocus = {
                                    restoreContentFocus = requester
                                    if (focusNow) initialFocusPending = false
                                    if (nova) savedSelection.value = NovaTitle(show = show)
                                    memory.watchlistKey = "show:${show.libraryId}:${show.title}"
                                },
                                onClick = { onShow(show) },
                                onLongClick = { requester -> onShowMenu(show, requester) },
                            )
                        }
                    }
                    if (missing.isNotEmpty() && session != null) {
                        item(span = { GridItemSpan(maxLineSpan) }) {
                            GridSectionHeader("Missing", "${missing.size} saved", compact = true)
                        }
                        gridItemsIndexed(missing, key = { _, title -> "missing:${title.identity()}" }) { _, title ->
                            val requester = remember { FocusRequester() }
                            DiscoverCard(session, title, Modifier.focusRequester(requester),
                                onFocus = {
                                    if (nova) savedSelection.value = NovaTitle(missing = title)
                                    restoreContentFocus = requester
                                    memory.watchlistKey = null
                                },
                                onClick = { selected = title })
                        }
                    }
                }
            }
        }
    }
}

@Composable
fun GridSectionHeader(title: String, subtitle: String, compact: Boolean = false) {
    Row(
        Modifier
            .fillMaxWidth()
            .padding(top = if (compact) 8.dp else 0.dp, bottom = 2.dp),
        verticalAlignment = Alignment.Bottom,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(title, color = TextColor, fontSize = if (compact) 16.sp else 22.sp, fontWeight = FontWeight.Black)
        Text(subtitle, color = Muted, fontSize = 12.sp, modifier = Modifier.padding(bottom = 2.dp))
    }
}

@Composable
fun HistoryView(
    session: Session?,
    libraries: List<Library>,
    showUpdate: Boolean,
    onHome: () -> Unit,
    onLibrary: (Library) -> Unit,
    onWatchlist: () -> Unit,
    onHistory: () -> Unit,
    onDiscover: () -> Unit,
    onSearch: () -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    onItem: (PopItem) -> Unit,
    onFind: (String) -> Unit,
    onWatchlistChanged: () -> Unit,
) {
    val memory = LocalBrowseMemory.current
    // Shown from the last load at once and refreshed behind it: every visit
    // (including Back from an entry's detail page) used to be a spinner and
    // a list reset to the top.
    var history by remember(session?.token) { mutableStateOf(memory.history) }
    var error by remember(session?.token) { mutableStateOf("") }
    var restoreContentFocus by remember { mutableStateOf<FocusRequester?>(null) }
    val restoreIndex = remember { memory.focusIndex }
    var selected by remember { mutableStateOf<DiscoverTitle?>(null) }
    if (session != null) selected?.let { title ->
        MissingTitleDialog(session, title, { selected = null }) { onWatchlistChanged() }
    }
    val historyListState = rememberLazyListState(initialFirstVisibleItemIndex = restoreIndex)

    LaunchedEffect(session?.token) {
        val active = session ?: return@LaunchedEffect
        runCatching { Api(active).watchHistory() }
            .onSuccess {
                history = it
                memory.history = it
                error = ""
            }
            .onFailure { if (history == null) error = it.message ?: "Failed to load watch history" }
    }

    AppChrome(
        session = session,
        libraries = libraries,
        selected = "history",
        showUpdate = showUpdate,
        onHome = onHome,
        onLibrary = onLibrary,
        onWatchlist = onWatchlist,
        onHistory = onHistory,
        onDiscover = onDiscover,
        onSearch = onSearch,
        onUpdates = onUpdates,
        onScan = onScan,
        onLogout = onLogout,
        onSideNavigationExit = {
            restoreContentFocus?.let { target -> runCatching { target.requestFocus() }.isSuccess } ?: false
        },
    ) {
        when {
            error.isNotBlank() -> EmptyState(error, error = true)
            history == null -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(26.dp))
            }
            history!!.items.isEmpty() -> EmptyState("No watch history yet")
            else -> {
                val result = history!!
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    state = historyListState,
                    contentPadding = PaddingValues(start = 32.dp, end = 32.dp, top = 16.dp, bottom = 28.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    item {
                        GridSectionHeader(
                            "Watch History",
                            if (result.source == "trakt") "${result.items.size} plays · Trakt" else "${result.items.size} plays · This server",
                        )
                    }
                    itemsIndexed(result.items, key = { index, entry -> "${entry.id}:$index" }) { index, entry ->
                        val requester = remember { FocusRequester() }
                        HistoryListRow(
                            session = session,
                            entry = entry,
                            autoFocus = index == restoreIndex.coerceAtMost(result.items.lastIndex),
                            focusRequester = requester,
                            onFocus = {
                                restoreContentFocus = requester
                                memory.focusIndex = index
                            },
                            onClick = {
                                when {
                                    entry.item != null -> onItem(entry.item)
                                    entry.discovery != null -> selected = entry.discovery
                                    else -> onFind(entry.subtitle.substringBefore(" · S").ifBlank { entry.title })
                                }
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun HistoryListRow(
    session: Session?,
    entry: WatchHistoryEntry,
    autoFocus: Boolean,
    focusRequester: FocusRequester,
    onFocus: () -> Unit,
    onClick: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    LaunchedEffect(autoFocus) {
        if (autoFocus) {
            delay(160)
            focusRequester.requestFocus()
        }
    }
    Row(
        Modifier
            .fillMaxWidth()
            .height(if (novaEdition) 98.dp else 66.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(if (novaEdition) (if (focused) Surface3 else SurfaceColor) else Color.Transparent)
            .border(1.dp, if (focused) Accent else Color.Transparent, RoundedCornerShape(12.dp))
            .focusRequester(focusRequester)
            .onFocusChanged {
                focused = it.isFocused
                if (it.isFocused) onFocus()
            }
            .focusable()
            .tvActivate(onClick)
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (novaEdition && entry.item != null) {
            val title = remember(entry.item) { NovaTitle(item = entry.item) }
            Box(Modifier.size(144.dp, 80.dp).clip(CardShape).background(Surface2)) {
                SizedAsyncImage(title.backdrop(session), null, Modifier.fillMaxSize(), ContentScale.Crop,
                    320, 180, session?.token.orEmpty())
                val progress = LocalResumeProgress.current[entry.item.id] ?: 0f
                if (progress > 0) PosterProgressBar(progress)
            }
        } else Icon(
            if (entry.kind == "movie") Icons.Filled.Movie else Icons.Filled.LiveTv,
            contentDescription = entry.kind,
            tint = if (entry.kind == "movie") Accent else Teal,
            modifier = Modifier.size(22.dp),
        )
        Column(Modifier.weight(1f)) {
            Text(entry.title, color = TextColor, fontSize = if (novaEdition) 19.sp else 14.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val details = listOfNotNull(
                entry.subtitle.takeIf { it.isNotBlank() },
                entry.year.takeIf { it > 0 }?.toString(),
            ).joinToString(" · ")
            if (details.isNotBlank()) {
                Text(details, color = Muted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        Column(horizontalAlignment = Alignment.End) {
            Text(historyTimestamp(entry.watchedAt), color = Muted, fontSize = 12.sp)
            if (entry.item == null) Text(if (entry.discovery != null) "Missing" else "Find title", color = Teal, fontSize = 12.sp, fontWeight = FontWeight.Bold)
        }
    }
}

private fun historyTimestamp(value: String): String {
    val normalized = value.trim().replace('T', ' ')
    if (normalized.length < 16) return normalized
    return "${normalized.substring(0, 10)} · ${normalized.substring(11, 16)}"
}

@Composable
internal fun LibraryPageView(
    session: Session?,
    libraries: List<Library>,
    activeLibrary: Library,
    browser: LibraryBrowser,
    completedItems: Set<Long>,
    completedShows: Set<String>,
    watchlistItems: Set<Long>,
    watchlistShows: Set<String>,
    initialFocusKey: Any?,
    showUpdate: Boolean,
    onHome: () -> Unit,
    onLibrary: (Library) -> Unit,
    onWatchlist: () -> Unit,
    onHistory: () -> Unit,
    onDiscover: () -> Unit,
    onSearch: () -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    onFilters: (String, String, Double, String, String) -> Unit,
    onItem: (PopItem) -> Unit,
    onShow: (ShowSummary) -> Unit,
    onItemMenu: (PopItem, FocusRequester?) -> Unit,
    onShowMenu: (ShowSummary, FocusRequester?) -> Unit,
) {
    val items = browser.rows.items
    val shows = browser.rows.shows
    val loading = browser.loading
    val alphabet = browser.alphabet
    val (_, selectedGenre, selectedSort, selectedMinRating, selectedSeenStatus, selectedDecades) = browser.query
    val genres = browser.genres
    val decades = browser.decades
    var restoreGridFocus by remember(activeLibrary.id, selectedGenre) { mutableStateOf<FocusRequester?>(null) }
    // Held as a State object and read only inside BrowseBackdropLayer: reading
    // it here recomposed the whole library page on every D-pad move.
    val selectedTitle = remember(browser.query) { mutableStateOf<NovaTitle?>(null) }
    LaunchedEffect(browser.query, items.firstOrNull()?.id, shows.firstOrNull()?.title) {
        if (nova && selectedTitle.value == null) {
            selectedTitle.value = items.firstOrNull()?.let { NovaTitle(item = it) }
                ?: shows.firstOrNull()?.let { NovaTitle(show = it) }
        }
    }
    val focusedBackdrop = remember(activeLibrary.id) { mutableStateOf<BrowseBackdropPreview?>(null) }
    val focusedAlphabetLetter = remember(activeLibrary.id, selectedGenre, selectedSort) { mutableStateOf<String?>(null) }
    var suppressSideNavigationExpansion by remember { mutableStateOf(false) }
    var filterMenuOpen by remember(activeLibrary.id) { mutableStateOf(false) }
    var gridEntryFocusPending by remember(activeLibrary.id) { mutableStateOf(true) }
    val navFocusRequester = remember { FocusRequester() }
    val filterFocusRequester = remember { FocusRequester() }
    val alphabetFocusRequester = remember { FocusRequester() }
    LaunchedEffect(suppressSideNavigationExpansion) {
        if (suppressSideNavigationExpansion && !filterMenuOpen) {
            delay(900)
            suppressSideNavigationExpansion = false
        }
    }
    Box(Modifier.fillMaxSize().background(Bg)) {
        if (!nova) BrowseBackdropLayer(session, focusedBackdrop)
        AppChrome(
            session,
            libraries,
            selected = activeLibrary.id,
            showUpdate = showUpdate,
            onHome = onHome,
            onLibrary = onLibrary,
            onWatchlist = onWatchlist,
            onHistory = onHistory,
            onDiscover = onDiscover,
            onSearch = onSearch,
            onUpdates = onUpdates,
            onScan = onScan,
            onLogout = onLogout,
            navFocusRequester = navFocusRequester,
            onSideNavigationExit = {
                val target = restoreGridFocus
                target?.let { runCatching { it.requestFocus() }.getOrDefault(false) } ?: false
            },
            suppressSideNavigationExpansion = suppressSideNavigationExpansion,
            backShortcutEnabled = !filterMenuOpen,
            topBar = {
                Box(if (nova) Modifier.fillMaxWidth().fillMaxHeight(.41f) else Modifier) {
                    if (nova) NovaWallPreview(session, selectedTitle)
                    LibraryFilterBar(
                        activeLibrary = activeLibrary,
                        count = if (alphabet.isEmpty()) browser.rows.size else alphabet.sumOf { it.count },
                        partial = alphabet.isEmpty() && (browser.more || browser.start > 0),
                        loading = loading,
                        selectedGenre = selectedGenre,
                        selectedDecades = selectedDecades,
                        selectedSort = selectedSort,
                        selectedMinRating = selectedMinRating,
                        selectedSeenStatus = selectedSeenStatus,
                        genres = genres,
                        decades = decades,
                        firstFocusRequester = filterFocusRequester,
                        onApply = onFilters,
                        onMenuOpenChange = { open ->
                            filterMenuOpen = open
                            suppressSideNavigationExpansion = open
                        },
                    )
                }
            },
        ) {
            Row(Modifier.fillMaxSize()) {
                if (loading) {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(28.dp))
                    }
                } else if (browser.rows.size == 0) {
                    EmptyState("No matching titles")
                    LaunchedEffect(Unit) { filterFocusRequester.requestFocus() }
                } else if (activeLibrary.type == "tv") {
                    PosterGrid(
                        entries = shows,
                        key = { showFocusKey(it) },
                        initialFocusKey = initialFocusKey,
                        autoFocusOnEntry = gridEntryFocusPending,
                        alphabetTitle = { it.sortTitle.ifBlank { it.title } },
                        alphabetEntries = alphabet.takeIf { selectedSort.isBlank() } ?: emptyList(),
                        browser = browser,
                        alphabetFocusRequester = alphabetFocusRequester,
                        selectedAlphabetLetter = focusedAlphabetLetter,
                        restoreFocus = {
                            val target = restoreGridFocus
                            target?.let { runCatching { it.requestFocus() }.getOrDefault(false) } ?: false
                        },
                    ) { show, autoFocus, column, firstRow, rightEdge, focusRequester ->
                        ShowCard(
                            session = session,
                            show = show,
                            watched = completedShows.contains("${show.libraryId}\n${show.title.lowercase()}"),
                            watchlisted = watchlistShows.contains("${show.libraryId}\n${show.title.lowercase()}"),
                            autoFocus = autoFocus,
                            posterOnly = nova,
                            focusRequester = focusRequester,
                            onFocus = {
                                gridEntryFocusPending = false
                                restoreGridFocus = focusRequester
                                focusedAlphabetLetter.value = alphabetRailLetter(show.title, show.sortTitle)
                                if (nova) selectedTitle.value = NovaTitle(show = show)
                                else focusedBackdrop.value = show.backdropPreview()
                            },
                            onLeftEdge = if (column == 0) {
                                {
                                    suppressSideNavigationExpansion = true
                                    navFocusRequester.requestFocus()
                                    true
                                }
                            } else {
                                null
                            },
                            onRightEdge = if (rightEdge && selectedSort.isBlank() && alphabet.isNotEmpty()) {
                                { alphabetFocusRequester.requestFocus(); true }
                            } else {
                                null
                            },
                            onUp = if (firstRow) {
                                { filterFocusRequester.requestFocus(); true }
                            } else {
                                null
                            },
                            onClick = { onShow(show) },
                            onLongClick = { requester -> onShowMenu(show, requester) },
                        )
                    }
                } else {
                    PosterGrid(
                        entries = items,
                        key = { it.id },
                        initialFocusKey = initialFocusKey,
                        autoFocusOnEntry = gridEntryFocusPending,
                        alphabetTitle = { it.sortTitle.ifBlank { it.title } },
                        alphabetEntries = alphabet.takeIf { selectedSort.isBlank() } ?: emptyList(),
                        browser = browser,
                        alphabetFocusRequester = alphabetFocusRequester,
                        selectedAlphabetLetter = focusedAlphabetLetter,
                        restoreFocus = {
                            val target = restoreGridFocus
                            target?.let { runCatching { it.requestFocus() }.getOrDefault(false) } ?: false
                        },
                    ) { item, autoFocus, column, firstRow, rightEdge, focusRequester ->
                        ItemCard(
                            session = session,
                            item = item,
                            watched = completedItems.contains(item.id),
                            watchlisted = watchlistItems.contains(item.id),
                            autoFocus = autoFocus,
                            posterOnly = nova,
                            focusRequester = focusRequester,
                            onFocus = {
                                gridEntryFocusPending = false
                                restoreGridFocus = focusRequester
                                focusedAlphabetLetter.value = alphabetRailLetter(item.title, item.sortTitle)
                                if (nova) selectedTitle.value = NovaTitle(item = item)
                                else focusedBackdrop.value = item.backdropPreview()
                            },
                            onLeftEdge = if (column == 0) {
                                {
                                    suppressSideNavigationExpansion = true
                                    navFocusRequester.requestFocus()
                                    true
                                }
                            } else {
                                null
                            },
                            onRightEdge = if (rightEdge && selectedSort.isBlank() && alphabet.isNotEmpty()) {
                                { alphabetFocusRequester.requestFocus(); true }
                            } else {
                                null
                            },
                            onUp = if (firstRow) {
                                { filterFocusRequester.requestFocus(); true }
                            } else {
                                null
                            },
                            onClick = { onItem(item) },
                            onLongClick = { requester -> onItemMenu(item, requester) },
                        )
                    }
                }
            }
        }
    }
}

fun showFocusKey(show: ShowSummary): String = "${show.libraryId}\n${show.title.lowercase()}"

private data class BrowseBackdropPreview(val itemId: Long, val type: String, val version: Long)

private fun PopItem.backdropPreview(): BrowseBackdropPreview? = when {
    backdropPath.isNotBlank() -> BrowseBackdropPreview(id, "backdrop", backdropMtimeUnix)
    posterPath.isNotBlank() -> BrowseBackdropPreview(id, "poster", posterMtimeUnix)
    else -> null
}

private fun ShowSummary.backdropPreview(): BrowseBackdropPreview? = when {
    backdropItemId > 0 -> BrowseBackdropPreview(backdropItemId, "backdrop", backdropMtimeUnix)
    posterItemId > 0 -> BrowseBackdropPreview(posterItemId, "poster", posterMtimeUnix)
    else -> null
}

@Composable
private fun BrowseBackdropLayer(session: Session?, target: State<BrowseBackdropPreview?>) {
    // Follow focus only once it settles: scrolling through a row used to fetch
    // and decode a backdrop for every card passed.
    var preview by remember { mutableStateOf<BrowseBackdropPreview?>(null) }
    val wanted = target.value
    LaunchedEffect(wanted) {
        if (preview != null) delay(400)
        preview = wanted
    }
    val shown = preview
    if (session != null && shown != null) {
        SizedAsyncImage(
            model = imageUrl(session, shown.itemId, shown.type, shown.version, ArtworkBackground),
            contentDescription = null,
            // ModulateAlpha draws the image at 14% directly instead of through
            // a full-screen offscreen buffer every frame.
            modifier = Modifier.fillMaxSize().graphicsLayer {
                alpha = .14f
                compositingStrategy = CompositingStrategy.ModulateAlpha
            },
            contentScale = ContentScale.Crop,
            widthPx = if (shown.type == "backdrop") 960 else 600,
            heightPx = if (shown.type == "backdrop") 540 else 600,
            authToken = session.token,
        )
    }
    if (nova) {
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Color.Transparent, Bg))))
        return
    }
    Box(
        Modifier.fillMaxSize().background(
            Brush.verticalGradient(
                colors = listOf(
                    Bg.copy(alpha = .26f),
                    Bg.copy(alpha = .68f),
                    Bg.copy(alpha = .96f),
                    Bg,
                ),
                startY = 0f,
                endY = 780f,
            ),
        ),
    )
    Box(
        Modifier.fillMaxSize().background(
            Brush.horizontalGradient(
                colors = listOf(
                    Bg.copy(alpha = .36f),
                    Bg.copy(alpha = .76f),
                    Bg.copy(alpha = .94f),
                ),
                startX = 0f,
                endX = 900f,
            ),
        ),
    )
}

@Composable
fun LibraryFilterBar(
    activeLibrary: Library,
    count: Int,
    partial: Boolean,
    loading: Boolean,
    selectedGenre: String,
    selectedDecades: String,
    selectedSort: String,
    selectedMinRating: Double,
    selectedSeenStatus: String,
    genres: List<String>,
    decades: List<Int>,
    firstFocusRequester: FocusRequester? = null,
    onApply: (String, String, Double, String, String) -> Unit,
    onMenuOpenChange: (Boolean) -> Unit = {},
) {
    var drawerPage by remember(activeLibrary.id) { mutableStateOf<LibraryFilterPage?>(null) }
    var restoreFocus by remember(activeLibrary.id) { mutableStateOf<FocusRequester?>(null) }
    var filterReloadPending by remember(activeLibrary.id) { mutableStateOf(false) }
    val sortFocus = firstFocusRequester ?: remember { FocusRequester() }
    val filterFocus = remember { FocusRequester() }
    val scope = rememberCoroutineScope()

    fun openDrawer(page: LibraryFilterPage, requester: FocusRequester) {
        restoreFocus = requester
        drawerPage = page
    }
    fun closeDrawer(restoreImmediately: Boolean = true) {
        drawerPage = null
        if (restoreImmediately && !filterReloadPending) {
            scope.launch {
                delay(60)
                restoreFocus?.let { runCatching { it.requestFocus() } }
            }
        }
    }
    fun applyingFilter() {
        filterReloadPending = true
    }
    LaunchedEffect(drawerPage) { onMenuOpenChange(drawerPage != null) }
    LaunchedEffect(loading, drawerPage, filterReloadPending) {
        if (filterReloadPending && !loading && drawerPage == null) {
            delay(80)
            if (loading || drawerPage != null) return@LaunchedEffect
            restoreFocus?.let { runCatching { it.requestFocus() } }
            filterReloadPending = false
        }
    }
    val noun = if (activeLibrary.type == "tv") "show" else "movie"
    val countLabel = "$count${if (partial) "+" else ""} $noun${if (count == 1 && !partial) "" else "s"}"
    val selectedGenres = splitSelectedGenres(selectedGenre)
    val genreLabel = when (selectedGenres.size) {
        0 -> "Genre: All"
        1 -> "Genre: ${selectedGenres.first()}"
        else -> "Genre: ${selectedGenres.size} selected"
    }
    val selectedDecadeList = splitSelectedGenres(selectedDecades)
    // Multi-select pages collect ticks and apply once when the drawer closes;
    // each tick used to reload the whole library (spinner, four requests).
    var pendingGenres by remember { mutableStateOf<List<String>?>(null) }
    var pendingDecades by remember { mutableStateOf<List<String>?>(null) }
    // Applies ticked genres/decades once, when their page is left.
    fun commitPending(): Boolean {
        val genresChanged = pendingGenres?.let { it != selectedGenres } == true
        val decadesChanged = pendingDecades?.let { it != selectedDecadeList } == true
        if (genresChanged || decadesChanged) {
            applyingFilter()
            onApply(
                selectedSort,
                selectedSeenStatus,
                selectedMinRating,
                (pendingGenres ?: selectedGenres).joinToString(","),
                (pendingDecades ?: selectedDecadeList).joinToString(","),
            )
        }
        pendingGenres = null
        pendingDecades = null
        return genresChanged || decadesChanged
    }
    // Back: a filter page returns to the overview, the overview (or Sort)
    // closes the drawer.
    fun drawerBack() {
        when (drawerPage) {
            LibraryFilterPage.Genre, LibraryFilterPage.Decade -> {
                commitPending()
                drawerPage = LibraryFilterPage.Root
            }
            LibraryFilterPage.Seen, LibraryFilterPage.Rating -> drawerPage = LibraryFilterPage.Root
            else -> closeDrawer(restoreImmediately = !filterReloadPending)
        }
    }
    val activeFilters = listOf(
        selectedSeenStatus.isNotBlank(),
        selectedMinRating > 0.0,
        selectedGenres.isNotEmpty(),
        selectedDecadeList.isNotEmpty(),
    ).count { it }
    val decadeLabel = when (selectedDecadeList.size) {
        0 -> "Decade: All"
        1 -> "Decade: ${selectedDecadeList.first()}s"
        else -> "Decade: ${selectedDecadeList.size} selected"
    }
    Box(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = 26.dp, vertical = 10.dp),
    ) {
        // Scrolls rather than squeezing: long library names and filter labels
        // ("Sort: IMDb rating highest") pushed the last pills off screen.
        Row(
            Modifier.fillMaxWidth().then(if (nova) Modifier else Modifier.horizontalScroll(rememberScrollState())),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            // Two controls instead of five pills: sorting, and one filter
            // drawer that says how many filters are on.
            Text(activeLibrary.name, color = TextColor, fontSize = 24.sp, fontWeight = FontWeight.Black,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = if (nova) Modifier.widthIn(max = 240.dp) else Modifier)
            Text(countLabel, color = Muted, fontSize = 14.sp)
            if (nova) Spacer(Modifier.weight(1f)) else Spacer(Modifier.width(14.dp))
            Pill(text = if (nova) sortLabel(selectedSort) else "Sort: ${sortLabel(selectedSort)}", selected = selectedSort.isNotBlank(), modifier = Modifier.focusRequester(sortFocus), onClick = { openDrawer(LibraryFilterPage.Sort, sortFocus) })
            Pill(text = if (activeFilters == 0) "Filter" else "Filter \u00b7 $activeFilters active", selected = activeFilters > 0, modifier = Modifier.focusRequester(filterFocus), onClick = { openDrawer(LibraryFilterPage.Root, filterFocus) })
            if (activeFilters > 0) {
                Pill(text = "Clear", selected = false, onClick = {
                    applyingFilter()
                    restoreFocus = filterFocus
                    onApply(selectedSort, "", 0.0, "", "")
                })
            }
            if (nova) {
                Spacer(Modifier.width(8.dp))
                NovaClock()
            }
        }
        drawerPage?.let { page ->
            LibraryFilterDrawer(
                page = page,
                sort = selectedSort,
                seen = selectedSeenStatus,
                rating = selectedMinRating,
                selectedGenres = pendingGenres ?: selectedGenres,
                selectedDecades = pendingDecades ?: selectedDecadeList,
                genres = genres,
                decades = decades,
                onSort = { value ->
                    applyingFilter()
                    onApply(value, selectedSeenStatus, selectedMinRating, selectedGenre, selectedDecades)
                    closeDrawer(restoreImmediately = false)
                },
                onSeen = { value ->
                    applyingFilter()
                    onApply(selectedSort, value, selectedMinRating, selectedGenre, selectedDecades)
                    drawerPage = LibraryFilterPage.Root
                },
                onRating = { value ->
                    applyingFilter()
                    onApply(selectedSort, selectedSeenStatus, value, selectedGenre, selectedDecades)
                    drawerPage = LibraryFilterPage.Root
                },
                onGenres = { values -> pendingGenres = values },
                onDecades = { values -> pendingDecades = values },
                onPage = { drawerPage = it },
                onClearAll = {
                    pendingGenres = null
                    pendingDecades = null
                    applyingFilter()
                    onApply(selectedSort, "", 0.0, "", "")
                    closeDrawer(restoreImmediately = false)
                },
                seenSummary = seenOptions().firstOrNull { it.first == selectedSeenStatus }?.second ?: "All",
                ratingSummary = ratingOptions().firstOrNull { it.first == selectedMinRating }?.second ?: "All",
                genreSummary = genreLabel.removePrefix("Genre: "),
                decadeSummary = decadeLabel.removePrefix("Decade: "),
                activeFilters = activeFilters,
                onClose = { drawerBack() },
            )
        }
    }
}

private enum class LibraryFilterPage { Root, Sort, Seen, Rating, Genre, Decade }

@Composable
private fun LibraryFilterDrawer(
    page: LibraryFilterPage,
    sort: String,
    seen: String,
    rating: Double,
    selectedGenres: List<String>,
    selectedDecades: List<String>,
    genres: List<String>,
    decades: List<Int>,
    onSort: (String) -> Unit,
    onSeen: (String) -> Unit,
    onRating: (Double) -> Unit,
    onGenres: (List<String>) -> Unit,
    onDecades: (List<String>) -> Unit,
    onPage: (LibraryFilterPage) -> Unit,
    onClearAll: () -> Unit,
    seenSummary: String,
    ratingSummary: String,
    genreSummary: String,
    decadeSummary: String,
    activeFilters: Int,
    onClose: () -> Unit,
) {
    val firstFocus = remember { FocusRequester() }
    val entries = when (page) {
        LibraryFilterPage.Root -> buildList {
            add(UserDrawerEntry("Seen", Icons.Filled.Visibility, seenSummary, active = seen.isNotBlank()) { onPage(LibraryFilterPage.Seen) })
            add(UserDrawerEntry("IMDb rating", Icons.Filled.Star, ratingSummary, active = rating > 0.0) { onPage(LibraryFilterPage.Rating) })
            add(UserDrawerEntry("Genres", Icons.Filled.Category, genreSummary, active = selectedGenres.isNotEmpty()) { onPage(LibraryFilterPage.Genre) })
            add(UserDrawerEntry("Decades", Icons.Filled.DateRange, decadeSummary, active = selectedDecades.isNotEmpty()) { onPage(LibraryFilterPage.Decade) })
            if (activeFilters > 0) add(UserDrawerEntry("Clear all filters", Icons.Filled.Block, action = onClearAll))
        }
        LibraryFilterPage.Sort -> sortDropdownOptions().map { option ->
            UserDrawerEntry(option.label, Icons.AutoMirrored.Filled.Sort, active = sort == option.sort) { onSort(option.sort) }
        }
        LibraryFilterPage.Seen -> seenOptions().map { option ->
            UserDrawerEntry(option.second, Icons.Filled.Visibility, active = seen == option.first) { onSeen(option.first) }
        }
        LibraryFilterPage.Rating -> ratingOptions().map { option ->
            UserDrawerEntry(option.second, Icons.Filled.Star, active = rating == option.first) { onRating(option.first) }
        }
        LibraryFilterPage.Genre ->
            listOf(UserDrawerEntry("All genres", Icons.Filled.Category, active = selectedGenres.isEmpty()) { onGenres(emptyList()) }) +
            genres.map { genre ->
                UserDrawerEntry(genre, Icons.Filled.Category, active = selectedGenres.any { it.equals(genre, ignoreCase = true) }) {
                    onGenres(toggleGenre(selectedGenres, genre))
                }
            }
        LibraryFilterPage.Decade ->
            listOf(UserDrawerEntry("All decades", Icons.Filled.DateRange, active = selectedDecades.isEmpty()) { onDecades(emptyList()) }) +
            decades.sortedDescending().map { decade ->
                val value = decade.toString()
                UserDrawerEntry("${decade}s", Icons.Filled.DateRange, active = value in selectedDecades) {
                    onDecades(toggleGenre(selectedDecades, value))
                }
            }
    }
    BackHandler(onBack = onClose)
    LaunchedEffect(page) {
        delay(45)
        runCatching { firstFocus.requestFocus() }
    }
    Popup(alignment = Alignment.Center, onDismissRequest = onClose, properties = PopupProperties(focusable = true)) {
        Box(
            Modifier.fillMaxSize().background(Color.Black.copy(alpha = .32f)).onKeyEvent {
                it.type == KeyEventType.KeyDown && (it.key == Key.DirectionLeft || it.key == Key.DirectionRight)
            },
            contentAlignment = Alignment.CenterEnd,
        ) {
            Column(
                Modifier.tvDrawerPanel(),
            ) {
                Text(if (page == LibraryFilterPage.Sort) "SORT" else "FILTERS", color = Accent, fontSize = 12.sp, fontWeight = FontWeight.Black)
                Spacer(Modifier.height(7.dp))
                Text(
                    when (page) {
                        LibraryFilterPage.Root -> if (activeFilters == 0) "No filters" else "$activeFilters active"
                        LibraryFilterPage.Sort -> "Sort"
                        LibraryFilterPage.Seen -> "Seen status"
                        LibraryFilterPage.Rating -> "IMDb rating"
                        LibraryFilterPage.Genre -> "Genres"
                        LibraryFilterPage.Decade -> "Decades"
                    },
                    color = TextColor,
                    fontSize = 22.sp,
                    fontWeight = FontWeight.Black,
                )
                Spacer(Modifier.height(18.dp))
                LazyColumn(Modifier.fillMaxWidth().weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    itemsIndexed(entries) { index, entry ->
                        UserDrawerAction(entry, if (index == 0) Modifier.focusRequester(firstFocus) else Modifier)
                    }
                }
            }
        }
    }
}

private data class SortOption(val sort: String, val label: String)

private fun sortDropdownOptions(): List<SortOption> = listOf(
    SortOption("", "Name A-Z"),
    SortOption("title_desc", "Name Z-A"),
    SortOption("mtime", "File date newest"),
    SortOption("mtime_asc", "File date oldest"),
    SortOption("year_desc", "Release year newest"),
    SortOption("year", "Release year oldest"),
    SortOption("rating", "IMDb rating highest"),
    SortOption("rating_asc", "IMDb rating lowest"),
)

private fun sortLabel(sort: String): String = sortDropdownOptions().firstOrNull { it.sort == sort }?.label ?: "Name A-Z"
private fun seenOptions(): List<Pair<String, String>> = listOf("" to "All", "started" to "Started", "seen" to "Seen", "unseen" to "Unseen")
private fun ratingOptions(): List<Pair<Double, String>> = listOf(0.0 to "All", 6.0 to "6+", 7.0 to "7+", 8.0 to "8+")
private fun seenLabel(status: String): String = "Seen: " + (seenOptions().firstOrNull { it.first == status }?.second ?: "All")
private fun ratingLabel(rating: Double): String = "IMDb: " + (ratingOptions().firstOrNull { it.first == rating }?.second ?: "All")
private fun splitSelectedGenres(value: String): List<String> = value.split(",", "|").map { it.trim() }.filter { it.isNotBlank() }.distinctBy { it.lowercase() }
private fun Session?.userDisplayName(): String = this?.displayName?.ifBlank { username }?.ifBlank { "User" } ?: "User"
private fun toggleGenre(selected: List<String>, genre: String): List<String> {
    return if (selected.any { it.equals(genre, ignoreCase = true) }) {
        selected.filterNot { it.equals(genre, ignoreCase = true) }
    } else {
        selected + genre
    }
}

private fun tvExclusionSizeLabel(bytes: Long): String {
    if (bytes <= 0) return ""
    val gib = bytes.toDouble() / (1024.0 * 1024.0 * 1024.0)
    return if (gib >= 1) "%.1f GB".format(gib) else "%.0f MB".format(bytes.toDouble() / (1024.0 * 1024.0))
}

@Composable
internal fun UserMenuButton(
    session: Session?,
    showUpdate: Boolean,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    var page by remember { mutableStateOf(UserMenuPage.Root) }
    val buttonFocus = remember { FocusRequester() }
    val scope = rememberCoroutineScope()
    fun close(restoreFocus: Boolean = true) {
        open = false
        page = UserMenuPage.Root
        if (restoreFocus) {
            scope.launch {
                delay(60)
                runCatching { buttonFocus.requestFocus() }
            }
        }
    }
    Box {
        val avatar = avatarUrl(session)
        if (avatar.isNotBlank()) {
            AvatarButton(url = avatar, session = session, selected = open, focusRequester = buttonFocus, onClick = { open = true })
        } else {
            Pill(text = if (novaEdition) session.userDisplayName().take(1).uppercase() else session.userDisplayName(), selected = open, modifier = Modifier.focusRequester(buttonFocus), onClick = { open = true })
        }
        if (open) {
            UserMenuDrawer(
                session = session,
                page = page,
                showUpdate = showUpdate,
                onPage = { page = it },
                onUpdates = {
                    close(restoreFocus = false)
                    onUpdates()
                },
                onScan = {
                    close()
                    onScan()
                },
                onLogout = {
                    close(restoreFocus = false)
                    onLogout()
                },
                onClose = { close() },
            )
        }
    }
}

@Composable
private fun AvatarButton(url: String, session: Session?, selected: Boolean, focusRequester: FocusRequester, onClick: () -> Unit) {
    var focused by remember { mutableStateOf(false) }
    val border = when {
        focused -> Color.White.copy(alpha = .9f)
        selected -> Accent.copy(alpha = .6f)
        else -> Color.White.copy(alpha = .25f)
    }
    Box(
        Modifier
            .size(40.dp)
            .clip(CircleShape)
            .border(2.dp, border, CircleShape)
            .focusRequester(focusRequester)
            .onFocusChanged { focused = it.isFocused }
            .focusable()
            .tvActivate(onClick),
    ) {
        SizedAsyncImage(
            model = url,
            contentDescription = session.userDisplayName(),
            modifier = Modifier.fillMaxSize(),
            contentScale = ContentScale.Crop,
            widthPx = 96,
            heightPx = 96,
            authToken = session?.token.orEmpty(),
        )
    }
}

private enum class UserMenuPage { Root, Audio, Subtitles, PhoneLogin, NotInterested, ConfirmLogout }

data class UserDrawerEntry(
    val label: String,
    val icon: ImageVector,
    val detail: String = "",
    val active: Boolean = false,
    val action: () -> Unit,
)

@Composable
private fun UserMenuDrawer(
    session: Session?,
    page: UserMenuPage,
    showUpdate: Boolean,
    onPage: (UserMenuPage) -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    onClose: () -> Unit,
) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val audioOptions = listOf("" to "Track default") + prefLanguageChoices
    val subtitleOptions = subtitlePrefChoices
    val firstFocus = remember { FocusRequester() }
    var phoneQrPayload by remember { mutableStateOf("") }
    var phoneQrError by remember { mutableStateOf("") }
    var phoneQrRefresh by remember { mutableIntStateOf(0) }
    var exclusions by remember { mutableStateOf<List<RecommendationExclusion>>(emptyList()) }
    var exclusionsLoading by remember { mutableStateOf(false) }
    var exclusionsError by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    val entries = when (page) {
        UserMenuPage.Root -> buildList {
            add(UserDrawerEntry("Not interested", Icons.Filled.Block, action = { onPage(UserMenuPage.NotInterested) }))
            add(UserDrawerEntry("Sign in a phone", Icons.Filled.QrCode2, "QR code", action = { onPage(UserMenuPage.PhoneLogin) }))
            add(UserDrawerEntry("Preferred audio", Icons.AutoMirrored.Filled.VolumeUp, audioOptions.firstOrNull { it.first == PlaybackPrefs.audioLang }?.second.orEmpty(), action = { onPage(UserMenuPage.Audio) }))
            add(UserDrawerEntry("Preferred subtitles", Icons.Filled.Subtitles, subtitleOptions.firstOrNull { it.first == PlaybackPrefs.subtitleLang }?.second.orEmpty(), action = { onPage(UserMenuPage.Subtitles) }))
            // A toggle rather than a page: there are only two engines.
            add(UserDrawerEntry("Player engine", Icons.Filled.PlayArrow, if (PlaybackPrefs.useMpv) "mpv" else "ExoPlayer", action = {
                PlaybackPrefs.setEngine(context, if (PlaybackPrefs.useMpv) PlaybackPrefs.ENGINE_EXO else PlaybackPrefs.ENGINE_MPV)
            }))
            if (session?.isAdmin == true) add(UserDrawerEntry("Update libraries", Icons.Filled.Refresh, action = onScan))
            if (showUpdate) add(UserDrawerEntry("Update app", Icons.Filled.SystemUpdate, action = onUpdates))
            add(UserDrawerEntry("Logout", Icons.AutoMirrored.Filled.Logout, action = { onPage(UserMenuPage.ConfirmLogout) }))
        }
        UserMenuPage.Audio -> listOf(UserDrawerEntry("Back", Icons.AutoMirrored.Filled.ArrowBack, action = { onPage(UserMenuPage.Root) })) +
            audioOptions.map { option ->
                UserDrawerEntry(option.second, Icons.AutoMirrored.Filled.VolumeUp, active = PlaybackPrefs.audioLang == option.first) {
                    PlaybackPrefs.setAudio(context, option.first)
                    onPage(UserMenuPage.Root)
                }
            }
        UserMenuPage.Subtitles -> listOf(UserDrawerEntry("Back", Icons.AutoMirrored.Filled.ArrowBack, action = { onPage(UserMenuPage.Root) })) +
            subtitleOptions.map { option ->
                UserDrawerEntry(option.second, Icons.Filled.Subtitles, active = PlaybackPrefs.subtitleLang == option.first) {
                    PlaybackPrefs.setSubtitle(context, option.first)
                    onPage(UserMenuPage.Root)
                }
            }
        UserMenuPage.PhoneLogin -> emptyList()
        // Cancel first, so a reflexive OK doesn't sign out.
        UserMenuPage.ConfirmLogout -> listOf(
            UserDrawerEntry("Cancel", Icons.AutoMirrored.Filled.ArrowBack, action = { onPage(UserMenuPage.Root) }),
            UserDrawerEntry("Sign out", Icons.AutoMirrored.Filled.Logout, "Server address is kept", action = onLogout),
        )
        UserMenuPage.NotInterested -> listOf(
            UserDrawerEntry("Back", Icons.AutoMirrored.Filled.ArrowBack, action = { onPage(UserMenuPage.Root) }),
        ) + exclusions.map { entry ->
            val title = entry.item?.title ?: entry.show?.title ?: "Unavailable title"
            val detail = listOf(entry.path, tvExclusionSizeLabel(entry.sizeBytes)).filter { it.isNotBlank() }.joinToString(" · ")
            UserDrawerEntry(title, Icons.Filled.Block, detail = detail) {
                val active = session ?: return@UserDrawerEntry
                scope.launch {
                    runCatching {
                        val api = Api(active)
                        entry.item?.let { api.restoreItemRecommendation(it.id) }
                            ?: entry.show?.let { api.restoreShowRecommendation(it.libraryId, it.title) }
                    }.onSuccess { exclusions = exclusions.filterNot { it.key == entry.key } }
                        .onFailure { exclusionsError = "Couldn't restore: ${it.message ?: "request failed"}" }
                }
            }
        }
    }

    LaunchedEffect(page, session?.token) {
        if (page != UserMenuPage.NotInterested || session == null) return@LaunchedEffect
        exclusionsLoading = true
        exclusionsError = ""
        // A failed load used to read as "0 excluded".
        runCatching { Api(session).recommendationExclusions() }
            .onSuccess { exclusions = it }
            .onFailure { exclusionsError = "Couldn't load: ${it.message ?: "request failed"}" }
        exclusionsLoading = false
    }

    LaunchedEffect(page, phoneQrRefresh, session?.token) {
        if (page != UserMenuPage.PhoneLogin || session == null) return@LaunchedEffect
        phoneQrPayload = ""
        phoneQrError = ""
        runCatching {
            val api = Api(session)
            val started = api.startQrLogin("Cinnamon Android")
            api.approveQrLogin(started.code)
            JSONObject()
                .put("type", "popcorn-login")
                .put("server", session.server.trimEnd('/'))
                .put("code", started.code)
                .toString()
        }.onSuccess { phoneQrPayload = it }
            .onFailure { phoneQrError = it.message ?: "Could not create phone sign-in code" }
    }
    BackHandler {
        if (page == UserMenuPage.Root) onClose() else onPage(UserMenuPage.Root)
    }
    LaunchedEffect(page, entries.size, phoneQrPayload, phoneQrError) {
        delay(45)
        runCatching { firstFocus.requestFocus() }
    }
    Popup(alignment = Alignment.Center, onDismissRequest = onClose, properties = PopupProperties(focusable = true)) {
        Box(
            Modifier
                .fillMaxSize()
                .background(Color.Black.copy(alpha = .32f))
                .onKeyEvent {
                    it.type == KeyEventType.KeyDown && (it.key == Key.DirectionLeft || it.key == Key.DirectionRight)
                },
            contentAlignment = Alignment.CenterEnd,
        ) {
            Column(
                Modifier.tvDrawerPanel(),
                verticalArrangement = Arrangement.Top,
            ) {
                Text(
                    when (page) {
                        UserMenuPage.Root -> "USER MENU"
                        UserMenuPage.Audio -> "PREFERRED AUDIO"
                        UserMenuPage.Subtitles -> "PREFERRED SUBTITLES"
                        UserMenuPage.PhoneLogin -> "SIGN IN A PHONE"
                        UserMenuPage.NotInterested -> "NOT INTERESTED"
                        UserMenuPage.ConfirmLogout -> "LOGOUT"
                    },
                    color = Accent,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Black,
                )
                Spacer(Modifier.height(7.dp))
                Text(
                    when (page) {
                        UserMenuPage.Root -> session.userDisplayName()
                        UserMenuPage.PhoneLogin -> "Cinnamon Android"
                        UserMenuPage.NotInterested -> when {
                            exclusionsLoading -> "Loading…"
                            exclusionsError.isNotBlank() -> exclusionsError
                            else -> "${exclusions.size} excluded"
                        }
                        UserMenuPage.ConfirmLogout -> "Sign out of ${session.userDisplayName()}?"
                        else -> "Playback languages"
                    },
                    color = TextColor,
                    fontSize = 22.sp,
                    fontWeight = FontWeight.Black,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(18.dp))
                if (page == UserMenuPage.PhoneLogin) {
                    Column(
                        Modifier.fillMaxWidth().weight(1f),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        if (phoneQrPayload.isNotBlank()) {
                            QRCode(phoneQrPayload, Modifier.size(218.dp))
                            Text("Scan this code from the signed-out Cinnamon Android app.", color = TextColor, fontSize = 12.sp, lineHeight = 17.sp, textAlign = TextAlign.Center)
                            Text("The code signs the phone in as ${session.userDisplayName()}, expires in ten minutes, and works once.", color = Muted, fontSize = 12.sp, lineHeight = 16.sp, textAlign = TextAlign.Center)
                        } else if (phoneQrError.isBlank()) {
                            Box(Modifier.size(218.dp).clip(RoundedCornerShape(8.dp)).background(Surface2), contentAlignment = Alignment.Center) {
                                CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(28.dp))
                            }
                            Text("Creating a secure sign-in code…", color = Muted, fontSize = 12.sp)
                        } else {
                            Box(Modifier.size(218.dp).clip(RoundedCornerShape(8.dp)).background(Surface2).padding(20.dp), contentAlignment = Alignment.Center) {
                                Text(phoneQrError, color = ErrorRed, fontSize = 12.sp, textAlign = TextAlign.Center)
                            }
                        }
                        Spacer(Modifier.weight(1f))
                        UserDrawerAction(
                            UserDrawerEntry("Create a new code", Icons.Filled.Refresh) { phoneQrRefresh++ },
                        )
                        UserDrawerAction(
                            UserDrawerEntry("Back", Icons.AutoMirrored.Filled.ArrowBack) { onPage(UserMenuPage.Root) },
                            Modifier.focusRequester(firstFocus),
                        )
                    }
                } else {
                    LazyColumn(
                        Modifier.fillMaxWidth().weight(1f),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        itemsIndexed(entries) { index, entry ->
                            UserDrawerAction(
                                entry = entry,
                                modifier = if (index == 0) Modifier.focusRequester(firstFocus) else Modifier,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
fun UserDrawerAction(entry: UserDrawerEntry, modifier: Modifier = Modifier) {
    var focused by remember { mutableStateOf(false) }
    val tint = if (focused) TextColor else if (entry.active) Accent else Muted
    Row(
        modifier
            .fillMaxWidth()
            .height(46.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(if (focused) Accent.copy(alpha = .08f) else Color.Transparent)
            .border(1.dp, if (focused) Accent else Color.Transparent, RoundedCornerShape(12.dp))
            .onFocusChanged { focused = it.isFocused }
            .focusable()
            .tvActivate(entry.action)
            .padding(horizontal = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(11.dp),
    ) {
        Icon(entry.icon, contentDescription = null, tint = tint, modifier = Modifier.size(19.dp))
        Text(entry.label, color = tint, fontSize = 13.sp, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (entry.detail.isNotBlank()) Text(entry.detail, color = Muted, fontSize = 12.sp, maxLines = 1)
        if (entry.active) Icon(Icons.Filled.Check, contentDescription = "Selected", tint = Accent, modifier = Modifier.size(16.dp))
    }
}

@Composable
fun BrowserHeader(title: String, subtitle: String) {
    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
        Row(
            Modifier
                .fillMaxWidth()
                .widthIn(max = TvPageMaxWidth)
                .padding(start = 32.dp, end = 32.dp, top = 18.dp, bottom = 4.dp),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(title, color = TextColor, fontSize = 22.sp, fontWeight = FontWeight.Black)
            Text(subtitle, color = Muted, fontSize = 12.sp, modifier = Modifier.padding(bottom = 3.dp))
        }
    }
}

/* ── Home hero (rotating suggestion) ──
   Mirrors the web client's pickHeroItem: the hero cycles through suggestions
   with a reason (resume prompts, "because you watched X" genre matches, fresh
   arrivals, watchlist reminders, hidden gems) instead of pinning one item. */
private data class HeroPick(
    val key: String,
    val kick: String,
    val heading: String,
    val meta: String,
    val overview: String,
    val rating: Double,
    val backdropId: Long,
    val backdropVersion: Long,
    val item: PopItem?,
    val show: ShowSummary?,
)

private fun heroGenres(genres: String): List<String> =
    genres.split(",", "/", "|").map { it.trim() }.filter { it.isNotBlank() }

private fun heroItemPick(item: PopItem, kick: String): HeroPick? {
    if (item.backdropPath.isBlank()) return null
    val heading = if (item.kind == "episode") item.showTitle.ifBlank { item.title } else item.title
    val meta = if (item.kind == "episode") {
        listOfNotNull(
            "S%02dE%02d".format(item.seasonNumber, item.episodeNumber),
            item.episodeTitle.ifBlank { null },
        ).joinToString(" · ")
    } else {
        listOfNotNull(
            item.year.takeIf { it > 0 }?.toString(),
            fmtDuration(item.durationMs).ifBlank { null },
            heroGenres(item.genres).take(2).joinToString(", ").ifBlank { null },
        ).joinToString(" · ")
    }
    return HeroPick("item:${item.id}", kick, heading, meta, item.overview, item.rating, item.id, item.backdropMtimeUnix, item, null)
}

private fun heroShowPick(show: ShowSummary, kick: String): HeroPick? {
    if (show.backdropItemId <= 0) return null
    val meta = listOfNotNull(
        show.yearsLabel().ifBlank { null },
        "${show.seasonCount} " + if (show.seasonCount == 1) "season" else "seasons",
        heroGenres(show.genres).take(2).joinToString(", ").ifBlank { null },
    ).joinToString(" · ")
    return HeroPick("show:${show.libraryId}:${show.title}", kick, show.title, meta, show.overview, show.rating, show.backdropItemId, show.backdropMtimeUnix, null, show)
}

@Composable
private fun HomeHero(
    session: Session?,
    picks: List<HeroPick>,
    index: Int,
    onIndexChange: (Int) -> Unit,
    autoFocus: Boolean,
    onPlayItem: (PopItem) -> Unit,
    onPlayShow: (ShowSummary) -> Unit,
    onItem: (PopItem) -> Unit,
    onShow: (ShowSummary) -> Unit,
    onContentFocus: (FocusRequester) -> Unit,
    onDpadLeft: (() -> Boolean)? = null,
    onDpadDown: (() -> Boolean)? = null,
) {
    val heroRequester = remember { FocusRequester() }
    var heroFocused by remember { mutableStateOf(false) }
    var selectedAction by remember { mutableStateOf(0) }
    LaunchedEffect(autoFocus) {
        if (autoFocus) {
            androidx.compose.runtime.withFrameNanos { }
            runCatching { heroRequester.requestFocus() }
        }
    }
    // Rotate only while the hero has focus and the viewer has left it alone
    // for a while: it used to switch every 12s regardless, so OK could start
    // a different title than the one just read, and the decode + crossfade
    // hitched shelf scrolling further down.
    var lastHeroKeyAt by remember { mutableStateOf(0L) }
    LaunchedEffect(picks, index, heroFocused, lastHeroKeyAt) {
        if (picks.size > 1 && heroFocused) {
            delay(20_000)
            onIndexChange((index + 1) % picks.size)
        }
    }
    val pick = picks.getOrNull(index) ?: picks.firstOrNull() ?: return
    Box(
        Modifier
            .then(if (nova) Modifier else Modifier.padding(start = 24.dp, end = 28.dp, top = 5.dp, bottom = 8.dp))
            .fillMaxWidth()
            // 324dp left room for only a sliver of the first shelf on a 540dp
            // tall TV layout; at 250dp the first row of posters shows whole.
            .height(if (nova) 238.dp else 250.dp)
            .then(if (nova) Modifier else Modifier.clip(RoundedCornerShape(14.dp)).background(Surface2))
            .focusRequester(heroRequester)
            .onFocusChanged {
                heroFocused = it.isFocused
                if (it.isFocused) onContentFocus(heroRequester)
            }
            .focusable()
            .onPreviewKeyEvent { lastHeroKeyAt = SystemClock.elapsedRealtime(); false }
            .onKeyEvent { event ->
                if (event.type != KeyEventType.KeyDown) return@onKeyEvent false
                when (event.key) {
                    Key.DirectionLeft -> {
                        if (selectedAction > 0) {
                            selectedAction = 0
                            true
                        } else {
                            onDpadLeft?.invoke() ?: false
                        }
                    }
                    Key.DirectionRight -> {
                        if (nova && selectedAction == 1 && picks.size > 1) {
                            onIndexChange((index + 1) % picks.size)
                        } else selectedAction = 1
                        true
                    }
                    Key.DirectionDown -> onDpadDown?.invoke() ?: false
                    else -> false
                }
            }
            .tvActivate {
                if (selectedAction == 0) {
                    pick.item?.let(onPlayItem) ?: pick.show?.let(onPlayShow)
                } else {
                    pick.item?.let(onItem) ?: pick.show?.let(onShow)
                }
            },
    ) {
        Crossfade(targetState = pick, animationSpec = tween(700), label = "homeHero") { current ->
            Box(Modifier.fillMaxSize()) {
                if (session != null) {
                    SizedAsyncImage(
                        model = imageUrl(session, current.backdropId, "backdrop", current.backdropVersion, ArtworkBackdrop),
                        contentDescription = null,
                        modifier = Modifier.fillMaxSize(),
                        contentScale = ContentScale.Crop,
                        widthPx = 1280,
                        heightPx = 720,
                        authToken = session.token,
                    )
                }
                Box(
                    Modifier.fillMaxSize().background(
                        Brush.horizontalGradient(
                            colors = listOf(Bg.copy(alpha = .98f), Bg.copy(alpha = .82f), Bg.copy(alpha = .24f), Color.Transparent),
                        ),
                    ),
                )
                Box(
                    Modifier.fillMaxSize().background(
                        Brush.verticalGradient(
                            colors = listOf(Color.Transparent, Bg.copy(alpha = .08f), Bg.copy(alpha = .62f)),
                        ),
                    ),
                )
                Column(
                    Modifier
                        .align(Alignment.TopStart)
                        .fillMaxWidth(.58f)
                        .padding(start = 32.dp, end = 32.dp, top = 20.dp),
                    verticalArrangement = Arrangement.spacedBy(7.dp),
                ) {
                    Text(
                        current.kick,
                        color = Teal,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .clip(RoundedCornerShape(5.dp))
                            .background(Teal.copy(alpha = .10f))
                            .border(1.dp, Teal.copy(alpha = .36f), RoundedCornerShape(5.dp))
                            .padding(horizontal = 8.dp, vertical = 3.dp),
                    )
                    Text(
                        current.heading,
                        color = TextColor,
                        fontSize = 28.sp,
                        lineHeight = 31.sp,
                        fontWeight = FontWeight.Black,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        if (current.rating > 0) Text("★ ${formatRating(current.rating)}", color = Gold, fontSize = 13.sp, fontWeight = FontWeight.Bold)
                        if (current.meta.isNotBlank()) {
                            Text(current.meta, color = Muted, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }
                    if (current.overview.isNotBlank()) {
                        Text(
                            current.overview,
                            color = TextColor.copy(alpha = .82f),
                            fontSize = 13.sp,
                            lineHeight = 18.sp,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        HeroActionButton(
                            label = "Play",
                            icon = Icons.Filled.PlayArrow,
                            primary = true,
                            selected = heroFocused && selectedAction == 0,
                        )
                        HeroActionButton(
                            label = "More Info",
                            primary = false,
                            selected = heroFocused && selectedAction == 1,
                        )
                    }
                }
                Row(
                    Modifier.align(Alignment.BottomEnd).padding(end = 24.dp, bottom = 18.dp),
                    horizontalArrangement = Arrangement.spacedBy(7.dp),
                ) {
                    picks.take(6).forEachIndexed { dotIndex, _ ->
                        Box(
                            Modifier
                                .size(if (dotIndex == index) 7.dp else 6.dp)
                                .clip(CircleShape)
                                .background(if (dotIndex == index) Accent else Color.White.copy(alpha = .58f)),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun HeroActionButton(
    label: String,
    icon: ImageVector? = null,
    primary: Boolean,
    selected: Boolean,
) {
    val background = when {
        selected && primary -> Accent
        primary -> AccentDim
        else -> Color.Transparent
    }
    val outline = when {
        selected && primary -> Color(0xFFFFA66A)
        selected -> Accent.copy(alpha = .98f)
        primary -> Accent.copy(alpha = .48f)
        else -> Color.Transparent
    }
    Row(
        Modifier
            .height(40.dp)
            .clip(RoundedCornerShape(11.dp))
            .background(background)
            .border(1.dp, outline, RoundedCornerShape(11.dp))
            .padding(horizontal = 18.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(7.dp),
    ) {
        if (icon != null) {
            Icon(icon, contentDescription = null, tint = Color.White, modifier = Modifier.size(18.dp))
        }
        Text(label, color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Medium)
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun CuratedLanding(
    session: Session?,
    sections: List<HomeSection>,
    completedItems: Set<Long>,
    completedShows: Set<String>,
    watchlistItems: Set<Long>,
    watchlistShows: Set<String>,
    onPlayItem: (PopItem) -> Unit,
    onPlayShow: (ShowSummary) -> Unit,
    onItem: (PopItem) -> Unit,
    onShow: (ShowSummary) -> Unit,
    onMore: (HomeSection) -> Unit,
    onItemMenu: (PopItem, FocusRequester?) -> Unit,
    onShowMenu: (ShowSummary, FocusRequester?) -> Unit,
    onContentFocus: (FocusRequester) -> Unit = {},
    onHeroLeft: (() -> Boolean)? = null,
) {
    val memory = LocalBrowseMemory.current
    // Layouts this build can draw. Anything else is a section type from a newer
    // server: skip it rather than render a blank row.
    val drawable = remember(sections) { sections.filter { it.layout in setOf("hero", "poster", "progress") } }
    if (drawable.isEmpty()) {
        EmptyState("No media found")
        return
    }
    val heroSection = drawable.firstOrNull { it.layout == "hero" }
    val shelves = remember(drawable) { drawable.filter { it !== heroSection && it.hasContent() } }
    val heroEntries = remember(heroSection) {
        heroSection?.entries.orEmpty().mapNotNull { recommendation ->
            recommendation.item?.let { heroItemPick(it, recommendation.reason) }
                ?: recommendation.show?.let { heroShowPick(it, recommendation.reason) }
        }
    }
    val heroKeys = remember(heroEntries) { heroEntries.map { it.key } }
    var heroIndex by remember(heroKeys) { mutableStateOf(memory.heroIndex.takeIf { it in heroKeys.indices } ?: 0) }
    var initialFocusPending by remember { mutableStateOf(true) }
    // Coming back from a detail page lands on the card that was opened, not
    // on the hero at the top. Read once per composition of Home.
    val restoreSection = remember(shelves) { memory.sectionId?.takeIf { id -> shelves.any { it.id == id } } }
    val restoreKey = remember(shelves) { memory.key }
    val listState = rememberLazyListState(
        initialFirstVisibleItemIndex = restoreSection?.let { id -> shelves.indexOfFirst { it.id == id } + 1 } ?: 0,
    )
    // DOWN from the full-width hero would otherwise focus whatever card sits
    // under its center (and drift as the row scrolls); route it to the first
    // card of the first shelf instead.
    val firstShelfCardRequester = remember { FocusRequester() }
    val initialFocusTarget = when {
        restoreSection != null -> restoreSection
        heroEntries.isNotEmpty() -> "hero"
        else -> shelves.firstOrNull()?.id.orEmpty()
    }
    fun shouldInitialFocus(target: String, autoFocus: Boolean): Boolean {
        return initialFocusPending && autoFocus && initialFocusTarget == target
    }
    fun consumeInitialFocus(target: String, autoFocus: Boolean) {
        if (shouldInitialFocus(target, autoFocus)) {
            initialFocusPending = false
        }
    }
    // Shelves pivot: the focused card's row settles at one fixed height near
    // the top, with its shelf title fully visible, instead of wherever
    // minimal bring-into-view leaves it (half rows and cut titles above).
    // Rows keep the default horizontal behaviour (see PosterShelf).
    val density = LocalDensity.current
    val defaultSpec = LocalBringIntoViewSpec.current
    val pivotSpec = remember(density) {
        val pivotPx = with(density) { 44.dp.toPx() }
        object : BringIntoViewSpec {
            override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float = offset - pivotPx
        }
    }
    CompositionLocalProvider(LocalBringIntoViewSpec provides pivotSpec, LocalRowBringIntoViewSpec provides defaultSpec) {
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        state = listState,
        contentPadding = PaddingValues(top = 10.dp, bottom = 30.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        item(key = "hero", contentType = "hero") {
            if (heroEntries.isEmpty()) {
                BrowserHeader("Home", "")
            } else {
                HomeHero(
                    session = session,
                    picks = heroEntries,
                    index = heroIndex.coerceIn(0, heroEntries.lastIndex),
                    onIndexChange = {
                        heroIndex = it
                        memory.heroIndex = it
                    },
                    autoFocus = initialFocusPending && initialFocusTarget == "hero",
                    onPlayItem = onPlayItem,
                    onPlayShow = onPlayShow,
                    onItem = onItem,
                    onShow = onShow,
                    onContentFocus = { requester ->
                        if (initialFocusTarget == "hero") initialFocusPending = false
                        memory.sectionId = null
                        memory.key = null
                        onContentFocus(requester)
                    },
                    onDpadLeft = onHeroLeft,
                    // Falls back to default focus search when the first card is
                    // not composed (shelf scrolled far right, empty shelves).
                    onDpadDown = { runCatching { firstShelfCardRequester.requestFocus() }.isSuccess },
                )
            }
        }
        itemsIndexed(shelves, key = { _, section -> section.id }, contentType = { _, _ -> "shelf" }) { index, section ->
            val firstShelf = index == 0
            val restoring = section.id == restoreSection
            // A row shows a handful and stops; More appears only when the shelf
            // actually holds more than that, and opens the rest. A shelf of
            // three has nothing behind it and says so by having no More.
            val moreVisible = section.contentSize() > HomeShelfLimit
            // Stable list instances so shelves can skip recomposition.
            val shelfShows = remember(section) { section.shows.take(HomeShelfLimit) }
            val shelfItems = remember(section) { section.items.take(HomeShelfLimit) }
            if (section.shows.isNotEmpty()) {
                PosterShelf(
                    section.title,
                    section.subtitle,
                    shelfShows,
                    key = { it.title },
                    autoFocusFirst = firstShelf || restoring,
                    focusIndex = if (restoring) shelfShows.indexOfFirst { it.title == restoreKey }.coerceAtLeast(0) else 0,
                    moreVisible = moreVisible,
                    onMore = { onMore(section) },
                ) { show, autoFocus ->
                    val fallback = remember { FocusRequester() }
                    val requester = if (autoFocus && firstShelf) firstShelfCardRequester else fallback
                    val focusNow = shouldInitialFocus(section.id, autoFocus)
                    val key = "${show.libraryId}\n${show.title.lowercase()}"
                    ShowCard(session, show, watched = completedShows.contains(key), watchlisted = watchlistShows.contains(key), autoFocus = focusNow, focusRequester = requester, onFocus = { onContentFocus(requester); consumeInitialFocus(section.id, autoFocus); memory.remember(section.id, show.title) }, onClick = { onShow(show) }, onLongClick = { requester -> onShowMenu(show, requester) })
                }
            } else {
                PosterShelf(
                    section.title,
                    section.subtitle,
                    shelfItems,
                    key = { it.id },
                    autoFocusFirst = firstShelf || restoring,
                    focusIndex = if (restoring) shelfItems.indexOfFirst { it.id == restoreKey }.coerceAtLeast(0) else 0,
                    moreVisible = moreVisible,
                    onMore = { onMore(section) },
                ) { item, autoFocus ->
                    val fallback = remember { FocusRequester() }
                    val requester = if (autoFocus && firstShelf) firstShelfCardRequester else fallback
                    val focusNow = shouldInitialFocus(section.id, autoFocus)
                    ItemCard(session, item, watched = completedItems.contains(item.id), watchlisted = watchlistItems.contains(item.id), autoFocus = focusNow, focusRequester = requester, onFocus = { onContentFocus(requester); consumeInitialFocus(section.id, autoFocus); memory.remember(section.id, item.id) }, onClick = { onItem(item) }, onLongClick = { requester -> onItemMenu(item, requester) })
                }
            }
        }
    }
    }
}

// The bring-into-view behaviour rows should use inside a pivoting column.
val LocalRowBringIntoViewSpec = compositionLocalOf<BringIntoViewSpec?> { null }

// A focus move should not recompose the screen. These fields are read on re-entry.
internal class BrowseMemory {
    var history: WatchHistory? = null
    var focusIndex = 0
    val byTitle = mutableMapOf<String, Long>()
    var searchKey: String? = null
    var searchOptions = SearchOptions()
    var watchlistKey: String? = null
    var watchlistFilter = WatchlistFilter.All
    val shelfKeys = mutableMapOf<String, Any>()
    var sectionId: String? = null
    var key: Any? = null
    var heroIndex = 0

    fun remember(section: String, cardKey: Any) {
        sectionId = section
        key = cardKey
    }
}

internal val LocalBrowseMemory = compositionLocalOf<BrowseMemory> { error("Missing account") }

private fun HomeSection.hasContent(): Boolean = items.isNotEmpty() || shows.isNotEmpty() || entries.isNotEmpty()

private fun HomeSection.contentSize(): Int = maxOf(items.size, shows.size, entries.size)

// How many cards a row shows before More takes over. The shelf's own item count
// decides how many there are to page through, not how many are on screen.
internal const val HomeShelfLimit = 10

@Composable
fun ItemShelfView(
    session: Session?,
    title: String,
    items: List<PopItem>,
    completedItems: Set<Long>,
    watchlistItems: Set<Long>,
    onBack: () -> Unit,
    onItem: (PopItem) -> Unit,
    onItemMenu: (PopItem, FocusRequester?) -> Unit,
) {
    val memory = LocalBrowseMemory.current
    var initialFocusPending by remember(items.firstOrNull()?.id) { mutableStateOf(true) }
    // Per shelf title: back from a detail page lands on the opened card.
    val targetId = remember(items, title) {
        memory.byTitle[title]?.takeIf { id -> items.any { it.id == id } } ?: items.firstOrNull()?.id
    }
    val shelfGridState = remember(items, title) { LazyGridState(firstVisibleItemIndex = items.indexOfFirst { it.id == targetId }.coerceAtLeast(0)) }
    Column(Modifier.fillMaxSize().background(Bg)) {
        Row(
            Modifier
                .fillMaxWidth()
                .background(Color.Black.copy(alpha = .46f))
                .padding(horizontal = 28.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Pill("Back", selected = false, onClick = onBack)
            Text(title, color = Accent, fontSize = 18.sp, fontWeight = FontWeight.Black)
            Text("${items.size} items", color = Muted, fontSize = 12.sp)
        }
        if (items.isEmpty()) {
            EmptyState("No items")
            return@Column
        }
        val selection = remember(title, items) { mutableStateOf<NovaTitle?>(null) }
        Row(Modifier.fillMaxSize()) {
            if (nova) NovaPreview(session, selection,
                Modifier.fillMaxWidth(.37f).padding(start = 32.dp, top = 18.dp, bottom = 24.dp))
            LazyVerticalGrid(
                columns = GridCells.Adaptive(if (nova) 104.dp else 122.dp),
                state = shelfGridState,
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(horizontal = 32.dp, vertical = 18.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalArrangement = Arrangement.spacedBy(18.dp),
            ) {
                gridItemsIndexed(items, key = { _, item -> item.id }) { index, item ->
                    val requester = remember { FocusRequester() }
                    val focusNow = initialFocusPending && item.id == targetId
                    ItemCard(
                        session = session,
                        item = item,
                        watched = completedItems.contains(item.id),
                        watchlisted = watchlistItems.contains(item.id),
                        autoFocus = focusNow,
                        focusRequester = requester,
                        onFocus = {
                            if (focusNow) initialFocusPending = false
                            if (nova) selection.value = NovaTitle(item = item)
                            memory.byTitle[title] = item.id
                        },
                        onClick = { onItem(item) },
                        onLongClick = { onItemMenu(item, requester) },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun <T> PosterShelf(
    title: String,
    subtitle: String,
    entries: List<T>,
    key: (T) -> Any,
    autoFocusFirst: Boolean = false,
    focusIndex: Int = 0,
    moreVisible: Boolean = false,
    onMore: (() -> Unit)? = null,
    content: @Composable (T, Boolean) -> Unit,
) {
    // Start scrolled so a restored focus target is composed and can take focus.
    val rowState = rememberLazyListState(initialFirstVisibleItemIndex = (focusIndex - 1).coerceAtLeast(0))
    Column(Modifier.fillMaxWidth()) {
        Row(
            Modifier
                .fillMaxWidth()
                .padding(start = 32.dp, end = 32.dp, top = 8.dp, bottom = 4.dp),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(title, color = TextColor, fontSize = if (nova) 19.sp else 16.sp, fontWeight = FontWeight.Black)
            Text(subtitle, color = Muted, fontSize = 12.sp, modifier = Modifier.padding(bottom = 2.dp))
        }
        val rowSpec = LocalRowBringIntoViewSpec.current ?: LocalBringIntoViewSpec.current
        CompositionLocalProvider(LocalBringIntoViewSpec provides rowSpec) {
        LazyRow(
            modifier = Modifier.fillMaxWidth(),
            state = rowState,
            // Room for the focused card's scale-up; LazyRow clips to bounds.
            contentPadding = PaddingValues(horizontal = 32.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            itemsIndexed(entries, key = { _, item -> key(item) }) { index, item ->
                Box(Modifier.width(122.dp)) {
                    content(item, autoFocusFirst && index == focusIndex)
                }
            }
            if (moreVisible && onMore != null) {
                item(key = "more-$title") {
                    Box(Modifier.width(122.dp)) {
                        MoreCard(onClick = onMore)
                    }
                }
            }
        }
        }
    }
}

@Composable
private fun MoreCard(onClick: () -> Unit) {
    CardShell(onClick = onClick) {
        Box(
            Modifier
                .fillMaxWidth()
                .height(183.dp)
                .clip(RoundedCornerShape(6.dp))
                .background(SurfaceColor)
                .border(1.dp, Line, RoundedCornerShape(6.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("More", color = TextColor, fontSize = 15.sp, fontWeight = FontWeight.Black)
                Text("\u2192", color = Accent, fontSize = 24.sp, fontWeight = FontWeight.Black)
            }
        }
        Spacer(Modifier.height(5.dp))
        Text("Open full view", color = Muted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

private fun splitGenres(value: String): List<String> {
    return value
        .split(",", "/", "|", ";")
        .map { it.trim() }
        .filter { it.isNotBlank() }
}

private fun movieGenreShelves(items: List<PopItem>): List<Pair<String, List<PopItem>>> {
    val pairs = items.map { it to splitGenres(it.genres) }
    val topGenres = pairs
        .flatMap { it.second }
        .groupingBy { it }
        .eachCount()
        .entries
        .filter { it.value >= 4 }
        .sortedWith(compareByDescending<Map.Entry<String, Int>> { it.value }.thenBy(String.CASE_INSENSITIVE_ORDER) { it.key })
        .take(8)
        .map { it.key }
    return topGenres.mapNotNull { genre ->
        val entries = pairs
            .filter { (_, genres) -> genres.any { it.equals(genre, ignoreCase = true) } }
            .map { it.first }
            .sortedWith(compareByDescending<PopItem> { it.rating }.thenBy { it.title })
            .take(24)
        if (entries.isNotEmpty()) genre to entries else null
    }
}

private fun showGenreShelves(shows: List<ShowSummary>): List<Pair<String, List<ShowSummary>>> {
    val pairs = shows.map { it to splitGenres(it.genres) }
    val topGenres = pairs
        .flatMap { it.second }
        .groupingBy { it }
        .eachCount()
        .entries
        .filter { it.value >= 3 }
        .sortedWith(compareByDescending<Map.Entry<String, Int>> { it.value }.thenBy(String.CASE_INSENSITIVE_ORDER) { it.key })
        .take(8)
        .map { it.key }
    return topGenres.mapNotNull { genre ->
        val entries = pairs
            .filter { (_, genres) -> genres.any { it.equals(genre, ignoreCase = true) } }
            .map { it.first }
            .sortedWith(compareByDescending<ShowSummary> { it.rating }.thenBy { it.title })
            .take(24)
        if (entries.isNotEmpty()) genre to entries else null
    }
}

private fun List<PopItem>.shuffledStable(): List<PopItem> {
    return sortedBy { ((it.id * 1103515245L + 12345L) and 0x7fffffff).toInt() }
}

private fun <T> List<T>.shuffledStableBy(selector: (T) -> String): List<T> {
    return sortedBy { selector(it).fold(0) { acc, c -> (acc * 31 + c.code) and 0x7fffffff } }
}

@Composable
fun EmptyState(text: String, error: Boolean = false) {
    Box(Modifier.fillMaxSize().padding(32.dp), contentAlignment = Alignment.Center) {
        Text(
            text,
            color = if (error) ErrorRed else Muted,
            fontSize = 14.sp,
            textAlign = TextAlign.Center,
        )
    }
}

// ── Show View ──
