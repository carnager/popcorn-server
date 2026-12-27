package dev.popcorn.companion

import androidx.compose.material.icons.filled.PlayCircleOutline
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import dev.popcorn.api.TvTarget

import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.imePadding
import androidx.compose.material.icons.filled.Tune
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.IconButton
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.heightIn
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.LaunchedEffect
import kotlinx.coroutines.CancellationException
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.key
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.BookmarkBorder
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.VisibilityOff
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import java.time.Duration
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.format.DateTimeFormatter

@Composable
private fun CaramelNavigation(
    chip: DiscoverChip,
    activeRequests: Int,
    filtering: Boolean,
    onFilter: () -> Unit,
    kind: String,
    onKind: (String) -> Unit,
    onChip: (DiscoverChip) -> Unit,
    onRefresh: () -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    val formats = chip.shelf != null && chip != DiscoverChip.Mixer
    @Composable fun Formats() {
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            DiscoverPill("Movies", kind == "movies", small = true) { if (kind != "movies") onKind("movies") }
            DiscoverPill("Shows", kind == "shows", small = true) { if (kind != "shows") onKind("shows") }
        }
    }
    BoxWithConstraints(Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, bottom = 8.dp)) {
        val compact = maxWidth < 344.dp || LocalDensity.current.fontScale > 1.15f
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) {
                    Row(
                        Modifier.heightIn(min = 48.dp).clickable(onClickLabel = "Choose Caramel section") { expanded = true },
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(chip.label, color = TextColor, fontSize = 19.sp, fontWeight = FontWeight.Bold,
                            modifier = Modifier.weight(1f, fill = false))
                        Icon(Icons.Default.ExpandMore, contentDescription = null, tint = Accent)
                    }
                    DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }, containerColor = Surface2) {
                        DiscoverChip.entries.forEach { section ->
                            val count = if (section == DiscoverChip.Requests && activeRequests > 0) " · $activeRequests" else ""
                            DropdownMenuItem(
                                text = { Text(section.label + count, color = if (chip == section) Accent else TextColor) },
                                trailingIcon = { if (chip == section) Icon(Icons.Default.Check, null, tint = Accent) },
                                onClick = {
                                    expanded = false
                                    if (section != chip) onChip(section)
                                },
                            )
                        }
                        DropdownMenuItem(
                            text = { Text("Refresh", color = TextColor) },
                            trailingIcon = { Icon(Icons.Default.Refresh, null, tint = Muted) },
                            onClick = { expanded = false; onRefresh() },
                        )
                    }
                }
                if (formats && !compact) Formats()
                if (chip != DiscoverChip.Search) IconButton(onClick = { onChip(DiscoverChip.Search) }) {
                    Icon(Icons.Default.Search, contentDescription = "Search Caramel", tint = TextColor)
                }
                IconButton(onClick = onFilter) {
                    Icon(Icons.Default.Tune, contentDescription = "Filter titles", tint = if (filtering) Accent else TextColor)
                }
            }
            if (formats && compact) Formats()
        }
    }
}

// ── Caramel & Requests ──
//
// One mobile-first surface for everything outside the library:
// - Request: live TMDb search to request movies or TV shows (with optional season selection)
// - Requests: live request queue with progress bars, cancel, and admin approve/decline
// - Upcoming: personalized upcoming movies & shows + airing soon episodes
// - Trending, For you, Saved and History use the shared Caramel profile.

