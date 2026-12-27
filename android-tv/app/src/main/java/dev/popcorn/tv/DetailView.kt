package dev.popcorn.tv

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.Block
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.PlayCircleOutline
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.filled.Replay
import androidx.compose.material.icons.filled.Tune
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.zIndex
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import kotlinx.coroutines.delay
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.foundation.onFocusedBoundsChanged
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.ui.unit.IntOffset
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.animation.core.animateIntAsState
import kotlinx.coroutines.launch
import java.util.Locale

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DetailView(
    item: PopItem,
    session: Session?,
    libraries: List<Library>,
    showUpdate: Boolean,
    watched: Boolean,
    watchlisted: Boolean,
    recommendationExcluded: Boolean,
    onPlay: (Int?, Int?, Long) -> Unit,
    onTrailer: (Boolean) -> Unit,
    onWatchlistChange: (Boolean) -> Unit,
    onPreferenceChange: (MediaPreference) -> Unit,
    onResetProgress: () -> Unit,
    userRating: Int = 0,
    onRate: (Int) -> Unit = {},
    onHome: () -> Unit,
    onLibrary: (Library) -> Unit,
    onDiscover: () -> Unit,
    onSearch: () -> Unit,
    onWatchlist: () -> Unit,
    onHistory: () -> Unit,
    onUpdates: () -> Unit,
    onScan: () -> Unit,
    onLogout: () -> Unit,
    onActor: (Actor) -> Unit,
    onMoreLikeThis: (List<PopItem>) -> Unit,
    onSimilarItem: (PopItem) -> Unit = {},
    completedItems: Set<Long> = emptySet(),
    watchlistItems: Set<Long> = emptySet(),
) {
    var streams by remember(item.id) { mutableStateOf(emptyList<StreamInfo>()) }
    var detailItem by remember(item.id) { mutableStateOf(item) }
    var ratingMenuOpen by remember(item.id) { mutableStateOf(false) }
    var selectedAudio by remember(item.id) { mutableStateOf<Int?>(null) }
    var selectedSubtitle by remember(item.id) { mutableStateOf<Int?>(null) }
    var streamsLoaded by remember(item.id) { mutableStateOf(false) }
    var externalRatings by remember(item.id) { mutableStateOf<ExternalRatings?>(null) }
    var sidecars by remember(item.id) { mutableStateOf(SidecarStatus()) }
    var audioMenuOpen by remember { mutableStateOf(false) }
    var subtitleMenuOpen by remember { mutableStateOf(false) }
    var fullTextOpen by remember { mutableStateOf(false) }
    var resumeProgress by remember(item.id) { mutableStateOf<PlaybackProgress?>(null) }
    var similar by remember(item.id) { mutableStateOf<List<PopItem>>(emptyList()) }
    val audioFocus = remember { FocusRequester() }
    val subtitleFocus = remember { FocusRequester() }
    val descriptionFocus = remember { FocusRequester() }
    val playFocus = remember { FocusRequester() }
    val castFocus = remember { FocusRequester() }
    val similarFocus = remember { FocusRequester() }
    val navFocus = remember { FocusRequester() }

    LaunchedEffect(item.id) {
        detailItem = item
        val active = session ?: return@LaunchedEffect
        runCatching { Api(active).item(item.id) }
            .onSuccess { detailItem = it }
    }

    LaunchedEffect(item.id) {
        val active = session ?: return@LaunchedEffect
        runCatching { Api(active).streams(item.id) }
            .onSuccess { list ->
                streams = list
                selectedAudio = preferredAudioIndex(list.filter { it.type == "audio" })
                selectedSubtitle = preferredSubtitleIndex(list.filter { it.type == "subtitle" })
                streamsLoaded = true
            }
            .onFailure { streamsLoaded = true }
    }

    LaunchedEffect(item.id) {
        val active = session ?: return@LaunchedEffect
        externalRatings = null
        runCatching { Api(active).ratings(item.id) }
            .onSuccess { externalRatings = it }
    }

    LaunchedEffect(item.id) {
        val active = session ?: return@LaunchedEffect
        sidecars = SidecarStatus()
        runCatching { Api(active).itemSidecars(item.id) }
            .onSuccess { sidecars = it }
    }

    LaunchedEffect(item.id) {
        val active = session ?: return@LaunchedEffect
        resumeProgress = runCatching { Api(active).progress(item.id) }.getOrNull()
    }

    LaunchedEffect(item.id) {
        similar = emptyList()
        if (item.kind != "movie") return@LaunchedEffect
        val active = session ?: return@LaunchedEffect
        similar = runCatching { Api(active).similar(item.id) }.getOrDefault(emptyList())
    }

    val audioTracks = remember(streams) { streams.filter { it.type == "audio" } }
    val subtitleTracks = remember(streams) { streams.filter { it.type == "subtitle" } }
    val displayTitle = if (detailItem.kind == "episode") detailItem.episodeTitle.ifBlank { detailItem.title } else detailItem.title
    val metadata = remember(detailItem) { detailMetadata(detailItem) }
    val audioLabel = selectedTrackLabel(audioTracks, selectedAudio, if (streamsLoaded) "Default audio" else "Loading\u2026")
    val subtitleLabel = selectedTrackLabel(subtitleTracks, selectedSubtitle, if (streamsLoaded) "Off" else "Loading\u2026")
    val resumePosition = resumeProgress?.positionMs ?: 0L
    val resumeDuration = resumeProgress?.durationMs?.takeIf { it > 0 } ?: detailItem.durationMs
    // Resume keys off the saved position, not the completed flag, so a finished
    // (still "seen") item being re-watched still offers Resume.
    val canResume = resumeProgress != null && progressResumable(resumePosition, resumeDuration)
    val hasSavedProgress = resumeProgress?.let { it.positionMs > 0 || it.completed } == true

    LaunchedEffect(item.id) {
        if (nova) androidx.compose.runtime.withFrameNanos { } else delay(260)
        runCatching { playFocus.requestFocus() }
    }

    var detailViewportPx by remember { mutableStateOf(0) }
    var detailContentPx by remember { mutableStateOf(0) }
    var detailTargetShift by remember(item.id) { mutableStateOf(0) }
    val detailShift by animateIntAsState(
        targetValue = detailTargetShift.coerceIn(0, (detailContentPx - detailViewportPx).coerceAtLeast(0)),
        animationSpec = tween(durationMillis = 220),
        label = "detailShift",
    )
    var detailColumnCoords by remember { mutableStateOf<androidx.compose.ui.layout.LayoutCoordinates?>(null) }
    val density = androidx.compose.ui.platform.LocalDensity.current
    // Keep whatever has focus fully on screen, preferring the very top (title
    // and poster visible) whenever the focused element fits there. Moves only
    // when focus changes, so it never fights the D-pad.
    fun followFocus(focused: androidx.compose.ui.layout.LayoutCoordinates?) {
        val column = detailColumnCoords ?: return
        if (focused == null || !focused.isAttached || !column.isAttached) return
        val rect = column.localBoundingBoxOf(focused, clipBounds = false)
        val topMargin = with(density) { 24.dp.toPx() }
        val bottomMargin = with(density) { 40.dp.toPx() }
        val viewport = detailViewportPx.toFloat()
        detailTargetShift = if (rect.bottom + bottomMargin <= viewport) {
            0
        } else {
            minOf(rect.bottom + bottomMargin - viewport, rect.top - topMargin).coerceAtLeast(0f).toInt()
        }
    }

    Box(Modifier.fillMaxSize().background(Bg)) {
        if (nova) {
            NovaScene(session, remember(detailItem) { NovaTitle(item = detailItem) })
        } else {
        // Full-screen backdrop
        if (detailItem.backdropPath.isNotBlank() && session != null) {
            SizedAsyncImage(
                model = imageUrl(session, detailItem.id, "backdrop", detailItem.backdropMtimeUnix, ArtworkBackdrop),
                contentDescription = null,
                modifier = Modifier.fillMaxSize(),
                contentScale = ContentScale.Crop,
                widthPx = 1280,
                heightPx = 720,
                authToken = session.token,
            )
        } else if (detailItem.posterPath.isNotBlank() && session != null) {
            SizedAsyncImage(
                model = imageUrl(session, detailItem.id, "poster", detailItem.posterMtimeUnix, ArtworkBackground),
                contentDescription = null,
                modifier = Modifier.fillMaxSize(),
                contentScale = ContentScale.Crop,
                widthPx = 900,
                heightPx = 900,
                authToken = session.token,
            )
        }

        // Heavy bottom gradient for content readability
        Box(
            Modifier.fillMaxSize().background(
                Brush.verticalGradient(
                    colors = listOf(
                        Bg.copy(alpha = .15f),
                        Bg.copy(alpha = .40f),
                        Bg.copy(alpha = .92f),
                        Bg,
                    ),
                    startY = 0f,
                    endY = 900f,
                )
            )
        )
        // Left-side gradient for text
        Box(
            Modifier.fillMaxSize().background(
                Brush.horizontalGradient(
                    colors = listOf(
                        Bg.copy(alpha = .85f),
                        Bg.copy(alpha = .50f),
                        Color.Transparent,
                    ),
                    startX = 0f,
                    endX = 800f,
                )
            )
        )

        }
        SideNavigation(
            session = session,
            libraries = libraries,
            selected = item.libraryId,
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
            firstFocusRequester = navFocus,
            onExit = { requestDetailFocus(playFocus) },
        )

        // Fades out while the page is shifted, so content sliding up doesn't
        // run underneath it.
        val brandAlpha by animateFloatAsState(if (detailTargetShift > 8) 0f else 1f, tween(180), label = "brandAlpha")
        if (!nova) CinnamonBrand(
            modifier = Modifier.align(Alignment.TopStart).zIndex(if (nova) 3f else 0f).padding(start = 26.dp, top = 24.dp).graphicsLayer { alpha = brandAlpha },
            markSize = 42,
            fontSize = 21,
            collapsible = true,
        )

        // Taller than the screen with a long synopsis and the cast row. No
        // scroll container: its bring-into-view moves the page on every focus
        // change and fights anything steering it — what makes scrolling TV
        // pages jitter. The column is shifted by followFocus instead.
        Box(
            Modifier
                .fillMaxSize()
                .clipToBounds()
                .padding(start = if (nova) NovaRailWidth else 0.dp).clipToBounds()
                .onSizeChanged { detailViewportPx = it.height },
        ) {
        Column(
            Modifier
                .fillMaxWidth()
                .wrapContentHeight(Alignment.Top, unbounded = true)
                .onSizeChanged { detailContentPx = it.height }
                .offset { IntOffset(0, -detailShift) }
                .onGloballyPositioned { detailColumnCoords = it }
                .onFocusedBoundsChanged { followFocus(it) }
                .padding(start = if (nova) 26.dp else 116.dp, end = 34.dp),
        ) {
            Spacer(Modifier.height(if (nova) 26.dp else 82.dp))
            DetailHeroContent(
                session = session,
                detailItem = detailItem,
                displayTitle = displayTitle,
                metadata = metadata,
                externalRatings = externalRatings,
                audioTracks = audioTracks,
                selectedAudio = selectedAudio,
                audioLabel = audioLabel,
                subtitleLabel = subtitleLabel,
                audioFocus = audioFocus,
                subtitleFocus = subtitleFocus,
                descriptionFocus = descriptionFocus,
                playFocus = playFocus,
                castFocus = castFocus,
                watched = watched,
                watchlisted = watchlisted,
                recommendationExcluded = recommendationExcluded,
                userRating = userRating,
                onRateMenu = { ratingMenuOpen = true },
                showSimilar = false,
                onAudio = { audioMenuOpen = true },
                onSubtitle = { subtitleMenuOpen = true },
                onFullText = { fullTextOpen = true },
                canResume = canResume,
                hasSavedProgress = hasSavedProgress,
                resumePositionMs = resumePosition,
                onResume = { onPlay(selectedAudio, selectedSubtitle, resumePosition) },
                onPlayFromStart = { onPlay(selectedAudio, selectedSubtitle, 0L) },
                onTrailer = { onTrailer(sidecars.trailer) },
                onWatchlistChange = { onWatchlistChange(!watchlisted) },
                onPreferenceChange = onPreferenceChange,
                onResetProgress = {
                    resumeProgress = null
                    onResetProgress()
                },
                onSimilar = { onMoreLikeThis(similar) },
            )

            if (detailItem.actors.isNotEmpty()) {
                Spacer(Modifier.height(12.dp))
                CastStrip(
                    session = session,
                    actors = detailItem.actors,
                    firstFocusRequester = castFocus,
                    onUp = { requestDetailFocus(descriptionFocus) || requestDetailFocus(audioFocus) },
                    onDown = { requestDetailFocus(similarFocus) },
                    onActor = onActor,
                )
            }
            // "More like this" as a row on the page instead of an action
            // button: the button was cut off at the right edge whenever
            // "Start over" was present, and opened a separate shelf page.
            if (similar.isNotEmpty()) {
                Spacer(Modifier.height(18.dp))
                Text("More like this", color = Color.White, fontSize = 19.sp, fontWeight = FontWeight.Bold)
                Spacer(Modifier.height(4.dp))
                LazyRow(
                    // Room for the focused card's scale-up on all sides.
                    contentPadding = PaddingValues(horizontal = 6.dp, vertical = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    itemsIndexed(similar.take(20), key = { _, it -> it.id }) { index, similarItem ->
                        Box(Modifier.width(122.dp)) {
                            ItemCard(
                                session = session,
                                item = similarItem,
                                watched = completedItems.contains(similarItem.id),
                                watchlisted = watchlistItems.contains(similarItem.id),
                                focusRequester = if (index == 0) similarFocus else null,
                                onUp = { requestDetailFocus(castFocus) || requestDetailFocus(descriptionFocus) },
                                onClick = { onSimilarItem(similarItem) },
                            )
                        }
                    }
                }
            }
            // Keeps the last row clear of the bottom overscan edge.
            Spacer(Modifier.height(36.dp))
        }
        }

        if (!streamsLoaded) {
            CircularProgressIndicator(
                color = Accent,
                strokeWidth = 2.dp,
                modifier = Modifier.align(Alignment.Center).size(24.dp),
            )
        }
    }

    if (audioMenuOpen) {
        TrackChoiceDialog(
            title = "Audio Track",
            tracks = audioTracks,
            selected = selectedAudio,
            allowNone = false,
            emptyLabel = "Default",
            onDismiss = { audioMenuOpen = false },
            onSelect = { selectedAudio = it; audioMenuOpen = false },
        )
    }

    if (subtitleMenuOpen) {
        TrackChoiceDialog(
            title = "Subtitle Track",
            tracks = subtitleTracks,
            selected = selectedSubtitle,
            allowNone = true,
            emptyLabel = "Off",
            onDismiss = { subtitleMenuOpen = false },
            onSelect = { selectedSubtitle = it; subtitleMenuOpen = false },
        )
    }

    if (fullTextOpen) {
        FullTextDialog(item = detailItem, onDismiss = { fullTextOpen = false })
    }

    if (ratingMenuOpen) {
        RatingDialog(
            current = userRating,
            onDismiss = { ratingMenuOpen = false },
            onSelect = { value ->
                ratingMenuOpen = false
                onRate(value)
            },
        )
    }
}

@Composable
private fun DetailHeroContent(
    session: Session?,
    detailItem: PopItem,
    displayTitle: String,
    metadata: String,
    externalRatings: ExternalRatings?,
    audioTracks: List<StreamInfo>,
    selectedAudio: Int?,
    audioLabel: String,
    subtitleLabel: String,
    audioFocus: FocusRequester,
    subtitleFocus: FocusRequester,
    descriptionFocus: FocusRequester,
    playFocus: FocusRequester,
    castFocus: FocusRequester,
    watched: Boolean,
    watchlisted: Boolean,
    recommendationExcluded: Boolean,
    canResume: Boolean,
    hasSavedProgress: Boolean,
    resumePositionMs: Long,
    showSimilar: Boolean,
    onAudio: () -> Unit,
    onSubtitle: () -> Unit,
    onFullText: () -> Unit,
    onResume: () -> Unit,
    onPlayFromStart: () -> Unit,
    onTrailer: () -> Unit,
    onWatchlistChange: () -> Unit,
    onPreferenceChange: (MediaPreference) -> Unit,
    onResetProgress: () -> Unit,
    userRating: Int,
    onRateMenu: () -> Unit,
    onSimilar: () -> Unit,
) {
    var resumeMenuOpen by remember { mutableStateOf(false) }
    var preferenceMenuOpen by remember { mutableStateOf(false) }
    val preference = when {
        recommendationExcluded -> MediaPreference.NotInterested
        watched -> MediaPreference.Seen
        else -> MediaPreference.Unwatched
    }
    Row(
        Modifier.fillMaxWidth().widthIn(max = 900.dp),
        horizontalArrangement = Arrangement.spacedBy(24.dp),
        verticalAlignment = Alignment.Top,
    ) {
        if (!nova && detailItem.posterPath.isNotBlank() && session != null) {
            Column(Modifier.width(134.dp)) {
                SizedAsyncImage(
                    model = imageUrl(session, detailItem.id, "poster", detailItem.posterMtimeUnix, ArtworkCard),
                    contentDescription = null,
                    modifier = Modifier
                        .fillMaxWidth()
                        .aspectRatio(2f / 3f)
                        .clip(RoundedCornerShape(8.dp)),
                    contentScale = ContentScale.Crop,
                    widthPx = 280,
                    heightPx = 420,
                    authToken = session.token,
                )
                val genres = detailGenres(detailItem)
                if (genres.isNotEmpty()) {
                    Spacer(Modifier.height(8.dp))
                    Text(
                        genres.joinToString(", "),
                        color = Teal.copy(alpha = .86f),
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                        lineHeight = 15.sp,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        Column(Modifier.widthIn(max = if (nova) 670.dp else 640.dp)) {
            if (nova) {
                val category = if (detailItem.kind == "episode") {
                    "${detailItem.showTitle}   /   S${detailItem.seasonNumber} E${detailItem.episodeNumber}"
                } else detailGenres(detailItem).joinToString("   /   ").ifBlank { "Feature film" }
                NovaLabel(category)
                Spacer(Modifier.height(8.dp))
            }
            Text(
                displayTitle,
                color = Color.White,
                fontSize = if (nova) 43.sp else 30.sp,
                letterSpacing = if (nova) (-1.4).sp else 0.sp,
                fontWeight = FontWeight.Black,
                lineHeight = if (nova) 45.sp else 33.sp,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )

            if (detailItem.originalTitle.isNotBlank() && detailItem.originalTitle != displayTitle) {
                Spacer(Modifier.height(2.dp))
                Text(
                    detailItem.originalTitle,
                    color = Muted,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Medium,
                    fontStyle = FontStyle.Italic,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            Spacer(Modifier.height(6.dp))

            Row(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (metadata.isNotBlank()) {
                    Text(metadata, color = Color.White.copy(alpha = .85f), fontSize = 14.sp, fontWeight = FontWeight.Medium)
                }
                if (detailItem.officialRating.isNotBlank()) {
                    ContentRatingChip(detailItem.officialRating)
                }
            }

            DetailRatingRow(detailItem, externalRatings)

            // Actions first: Play is where focus lands, and it no longer moves
            // down the page with the length of the synopsis.
            Spacer(Modifier.height(14.dp))
            Row(
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                // One press plays: Resume when there is a resume point, from
                // the start otherwise. Restarting and resetting moved to their
                // own button instead of a sheet in front of every play.
                PlayButton(
                    label = if (canResume) "Resume" else "Play",
                    detail = if (canResume) fmtClock(resumePositionMs) else null,
                    focusRequester = playFocus,
                    onUp = { !nova },
                    onDown = { requestDetailFocus(audioFocus) },
                    onClick = { if (canResume) onResume() else onPlayFromStart() },
                )
                if (hasSavedProgress) {
                    ActionToggle(
                        label = "Start over",
                        icon = Icons.Filled.Replay,
                        active = false,
                        onUp = { !nova },
                        onDown = { requestDetailFocus(audioFocus) },
                        onClick = { resumeMenuOpen = true },
                    )
                }
                ActionToggle(
                    label = "Trailer",
                    icon = Icons.Filled.PlayCircleOutline,
                    active = false,
                    onUp = { !nova },
                    onDown = { requestDetailFocus(audioFocus) },
                    onClick = onTrailer,
                )
                ActionIcon(
                    icon = when (preference) {
                        MediaPreference.Unwatched -> Icons.Filled.CheckCircle
                        MediaPreference.Seen -> Icons.Filled.CheckCircle
                        MediaPreference.NotInterested -> Icons.Filled.Block
                    },
                    label = when (preference) {
                        MediaPreference.Unwatched -> "Unwatched"
                        MediaPreference.Seen -> "Seen"
                        MediaPreference.NotInterested -> "Not interested"
                    },
                    contentDescription = "Viewing preference",
                    active = preference != MediaPreference.Unwatched,
                    activeTint = if (preference == MediaPreference.NotInterested) ErrorRed else Accent,
                    onUp = { !nova },
                    onDown = { requestDetailFocus(audioFocus) },
                    onClick = { preferenceMenuOpen = true },
                )
                ActionIcon(
                    icon = Icons.Filled.Bookmark,
                    label = "Watchlist",
                    contentDescription = if (watchlisted) "On watchlist" else "Add to watchlist",
                    active = watchlisted,
                    activeTint = Teal,
                    onUp = { !nova },
                    onDown = { requestDetailFocus(audioFocus) },
                    onClick = onWatchlistChange,
                )
                ActionIcon(
                    icon = Icons.Filled.Star,
                    label = if (userRating > 0) "Rated $userRating" else "Rate",
                    contentDescription = if (userRating > 0) "Rated $userRating of 10" else "Rate",
                    active = userRating > 0,
                    activeTint = Gold,
                    onUp = { !nova },
                    onDown = { requestDetailFocus(audioFocus) },
                    onClick = onRateMenu,
                )
                if (showSimilar) {
                    ActionToggle(
                        label = "Similar",
                        icon = Icons.Filled.Tune,
                        active = false,
                        onUp = { !nova },
                        onDown = { requestDetailFocus(audioFocus) },
                        onClick = onSimilar,
                    )
                }
            }
            val chips = detailChips(detailItem, audioTracks, selectedAudio)
            Spacer(Modifier.height(14.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                SelectorBadge(
                    label = "Audio",
                    value = audioLabel,
                    focusRequester = audioFocus,
                    onLeft = { true },
                    onRight = {
                        subtitleFocus.requestFocus()
                        true
                    },
                    onUp = { requestDetailFocus(playFocus) },
                    onDown = { requestDetailFocus(descriptionFocus) },
                    onClick = onAudio,
                )
                SelectorBadge(
                    label = "Subs",
                    value = subtitleLabel,
                    focusRequester = subtitleFocus,
                    onLeft = {
                        audioFocus.requestFocus()
                        true
                    },
                    onUp = { requestDetailFocus(playFocus) },
                    onDown = { requestDetailFocus(descriptionFocus) },
                    onClick = onSubtitle,
                )
                chips.forEach { TechChip(it) }
            }
            FocusableDescriptionPanel(
                overview = detailItem.overview,
                focusRequester = descriptionFocus,
                maxLines = if (nova) 4 else 8,
                maxWidth = if (nova) 590.dp else 900.dp,
                onUp = { requestDetailFocus(audioFocus) },
                onDown = { requestDetailFocus(castFocus) },
                onClick = onFullText,
            )

        }
        if (nova && detailItem.posterPath.isNotBlank()) {
            Column(Modifier.weight(1f).padding(top = 6.dp, end = 12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Poster(session, detailItem.id, Modifier.fillMaxWidth(), detailItem.posterMtimeUnix, displayTitle)
                if (canResume) {
                    Box(Modifier.fillMaxWidth().height(4.dp).background(Surface3)) {
                        Box(Modifier.fillMaxHeight().fillMaxWidth(LocalResumeProgress.current[detailItem.id] ?: 0f)
                            .background(Accent))
                    }
                }
            }
        }
    }

    if (resumeMenuOpen) {
        TvSelectionShelf(
            title = "PLAYBACK",
            subtitle = "Start over?",
            options = buildList {
                add(TvSelectionOption("Play from beginning") {
                    resumeMenuOpen = false
                    onPlayFromStart()
                })
                add(TvSelectionOption("Reset progress") {
                    resumeMenuOpen = false
                    onResetProgress()
                })
            },
            onDismiss = { resumeMenuOpen = false },
        )
    }
    if (preferenceMenuOpen) {
        MediaPreferenceDialog(
            current = preference,
            allowNotInterested = detailItem.kind == "movie",
            onDismiss = { preferenceMenuOpen = false },
            onSelect = {
                preferenceMenuOpen = false
                onPreferenceChange(it)
            },
        )
    }
}

private fun requestDetailFocus(requester: FocusRequester): Boolean {
    return runCatching { requester.requestFocus() }.isSuccess
}

// ── Action buttons ──

@Composable
fun PlayButton(
    label: String = "Play",
    detail: String? = null,
    primary: Boolean = true,
    focusRequester: FocusRequester? = null,
    onFocus: () -> Unit = {},
    onUp: (() -> Boolean)? = null,
    onDown: (() -> Boolean)? = null,
    onClick: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    val bg = when {
        focused -> Accent
        primary -> AccentDim
        else -> SurfaceColor
    }
    val contentColor = if (nova && focused) Bg else TextColor
    val borderColor = when {
        focused -> Color(0xFFFFA66A)
        primary -> Color.Transparent
        else -> Color.Transparent
    }
    Row(
        Modifier
            .height(42.dp)
            .clip(if (nova) RoundedCornerShape(50) else RoundedCornerShape(11.dp))
            .background(bg)
            .border(2.dp, borderColor, if (nova) RoundedCornerShape(50) else RoundedCornerShape(11.dp))
            .onFocusChanged {
                focused = it.isFocused
                if (it.isFocused) onFocus()
            }
            .then(if (focusRequester != null) Modifier.focusRequester(focusRequester) else Modifier)
            .focusable()
            .onPreviewKeyEvent {
                when {
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionUp && onUp != null -> onUp()
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && onDown != null -> onDown()
                    else -> false
                }
            }
            .tvActivate(onClick)
            .padding(horizontal = 24.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text("\u25B6", color = contentColor, fontSize = 16.sp, fontWeight = FontWeight.Black)
        Text(label, color = contentColor, fontSize = 15.sp, fontWeight = FontWeight.Bold)
        if (detail != null) {
            Text(detail, color = contentColor.copy(alpha = .72f), fontSize = 12.sp, fontWeight = FontWeight.Medium)
        }
    }
}

@Composable
fun FocusableDescriptionPanel(
    overview: String,
    maxLines: Int = 3,
    maxWidth: Dp = 620.dp,
    focusRequester: FocusRequester? = null,
    onFocus: () -> Unit = {},
    onUp: (() -> Boolean)? = null,
    onDown: (() -> Boolean)? = null,
    onClick: () -> Unit,
) {
    if (overview.isBlank()) return
    var focused by remember { mutableStateOf(false) }

    Spacer(Modifier.height(10.dp))
    Column(
        Modifier
            .widthIn(max = maxWidth)
            .clip(RoundedCornerShape(8.dp))
            .background(Color.Transparent)
            .border(1.dp, if (focused) Accent.copy(alpha = .80f) else Color.Transparent, RoundedCornerShape(8.dp))
            .onFocusChanged {
                focused = it.isFocused
                if (it.isFocused) onFocus()
            }
            .then(if (focusRequester != null) Modifier.focusRequester(focusRequester) else Modifier)
            .focusable()
            .onPreviewKeyEvent {
                when {
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionUp && onUp != null -> onUp()
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && onDown != null -> onDown()
                    else -> false
                }
            }
            .tvActivate(onClick)
            .padding(horizontal = 6.dp, vertical = 7.dp),
    ) {
        Text(
            overview,
            color = Color.White.copy(alpha = .86f),
            fontSize = 15.sp,
            lineHeight = 21.sp,
            maxLines = maxLines,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun FullTextDialog(item: PopItem, onDismiss: () -> Unit) {
    val scroll = rememberScrollState()
    val scope = rememberCoroutineScope()
    val bodyFocus = remember { FocusRequester() }

    LaunchedEffect(Unit) {
        bodyFocus.requestFocus()
    }

    Dialog(onDismissRequest = onDismiss) {
        Column(
            Modifier
                .width(720.dp)
                .heightIn(max = 520.dp)
                .clip(RoundedCornerShape(10.dp))
                .background(SurfaceColor)
                .border(1.dp, Line, RoundedCornerShape(10.dp))
                .padding(22.dp),
        ) {
            Text(item.episodeTitle.ifBlank { item.title }, color = TextColor, fontSize = 22.sp, fontWeight = FontWeight.Black, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (item.tagline.isNotBlank()) {
                Spacer(Modifier.height(8.dp))
                Text(item.tagline, color = Accent, fontSize = 14.sp, fontWeight = FontWeight.Bold)
            }
            Spacer(Modifier.height(16.dp))
            Column(
                Modifier
                    .fillMaxWidth()
                    .heightIn(max = 390.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .border(1.dp, Line.copy(alpha = .6f), RoundedCornerShape(8.dp))
                    .focusRequester(bodyFocus)
                    .focusable()
                    .onPreviewKeyEvent {
                        if (it.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                        when (it.key) {
                            Key.DirectionDown -> {
                                scope.launch { scroll.animateScrollTo((scroll.value + 180).coerceAtMost(scroll.maxValue)) }
                                true
                            }
                            Key.DirectionUp -> {
                                scope.launch { scroll.animateScrollTo((scroll.value - 180).coerceAtLeast(0)) }
                                true
                            }
                            else -> false
                        }
                    }
                    .verticalScroll(scroll)
                    .padding(14.dp),
            ) {
                Text(item.overview.ifBlank { "No description available." }, color = TextColor.copy(alpha = .88f), fontSize = 15.sp, lineHeight = 23.sp)
                val rows = detailFactRows(item)
                if (rows.isNotEmpty()) {
                    Spacer(Modifier.height(18.dp))
                    DetailFactRows(rows)
                }
            }
        }
    }
}

// ── Info chips ──

@Composable
private fun ContentRatingChip(text: String) {
    Text(
        text,
        color = Color.White,
        fontSize = 12.sp,
        fontWeight = FontWeight.Black,
        maxLines = 1,
        modifier = Modifier
            .border(1.dp, Color.White.copy(alpha = .5f), RoundedCornerShape(3.dp))
            .padding(horizontal = 6.dp, vertical = 2.dp),
    )
}

@Composable
private fun TechChip(text: String) {
    Text(
        text,
        color = TextColor.copy(alpha = .85f),
        fontSize = 12.sp,
        fontWeight = FontWeight.Bold,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier
            .clip(RoundedCornerShape(4.dp))
            .border(1.dp, Color.White.copy(alpha = .14f), RoundedCornerShape(4.dp))
            .padding(horizontal = 8.dp, vertical = 4.dp),
    )
}

private fun detailGenres(item: PopItem): List<String> =
    item.genres.split(",", "/", "|").map { it.trim() }.filter { it.isNotBlank() }.take(3)

@Composable
private fun SelectorBadge(
    label: String,
    value: String,
    focusRequester: FocusRequester? = null,
    onFocus: () -> Unit = {},
    onLeft: (() -> Boolean)? = null,
    onRight: (() -> Boolean)? = null,
    onUp: (() -> Boolean)? = null,
    onDown: (() -> Boolean)? = null,
    onClick: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    // A real button now (was a 28dp chip at 12sp, easy to miss beside the
    // tech chips). Wide enough for "Deutsch · DTS-HD MA 7.1".
    Row(
        Modifier
            .height(40.dp)
            .widthIn(max = 320.dp)
            .clip(RoundedCornerShape(10.dp))
            .background(if (focused) Accent.copy(alpha = .22f) else Color.White.copy(alpha = .06f))
            .border(if (focused) 2.dp else 1.dp, if (focused) Accent else Color.White.copy(alpha = .14f), RoundedCornerShape(10.dp))
            .onFocusChanged {
                focused = it.isFocused
                if (it.isFocused) onFocus()
            }
            .then(if (focusRequester != null) Modifier.focusRequester(focusRequester) else Modifier)
            .focusable()
            .onPreviewKeyEvent {
                when {
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionLeft && onLeft != null -> onLeft()
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionRight && onRight != null -> onRight()
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionUp && onUp != null -> onUp()
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && onDown != null -> onDown()
                    else -> false
                }
            }
            .tvActivate(onClick)
            .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(7.dp),
    ) {
        Text(label, color = if (focused) Color.White else Muted, fontSize = 13.sp, fontWeight = FontWeight.Black, maxLines = 1)
        Text(value, color = TextColor, fontSize = 14.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
        Text("\u25BE", color = if (focused) Accent else Muted, fontSize = 12.sp, fontWeight = FontWeight.Bold)
    }
}

@Composable
private fun DetailRatingRow(item: PopItem, ratings: ExternalRatings?) {
    val badges = mutableListOf<Pair<String, String>>()
    if ((ratings?.imdbRating ?: 0.0) > 0) badges.add("IMDb" to "%.1f".format(Locale.US, ratings!!.imdbRating))
    if ((ratings?.tmdbRating ?: 0.0) > 0) badges.add("TMDb" to "%.1f".format(Locale.US, ratings!!.tmdbRating))
    if ((ratings?.rottenTomatoesRating ?: 0) > 0) badges.add("RT" to "${ratings!!.rottenTomatoesRating}%")
    if ((ratings?.metacriticRating ?: 0) > 0) badges.add("MC" to ratings!!.metacriticRating.toString())
    if (badges.isEmpty() && item.rating > 0) badges.add("NFO" to "%.1f".format(Locale.US, item.rating))

    if (badges.isEmpty()) return

    Spacer(Modifier.height(8.dp))
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        badges.take(4).forEach { (label, value) -> SourceRatingBadge(label, value) }
    }
}

fun detailFactRows(item: PopItem): List<Pair<String, String>> {
    return listOfNotNull(
        item.tagline.takeIf { it.isNotBlank() }?.let { "Tagline" to it },
        item.directors.takeIf { it.isNotBlank() }?.let { "Director" to it },
        item.writers.takeIf { it.isNotBlank() }?.let { "Writers" to it },
        item.studios.takeIf { it.isNotBlank() }?.let { "Studios" to it },
        item.countries.takeIf { it.isNotBlank() }?.let { "Country" to it },
    )
}

@Composable
fun DetailFactRows(rows: List<Pair<String, String>>) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        rows.take(6).forEach { (label, value) ->
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.Top) {
                Text(label, color = Accent.copy(alpha = .85f), fontSize = 12.sp, fontWeight = FontWeight.Black, modifier = Modifier.width(58.dp))
                Text(value, color = Color.White.copy(alpha = .75f), fontSize = 12.sp, lineHeight = 15.sp, maxLines = if (label == "Tags") 2 else 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

// ── Cast ──

@Composable
fun CastStrip(
    session: Session?,
    actors: List<Actor>,
    firstFocusRequester: FocusRequester? = null,
    onUp: (() -> Boolean)? = null,
    onDown: (() -> Boolean)? = null,
    onActor: (Actor) -> Unit,
) {
    Column(Modifier.widthIn(max = 920.dp)) {
        Text("Cast", color = Color.White, fontSize = 19.sp, fontWeight = FontWeight.Bold)
        Spacer(Modifier.height(8.dp))
        LazyRow(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            itemsIndexed(actors.take(14)) { index, actor ->
                CastAvatar(
                    session = session,
                    actor = actor,
                    focusRequester = if (index == 0) firstFocusRequester else null,
                    onUp = onUp,
                    onDown = onDown,
                    onClick = { onActor(actor) },
                )
            }
        }
    }
}

@Composable
private fun CastAvatar(
    session: Session?,
    actor: Actor,
    focusRequester: FocusRequester? = null,
    onUp: (() -> Boolean)? = null,
    onDown: (() -> Boolean)? = null,
    onClick: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    val thumbUrl = actorImageUrl(session, actor.thumb)
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier
            .width(78.dp)
            .onFocusChanged { focused = it.isFocused }
            .then(if (focusRequester != null) Modifier.focusRequester(focusRequester) else Modifier)
            .focusable()
            .onPreviewKeyEvent {
                when {
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionUp && onUp != null -> onUp()
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && onDown != null -> onDown()
                    else -> false
                }
            }
            .tvActivate(onClick),
    ) {
        Box(
            Modifier
                .size(60.dp)
                .clip(CircleShape)
                .background(Surface2)
                .border(2.dp, if (focused) FocusGlow else Color.Transparent, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            if (thumbUrl.isNotBlank()) {
                SizedAsyncImage(
                    model = thumbUrl,
                    contentDescription = actor.name,
                    modifier = Modifier.fillMaxSize(),
                    contentScale = ContentScale.Crop,
                    widthPx = 120,
                    heightPx = 120,
                    authToken = if (actor.thumb.startsWith("/")) session?.token.orEmpty() else "",
                )
            } else {
                Text(actorInitials(actor.name), color = Accent, fontSize = 16.sp, fontWeight = FontWeight.Black)
            }
        }
        Spacer(Modifier.height(4.dp))
        Text(actor.name, color = TextColor, fontSize = 12.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (actor.role.isNotBlank()) {
            Text(actor.role, color = Muted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

private fun actorInitials(name: String): String {
    val parts = name.trim().split(Regex("\\s+")).filter { it.isNotBlank() }
    return parts.take(2).mapNotNull { it.firstOrNull()?.uppercaseChar()?.toString() }.joinToString("").ifBlank { "?" }
}

// ── Metadata helpers ──

private fun detailMetadata(item: PopItem): String {
    val parts = mutableListOf<String>()
    if (item.kind == "episode") {
        if (item.showTitle.isNotBlank()) parts.add(item.showTitle)
        if (item.seasonNumber > 0 || item.episodeNumber > 0) parts.add("S%02dE%02d".format(item.seasonNumber, item.episodeNumber))
    } else if (item.year > 0) {
        parts.add(item.year.toString())
    }
    if (item.durationMs > 0) {
        parts.add(fmtDuration(item.durationMs))
        parts.add(fmtEndsAround(item.durationMs))
    }
    return parts.joinToString("  \u2022  ")
}

private fun detailChips(item: PopItem, audioTracks: List<StreamInfo>, selectedAudio: Int?): List<String> {
    val chips = mutableListOf<String>()
    val resolution = when {
        item.height >= 2000 -> "4K"
        item.height >= 1000 -> "1080p"
        item.height >= 700 -> "720p"
        item.height > 0 -> "${item.height}p"
        else -> ""
    }
    if (resolution.isNotBlank()) chips.add(resolution)
    item.videoCodec.takeIf { it.isNotBlank() }?.let { chips.add(it.uppercase(Locale.US)) }
    return chips.take(3)
}

// ── Track selection UI ──

@Composable
fun TrackSelectorButton(label: String, value: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    var focused by remember { mutableStateOf(false) }
    Row(
        modifier
            .height(48.dp)
            .clip(RoundedCornerShape(6.dp))
            .background(if (focused) Surface3 else Surface2)
            .border(2.dp, if (focused) FocusGlow else Line, RoundedCornerShape(6.dp))
            .onFocusChanged { focused = it.isFocused }
            .focusable()
            .tvActivate(onClick)
            .padding(horizontal = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text(label, color = if (focused) Accent else Muted, fontSize = 12.sp, fontWeight = FontWeight.Bold)
            Text(value, color = TextColor, fontSize = 12.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Text("\u25BE", color = if (focused) Accent else Muted, fontSize = 14.sp, fontWeight = FontWeight.Bold)
    }
}

@Composable
fun TrackChoiceDialog(
    title: String,
    tracks: List<StreamInfo>,
    selected: Int?,
    allowNone: Boolean,
    emptyLabel: String,
    onDismiss: () -> Unit,
    onSelect: (Int?) -> Unit,
) {
    TvSelectionShelf(
        title = title.uppercase(Locale.US),
        subtitle = "Choose track",
        options = buildList {
            if (allowNone) add(TvSelectionOption(emptyLabel, selected == null) { onSelect(null) })
            tracks.forEach { track ->
                add(TvSelectionOption(track.label(), track.index == selected) { onSelect(track.index) })
            }
        },
        onDismiss = onDismiss,
    )
}

fun selectedTrackLabel(tracks: List<StreamInfo>, selected: Int?, fallback: String): String {
    return tracks.firstOrNull { it.index == selected }?.shortLabel() ?: fallback
}

@Composable
private fun TrackRow(label: String, selected: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    var focused by remember { mutableStateOf(false) }
    val bg = when {
        selected && focused -> Accent.copy(alpha = .25f)
        selected -> Accent.copy(alpha = .12f)
        focused -> Surface2
        else -> Color.Transparent
    }
    val border = when {
        focused -> FocusGlow
        selected -> Accent.copy(alpha = .30f)
        else -> Color.Transparent
    }
    Row(
        modifier
            .fillMaxWidth()
            .padding(vertical = 1.dp)
            .clip(RoundedCornerShape(6.dp))
            .background(bg)
            .border(1.dp, border, RoundedCornerShape(6.dp))
            .onFocusChanged { focused = it.isFocused }
            .focusable()
            .tvActivate(onClick)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            if (selected) "\u25C9" else "\u25CB",
            color = if (selected) Accent else Muted,
            fontSize = 14.sp,
        )
        Text(label, color = if (selected) TextColor else Muted, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

private data class TvSelectionOption(
    val label: String,
    val selected: Boolean = false,
    val action: () -> Unit,
)

@Composable
private fun TvSelectionShelf(
    title: String,
    subtitle: String,
    options: List<TvSelectionOption>,
    onDismiss: () -> Unit,
) {
    val firstFocus = remember { FocusRequester() }
    // Open on the current value, not row 0: in the rating sheet row 0 is
    // "Remove rating", one reflexive OK away from deleting it.
    val focusIndex = remember(title, options.size) { options.indexOfFirst { it.selected }.coerceAtLeast(0) }
    val listState = rememberLazyListState(initialFirstVisibleItemIndex = (focusIndex - 2).coerceAtLeast(0))
    BackHandler(onBack = onDismiss)
    LaunchedEffect(title, options.size) {
        delay(45)
        runCatching { firstFocus.requestFocus() }
    }
    Popup(alignment = Alignment.Center, onDismissRequest = onDismiss, properties = PopupProperties(focusable = true)) {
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
            ) {
                Text(title, color = Accent, fontSize = 13.sp, fontWeight = FontWeight.Black)
                Spacer(Modifier.height(7.dp))
                Text(subtitle, color = TextColor, fontSize = 22.sp, fontWeight = FontWeight.Black)
                Spacer(Modifier.height(18.dp))
                LazyColumn(Modifier.fillMaxWidth().weight(1f), state = listState, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    itemsIndexed(options) { index, option ->
                        TrackRow(
                            label = option.label,
                            selected = option.selected,
                            modifier = if (index == focusIndex) Modifier.focusRequester(firstFocus) else Modifier,
                            onClick = option.action,
                        )
                    }
                }
            }
        }
    }
}


@Composable
fun RatingDialog(current: Int, onDismiss: () -> Unit, onSelect: (Int) -> Unit) {
    TvSelectionShelf(
        title = "RATING",
        subtitle = "Your rating",
        options = buildList {
            if (current > 0) add(TvSelectionOption("Remove rating") { onSelect(0) })
            for (value in 10 downTo 1) {
                add(TvSelectionOption("\u2605".repeat(value) + "  $value/10", value == current) { onSelect(value) })
            }
        },
        onDismiss = onDismiss,
    )
}

@Composable
fun MediaPreferenceDialog(
    current: MediaPreference,
    allowNotInterested: Boolean = true,
    onDismiss: () -> Unit,
    onSelect: (MediaPreference) -> Unit,
) {
    TvSelectionShelf(
        title = "WATCH STATUS",
        subtitle = "Viewing preference",
        options = buildList {
            add(TvSelectionOption("Unwatched", current == MediaPreference.Unwatched) { onSelect(MediaPreference.Unwatched) })
            add(TvSelectionOption("Seen", current == MediaPreference.Seen) { onSelect(MediaPreference.Seen) })
            if (allowNotInterested) {
                add(TvSelectionOption("Not interested", current == MediaPreference.NotInterested) { onSelect(MediaPreference.NotInterested) })
            }
        },
        onDismiss = onDismiss,
    )
}

// Secondary actions: fixed size with the label always visible. They used
// to grow from 58dp to 108dp on focus to reveal the label, shifting every
// button to the right while moving along the row.
@Composable
fun ActionIcon(
    icon: ImageVector,
    label: String,
    contentDescription: String,
    active: Boolean,
    activeTint: Color = Accent,
    focusRequester: FocusRequester? = null,
    onFocus: () -> Unit = {},
    onUp: (() -> Boolean)? = null,
    onDown: (() -> Boolean)? = null,
    onClick: () -> Unit,
) {
    var focused by remember { mutableStateOf(false) }
    val tint = when {
        focused -> Color.White
        active -> activeTint
        else -> Muted
    }
    Column(
        Modifier
            .width(78.dp)
            .height(54.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(if (focused) Accent.copy(alpha = .22f) else if (nova) Surface2.copy(.82f) else Color.Transparent)
            .border(if (focused) 2.dp else 0.dp, if (focused) Accent else Color.Transparent, RoundedCornerShape(12.dp))
            .onFocusChanged {
                focused = it.isFocused
                if (it.isFocused) onFocus()
            }
            .then(if (focusRequester != null) Modifier.focusRequester(focusRequester) else Modifier)
            .focusable()
            .onPreviewKeyEvent {
                when {
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionUp && onUp != null -> onUp()
                    it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && onDown != null -> onDown()
                    else -> false
                }
            }
            .tvActivate(onClick)
            .padding(horizontal = 4.dp, vertical = 5.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(3.dp, Alignment.CenterVertically),
    ) {
        Icon(icon, contentDescription = contentDescription, tint = tint, modifier = Modifier.size(20.dp))
        Text(label, color = tint, fontSize = 12.sp, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
fun ActionToggle(
    label: String,
    icon: ImageVector,
    active: Boolean,
    focusRequester: FocusRequester? = null,
    onFocus: () -> Unit = {},
    onUp: (() -> Boolean)? = null,
    onDown: (() -> Boolean)? = null,
    onClick: () -> Unit,
) = ActionIcon(
    icon = icon,
    label = label,
    contentDescription = label,
    active = active,
    focusRequester = focusRequester,
    onFocus = onFocus,
    onUp = onUp,
    onDown = onDown,
    onClick = onClick,
)
