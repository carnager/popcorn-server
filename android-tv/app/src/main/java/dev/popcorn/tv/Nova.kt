package dev.popcorn.tv

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.filled.*
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.*
import androidx.compose.ui.input.key.*
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.zIndex
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import java.util.Date

@Composable
internal fun NovaClock() {
    val context = LocalContext.current
    val format = remember(context) { android.text.format.DateFormat.getTimeFormat(context) }
    var time by remember { mutableStateOf(format.format(Date())) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(60_000L - System.currentTimeMillis() % 60_000L)
            time = format.format(Date())
        }
    }
    Text(time, color = TextColor, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
}

@Composable
internal fun NovaWelcome() {
    Canvas(Modifier.fillMaxSize()) {
        val origin = Offset(size.width * .19f, size.height * .57f)
        drawRect(Brush.radialGradient(listOf(Color(0xffcd6143), Color(0xff5b3048), Bg),
            origin, size.width * .58f))
        repeat(24) {
            drawCircle(TextColor.copy(.16f), size.width * (.12f + it * .014f),
                origin, style = Stroke(width = 1.dp.toPx()))
        }
    }
    Column(Modifier.fillMaxSize().padding(start = 80.dp), verticalArrangement = Arrangement.Center) {
        CinnamonBrand(markSize = 58, fontSize = 32)
        Spacer(Modifier.height(16.dp))
        Text("Welcome home.", color = TextColor, fontSize = 40.sp,
            letterSpacing = (-1.5).sp, fontWeight = FontWeight.Black)
        Text("Connect to your Popcorn server", color = TextColor, fontSize = 16.sp)
    }
}