@Composable
fun DiscoverPage(
    session: Session,
    chip: DiscoverChip,
    movieMix: List<RequestSearchHit>,
    onMix: (List<RequestSearchHit>) -> Unit,
    onChip: (DiscoverChip) -> Unit,
    kind: String,
    onKind: (String) -> Unit,
    upcomingTab: String,
    onUpcomingTab: (String) -> Unit,
    entries: List<TraktEntry>,
    loading: Boolean,
    error: String,
    fetchedAt: String,
    onRefresh: () -> Unit,
    wantedKeys: Set<String>,
    onWant: (TraktEntry) -> Unit,
    onHide: (TraktEntry) -> Unit,
    onArrived: (PopItem) -> Unit,
    onLibrary: (TraktEntry) -> Unit,
    // Request search
    requestGenre: String?,
    onRequestGenre: (String?) -> Unit,
    requestQuery: String,
    onRequestQuery: (String) -> Unit,
    requestKind: String,
    onRequestKind: (String) -> Unit,
    requestHits: List<RequestSearchHit>,
    requestSearchLoading: Boolean,
    requestSearchError: String,
    // Requests list & actions
    requests: List<MediaRequest>,
    requestsLoading: Boolean,
    requestsError: String,
    submittingKeys: Set<String>,
    onRequestTitle: (
        kind: String,
        tmdbId: Int,
        title: String,
        year: Int,
        posterUrl: String,
        overview: String,
        imdbId: String,
        seasons: List<Int>,
        episode: Int?,
        note: String,
    ) -> Unit,
    onCancelRequest: (MediaRequest) -> Unit,
    onApproveRequest: (MediaRequest) -> Unit,
    onDeclineRequest: (MediaRequest) -> Unit,
    onOpenLibraryItemId: (Long) -> Unit,
) {
    val metadata = remember(session) { CaramelMetadata(session) }
    var openedEntry by remember { mutableStateOf<TraktEntry?>(null) }
    var requestDialogTarget by remember { mutableStateOf<RequestDraft?>(null) }
    var recentVersion by remember { mutableStateOf(0) }
    var mixQuery by remember(chip) { mutableStateOf("") }
    var requestFilter by remember { mutableStateOf("active") }

    val pickingMovie = chip == DiscoverChip.Mixer && mixQuery.isNotBlank()
    val filters = remember(metadata, chip, kind, upcomingTab, pickingMovie, requestGenre) { TitleFilters(metadata) }
    val activeRequestCount = remember(requests) { requests.count { it.isActive } }
    val requestByMediaKey = remember(requests) {
        buildMap<String, MediaRequest> {
            requests.forEach { req ->
                val existing = get(req.mediaKey)
                if (existing == null || (req.isActive && !existing.isActive)) {
                    put(req.mediaKey, req)
                }
            }
        }
    }

    Column(Modifier.fillMaxSize()) {
        CaramelNavigation(chip, activeRequestCount, filters.selection.active, { filters.open = true },
            kind, onKind, onChip) {
            recentVersion++
            onRefresh()
        }

        when (chip) {
            DiscoverChip.Search -> {
                RequestSearchContent(
                    filters = filters,
                    metadata = metadata,
                    session = session,
                    genre = requestGenre,
                    onGenre = onRequestGenre,
                    query = requestQuery,
                    onQuery = onRequestQuery,
                    kind = requestKind,
                    onKind = onRequestKind,
                    hits = requestHits,
                    loading = requestSearchLoading,
                    error = requestSearchError,
                    requestByMediaKey = requestByMediaKey,
                    submittingKeys = submittingKeys,
                    recentVersion = recentVersion,
                    onRequests = { onChip(DiscoverChip.Requests) },
                    onRefresh = { recentVersion++ },
                    onForYou = { onChip(DiscoverChip.ForYou) },
                    onOpenHit = { hit, checkRequested ->
                        if (hit.inLibrary && hit.libraryItemId > 0) {
                            onOpenLibraryItemId(hit.libraryItemId)
                        } else {
                            requestDialogTarget = RequestDraft(
                                kind = hit.kind,
                                tmdbId = hit.tmdbId,
                                title = hit.title,
                                year = hit.year,
                                posterUrl = hit.posterUrl,
                                overview = hit.overview,
                                imdbId = "",
                                librarySeasons = hit.librarySeasons,
                                status = hit.requestStatus,
                                rating = hit.rating,
                                checkRequested = checkRequested,
                            )
                        }
                    },
                )
            }

            DiscoverChip.Requests -> {
                RequestsListContent(
                    titleFilters = filters,
                    metadata = metadata,
                    session = session,
                    requests = requests,
                    filter = requestFilter,
                    onFilter = { requestFilter = it },
                    loading = requestsLoading,
                    error = requestsError,
                    onCancel = onCancelRequest,
                    onApprove = onApproveRequest,
                    onDecline = onDeclineRequest,
                )
            }

            else -> {
                freshnessLabel(fetchedAt)?.let { label ->
                    Text(
                        label,
                        color = Muted,
                        fontSize = 11.sp,
                        modifier = Modifier.padding(start = 18.dp, bottom = 6.dp),
                    )
                }

                if (chip == DiscoverChip.Mixer) {
                    MovieMixer(filters, metadata, session, movieMix, mixQuery, { mixQuery = it }) {
                        mixQuery = ""
                        onMix(it)
                    }
                } else if (chip == DiscoverChip.Upcoming) {
                    Row(
                        Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        DiscoverPill("For you", upcomingTab == "recs", small = true) { onUpcomingTab("recs") }
                        DiscoverPill("Airing soon", upcomingTab == "airing", small = true) { onUpcomingTab("airing") }
                    }
                }

                val visible = if (pickingMovie) emptyList() else filters.applyTo(entries) {
                    metadata.cachedGenres(it) to (it.inLibrary || it.item != null || it.libraryId.isNotBlank())
                }
                when {
                    pickingMovie -> Unit
                    chip == DiscoverChip.Mixer && movieMix.isEmpty() -> DiscoverNotice(
                        "What are you in the mood for?",
                        "Choose up to four movies. Suggestions shared by several picks come first.",
                    )
                    loading && entries.isEmpty() -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(26.dp))
                    }
                    error.isNotBlank() -> DiscoverNotice("Could not reach the service", error)
                    entries.isEmpty() -> DiscoverNotice(emptyTitle(chip, upcomingTab), emptyBody(chip, upcomingTab))
                    visible.isEmpty() -> NoMatchingTitles()
                    else -> LazyColumn(
                        state = key(chip, kind, upcomingTab, filters.selection) { rememberLazyListState() },
                        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        items(visible, key = { it.key }) { entry ->
                            val liveReq = requestByMediaKey[entry.mediaRequestKey]
                            val effectiveStatus = liveReq?.displayStage ?: entry.requestStatus
                            val effectiveProgress = liveReq?.progress ?: 0.0
                            val canRequest = entry.item == null && entry.tmdbId > 0 && entry.kind != "episode" && (!entry.inLibrary || entry.requestKind == "tv")
                            DiscoverRow(
                                metadata = metadata,
                                session = session,
                                entry = entry,
                                wanted = wantedKeys.contains(entry.mediaRequestKey),
                                showHide = chip == DiscoverChip.ForYou || chip == DiscoverChip.Mixer,
                                canRequest = canRequest,
                                requestStatus = effectiveStatus,
                                requestProgress = effectiveProgress,
                                submitting = submittingKeys.contains(entry.mediaRequestKey),
                                onRequest = {
                                    requestDialogTarget = RequestDraft(entry.requestKind, entry.tmdbId, entry.displayTitle,
                                        entry.year, entry.posterUrl, entry.overview, entry.imdbId, status = effectiveStatus, rating = entry.rating, imdbRating = entry.imdbRating, rottenTomatoes = entry.rottenTomatoes, checkRequested = true)
                                },
                                onWant = { onWant(entry) },
                                onHide = { onHide(entry) },
                                onOpen = { openedEntry = it },
                                onArrived = onArrived,
                                onLibrary = { onLibrary(entry) },
                            )
                        }
                    }
                }
            }
        }
    }

    openedEntry?.let { entry ->
        val liveReq = requestByMediaKey[entry.mediaRequestKey]
        val effectiveStatus = liveReq?.displayStage ?: entry.requestStatus
        DiscoverSheet(
            metadata = metadata,
            session = session,
            entry = entry,
            wanted = wantedKeys.contains(entry.mediaRequestKey),
            canRequest = entry.item == null && entry.tmdbId > 0 && entry.kind != "episode" && (!entry.inLibrary || entry.requestKind == "tv"),
            requestStatus = effectiveStatus,
            onLibrary = { openedEntry = null; onLibrary(entry) },
            onRequest = {
                openedEntry = null
                requestDialogTarget = RequestDraft(entry.requestKind, entry.tmdbId, entry.displayTitle,
                    entry.year, entry.posterUrl, entry.overview, entry.imdbId, status = effectiveStatus, rating = entry.rating, imdbRating = entry.imdbRating, rottenTomatoes = entry.rottenTomatoes, checkRequested = true)
            },
            onWant = {
                onWant(entry)
                openedEntry = null
            },
            onHide = {
                onHide(entry)
                openedEntry = null
            },
            onDismiss = { openedEntry = null },
        )
    }

    requestDialogTarget?.let { draft ->
        val existingReq = requestByMediaKey["${draft.kind}:${draft.tmdbId}"]
        RequestConfirmSheet(
            metadata = metadata,
            session = session,
            draft = draft,
            existingRequest = existingReq,
            onSubmit = { part, note ->
                onRequestTitle(
                    draft.kind,
                    draft.tmdbId,
                    draft.title,
                    draft.year,
                    draft.posterUrl,
                    draft.overview,
                    draft.imdbId,
                    listOfNotNull(part?.season),
                    part?.episode,
                    note,
                )
                requestDialogTarget = null
            },
            onDismiss = { requestDialogTarget = null },
        )
    }
}

private data class RequestDraft(
    val kind: String,
    val tmdbId: Int,
    val title: String,
    val year: Int,
    val posterUrl: String,
    val overview: String,
    val imdbId: String,
    val librarySeasons: List<Int> = emptyList(),
    val status: String = "",
    val rating: Double = 0.0,
    val imdbRating: Double = 0.0,
    val rottenTomatoes: Int = 0,
    val checkRequested: Boolean = false,
)

@Composable
private fun DiscoverRatings(session: Session, kind: String, id: Int, tmdb: Double, imdb: Double, tomatoes: Int) {
    var scores by remember(session, kind, id) { mutableStateOf<ExternalRatings?>(null) }
    LaunchedEffect(session, kind, id) {
        if (id > 0) {
            try {
                scores = Api(session).discoverRatings(kind, id)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Keep the scores already supplied by search when offline.
            }
        }
    }
    val labels = listOfNotNull(
        (scores?.tmdbRating?.takeIf { it > 0 } ?: tmdb).takeIf { it > 0 }?.let { "TMDb %.1f/10".format(it) },
        (scores?.imdbRating?.takeIf { it > 0 } ?: imdb).takeIf { it > 0 }?.let { "IMDb %.1f/10".format(it) },
        (scores?.rottenTomatoesRating?.takeIf { it > 0 } ?: tomatoes).takeIf { it > 0 }?.let { "Rotten Tomatoes $it%" },
        scores?.metacriticRating?.takeIf { it > 0 }?.let { "Metacritic $it/100" },
    )
    if (labels.isNotEmpty()) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            labels.chunked(2).forEach { pair ->
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    pair.forEach { label ->
                        Text(label, color = TextColor, fontSize = 13.sp, fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.weight(1f).clip(RoundedCornerShape(8.dp)).background(Surface2).padding(10.dp))
                    }
                }
            }
        }
    }
}

@Composable
private fun RecentBrowse(
    visible: List<RequestSearchHit>,
    selection: CaramelFilter,
    busy: Boolean,
    failed: Boolean,
    requests: Map<String, MediaRequest>,
    card: @Composable (RequestSearchHit) -> Unit,
    onRequests: () -> Unit,
    onRefresh: () -> Unit,
    onForYou: () -> Unit,
) {
    val active = requests.values.filter { it.isActive }
    val focus = active.firstOrNull { it.isInFlight } ?: active.firstOrNull()
    LazyColumn(
        state = key(selection) { rememberLazyListState() },
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (focus != null) item {
            Column(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp))
                    .background(Surface2).clickable(onClick = onRequests).padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Your requests · ${active.size}", color = Muted, fontSize = 12.sp, modifier = Modifier.weight(1f))
                    Text("View queue  ›", color = Accent, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                }
                Text(focus.title, color = TextColor, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                RequestStatusBadge(focus.displayStage, focus.progress)
                if ((focus.status == "downloading" || focus.status == "copying") && focus.progress > 0) {
                    LinearProgressIndicator(progress = { (focus.progress / 100).toFloat().coerceIn(0f, 1f) },
                        modifier = Modifier.fillMaxWidth(), color = Teal, trackColor = Line)
                }
            }
        }
        if (busy) item { LinearProgressIndicator(Modifier.fillMaxWidth(), color = Accent) }
        if (visible.isNotEmpty()) item {
            Column {
                Text("Recently available", fontSize = 23.sp, fontWeight = FontWeight.Bold, color = TextColor)
                Text("Uploads from the last 7 days outside your library. Tap a poster for details.", color = Muted, fontSize = 13.sp)
            }
        }
        items(visible, key = { it.mediaKey }) { hit -> card(hit) }
        if (failed || (!busy && visible.isEmpty())) item {
            if (!failed && selection.active) NoMatchingTitles()
            else Column(verticalArrangement = Arrangement.spacedBy(9.dp)) {
                Text(if (failed) "Recent releases unavailable" else "Find your next watch", color = TextColor, fontSize = 19.sp, fontWeight = FontWeight.Bold)
                Text("Search by title above or explore your recommendations.", color = Muted, fontSize = 14.sp)
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    DiscoverAction("For you", Icons.Default.PlayArrow, true, onForYou)
                    if (failed) DiscoverAction("Retry", Icons.Default.Refresh, onClick = onRefresh)
                }
            }
        }
    }
}

@Composable
private fun RequestSearchContent(
    genre: String?,
    onGenre: (String?) -> Unit,
    filters: TitleFilters,
    metadata: CaramelMetadata,
    session: Session,
    query: String,
    onQuery: (String) -> Unit,
    kind: String,
    onKind: (String) -> Unit,
    hits: List<RequestSearchHit>,
    loading: Boolean,
    error: String,
    requestByMediaKey: Map<String, MediaRequest>,
    submittingKeys: Set<String>,
    recentVersion: Int,
    onRequests: () -> Unit,
    onRefresh: () -> Unit,
    onForYou: () -> Unit,
    onOpenHit: (RequestSearchHit, Boolean) -> Unit,
) {
    val api = remember(session) { Api(session) }
    val context = LocalContext.current
    val keyboard = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
    var names by remember(api) { mutableStateOf<Map<String, Map<Int, String>>?>(null) }
    LaunchedEffect(api, recentVersion) {
        names = api.searchGenres(context)
    }
    val choices = remember(names) { genreChoices(names.orEmpty()) }
    val selected = choices.firstOrNull { it.name == genre }
    val suggestions = choices.suggestions(query, kind)
    fun chooseGenre(choice: GenreChoice) {
        keyboard?.hide()
        onGenre(choice.name)
    }
    fun edit(text: String) {
        if (!genre.isNullOrEmpty()) onGenre("")
        onQuery(text)
    }
    var recent by remember(session) { mutableStateOf<List<RequestSearchHit>>(emptyList()) }
    var loadingRecent by remember { mutableStateOf(true) }
    var recentFailed by remember { mutableStateOf(false) }
    LaunchedEffect(session, recentVersion) {
        loadingRecent = true
        recentFailed = false
        try {
            recent = api.recentTitles()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            recentFailed = true
        } finally {
            loadingRecent = false
        }
    }
    val card: @Composable (RequestSearchHit) -> Unit = { hit ->
        val live = requestByMediaKey[hit.mediaKey]
        RequestSearchRow(
            metadata = metadata,
            session = session,
            hit = hit,
            status = live?.displayStage ?: hit.requestStatus,
            progress = live?.progress ?: 0.0,
            submitting = hit.mediaKey in submittingKeys,
            onRequest = { onOpenHit(hit, true) },
            onOpen = { onOpenHit(hit, false) },
        )
    }
    Column(Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                PopTextField(query, ::edit, if (genre == null) "Search titles or genres" else "Search genres", Modifier.weight(1f))
                if (query.isNotEmpty()) androidx.compose.material3.IconButton(onClick = { edit("") }) {
                    Icon(Icons.Default.Close, contentDescription = "Clear search", tint = Muted)
                }
            }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                listOf("all" to "All", "movie" to "Movies", "tv" to "TV shows").forEach { (value, label) ->
                    if (selected == null || selected.supports(value)) {
                        DiscoverPill(label, kind == value, small = true) { if (kind != value) onKind(value) }
                    }
                }
                DiscoverPill("Genres", genre != null, small = true) {
                    onGenre(if (genre == null) "" else null)
                }
            }
            if (genre == null && query.isNotBlank() && suggestions.isNotEmpty()) {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    items(suggestions, key = { it.name }) { choice ->
                        DiscoverPill("Genre · ${choice.name}", false) { chooseGenre(choice) }
                    }
                }
            }
        }
        Spacer(Modifier.height(10.dp))

        if (genre != null) {
            when {
                names == null -> LinearProgressIndicator(Modifier.fillMaxWidth(), color = Accent)
                choices.isEmpty() -> DiscoverNotice("Genres unavailable", "Refresh Caramel to try again, or switch to title search.")
                selected != null -> GenreResults(api, selected, kind, names.orEmpty(), recentVersion, filters, card)
                else -> {
                    filters.searchResults(emptyList())
                    if (suggestions.isEmpty()) DiscoverNotice("No matching genres", "Try another name or change the format.")
                    else Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).imePadding().padding(horizontal = 16.dp)) {
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            suggestions.forEach { choice ->
                                DiscoverPill(choice.name, false) { chooseGenre(choice) }
                            }
                        }
                    }
                }
            }
            return@Column
        }
        val candidates = if (query.isBlank()) recent.filter { kind == "all" || kind == it.kind } else hits
        val visible = filters.searchResults(candidates)
        when {
            query.isBlank() -> RecentBrowse(visible, filters.selection, loadingRecent, recentFailed, requestByMediaKey,
                card, onRequests, onRefresh, onForYou)
            query.trim().length < 2 -> DiscoverNotice("Keep typing", "Enter at least two characters to search.")
            loading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(26.dp))
            }
            error.isNotBlank() -> DiscoverNotice("Search failed", error)
            hits.isEmpty() -> DiscoverNotice("No matches for \"${query.trim()}\"", "Try another spelling or switch between Movies and TV Shows.")
            visible.isEmpty() -> NoMatchingTitles()
            else -> LazyColumn(
                state = key(filters.selection) { rememberLazyListState() },
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                items(visible, key = { it.mediaKey }) { hit -> card(hit) }
            }
        }
    }
}