@Composable
internal fun NovaLabel(text: String, color: Color = Accent) {
    Text(text.uppercase(), color = color, fontSize = 11.sp, fontWeight = FontWeight.Bold,
        letterSpacing = 1.65.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
}

@Composable
internal fun NovaTab(label: String, active: Boolean, modifier: Modifier = Modifier, action: () -> Unit) {
    var focus by remember { mutableStateOf(false) }
    Column(modifier.clip(CircleShape).background(if (focus) TextColor else Color.Transparent)
        .onFocusChanged { focus = it.isFocused }.clickable(onClick = action)
        .padding(horizontal = 13.dp, vertical = 7.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Text(label, color = when {
            focus -> Bg
            active -> Accent
            else -> TextColor.copy(.78f)
        }, fontWeight = if (active) FontWeight.Black else FontWeight.SemiBold,
            fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

internal val NovaRailWidth = 68.dp

@Composable
internal fun NovaRail(
    libraries: List<Library>, selected: String, requester: FocusRequester,
    onHome: () -> Unit, onLibrary: (Library) -> Unit, onDiscover: () -> Unit,
    onWatchlist: () -> Unit, onHistory: () -> Unit, onSearch: () -> Unit,
    onFocus: (Boolean) -> Unit, onExit: (() -> Boolean)?, account: @Composable () -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    // Expand above the page. A focus change must never resize the poster grid.
    Column(Modifier.zIndex(5f).fillMaxHeight().width(if (expanded) 208.dp else NovaRailWidth)
        .background(if (expanded) SurfaceColor else Bg)
        .onFocusChanged {
            expanded = it.hasFocus
            onFocus(it.hasFocus)
        }.onPreviewKeyEvent {
            it.type == KeyEventType.KeyDown && it.key == Key.DirectionRight && onExit?.invoke() == true
        }.focusGroup().padding(horizontal = 10.dp, vertical = 22.dp),
        horizontalAlignment = Alignment.CenterHorizontally) {
        CinnamonBrand(markSize = 34, showName = expanded, fontSize = 16)
        Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(5.dp, Alignment.CenterVertically)) {
            @Composable
            fun destination(id: String, name: String, icon: androidx.compose.ui.graphics.vector.ImageVector,
                            action: () -> Unit) {
                val active = id == selected
                var focused by remember { mutableStateOf(false) }
                val tint = when {
                    focused -> Bg
                    active -> Accent
                    else -> Muted
                }
                Row(Modifier.fillMaxWidth().height(44.dp).clip(RoundedCornerShape(13.dp))
                    .background(when {
                        focused -> TextColor
                        active -> Accent.copy(.14f)
                        else -> Color.Transparent
                    })
                    .then(if (active) Modifier.focusRequester(requester) else Modifier)
                    .onFocusChanged { focused = it.isFocused }
                    .clickable(onClick = action), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.width(48.dp), contentAlignment = Alignment.Center) {
                        Icon(icon, name, Modifier.size(23.dp), tint)
                    }
                    if (expanded) Text(name, color = tint, fontSize = 15.sp, fontWeight = FontWeight.Bold,
                        maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            destination("home", "Home", Icons.Filled.Home, onHome)
            libraries.forEach { library ->
                destination(library.id, library.name.ifBlank { library.id },
                    if (library.type == "tv") Icons.Filled.LiveTv else Icons.Filled.Movie) { onLibrary(library) }
            }
            destination("discover", "Caramel", Icons.Filled.Explore, onDiscover)
            destination("watchlist", "My list", Icons.Filled.Bookmark, onWatchlist)
            destination("history", "History", Icons.Filled.History, onHistory)
            destination("search", "Search", Icons.Filled.Search, onSearch)
        }
        account()
    }
}

// Read selection here so key repeats only redraw the summary and the two focus frames.
@Composable
internal fun NovaWallPreview(session: Session?, selection: State<NovaTitle?>) {
    val title = selection.value ?: return
    Box(Modifier.fillMaxSize()) {
        NovaScene(session, title)
        Column(Modifier.fillMaxWidth(.65f).padding(start = 26.dp, top = 62.dp, bottom = 4.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(title.name, color = TextColor, fontWeight = FontWeight.Bold,
                fontSize = if (title.name.length > 30) 29.sp else 36.sp,
                lineHeight = 38.sp, letterSpacing = (-.9).sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val genre = title.genre.split(',', '/', '|').first().trim()
            Text(listOf(title.facts, genre).filter(String::isNotBlank).joinToString("   ·   "),
                color = Accent, fontSize = 15.sp, fontWeight = FontWeight.Bold,
                maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(title.summary, color = TextColor, fontSize = 17.sp, lineHeight = 22.sp,
                maxLines = 3, overflow = TextOverflow.Ellipsis)
        }
    }
}

// One lightweight selection for every place a viewer can browse a local title.
internal data class NovaTitle(val item: PopItem? = null, val show: ShowSummary? = null, val reason: String = "", val missing: DiscoverTitle? = null) {
    val id = item?.id ?: show?.let(::showFocusKey) ?: ""
    val name = item?.let { it.showTitle.ifBlank { it.title } } ?: show?.title.orEmpty()
    val summary = item?.overview ?: show?.overview.orEmpty()
    val poster = item?.id ?: show?.posterItemId ?: 0L
    val version = item?.posterMtimeUnix ?: show?.posterMtimeUnix ?: 0L
    val genre = item?.genres ?: show?.genres.orEmpty()
    val rating = item?.rating ?: show?.rating ?: 0.0
    val subtitle = if (item?.kind == "episode") {
        "S${item.seasonNumber} E${item.episodeNumber}   ${item.episodeTitle.ifBlank { item.title }}"
    } else ""
    val facts = listOfNotNull(
        item?.year?.takeIf { it > 0 }?.toString() ?: show?.yearsLabel(),
        item?.let { fmtDuration(it.durationMs) },
        show?.let { "${it.seasonCount} " + if (it.seasonCount == 1) "season" else "seasons" },
        item?.officialRating,
        if (rating > 0) "★ ${formatRating(rating)}" else null
    ).filter(String::isNotBlank).joinToString("   ·   ")

    fun backdrop(session: Session?): String = when {
        item != null && item.backdropPath.isNotBlank() -> imageUrl(session, item.id, "backdrop", item.backdropMtimeUnix, ArtworkBackdrop)
        show != null && show.backdropItemId > 0 -> imageUrl(session, show.backdropItemId, "backdrop", show.backdropMtimeUnix, ArtworkBackdrop)
        else -> imageUrl(session, poster, "poster", version, ArtworkBackground)
    }
}

// Artwork trails rapid key repeats. Text, selection and activation always
// follow the current item, even if an image is still in flight.
@Composable
internal fun NovaScene(session: Session?, title: NovaTitle?, modifier: Modifier = Modifier) {
    val url = remember(session, title) { title?.backdrop(session).orEmpty() }
    var shown by remember { mutableStateOf(url) }
    LaunchedEffect(url) {
        if (shown.isNotBlank()) delay(155)
        shown = url
    }
    Box(modifier.fillMaxSize().background(Brush.linearGradient(listOf(Bg, Surface3, Bg)))) {
        if (shown.isNotBlank()) SizedAsyncImage(shown, null, Modifier.fillMaxSize(),
            ContentScale.Crop, 1280, 720, session?.token.orEmpty())
        Box(Modifier.matchParentSize().background(Brush.horizontalGradient(
            0f to Bg, .28f to Bg.copy(.86f), .74f to Bg.copy(.08f), 1f to Bg.copy(.08f))))
        Box(Modifier.matchParentSize().background(Brush.verticalGradient(
            0f to Bg.copy(.32f), .32f to Color.Transparent, .75f to Bg.copy(.86f), 1f to Bg)))
    }
}

@Composable
internal fun NovaCopy(title: NovaTitle, modifier: Modifier = Modifier, compact: Boolean = false) {
    Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val label = title.reason.ifBlank { title.genre.ifBlank { if (title.show != null) "Series" else "Film" } }
        NovaLabel(label)
        Text(title.name, color = TextColor, fontWeight = FontWeight.Black,
            fontSize = if (compact) 29.sp else if (title.name.length > 29) 34.sp else 45.sp,
            letterSpacing = (-1.25).sp, lineHeight = if (compact) 32.sp else 42.sp,
            maxLines = 2, overflow = TextOverflow.Ellipsis)
        if (title.subtitle.isNotEmpty()) Text(title.subtitle, color = TextColor, fontSize = 15.sp,
            maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold)
        if (title.facts.isNotBlank()) Text(title.facts, color = Gold, fontSize = 14.sp, fontWeight = FontWeight.Bold,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (title.summary.isNotBlank()) Text(title.summary, color = TextColor.copy(.88f),
            fontSize = 15.sp, lineHeight = 20.sp, maxLines = if (compact) 5 else 3, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
internal fun NovaPreview(session: Session?, selected: State<NovaTitle?>, modifier: Modifier = Modifier) {
    val title = selected.value
    Box(modifier.fillMaxHeight().clip(RoundedCornerShape(18.dp)).background(SurfaceColor)) {
        if (title?.missing != null && session != null) {
            val hit = title.missing
            Column(Modifier.fillMaxSize().padding(20.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                DiscoverPoster(session, hit, Modifier.weight(1f).align(Alignment.CenterHorizontally))
                NovaLabel("Missing from library")
                Text(hit.title, color = TextColor, fontSize = 23.sp, fontWeight = FontWeight.Black,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(hit.metadata, color = Muted, fontSize = 14.sp, maxLines = 2)
            }
        } else if (title != null) {
            Box(Modifier.fillMaxWidth().fillMaxHeight(.60f)) {
                NovaScene(session, title)
                Box(Modifier.matchParentSize().background(Brush.verticalGradient(
                    0f to Color.Transparent, .35f to Color.Transparent, 1f to SurfaceColor)))
            }
            NovaCopy(title, Modifier.align(Alignment.BottomStart).padding(22.dp), compact = true)
        }
    }
}