@Composable
private fun GenreResults(
    api: Api,
    genre: GenreChoice,
    kind: String,
    names: Map<String, Map<Int, String>>,
    refresh: Int,
    filters: TitleFilters,
    card: @Composable (RequestSearchHit) -> Unit,
) {
    // Keep each format's pages when switching tabs. Only an explicit load or
    // refresh fetches more results once the first page is available.
    val pages = remember(api, genre, refresh) { androidx.compose.runtime.mutableStateMapOf<String, List<GenrePage>>() }
    val formats = genre.ids.keys.filter { kind == "all" || kind == it }
    var page by remember(genre, kind, refresh) { mutableStateOf(1) }
    var attempt by remember(genre, kind) { mutableStateOf(0) }
    var loading by remember(genre, kind) { mutableStateOf(true) }
    var failed by remember(genre, kind) { mutableStateOf(false) }
    LaunchedEffect(api, genre, kind, page, refresh, attempt) {
        loading = true
        failed = false
        try {
            for (format in formats) {
                val loaded = pages[format].orEmpty()
                if (loaded.size >= page || loaded.lastOrNull()?.hasMore == false) continue
                pages[format] = loaded + api.genrePage(genre, format, loaded.size + 1, names[format].orEmpty())
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            failed = true
        } finally {
            loading = false
        }
    }
    val rows = formats.map { format -> pages[format].orEmpty().flatMap { it.hits } }
    val hits = (0 until (rows.maxOfOrNull { it.size } ?: 0)).flatMap { i -> rows.mapNotNull { it.getOrNull(i) } }
        .distinctBy { it.mediaKey }
    val visible = filters.searchResults(hits)
    val nextPage = formats.mapNotNull { format ->
        pages[format]?.takeIf { it.lastOrNull()?.hasMore == true }?.let { it.size + 1 }
    }.minOrNull()
    LazyColumn(
        state = key(genre, kind, filters.selection) { rememberLazyListState() },
        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        items(visible, key = { it.mediaKey }) { hit -> card(hit) }
        if (visible.isEmpty() && !loading && !failed) item {
            Text(if (hits.isEmpty()) "No titles found." else "No matches in the loaded titles.", color = Muted)
        }
        item {
            when {
                loading -> LinearProgressIndicator(Modifier.fillMaxWidth(), color = Accent)
                failed -> DiscoverPill("Couldn’t load titles · Retry", false) { attempt++ }
                nextPage != null -> DiscoverPill("Load more", true) { page = nextPage }
            }
        }
    }
}

@Composable
private fun CaramelSynopsis(text: String, lines: Int = 3) {
    if (text.isBlank()) return
    var expanded by rememberSaveable(text) { mutableStateOf(false) }
    var clipped by remember(text) { mutableStateOf(false) }
    val action = if (expanded) "Show less" else "Read more"
    Column(
        Modifier.fillMaxWidth().animateContentSize().then(
            if (expanded || clipped) Modifier.clickable(onClickLabel = action) { expanded = !expanded }
            else Modifier
        ),
    ) {
        Text(
            text, color = TextColor.copy(alpha = .85f), fontSize = 14.sp, lineHeight = 20.sp,
            maxLines = if (expanded) Int.MAX_VALUE else lines, overflow = TextOverflow.Ellipsis,
            onTextLayout = { if (!expanded) clipped = it.hasVisualOverflow },
        )
        if (clipped || expanded) {
            Text(action, color = Accent, fontSize = 13.sp, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(top = 4.dp, bottom = 2.dp))
        }
    }
}

@Composable
private fun CaramelTitle(title: String, subtitle: String, facts: CaramelFacts, score: String = "") {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(title, color = TextColor, fontSize = 18.sp, lineHeight = 22.sp, fontWeight = FontWeight.Bold)
        val meta = listOf(subtitle, facts.runtime.takeIf { it > 0 }?.let { "$it min" }.orEmpty())
            .filter { it.isNotBlank() }.joinToString(" · ")
        if (meta.isNotBlank()) Text(meta, color = Muted, fontSize = 13.sp, lineHeight = 17.sp)
        if (facts.genres.isNotBlank()) Text(facts.genres, color = Teal, fontSize = 13.sp, lineHeight = 17.sp, fontWeight = FontWeight.Medium)
        if (facts.countries.isNotBlank()) Text(facts.countries, color = TextColor.copy(alpha = .8f), fontSize = 13.sp, lineHeight = 17.sp)
        if (score.isNotBlank()) Text(score, color = Gold, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
private fun CaramelCard(
    session: Session, poster: String, title: String, subtitle: String, facts: CaramelFacts,
    score: String, overview: String, onOpen: (() -> Unit)? = null, reason: String = "",
    openLabel: String = "Open details",
    status: @Composable () -> Unit = {},
    extra: @Composable () -> Unit = {},
    actions: @Composable () -> Unit,
) {
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(Surface1)
            .border(1.dp, Line.copy(alpha = .6f), RoundedCornerShape(16.dp)).padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        val open = if (onOpen == null) Modifier else Modifier.clickable(onClickLabel = openLabel, onClick = onOpen)
        Row(Modifier.fillMaxWidth().then(open),
            horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            PosterImage(session, poster, Modifier.width(88.dp))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                CaramelTitle(title, subtitle, facts, score.ifBlank { facts.scoreLabel })
                status()
                if (reason.isNotBlank()) Text(reason, color = Muted, fontSize = 12.sp, lineHeight = 16.sp)
            }
        }
        extra()
        CaramelSynopsis(overview)
        FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp)) { actions() }
    }
}

@Composable
private fun SearchHitCard(
    metadata: CaramelMetadata,
    session: Session,
    hit: RequestSearchHit,
    onOpen: () -> Unit,
    openLabel: String = "Open details",
    actions: @Composable () -> Unit,
) {
    val details = metadata.facts(hit.kind, hit.tmdbId)
    val facts = if (details.genres.isBlank()) details.copy(genres = hit.genres) else details
    val subtitle = listOfNotNull(
        if (hit.kind == "tv") "TV" else "Movie",
        (hit.year.takeIf { it > 0 } ?: facts.year).takeIf { it > 0 }?.toString(),
    ).joinToString(" · ")
    CaramelCard(session, hit.posterUrl, hit.title, subtitle, facts,
        hit.rating.takeIf { it > 0 }?.let { "TMDb %.1f".format(it) }.orEmpty(),
        facts.overview.ifBlank { hit.overview }, onOpen, openLabel = openLabel, actions = actions)
}

@Composable
private fun RequestSearchRow(
    metadata: CaramelMetadata,
    session: Session,
    hit: RequestSearchHit,
    status: String,
    progress: Double,
    submitting: Boolean,
    onRequest: () -> Unit,
    onOpen: () -> Unit,
) {
    SearchHitCard(metadata, session, hit, onOpen) {
        if (hit.inLibrary) {
            val libLabel = if (hit.kind == "tv" && hit.librarySeasons.isNotEmpty()) {
                "In Library (${formatSeasonsCompact(hit.librarySeasons)})"
            } else {
                "In Library"
            }
            StatusPill(libLabel, Teal)
            if (hit.kind == "tv" && status in setOf("", "available", "declined", "failed")) {
                DiscoverAction(
                    if (submitting) "Sending…" else "Seasons & episodes",
                    Icons.Default.Add,
                    primary = false,
                    onClick = { if (!submitting) onRequest() },
                )
            }
        } else if (status.isNotBlank() && status != "declined" && status != "failed") {
            RequestStatusBadge(status, progress)
        } else {
            DiscoverAction(
                if (submitting) "Sending…" else "Check availability",
                Icons.Default.Search,
                primary = true,
                onClick = { if (!submitting) onRequest() },
            )
        }
    }
}

@Composable
internal fun RequestsListContent(
    session: Session,
    requests: List<MediaRequest>,
    filter: String,
    onFilter: (String) -> Unit,
    loading: Boolean,
    error: String,
    onCancel: (MediaRequest) -> Unit,
    onApprove: (MediaRequest) -> Unit,
    onDecline: (MediaRequest) -> Unit,
    moderation: Boolean = false,
    titleFilters: TitleFilters? = null,
    metadata: CaramelMetadata = remember(session) { CaramelMetadata(session) },
) {
    val candidates = remember(requests, filter, session.userId) {
        when (filter) {
            "pending" -> requests.filter { it.status == "pending" }
            "active" -> requests.filter { it.isActive }
            "mine" -> requests.filter { it.userId == session.userId }
            else -> requests
        }
    }

    Column(Modifier.fillMaxSize()) {
        Row(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 10.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (moderation) DiscoverPill("Pending", filter == "pending", small = true) { onFilter("pending") }
            DiscoverPill("Active", filter == "active", small = true) { onFilter("active") }
            DiscoverPill("All (${requests.size})", filter == "all", small = true) { onFilter("all") }
            if (session.isAdmin && !moderation) {
                DiscoverPill("Mine", filter == "mine", small = true) { onFilter("mine") }
            }
        }

        val visible = titleFilters?.applyTo(candidates) {
            metadata.cachedGenres(it.kind, it.tmdbId) to (it.status == "available")
        } ?: candidates
        when {
            loading && requests.isEmpty() -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(26.dp))
            }
            error.isNotBlank() -> DiscoverNotice("Could not load requests", error)
            visible.isEmpty() && candidates.isNotEmpty() -> NoMatchingTitles()
            visible.isEmpty() && filter == "pending" -> DiscoverNotice("All caught up", "No requests are waiting for approval.")
            visible.isEmpty() -> DiscoverNotice(
                if (filter == "active") "No active requests" else "No requests yet",
                "Open Search to find movies and TV shows to request.",
            )
            else -> LazyColumn(
                state = key(filter, titleFilters?.selection) { rememberLazyListState() },
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                items(visible, key = { it.id }) { req ->
                    RequestCard(
                        metadata = metadata,
                        session = session,
                        req = req,
                        moderation = moderation,
                        onCancel = { onCancel(req) },
                        onApprove = { onApprove(req) },
                        onDecline = { onDecline(req) },
                    )
                }
            }
        }
    }
}

@Composable
private fun RequestCard(
    metadata: CaramelMetadata,
    session: Session,
    req: MediaRequest,
    moderation: Boolean,
    onCancel: () -> Unit,
    onApprove: () -> Unit,
    onDecline: () -> Unit,
) {
    val facts = metadata.facts(req.kind, req.tmdbId)
    val subtitle = buildList {
        add(if (req.kind == "tv") "TV" else "Movie")
        (req.year.takeIf { it > 0 } ?: facts.year).takeIf { it > 0 }?.let { add(it.toString()) }
        if (req.episode > 0 && req.seasons.size == 1) add(TvTarget(req.seasons.first(), req.episode).label)
        else if (req.seasons.isNotEmpty()) add(formatSeasonsCompact(req.seasons))
    }.joinToString(" · ")
    CaramelCard(
        session, req.posterUrl, req.title, subtitle, facts, score = "",
        overview = facts.overview.ifBlank { req.overview },
        reason = if (session.isAdmin && req.username.isNotBlank()) "Requested by ${req.username}" else "",
        status = { RequestStatusBadge(req.displayStage, req.progress) },
        extra = {
            if (req.statusMessage.isNotBlank()) {
                Text(
                    req.statusMessage,
                    color = if (req.status == "failed") ErrorRed else TextColor.copy(alpha = .78f),
                    fontSize = 12.sp,
                    lineHeight = 17.sp,
                )
            }

            if (req.status == "downloading" || req.status == "copying") {
                val frac = (req.progress / 100.0).toFloat().coerceIn(0f, 1f)
                LinearProgressIndicator(
                    progress = { frac },
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 2.dp)
                        .height(4.dp)
                        .clip(RoundedCornerShape(99.dp)),
                    color = if (req.status == "copying") Teal else Accent,
                    trackColor = Surface3,
                )
            } else if (req.status == "searching" || req.status == "importing") {
                LinearProgressIndicator(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 2.dp)
                        .height(4.dp)
                        .clip(RoundedCornerShape(99.dp)),
                    color = Teal,
                    trackColor = Surface3,
                )
            }

            if (req.note.isNotBlank()) {
                Text("\"${req.note}\"", color = Muted, fontSize = 13.sp, lineHeight = 18.sp)
            }
        },
    ) {
        if (moderation && session.isAdmin && req.kind == "tv" && req.tmdbId > 0) {
            var expanded by remember(req.id) { mutableStateOf(false) }
            if (expanded) PhoneMonitor(session, req.tmdbId, req.title)
            else DiscoverAction("Monitoring", Icons.Default.Bookmark) { expanded = true }
        }
        if (session.isAdmin && req.status == "pending") {
            DiscoverAction("Approve", Icons.Default.Check, primary = true, onClick = onApprove)
            DiscoverAction("Decline", Icons.Default.Close, onClick = onDecline)
        } else if (session.isAdmin || req.userId == session.userId) {
            DiscoverAction(
                if (req.status in setOf("available", "failed", "declined")) "Remove" else "Cancel",
                Icons.Default.Close,
                onClick = onCancel,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun RequestConfirmSheet(
    metadata: CaramelMetadata,
    session: Session,
    draft: RequestDraft,
    existingRequest: MediaRequest?,
    onSubmit: (part: TvTarget?, note: String) -> Unit,
    onDismiss: () -> Unit,
) {
    val facts = metadata.facts(draft.kind, draft.tmdbId, immediate = true)
    var target by remember(draft) { mutableStateOf<TvTarget?>(null) }
    val tv = draft.kind == "tv"
    var noteText by remember(draft) { mutableStateOf("") }

    val alreadyRequested = existingRequest?.isActive ?: (draft.status !in setOf("", "failed", "declined") && !(tv && draft.status == "available"))
    var attempt by remember(draft) { mutableStateOf(if (tv || draft.checkRequested) 1 else 0) }
    var guide by remember(draft) { mutableStateOf<ReleaseAvailability?>(null) }
    var manualEntry by remember(draft) { mutableStateOf(false) }
    val selection = target.takeUnless { manualEntry }
    var result by remember(draft, selection, attempt) { mutableStateOf<ReleaseAvailability?>(null) }
    LaunchedEffect(draft, attempt, alreadyRequested, selection) {
        if (alreadyRequested || attempt == 0) return@LaunchedEffect
        val next = if (tv && selection == null && guide?.state == "guide") guide else try {
            Api(session).availability(draft.kind, draft.tmdbId, selection)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            ReleaseAvailability("unreachable", "Couldn’t load availability. You can still send a request.", null)
        }
        if (tv && selection == null) guide = next
        result = next
    }
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Surface1,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(
            Modifier.fillMaxWidth().imePadding().verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Box(Modifier.width(88.dp)) {
                    PosterImage(session, draft.posterUrl, Modifier.fillMaxWidth())
                }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    val subtitle = listOfNotNull(
                        if (tv) "TV show" else "Movie",
                        (draft.year.takeIf { it > 0 } ?: facts.year).takeIf { it > 0 }?.toString(),
                    ).joinToString(" · ")
                    CaramelTitle(draft.title, subtitle, facts)
                    TrailerAction(session, draft.kind, draft.tmdbId, draft.title, draft.year)
                    if (draft.librarySeasons.isNotEmpty()) {
                        Text(
                            "In library: ${formatSeasonsCompact(draft.librarySeasons)}",
                            color = Teal,
                            fontSize = 12.sp,
                        )
                    }
                    if (existingRequest != null && existingRequest.isActive) {
                        RequestStatusBadge(existingRequest.displayStage, existingRequest.progress)
                    }
                }
            }

            DiscoverRatings(session, draft.kind, draft.tmdbId, draft.rating, draft.imdbRating, draft.rottenTomatoes)
            CaramelSynopsis(facts.overview.ifBlank { draft.overview }, lines = 5)

            if (!alreadyRequested) {
                val check = result
                if (attempt == 0) {
                    DiscoverAction(if (tv) "See seasons & episodes" else "Check availability", Icons.Default.Search, primary = true, onClick = { attempt++ })
                } else Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(Surface2).padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(7.dp)) {
                    if (check == null) {
                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth(), color = Accent)
                        Text(if (tv && selection == null) "Loading seasons…" else "Checking availability…", color = TextColor, fontWeight = FontWeight.SemiBold)
                        Text("Nothing has been requested yet.", color = Muted, fontSize = 13.sp)
                    } else {
                        Text(check.message, color = if (check.state == "available") Teal else TextColor, fontSize = 15.sp, fontWeight = FontWeight.SemiBold)
                        check.autoApprove?.let { auto ->
                            Text(if (auto) "Requests are approved automatically." else "An admin will review your request.", color = Muted, fontSize = 13.sp)
                        }
                        if (check.state in listOf("unreachable", "busy", "guide_error")) {
                            DiscoverAction("Retry check", Icons.Default.Refresh, onClick = { result = null; attempt++ })
                        }
                    }
                }
                if (tv) {
                    PhoneTvPicker(guide?.options.orEmpty(), target) { part, manual ->
                        manualEntry = manual
                        target = part
                    }
                }
                PopTextField(noteText, { noteText = it }, "Note (optional)")
                val label = if (tv) target?.let { "Request ${it.label}" } ?: "Choose a season or episode" else when (check?.state) {
                    null -> if (attempt == 0) "Send request" else "Request without waiting"
                    "missing", "filtered" -> "Request for later"
                    "available" -> "Send request"
                    else -> "Request anyway"
                }
                androidx.compose.material3.Button(
                    onClick = { onSubmit(target, noteText.trim()) },
                    enabled = !tv || (target != null && (manualEntry || check != null)),
                    colors = androidx.compose.material3.ButtonDefaults.buttonColors(containerColor = Accent, contentColor = Color.Black),
                    modifier = Modifier.fillMaxWidth().height(50.dp),
                ) { Text(label, fontWeight = FontWeight.SemiBold) }
            } else {
                Text("Already requested", color = Teal, fontWeight = FontWeight.SemiBold)
            }
            if (tv && session.isAdmin) PhoneMonitor(session, draft.tmdbId, draft.title)
            DiscoverAction("Close", Icons.Default.Close, onClick = onDismiss)
        }
    }
}

@Composable
private fun PhoneTvPicker(options: List<TvTarget>, target: TvTarget?, choose: (TvTarget?, Boolean) -> Unit) {
    val groups = remember(options) { options.groupBy { it.season } }
    var season by remember(groups.isEmpty()) { mutableStateOf(groups.keys.firstOrNull()) }
    var manual by remember { mutableStateOf(false) }
    var input by remember { mutableStateOf("") }
    if (groups.isNotEmpty()) {
        Text("Seasons and episodes", color = TextColor, fontWeight = FontWeight.SemiBold)
        LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            items(groups.keys.toList(), key = { it }) { number ->
                DiscoverPill("Season $number", number == season && !manual) {
                    manual = false
                    season = number
                    choose(null, manual)
                }
            }
        }
        if (!manual) {
            val choices = groups[season].orEmpty()
            androidx.compose.runtime.key(season) {
                LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    items(choices) { option ->
                        if (option.owned) StatusPill(option.description, Teal)
                        else DiscoverAction(option.description, if (target?.label == option.label) Icons.Default.Check else Icons.Default.Add,
                            primary = target?.label == option.label, onClick = { choose(option, false) })
                    }
                }
            }
        }
    }
    if (manual) {
        PopTextField(input, { input = it; choose(TvTarget.parse(it), true) }, "Season or episode, e.g. 2 or S02E03")
        Text("Wait for this exact pack or episode if it’s unavailable.", color = Muted, fontSize = 13.sp)
    } else {
        DiscoverAction("Enter a season or episode for later", Icons.Default.Add) {
            manual = true
            input = ""
            choose(null, manual)
        }
    }
}

@Composable
private fun PhoneMonitor(session: Session, tmdbId: Int, title: String) {
    val api = remember(session) { Api(session) }
    var enabled by remember(tmdbId) { mutableStateOf<Boolean?>(null) }
    var confirm by remember(tmdbId) { mutableStateOf(false) }
    var saving by remember(tmdbId) { mutableStateOf(false) }
    var failed by remember(tmdbId) { mutableStateOf(false) }
    var retry by remember(tmdbId) { mutableStateOf(0) }
    LaunchedEffect(tmdbId, retry, saving) {
        failed = false
        try {
            enabled = if (saving) api.setMonitoring(tmdbId, title, enabled != true)
                else api.monitoring(tmdbId)
            confirm = false
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            failed = true
            enabled = null
        } finally {
            saving = false
        }
    }
    when {
        failed -> DiscoverAction("Monitoring unavailable · Retry", Icons.Default.Refresh) { retry++ }
        saving -> Text("Saving…", color = Muted)
        enabled == null -> Text("Checking monitoring…", color = Muted)
        confirm -> {
            Text(if (enabled == true) "Stop automatically downloading new episodes for everyone?"
                else "Automatically download new episodes for everyone. With no episodes in the library, this includes uploads from the last 14 days.",
                color = TextColor, fontSize = 14.sp)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                DiscoverAction("Cancel", Icons.Default.Close) { confirm = false }
                DiscoverAction("Confirm", Icons.Default.Check, primary = true) { saving = true }
            }
        }
        else -> DiscoverAction(if (enabled == true) "Monitoring · Stop" else "Monitor new episodes", Icons.Default.Bookmark,
            primary = enabled == true, onClick = { confirm = true })
    }
}

// A synopsis before you decide you want it — the thing a row has no room for.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun DiscoverSheet(
    metadata: CaramelMetadata,
    session: Session,
    entry: TraktEntry,
    wanted: Boolean,
    canRequest: Boolean,
    requestStatus: String,
    onLibrary: () -> Unit,
    onRequest: () -> Unit,
    onWant: () -> Unit,
    onHide: () -> Unit,
    onDismiss: () -> Unit,
) {
    val facts = entry.facts(metadata, immediate = true)
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = Surface1,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, bottom = 28.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Box(Modifier.width(96.dp)) {
                    PosterImage(session, entry.posterUrl, Modifier.fillMaxWidth())
                }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    CaramelTitle(entry.displayTitle, discoverDetail(entry, facts.year), facts)
                    if (entry.reason.isNotBlank()) Text(entry.reason, color = Muted, fontSize = 13.sp)
                    TrailerAction(session, entry.requestKind, if (entry.kind == "episode") entry.showTmdbId else entry.tmdbId, entry.displayTitle, entry.year)

                }
            }
            if (entry.kind != "episode") {
                DiscoverRatings(session, entry.requestKind, entry.tmdbId, entry.rating, entry.imdbRating, entry.rottenTomatoes)
            } else {
                entry.scoreLabel?.let { Text(it, color = Teal, fontSize = 13.sp) }
            }
            Text(
                facts.overview.ifBlank { "No description available." },
                color = TextColor.copy(alpha = .82f),
                fontSize = 14.sp,
                lineHeight = 20.sp,
            )
            FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (entry.libraryId.isNotBlank()) DiscoverAction("Open in library", Icons.Default.PlayArrow, primary = true, onClick = onLibrary)
                if (canRequest) {
                    if (requestStatus.isNotBlank() && requestStatus != "declined" && requestStatus != "failed") {
                        RequestStatusBadge(requestStatus, 0.0)
                    } else {
                        DiscoverAction("Check availability", Icons.Default.Search, primary = true, onClick = onRequest)
                    }
                }
                DiscoverAction(
                    if (wanted) "Saved" else "Save",
                    if (wanted) Icons.Default.Bookmark else Icons.Default.BookmarkBorder,
                    primary = false,
                    onClick = onWant,
                )
                DiscoverAction("Not for me", Icons.Default.VisibilityOff, onClick = onHide)
            }
        }
    }
}

@Composable
private fun DiscoverRow(
    metadata: CaramelMetadata,
    session: Session,
    entry: TraktEntry,
    wanted: Boolean,
    showHide: Boolean,
    canRequest: Boolean,
    requestStatus: String,
    requestProgress: Double,
    submitting: Boolean,
    onLibrary: () -> Unit,
    onRequest: () -> Unit,
    onWant: () -> Unit,
    onHide: () -> Unit,
    onOpen: (TraktEntry) -> Unit,
    onArrived: (PopItem) -> Unit,
) {
    val arrived = entry.item
    val facts = entry.facts(metadata)
    val poster = if (arrived != null) imageUrl(session, arrived.id, arrived.posterMtimeUnix, width = ArtworkCard) else entry.posterUrl
    val score = listOfNotNull(entry.scoreLabel, entry.rottenTomatoes.takeIf { it > 0 }?.let { "RT $it%" }).joinToString(" · ")
    CaramelCard(session, poster, entry.displayTitle, discoverDetail(entry, facts.year), facts,
        score, facts.overview, { if (arrived != null) onArrived(arrived) else onOpen(entry) },
        entry.reason.takeUnless { it == "Trending this week" }.orEmpty()) {
        if (arrived != null) {
            DiscoverAction("Watch", Icons.Default.PlayArrow, primary = true) { onArrived(arrived) }
        } else {
            if (entry.libraryId.isNotBlank()) DiscoverAction("Open in library", Icons.Default.PlayArrow, primary = true, onClick = onLibrary)
            if (canRequest) {
                if (requestStatus.isNotBlank() && requestStatus != "declined" && requestStatus != "failed") {
                    RequestStatusBadge(requestStatus, requestProgress)
                } else {
                    DiscoverAction(
                        if (submitting) "Sending…" else "Check availability",
                        Icons.Default.Search,
                        primary = true,
                        onClick = { if (!submitting) onRequest() },
                    )
                }
            }
            DiscoverAction(
                if (wanted) "Saved" else "Save",
                if (wanted) Icons.Default.Bookmark else Icons.Default.BookmarkBorder,
                primary = false,
                onClick = onWant,
            )
            if (showHide) {
                DiscoverAction("Hide", Icons.Default.VisibilityOff, onClick = onHide)
            }
        }
    }
}

@Composable
private fun RequestStatusBadge(status: String, progress: Double) {
    val (label, color) = when (status.lowercase()) {
        "pending" -> "Pending" to Gold
        "upcoming" -> "Upcoming" to Gold
        "approved" -> "Approved" to Teal
        "searching" -> "Searching" to Teal
        "downloading" -> (if (progress > 0) "Downloading ${progress.toInt()}%" else "Downloading") to Accent
        "copying", "transcoding", "staging", "ocr", "analyzing", "queued" -> {
            val stage = when (status) {
                "ocr" -> "Subtitle OCR"
                "queued" -> "Queued for transcoding"
                else -> status.replaceFirstChar { it.uppercase() }
            }
            (if (progress > 0) "$stage ${progress.toInt()}%" else stage) to Teal
        }
        "importing" -> "Importing" to Teal
        "available" -> "Available" to Teal
        "declined" -> "Declined" to ErrorRed
        "failed" -> "Failed" to ErrorRed
        else -> status.replaceFirstChar { it.uppercase() } to Muted
    }
    StatusPill(label, color)
}

@Composable
private fun StatusPill(label: String, color: Color) {
    Box(
        Modifier
            .clip(RoundedCornerShape(8.dp))
            .background(color.copy(alpha = .16f))
            .border(1.dp, color.copy(alpha = .5f), RoundedCornerShape(8.dp))
            .padding(horizontal = 9.dp, vertical = 5.dp),
    ) {
        Text(label, color = color, fontSize = 11.5.sp, fontWeight = FontWeight.Bold, maxLines = 1)
    }
}

@Composable
internal fun DiscoverPill(label: String, selected: Boolean, small: Boolean = false, onClick: () -> Unit) {
    Box(
        Modifier
            .clip(RoundedCornerShape(99.dp))
            .background(if (selected) Accent.copy(alpha = .16f) else Surface1)
            .border(1.dp, if (selected) Accent.copy(alpha = .7f) else Line.copy(alpha = .5f), RoundedCornerShape(99.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = if (small) 12.dp else 14.dp, vertical = if (small) 6.dp else 8.dp),
    ) {
        Text(
            label,
            color = if (selected) TextColor else Muted,
            fontSize = if (small) 12.sp else 13.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
        )
    }
}

@Composable
private fun TrailerAction(session: Session, kind: String, id: Int, title: String, year: Int) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    DiscoverAction("Trailer", Icons.Default.PlayCircleOutline) {
        dev.popcorn.api.openTrailer(context, scope, session.server, session.token, kind, id.toString(),
            title, year, session.metadataLanguage.startsWith("de"))
    }
}

@Composable
private fun DiscoverAction(label: String, icon: ImageVector, primary: Boolean = false, onClick: () -> Unit) {
    Row(
        Modifier
            .clip(RoundedCornerShape(9.dp))
            .background(if (primary) Accent.copy(alpha = .18f) else Color.Transparent)
            .border(1.dp, if (primary) Accent.copy(alpha = .55f) else Line.copy(alpha = .6f), RoundedCornerShape(9.dp))
            .clickable(onClick = onClick)
            .heightIn(min = 40.dp).padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(icon, contentDescription = null, tint = if (primary) Accent else Muted, modifier = Modifier.size(15.dp))
        Text(label, color = if (primary) TextColor else Muted, fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
    }
}

@Composable
private fun NoMatchingTitles() = DiscoverNotice("No matching titles", "Change or clear the filters to see more titles.")

@Composable
private fun DiscoverNotice(title: String, body: String) {
    Column(
        Modifier.fillMaxSize().padding(horizontal = 28.dp, vertical = 40.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(title, color = TextColor, fontSize = 16.sp, fontWeight = FontWeight.Bold)
        Text(body, color = Muted, fontSize = 13.5.sp, lineHeight = 19.sp)
    }
}

private fun emptyTitle(chip: DiscoverChip, upcomingTab: String): String = when (chip) {
    DiscoverChip.Trending -> "No trending titles"
    DiscoverChip.History -> "No plays yet"
    DiscoverChip.Mixer -> "No new suggestions"
    DiscoverChip.ForYou -> "No suggestions right now"
    DiscoverChip.Wanted -> "No saved titles yet"
    DiscoverChip.Upcoming -> if (upcomingTab == "recs") "No upcoming picks right now" else "Nothing airing soon"
    DiscoverChip.Search -> "Search TMDb"
    DiscoverChip.Requests -> "No requests"
}

private fun emptyBody(chip: DiscoverChip, upcomingTab: String): String = when (chip) {
    DiscoverChip.Trending -> "Refresh to try again."
    DiscoverChip.History -> "Your recent Caramel viewing history will appear here."
    DiscoverChip.Mixer -> "Try another combination of movies."
    DiscoverChip.ForYou -> "Recommendations use your Caramel history, ratings, saved titles and genre preferences."
    DiscoverChip.Wanted -> "Save titles in Caramel to find them here."
    DiscoverChip.Upcoming -> if (upcomingTab == "recs") {
        "Upcoming movies and shows tailored to your watch history and Trakt watchlist will appear here."
    } else {
        "New episodes of the shows in your library will appear here before they air."
    }
    DiscoverChip.Search -> "Search for any movie or TV show to request it."
    DiscoverChip.Requests -> "Your requested movies and shows will appear here."
}

private fun formatSeasonsCompact(seasons: List<Int>): String {
    if (seasons.isEmpty()) return ""
    val sorted = seasons.distinct().sorted()
    return if (sorted.size == 1) "S${sorted.first()}" else "S${sorted.joinToString(",")}"
}

@Composable
private fun TraktEntry.facts(metadata: CaramelMetadata, immediate: Boolean = false): CaramelFacts {
    val episode = kind == "episode"
    val facts = metadata.facts(requestKind, if (episode) showTmdbId else tmdbId, immediate)
    return facts.copy(
        genres = facts.genres.ifBlank { genres.ifBlank { item?.genres.orEmpty() } },
        countries = facts.countries.ifBlank { item?.countries.orEmpty() },
        overview = if (episode) overview.ifBlank { item?.overview.orEmpty() } else facts.overview.ifBlank { overview },
        runtime = if (episode || runtime > 0) runtime else facts.runtime,
        year = year.takeIf { it > 0 } ?: facts.year,
    )
}

private fun discoverDetail(entry: TraktEntry, year: Int): String {
    val parts = mutableListOf<String>()
    if (entry.kind == "episode" && entry.season > 0) {
        parts.add("S%02dE%02d".format(entry.season, entry.episode))
    } else {
        if (entry.kind == "show" || entry.kind == "tv") parts.add("TV")
        else if (entry.kind == "movie") parts.add("Movie")
        if (year > 0) parts.add(year.toString())
    }
    airsIn(entry.airedAt)?.let { parts.add(it) }
    return parts.joinToString(" · ")
}

private fun freshnessLabel(fetchedAt: String): String? {
    if (fetchedAt.isBlank()) return null
    val at = runCatching { OffsetDateTime.parse(fetchedAt) }.getOrNull() ?: return null
    val minutes = Duration.between(at, OffsetDateTime.now()).toMinutes()
    return when {
        minutes < 2 -> "updated just now"
        minutes < 60 -> "updated $minutes minutes ago"
        minutes < 120 -> "updated an hour ago"
        else -> "updated ${minutes / 60} hours ago"
    }
}

private fun airsIn(airedAt: String): String? {
    if (airedAt.isBlank()) return null
    val parsed = runCatching { OffsetDateTime.parse(airedAt) }.getOrNull()
    if (parsed != null) {
        val days = Duration.between(OffsetDateTime.now(), parsed).toDays()
        return when {
            days < 0 -> "aired ${parsed.format(DateTimeFormatter.ofPattern("d MMM"))}"
            days == 0L -> "today"
            days == 1L -> "tomorrow"
            days < 7 -> "in $days days"
            else -> parsed.format(DateTimeFormatter.ofPattern("d MMM"))
        }
    }
    // Handle YYYY-MM-DD dates (from upcoming-recommendations / anticipated releases)
    val date = runCatching { LocalDate.parse(airedAt.take(10)) }.getOrNull() ?: return null
    val days = java.time.temporal.ChronoUnit.DAYS.between(LocalDate.now(), date)
    return when {
        days < 0 -> date.format(DateTimeFormatter.ofPattern("d MMM yyyy"))
        days == 0L -> "today"
        days == 1L -> "tomorrow"
        days < 14 -> "in $days days"
        else -> date.format(DateTimeFormatter.ofPattern("d MMM yyyy"))
    }
}

@Composable
private fun MovieMixer(
    filters: TitleFilters,
    metadata: CaramelMetadata,
    session: Session,
    movies: List<RequestSearchHit>,
    query: String,
    onQuery: (String) -> Unit,
    change: (List<RequestSearchHit>) -> Unit,
) {
    val term = query.trim()
    var hits by remember(term) { mutableStateOf<List<RequestSearchHit>?>(null) }
    var error by remember(term) { mutableStateOf("") }
    val keyboard = androidx.compose.ui.platform.LocalSoftwareKeyboardController.current
    LaunchedEffect(term) {
        if (term.length < 2) return@LaunchedEffect
        kotlinx.coroutines.delay(300)
        try {
            hits = Api(session).requestsSearch(term, "movie")
                .filter { it.kind == "movie" && it.tmdbId > 0 && movies.none { m -> m.tmdbId == it.tmdbId } }
                .distinctBy { it.tmdbId }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: "Movie search failed"
        }
    }
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (movies.isNotEmpty()) {
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                movies.forEach { movie ->
                    DiscoverPill("${movie.title}  ×", true, small = true) { change(movies - movie) }
                }
            }
        }
        if (movies.size < 4) Row(verticalAlignment = Alignment.CenterVertically) {
            PopTextField(query, onQuery, "Add a movie · ${movies.size}/4", Modifier.weight(1f))
            if (query.isNotEmpty()) androidx.compose.material3.IconButton(onClick = { onQuery("") }) {
                Icon(Icons.Default.Close, "Clear search", tint = Muted)
            }
        }
        val visible = if (term.isEmpty()) emptyList() else filters.searchResults(hits.orEmpty())
        when {
            term.isEmpty() -> Unit
            term.length < 2 -> Text("Type at least two characters", color = Muted)
            error.isNotBlank() -> Text(error, color = ErrorRed)
            hits == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
            hits.isNullOrEmpty() -> Text("No other matches", color = Muted)
            visible.isEmpty() -> NoMatchingTitles()
            else -> LazyColumn(
                Modifier.imePadding(),
                state = key(filters.selection) { rememberLazyListState() },
                verticalArrangement = Arrangement.spacedBy(12.dp),
                contentPadding = PaddingValues(bottom = 16.dp),
            ) {
                items(visible, key = { it.tmdbId }) { movie ->
                    val add = {
                        keyboard?.hide()
                        change(movies + movie)
                    }
                    SearchHitCard(metadata, session, movie, add, openLabel = "Add to mix") {
                        DiscoverAction("Add to mix", Icons.Default.Add, primary = true, onClick = add)
                    }
                }
            }
        }
    }
}
