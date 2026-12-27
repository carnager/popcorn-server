package dev.popcorn.tv

import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.KeyEvent as AndroidKeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.viewModels
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import android.os.SystemClock
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

class MainActivity : ComponentActivity() {
    private val account by viewModels<SessionViewModel>()

    // Keep platform key dispatch for the embedded Android PlayerView as well as Compose.
    @android.annotation.SuppressLint("RestrictedApi")
    override fun dispatchKeyEvent(event: AndroidKeyEvent): Boolean {
        if (PlayerBackBridge.dispatch(event)) return true
        if (PlayerOsdBridge.dispatch(event)) return true
        if (BrowseBackBridge.dispatch(event)) return true
        return super.dispatchKeyEvent(event)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        PlaybackPrefs.load(this)
        setContent {
            MaterialTheme {
                Surface(color = Bg) {
                    PopcornApp(account)
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
    }
}

data class WatchMenuState(
    val title: String,
    val watched: Boolean,
    val watchlisted: Boolean? = null,
    val onMarkWatched: () -> Unit,
    val onMarkUnwatched: () -> Unit,
    val onAddWatchlist: (() -> Unit)? = null,
    val onRemoveWatchlist: (() -> Unit)? = null,
    val restoreFocus: (() -> Unit)? = null,
)

@Composable
private fun PopcornApp(account: SessionViewModel) {
    // Dispose all account-owned state, effects and work on sign-out or a new login.
    key(account.session?.server, account.session?.token) {
        CompositionLocalProvider(LocalBrowseMemory provides account.memory) {
            AccountScreens(account)
        }
    }
}

@Composable
private fun AccountScreens(account: SessionViewModel) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val prefs = account.prefs
    val session = account.session
    var screen by remember { mutableStateOf<Screen>(if (session == null) Screen.Login else Screen.Loading) }
    var libraries by remember { mutableStateOf<List<Library>>(emptyList()) }
    var homeSections by remember { mutableStateOf<List<HomeSection>>(emptyList()) }
    // Set only by an explicit watchlist change. Home otherwise shows what it
    // showed when you opened it: shelves that re-shuffle because something was
    // marked watched are unsettling, and the next visit picks it all up anyway.
    var homeStale by remember { mutableStateOf(false) }
    var homeEditDraft by remember { mutableStateOf<List<HomeLayoutSection>>(emptyList()) }
    // The hero always draws at the top whatever its position, so it is carried
    // through the editor untouched rather than offered as a movable shelf.
    var homePinnedSections by remember { mutableStateOf<List<HomeLayoutSection>>(emptyList()) }
    var homeCatalog by remember { mutableStateOf<List<HomeSectionType>>(emptyList()) }
    var homeEditIndex by remember { mutableStateOf(0) }
    var homeEditGrabbed by remember { mutableStateOf(false) }
    var homeShelvesOpen by remember { mutableStateOf(false) }
    var homeActionsIndex by remember { mutableStateOf<Int?>(null) }
    var homeOptionsIndex by remember { mutableStateOf<Int?>(null) }
    // The options sheet edits its own copy of the shelf and writes it back when
    // it closes. Editing the draft on every keypress recomposed the rail
    // underneath the popup, which cost the sheet its focus mid-cycle.
    var homeOptionsSection by remember { mutableStateOf<HomeLayoutSection?>(null) }
    // facet name -> values, per media kind, for the filter shelf's pickers.
    var homeFacets by remember { mutableStateOf<Map<String, Map<String, List<String>>>>(emptyMap()) }
    var homeFacetPicker by remember { mutableStateOf<Triple<Int, String, String>?>(null) }
    var recommendationExclusionKeys by remember { mutableStateOf<Set<String>>(emptySet()) }
    var completedItems by remember { mutableStateOf<Set<Long>>(emptySet()) }
    var resumeFractionById by remember { mutableStateOf<Map<Long, Float>>(emptyMap()) }
    var completedShows by remember { mutableStateOf<Set<String>>(emptySet()) }
    var userItemRatings by remember { mutableStateOf<Map<Long, Int>>(emptyMap()) }
    var watchlistItems by remember { mutableStateOf<Set<Long>>(emptySet()) }
    var watchlistShows by remember { mutableStateOf<Set<String>>(emptySet()) }
    var watchlistMovies by remember { mutableStateOf<List<PopItem>>(emptyList()) }
    var watchlistTvShows by remember { mutableStateOf<List<ShowSummary>>(emptyList()) }
    var updateAvailable by remember { mutableStateOf(false) }
    var updateDialogOpen by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf(account.loginMessage) }
    // Informational counterpart to error ("Library update started").
    var notice by remember { mutableStateOf("") }
    var loading by remember { mutableStateOf(false) }
    var searchQuery by remember { mutableStateOf("") }
    var searchReturnScreen by remember { mutableStateOf<Screen>(Screen.Home) }
    var loadGeneration by remember { mutableStateOf(0) }
    val discover = account.discover
    val browser = remember { LibraryBrowser(scope) { error = it } }
    var watchMenu by remember { mutableStateOf<WatchMenuState?>(null) }
    val remoteKey = remember(session) { session?.let(::accountCacheKey) }
    var deviceId by remember(remoteKey) { mutableStateOf(prefs.getString("remoteDeviceId.$remoteKey", "").orEmpty()) }
    // A bandwidth cap picked in the player lasts for this app session only.
    // Persisted, one pick for a bad Wi-Fi evening turned every later title into
    // a server transcode — and with mpv, which plays nearly everything
    // directly, that was almost never what was wanted.
    var preferredBandwidthKbps by remember {
        prefs.edit().remove("preferredBandwidthKbps").apply()
        mutableStateOf<Int?>(null)
    }
    var lastRemoteCommandId by remember(remoteKey) { mutableStateOf(prefs.getLong("remoteCommandId.$remoteKey", 0L)) }
    var pendingPlayerCommand by remember { mutableStateOf<PlayerRemoteCommand?>(null) }
    var lastDetail by remember { mutableStateOf<Screen.Detail?>(null) }
    var lastPlayerReturnScreen by remember { mutableStateOf<Screen?>(null) }
    var homeGrabSnapshot by remember { mutableStateOf<List<HomeLayoutSection>?>(null) }
    var libraryFocusKey by remember { mutableStateOf<Any?>(null) }
    var showFocusSeason by remember { mutableStateOf<Int?>(null) }
    var seasonFocusEpisode by remember { mutableStateOf<Long?>(null) }
    var visibleContentRefresh by remember { mutableStateOf(0L) }
    var lastScanSignature by remember { mutableStateOf("") }
    // Cancel long-lived connections and polling while the Activity is stopped.
    var appVisible by remember { mutableStateOf(true) }
    var lastResumeRefreshAt by remember { mutableStateOf(0L) }
    var newEpisodesByShow by remember { mutableStateOf<Map<String, Int>>(emptyMap()) }
    // Corner brand: name for a few seconds after start, then just the mark.
    LaunchedEffect(Unit) {
        delay(4_000)
        BrandChrome.expanded = false
    }
    // Bumped by "Retry now" on the startup screen to restart the load loop.
    var startupAttempt by remember { mutableStateOf(0) }

    fun showKey(show: ShowSummary): String = "${show.libraryId}\n${show.title.lowercase()}"

    fun logout() = account.logout()

    fun refreshProgress(activeSession: Session) {
        scope.launch {
            runCatching {
                val api = Api(activeSession)
                val (progress, showProgress, ratings) = coroutineScope {
                    val progress = async { api.progressList() }
                    val showProgress = async { api.showProgress() }
                    val ratings = async { api.userRatings() }
                    val newEpisodes = async { runCatching { api.newEpisodeCounts() }.getOrDefault(emptyMap()) }
                    newEpisodesByShow = newEpisodes.await()
                    Triple(progress.await(), showProgress.await(), ratings.await())
                }
                completedItems = progress.filter { it.completed }.map { it.itemId }.toSet()
                resumeFractionById = resumeFractionMap(progress)
                completedShows = showProgress.filter { it.completed }.map { "${it.libraryId}\n${it.showTitle.lowercase()}" }.toSet()
                userItemRatings = ratings.filter { it.kind != "show" && it.itemId > 0 }.associate { it.itemId to it.rating }
            }
        }
    }

    fun setItemRating(activeSession: Session, item: PopItem, rating: Int) {
        scope.launch {
            runCatching {
                val api = Api(activeSession)
                if (rating > 0) api.setItemRating(item.id, rating) else api.deleteItemRating(item.id)
            }.onSuccess {
                userItemRatings = if (rating > 0) userItemRatings + (item.id to rating) else userItemRatings - item.id
            }.onFailure {
                error = it.message ?: "Failed to save rating"
            }
        }
    }

    fun refreshWatchlist(activeSession: Session) {
        scope.launch {
            runCatching {
                val list = Api(activeSession).watchlist()
                watchlistMovies = list.items.filter { it.kind == "movie" }
                watchlistTvShows = list.shows
                watchlistItems = list.items.map { it.id }.toSet()
                watchlistShows = list.shows.map { showKey(it) }.toSet()
            }
        }
    }

    fun refreshUpdateAvailable(activeSession: Session) {
        scope.launch {
            updateAvailable = runCatching { Api(activeSession).tvUpdate(appVersionCode(context)).available }.getOrDefault(false)
        }
    }

    fun applyHomePayload(activeSession: Session, payload: HomePayload, generation: Int? = null, showHome: Boolean = true) {
        if (account.session?.token != activeSession.token || (generation != null && generation != loadGeneration)) return
        libraries = payload.libraries
        if (payload.user.username.isNotBlank() && (activeSession.username != payload.user.username || activeSession.displayName != payload.user.displayName || activeSession.isAdmin != payload.user.isAdmin || activeSession.userId != payload.user.id || activeSession.avatar != payload.user.avatar)) {
            val updated = activeSession.copy(username = payload.user.username, displayName = payload.user.displayName, isAdmin = payload.user.isAdmin, userId = payload.user.id, avatar = payload.user.avatar)
            account.save(updated)
        }
        homeSections = payload.sections
        recommendationExclusionKeys = payload.excludedRecommendationKeys
        completedItems = payload.progress.filter { it.completed }.map { it.itemId }.toSet()
        resumeFractionById = resumeFractionMap(payload.progress)
        completedShows = payload.showProgress.filter { it.completed }.map { "${it.libraryId}\n${it.showTitle.lowercase()}" }.toSet()
        watchlistMovies = payload.watchlist.items.filter { it.kind == "movie" }
        watchlistTvShows = payload.watchlist.shows
        watchlistItems = payload.watchlist.items.map { it.id }.toSet()
        watchlistShows = payload.watchlist.shows.map { showKey(it) }.toSet()
        scope.launch(Dispatchers.IO) {
            AppCache.writeHomeSections(context, activeSession, payload.sectionsJson)
            AppCache.writeLibraries(context, activeSession, payload.libraries)
        }
        if (showHome) screen = Screen.Home
        loading = false
        error = ""
    }

    fun setItemWatched(activeSession: Session, item: PopItem, watched: Boolean) {
        scope.launch {
            runCatching {
                val api = Api(activeSession)
                if (watched) {
                    api.markItemWatched(item)
                } else {
                    api.unmarkItemWatched(item.id)
                }
            }.onSuccess {
                completedItems = if (watched) completedItems + item.id else completedItems - item.id
                refreshProgress(activeSession)
            }.onFailure {
                error = it.message ?: "Failed to update watched state"
            }
        }
    }

    fun setShowWatched(activeSession: Session, show: ShowSummary, watched: Boolean) {
        scope.launch {
            runCatching {
                val api = Api(activeSession)
                if (watched) {
                    api.markShowWatched(show.libraryId, show.title)
                } else {
                    api.unmarkShowWatched(show.libraryId, show.title)
                }
            }.onSuccess {
                val key = showKey(show)
                completedShows = if (watched) completedShows + key else completedShows - key
                refreshProgress(activeSession)
            }.onFailure {
                error = it.message ?: "Failed to update watched state"
            }
        }
    }

    fun setSeasonWatched(activeSession: Session, season: SeasonSummary, watched: Boolean) {
        scope.launch {
            runCatching {
                val api = Api(activeSession)
                if (watched) {
                    api.markSeasonWatched(season.libraryId, season.showTitle, season.seasonNumber)
                } else {
                    api.unmarkSeasonWatched(season.libraryId, season.showTitle, season.seasonNumber)
                }
            }.onSuccess {
                visibleContentRefresh++
                refreshProgress(activeSession)
            }.onFailure {
                error = it.message ?: "Failed to update season watched state"
            }
        }
    }

    fun setItemWatchlisted(activeSession: Session, item: PopItem, listed: Boolean) {
        scope.launch {
            runCatching {
                val api = Api(activeSession)
                if (listed) {
                    api.addItemWatchlist(item.id)
                } else {
                    api.removeItemWatchlist(item.id)
                }
            }.onSuccess {
                homeStale = true
                watchlistItems = if (listed) watchlistItems + item.id else watchlistItems - item.id
                if (listed && item.kind == "movie") {
                    watchlistMovies = (listOf(item) + watchlistMovies).distinctBy { it.id }
                } else {
                    watchlistMovies = watchlistMovies.filterNot { it.id == item.id }
                }
                refreshWatchlist(activeSession)
            }.onFailure {
                error = it.message ?: "Failed to update watchlist"
            }
        }
    }

    fun setShowWatchlisted(activeSession: Session, show: ShowSummary, listed: Boolean) {
        scope.launch {
            runCatching {
                val api = Api(activeSession)
                if (listed) {
                    api.addShowWatchlist(show.libraryId, show.title)
                } else {
                    api.removeShowWatchlist(show.libraryId, show.title)
                }
            }.onSuccess {
                homeStale = true
                val key = showKey(show)
                watchlistShows = if (listed) watchlistShows + key else watchlistShows - key
                watchlistTvShows = if (listed) (listOf(show) + watchlistTvShows).distinctBy { showKey(it) } else watchlistTvShows.filterNot { showKey(it) == key }
                refreshWatchlist(activeSession)
            }.onFailure {
                error = it.message ?: "Failed to update watchlist"
            }
        }
    }

    // "Not interested" hides the entry straight away; the next home refresh
    // rebuilds the shelf without it.
    fun dropRecommendation(sections: List<HomeSection>, key: String): List<HomeSection> {
        return sections
            .map { section -> section.copy(entries = section.entries.filterNot { it.key == key }) }
            .filter { it.entries.isNotEmpty() || it.items.isNotEmpty() || it.shows.isNotEmpty() }
    }

    fun setItemRecommendationExcluded(activeSession: Session, item: PopItem, excluded: Boolean) {
        scope.launch {
            val key = "item:${item.id}"
            runCatching {
                val api = Api(activeSession)
                if (excluded) api.excludeItemRecommendation(item.id) else api.restoreItemRecommendation(item.id)
            }.onSuccess {
                recommendationExclusionKeys = if (excluded) recommendationExclusionKeys + key else recommendationExclusionKeys - key
                homeSections = dropRecommendation(homeSections, key)
            }.onFailure { error = it.message ?: "Failed to update recommendations" }
        }
    }

    fun setShowRecommendationExcluded(activeSession: Session, show: ShowSummary, excluded: Boolean) {
        scope.launch {
            val key = "show:${show.libraryId.trim().lowercase()}:${show.title.trim().lowercase()}"
            runCatching {
                val api = Api(activeSession)
                if (excluded) api.excludeShowRecommendation(show.libraryId, show.title) else api.restoreShowRecommendation(show.libraryId, show.title)
            }.onSuccess {
                recommendationExclusionKeys = if (excluded) recommendationExclusionKeys + key else recommendationExclusionKeys - key
                homeSections = dropRecommendation(homeSections, key)
            }.onFailure { error = it.message ?: "Failed to update recommendations" }
        }
    }

    fun setItemPreference(activeSession: Session, item: PopItem, preference: MediaPreference) {
        scope.launch {
            val key = "item:${item.id}"
            runCatching {
                val api = Api(activeSession)
                when (preference) {
                    MediaPreference.Unwatched -> {
                        api.restoreItemRecommendation(item.id)
                        api.unmarkItemWatched(item.id)
                    }
                    MediaPreference.Seen -> {
                        api.restoreItemRecommendation(item.id)
                        api.markItemWatched(item)
                    }
                    MediaPreference.NotInterested -> {
                        api.unmarkItemWatched(item.id)
                        api.excludeItemRecommendation(item.id)
                    }
                }
            }.onSuccess {
                completedItems = if (preference == MediaPreference.Seen) completedItems + item.id else completedItems - item.id
                recommendationExclusionKeys = if (preference == MediaPreference.NotInterested) recommendationExclusionKeys + key else recommendationExclusionKeys - key
                if (preference == MediaPreference.NotInterested) homeSections = dropRecommendation(homeSections, key)
                refreshProgress(activeSession)
            }.onFailure { error = it.message ?: "Failed to update viewing preference" }
        }
    }

    fun setShowPreference(activeSession: Session, show: ShowSummary, preference: MediaPreference) {
        scope.launch {
            val marker = showKey(show)
            val key = "show:${show.libraryId.trim().lowercase()}:${show.title.trim().lowercase()}"
            runCatching {
                val api = Api(activeSession)
                when (preference) {
                    MediaPreference.Unwatched -> {
                        api.restoreShowRecommendation(show.libraryId, show.title)
                        api.unmarkShowWatched(show.libraryId, show.title)
                    }
                    MediaPreference.Seen -> {
                        api.restoreShowRecommendation(show.libraryId, show.title)
                        api.markShowWatched(show.libraryId, show.title)
                    }
                    MediaPreference.NotInterested -> {
                        api.unmarkShowWatched(show.libraryId, show.title)
                        api.excludeShowRecommendation(show.libraryId, show.title)
                    }
                }
            }.onSuccess {
                completedShows = if (preference == MediaPreference.Seen) completedShows + marker else completedShows - marker
                recommendationExclusionKeys = if (preference == MediaPreference.NotInterested) recommendationExclusionKeys + key else recommendationExclusionKeys - key
                if (preference == MediaPreference.NotInterested) homeSections = dropRecommendation(homeSections, key)
                refreshProgress(activeSession)
            }.onFailure { error = it.message ?: "Failed to update viewing preference" }
        }
    }

    fun handleRemoteCommand(activeSession: Session, command: RemoteCommand) {
        scope.launch {
            when (command.type) {
                "playItem" -> {
                    val itemId = command.payload.optLong("itemId")
                    if (itemId > 0) {
                        runCatching { Api(activeSession).item(itemId) }
                            .onSuccess { item ->
                                lastDetail = Screen.Detail(item, Screen.Home)
                                val audio = command.payload.optIntOrNull("audioIndex")
                                val subtitle = command.payload.optIntOrNull("subtitleIndex")
                                // Honour an explicit position from the remote so
                                // "Start over" really starts over. Without one
                                // (older companion builds), resume like every
                                // other play path here does — casting used to
                                // restart a half-watched item from zero.
                                val start = command.payload.optLongOrNull("positionMs")
                                    ?: runCatching { Api(activeSession).progress(itemId) }.getOrNull()
                                        ?.takeIf { progressResumable(it.positionMs, it.durationMs) }
                                        ?.positionMs
                                    ?: 0L
                                screen = Screen.Player(item, audio, subtitle, start, token = command.id, tracksChosen = command.payload.has("audioIndex") || command.payload.has("subtitleIndex"))
                            }
                            .onFailure { error = it.message ?: "Remote play failed" }
                    }
                }
                "pause", "resume", "seek", "stop", "bandwidth" -> pendingPlayerCommand = PlayerRemoteCommand(command.id, command.type, command.payload)
            }
        }
    }

    fun closeWatchMenu(menu: WatchMenuState? = watchMenu) {
        watchMenu = null
        menu?.restoreFocus?.let { restore ->
            scope.launch {
                delay(90)
                runCatching { restore() }
            }
        }
    }

    fun openItemWatchMenu(item: PopItem, focusRequester: FocusRequester?) {
        val active = session ?: return
        val watched = completedItems.contains(item.id)
        val listed = watchlistItems.contains(item.id)
        watchMenu = WatchMenuState(
            title = item.episodeTitle.ifBlank { item.title },
            watched = watched,
            watchlisted = listed,
            onMarkWatched = { setItemWatched(active, item, true) },
            onMarkUnwatched = { setItemWatched(active, item, false) },
            onAddWatchlist = { setItemWatchlisted(active, item, true) },
            onRemoveWatchlist = { setItemWatchlisted(active, item, false) },
            restoreFocus = { focusRequester?.requestFocus() },
        )
    }

    fun openShowWatchMenu(show: ShowSummary, focusRequester: FocusRequester?) {
        val active = session ?: return
        val watched = completedShows.contains(showKey(show))
        val listed = watchlistShows.contains(showKey(show))
        watchMenu = WatchMenuState(
            title = show.title,
            watched = watched,
            watchlisted = listed,
            onMarkWatched = { setShowWatched(active, show, true) },
            onMarkUnwatched = { setShowWatched(active, show, false) },
            onAddWatchlist = { setShowWatchlisted(active, show, true) },
            onRemoveWatchlist = { setShowWatchlisted(active, show, false) },
            restoreFocus = { focusRequester?.requestFocus() },
        )
    }

    fun openSeasonWatchMenu(season: SeasonSummary, focusRequester: FocusRequester?) {
        val active = session ?: return
        scope.launch {
            runCatching { Api(active).episodes(season.libraryId, season.showTitle, season.seasonNumber) }
                .onSuccess { seasonEpisodes ->
                    val watched = seasonEpisodes.isNotEmpty() && seasonEpisodes.all { it.id in completedItems }
                    watchMenu = WatchMenuState(
                        title = season.title.ifBlank { "Season ${season.seasonNumber}" },
                        watched = watched,
                        onMarkWatched = { setSeasonWatched(active, season, true) },
                        onMarkUnwatched = { setSeasonWatched(active, season, false) },
                        restoreFocus = { focusRequester?.requestFocus() },
                    )
                }
                .onFailure { error = it.message ?: "Failed to load season options" }
        }
    }

    fun scanSignature(statuses: List<ScanStatus>): String {
        return statuses
            .filter { it.finishedAt.isNotBlank() }
            .sortedBy { it.libraryId }
            .joinToString("|") { status ->
                listOf(status.libraryId, status.finishedAt, status.status, status.mediaFound, status.itemsImported, status.errors).joinToString(":")
            }
    }

    suspend fun waitForLibraryUpdate(api: Api) {
        val previous = lastScanSignature
        var sawRunning = false
        val started = System.currentTimeMillis()
        while (System.currentTimeMillis() - started < 30L * 60L * 1000L) {
            delay(1500)
            val statuses = runCatching { api.scanStatus() }.getOrNull() ?: continue
            val running = statuses.any { it.status == "running" }
            sawRunning = sawRunning || running
            val signature = scanSignature(statuses)
            if (signature.isNotBlank() && signature != previous && !running) {
                lastScanSignature = signature
                return
            }
            if (sawRunning && !running) {
                if (signature.isNotBlank()) lastScanSignature = signature
                return
            }
        }
    }

    LaunchedEffect(session, appVisible) {
        if (!appVisible) return@LaunchedEffect
        val active = session ?: return@LaunchedEffect
        delay(1500)
        val api = Api(active)
        var backoff = 2000L
        while (true) {
            val registered = try {
                api.registerDevice(deviceId.ifBlank { null }, if (novaEdition) "${android.os.Build.MODEL} · Nova" else shieldDeviceName())
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Exception) {
                if (e is HttpException && e.code == 403 && deviceId.isNotBlank()) {
                    deviceId = ""
                    continue
                }
                delay(backoff)
                backoff = (backoff * 2).coerceAtMost(30_000L)
                continue
            }
            if (registered != deviceId) {
                deviceId = registered
                lastRemoteCommandId = 0L
                prefs.edit().putString("remoteDeviceId.$remoteKey", registered)
                    .remove("remoteCommandId.$remoteKey").apply()
            }
            break
        }
        val currentDevice = deviceId
        while (true) {
            // Fast only while playing, where the phone is used as a remote.
            delay(if (screen is Screen.Player) 700 else 2_000)
            runCatching { api.remoteCommands(currentDevice, lastRemoteCommandId) }
                .onSuccess { commands ->
                    for (command in commands) {
                        if (command.id > lastRemoteCommandId) {
                            lastRemoteCommandId = command.id
                            prefs.edit().putLong("remoteCommandId.$remoteKey", lastRemoteCommandId).apply()
                        }
                        handleRemoteCommand(active, command)
                    }
                }
        }
    }

    fun loadHome(activeSession: Session) {
        loadGeneration += 1
        val generation = loadGeneration
        scope.launch {
            loading = homeSections.isEmpty()
            error = ""
            screen = Screen.Home
            runCatching { Api(activeSession).home() }
                .onSuccess { applyHomePayload(activeSession, it, generation, showHome = screen is Screen.Home) }
                .onFailure { error = it.message ?: "Load failed" }
            if (generation == loadGeneration) loading = false
        }
    }

    fun loadLibraryPage(library: Library, active: Session, query: LibraryQuery = LibraryQuery(library), refresh: Boolean = false) {
        loadGeneration++
        error = ""
        if (!refresh) libraryFocusKey = null
        screen = Screen.LibraryPage(library)
        browser.open(LibraryRepository(context, active), query, refresh)
    }

    fun refreshVisibleContent(activeSession: Session) {
        when (val current = screen) {
            Screen.Home -> if (libraries.isNotEmpty()) loadHome(activeSession)
            Screen.Watchlist -> refreshWatchlist(activeSession)
            is Screen.LibraryPage -> loadLibraryPage(current.library, activeSession, browser.query, refresh = true)
            is Screen.Show -> visibleContentRefresh += 1
            is Screen.Detail -> scope.launch {
                runCatching { Api(activeSession).item(current.item.id) }
                    .onSuccess { refreshed -> if (screen == current) screen = current.copy(item = refreshed) }
            }
            else -> Unit
        }
    }

    fun scanLibraries() {
        val active = session ?: return
        if (!active.isAdmin) return
        scope.launch {
            runCatching {
                val api = Api(active)
                api.scanLibraries()
                notice = "Library update started"
                waitForLibraryUpdate(api)
                refreshVisibleContent(active)
            }
                .onFailure { error = it.message ?: "Library update failed" }
        }
    }

    val eventCursor = remember { mutableStateOf("") }
    var catalogRevision by remember { mutableStateOf(0L) }
    var appliedRevision by remember { mutableStateOf(0L) }
    var requestsRevision by remember { mutableStateOf(0L) }
    LaunchedEffect(session, appVisible) {
        val active = session ?: return@LaunchedEffect
        if (!appVisible) return@LaunchedEffect
        val api = Api(active)
        var retryMs = 2_000L
        while (true) {
            try {
                libraryEvents(active, eventCursor.value).collect { event ->
                    eventCursor.value = event.id
                    retryMs = 2_000L
                    val page = screen as? Screen.LibraryPage
                    if (event.catalogChanged && (page == null || event.libraryId.isEmpty() || page.library.id == event.libraryId)) {
                        catalogRevision++
                    }
                    if (event.topic == "request.fulfilled" || event.topic == "reset") requestsRevision++
                }
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (_: Exception) {
                // A proxy can block streaming. Fall back to scan snapshots during reconnects.
                runCatching { api.scanStatus() }.onSuccess { statuses ->
                    if (statuses.none { it.status == "running" }) {
                        val signature = scanSignature(statuses)
                        if (signature != lastScanSignature) catalogRevision++
                        lastScanSignature = signature
                    }
                }
            }
            delay(retryMs)
            retryMs = (retryMs * 2).coerceAtMost(30_000L)
        }
    }
    LaunchedEffect(catalogRevision, appVisible) {
        val active = session ?: return@LaunchedEffect
        if (!appVisible || catalogRevision == appliedRevision) return@LaunchedEffect
        // A scan emits many changes. Refresh after the burst settles.
        delay(2_500)
        appliedRevision = catalogRevision
        refreshVisibleContent(active)
    }

    DisposableEffect(session) {
        val activeSession = session
        val lifecycle = (context as? ComponentActivity)?.lifecycle
        if (activeSession == null || lifecycle == null) {
            onDispose { }
        } else {
            val observer = LifecycleEventObserver { _, event ->
                if (event == Lifecycle.Event.ON_START) appVisible = true
                if (event == Lifecycle.Event.ON_STOP) appVisible = false
                if (event == Lifecycle.Event.ON_RESUME) {
                    refreshProgress(activeSession)
                    refreshWatchlist(activeSession)
                    // Resume fires after every trailer, screensaver and settings
                    // detour; reloading whole screens each time cost a spinner and
                    // the scroll position. Progress and watchlist above are enough;
                    // content refreshes at most every few minutes.
                    val now = SystemClock.elapsedRealtime()
                    if (now - lastResumeRefreshAt >= 5 * 60_000L) {
                        lastResumeRefreshAt = now
                        when (screen) {
                            Screen.Home -> if (libraries.isNotEmpty()) loadHome(activeSession)
                            is Screen.Show -> visibleContentRefresh += 1
                            else -> Unit
                        }
                    }
                }
            }
            lifecycle.addObserver(observer)
            onDispose { lifecycle.removeObserver(observer) }
        }
    }

    LaunchedEffect(session, appVisible) {
        val active = session ?: return@LaunchedEffect
        if (!appVisible) return@LaunchedEffect
        delay(8000)
        while (true) {
            updateAvailable = runCatching { Api(active).tvUpdate(appVersionCode(context)).available }.getOrDefault(false)
            delay(5 * 60 * 1000)
        }
    }

    // Putting something on the watchlist is a request to see it there, so that
    // one change refreshes home — on arrival if you were elsewhere, at once if
    // you were already on it.
    LaunchedEffect(screen, homeStale) {
        if (screen !is Screen.Home || !homeStale) return@LaunchedEffect
        val active = session ?: return@LaunchedEffect
        homeStale = false
        loadHome(active)
    }

    LaunchedEffect(startupAttempt) {
        val active = session ?: return@LaunchedEffect
        loading = true
        // Overlap the first request with disk reads. The cached UI remains
        // available even while an unreachable server is timing out.
        val firstRequest = async { runCatching { Api(active).home() } }
        val cachedLibraries = withContext(Dispatchers.IO) { AppCache.readLibraries(context, active) }
        if (cachedLibraries.isNotEmpty()) {
            libraries = cachedLibraries
            homeSections = withContext(Dispatchers.IO) { AppCache.readHomeSections(context, active) }
            if (homeSections.isNotEmpty()) {
                screen = Screen.Home
                loading = false
            }
        }
        // Only a rejected token sends you to login. A server that is down or
        // restarting is waited out, so restarting popcornd never costs a login.
        var backoff = 2_000L
        var result = firstRequest.await()
        while (true) {
            val payload = result.getOrNull()
            if (payload != null) {
                // Cached home may have let you browse on while this retried.
                applyHomePayload(active, payload, showHome = screen is Screen.Loading || screen is Screen.Home)
                break
            }
            val failure = result.exceptionOrNull()
            if (failure is HttpException && failure.code == 401) {
                account.logout("Session expired, please sign in again")
                break
            }
            error = "Server unavailable, retrying…"
            loading = false
            delay(backoff)
            backoff = (backoff * 2).coerceAtMost(30_000L)
            result = runCatching { Api(active).home() }
        }
    }

    // The "More" chip on a shelf. Known targets open the screen that shows the
    // whole set; anything else falls back to a plain shelf of what the section
    // carries, so a section type this build predates still works.
    // More opens everything the shelf holds, as a grid. Shows have no grid
    // screen of their own, so those keep to the pages that list them.
    fun openShelfTarget(section: HomeSection) {
        val active = session ?: return
        if (section.items.isNotEmpty()) {
            screen = Screen.ItemShelf(section.title, section.items)
            return
        }
        when (section.more) {
            "recent/tv" -> libraries.firstOrNull { it.type == "tv" }?.let { library ->
                loadLibraryPage(library, active, LibraryQuery(library, sort = "mtime"))
            }
            "watchlist" -> {
                refreshWatchlist(active)
                screen = Screen.Watchlist
            }
        }
    }

    // The arrange screen works on the layout document, not on the rendered
    // shelves: the server owns what a shelf contains, the account owns which
    // shelves there are and in what order.
    fun startHomeArrange(activeSession: Session) {
        scope.launch {
            val api = Api(activeSession)
            val catalog = runCatching { api.homeCatalog() }.getOrNull()
            val layout = runCatching { api.homeLayout() }.getOrNull()
            if (catalog == null || layout == null) {
                error = "Could not load the shelf list"
                return@launch
            }
            homeCatalog = catalog
            val (pinned, editable) = layout.sections.partition { section ->
                catalog.firstOrNull { it.type == section.type }?.layout == "hero"
            }
            homePinnedSections = pinned
            homeEditDraft = withUniqueIds(editable)
            homeEditIndex = 0
            homeEditGrabbed = false
            homeShelvesOpen = false
            homeOptionsSection = null
            homeOptionsIndex = null
            screen = Screen.ArrangeHome
        }
    }

    fun finishHomeArrange(activeSession: Session) {
        val draft = homePinnedSections + homeEditDraft
        homeEditGrabbed = false
        homeShelvesOpen = false
        homeFacetPicker = null
        homeOptionsSection = null
        homeOptionsIndex = null
        screen = Screen.Home
        scope.launch {
            runCatching { Api(activeSession).saveHomeLayout(draft) }
                .onSuccess { loadHome(activeSession) }
                .onFailure { error = it.message ?: "Could not save the layout" }
        }
    }

    fun loadHomeFacets(activeSession: Session, kind: String) {
        if (homeFacets.containsKey(kind)) return
        scope.launch {
            runCatching { Api(activeSession).homeFacets(kind) }
                .onSuccess { homeFacets = homeFacets + (kind to it) }
        }
    }

    fun returnFromDetail(s: Screen.Detail) {
        lastDetail = null
        screen = s.returnTo
    }

    fun openSearch() {
        if (screen !is Screen.Search && screen !is Screen.Login && screen !is Screen.Loading) {
            searchReturnScreen = screen
        }
        screen = Screen.Search
    }

    fun closeSearch() {
        screen = when (val target = searchReturnScreen) {
            Screen.Search, Screen.Login, Screen.Loading -> Screen.Home
            else -> target
        }
    }

    fun returnFromPlayer() {
        val active = session
        val player = screen as? Screen.Player
        if (active != null && player != null) {
            scope.launch {
                runCatching {
                    Api(active).clientLog(
                        JSONObject()
                            .put("deviceId", deviceId)
                            .put("deviceName", shieldDeviceName())
                            .put("event", "return-from-player")
                            .put("screen", "main")
                            .put("itemId", player.item.id)
                            .put("title", if (player.item.kind == "episode") player.item.episodeTitle.ifBlank { player.item.title } else player.item.title)
                            .put("message", lastPlayerReturnScreen?.javaClass?.simpleName ?: lastDetail?.javaClass?.simpleName.orEmpty()),
                    )
                }
            }
        }
        screen = lastPlayerReturnScreen ?: lastDetail ?: Screen.Home
        lastPlayerReturnScreen = null
        session?.let { active -> refreshProgress(active) }
    }

    fun playEpisode(item: PopItem, returnScreen: Screen) {
        val active = session ?: return
        scope.launch {
            val progress = runCatching { Api(active).progress(item.id) }.getOrNull()
            val startPosition = progress
                ?.takeIf { progressResumable(it.positionMs, it.durationMs) }
                ?.positionMs
                ?: 0L
            lastPlayerReturnScreen = returnScreen
            screen = Screen.Player(item, audioIndex = null, subtitleIndex = null, startPositionMs = startPosition)
        }
    }

    // Back unwinds the arrange screen one step at a time — picker, checklist,
    // a held shelf — and only then saves and returns home.
    BackHandler(enabled = screen is Screen.ArrangeHome) {
        when {
            homeFacetPicker != null -> homeFacetPicker = null
            homeActionsIndex != null -> homeActionsIndex = null
            homeOptionsIndex != null -> {
                val optionsIndex = homeOptionsIndex
                val edited = homeOptionsSection
                if (optionsIndex != null && edited != null) {
                    homeEditDraft = updateSection(homeEditDraft, optionsIndex) { edited }
                }
                homeOptionsSection = null
                homeOptionsIndex = null
            }
            homeShelvesOpen -> homeShelvesOpen = false
            // Back while carrying a shelf puts it back where it was picked up
            // (each move already rewrote the draft).
            homeEditGrabbed -> {
                homeGrabSnapshot?.let { homeEditDraft = it }
                homeGrabSnapshot = null
                homeEditGrabbed = false
            }
            else -> session?.let { finishHomeArrange(it) }
        }
    }

    BackHandler(
        // ArrangeHome has its own handler above (unwind, then save); this one
        // was registered later and won, discarding the arrangement.
        enabled = screen !is Screen.Home &&
            screen !is Screen.ArrangeHome &&
            screen !is Screen.Login &&
            screen !is Screen.Watchlist &&
            screen !is Screen.LibraryPage &&
            screen !is Screen.Search,
    ) {
        when (val s = screen) {
            is Screen.Show -> screen = s.returnTo
            is Screen.Detail -> returnFromDetail(s)
            is Screen.ItemShelf -> screen = s.returnTo ?: Screen.Home
            is Screen.Actor -> screen = s.returnTo
            is Screen.Filmography -> screen = s.returnTo
            is Screen.Player -> returnFromPlayer()
            is Screen.SidecarPlayer -> screen = s.returnScreen
            else -> screen = Screen.Home
        }
    }

    CompositionLocalProvider(LocalResumeProgress provides resumeFractionById, LocalNotInterested provides recommendationExclusionKeys, LocalNewEpisodes provides newEpisodesByShow) {
    when (val current = screen) {
        Screen.Loading -> LoadingView(
            error = error,
            server = session?.server.orEmpty(),
            onRetry = {
                error = ""
                startupAttempt += 1
            },
            onSignOut = ::logout,
        )
        Screen.Login -> LoginView(
            initialServer = prefs.getString("server", "http://10.0.2.2:8097") ?: "http://10.0.2.2:8097",
            initialUsername = prefs.getString("username", "") ?: "",
            busy = loading,
            error = error,
            onLogin = { server, username, password ->
                scope.launch {
                    error = ""
                    loading = true
                    runCatching { Api(Session(server.trimEnd('/'), "")).login(username, password) }
                        .onSuccess {
                            account.save(it)
                            screen = Screen.Loading
                        }
                        .onFailure { error = it.message ?: "Login failed" }
                    loading = false
                }
            },
            onQrLogin = {
                account.save(it)
                screen = Screen.Loading
            },
        )
        Screen.Home -> HomeView(
            session = session,
            libraries = libraries,
            sections = homeSections,
            onArrange = { session?.let { startHomeArrange(it) } },
            completedItems = completedItems,
            completedShows = completedShows,
            watchlistItems = watchlistItems,
            watchlistShows = watchlistShows,
            error = error,
            loading = loading,
            showUpdate = updateAvailable,
            onHome = { session?.let { loadHome(it) } },
            onLibrary = { lib -> session?.let { loadLibraryPage(lib, it) } },
            onWatchlist = {
                session?.let { refreshWatchlist(it) }
                screen = Screen.Watchlist
            },
            onHistory = { screen = Screen.History },
            onDiscover = { screen = Screen.Discover },
            onSearch = ::openSearch,
            onUpdates = { updateDialogOpen = true },
            onScan = ::scanLibraries,
            onLogout = ::logout,
            onMore = ::openShelfTarget,
            onPlayItem = { item ->
                scope.launch {
                    val progress = session?.let { active -> runCatching { Api(active).progress(item.id) }.getOrNull() }
                    val startPosition = progress
                        ?.takeIf { progressResumable(it.positionMs, it.durationMs) }
                        ?.positionMs
                        ?: 0L
                    lastPlayerReturnScreen = Screen.Home
                    screen = Screen.Player(item, audioIndex = null, subtitleIndex = null, startPositionMs = startPosition)
                }
            },
            onPlayShow = { show ->
                scope.launch {
                    val active = session
                    val episodes = if (active != null) {
                        runCatching { Api(active).episodes(show.libraryId, show.title) }.getOrDefault(emptyList())
                    } else {
                        emptyList()
                    }
                    val episode = episodes.firstOrNull { it.id !in completedItems } ?: episodes.firstOrNull()
                    if (episode != null) {
                        val progress = active?.let { runCatching { Api(it).progress(episode.id) }.getOrNull() }
                        val startPosition = progress
                            ?.takeIf { progressResumable(it.positionMs, it.durationMs) }
                            ?.positionMs
                            ?: 0L
                        lastPlayerReturnScreen = Screen.Home
                        screen = Screen.Player(episode, audioIndex = null, subtitleIndex = null, startPositionMs = startPosition)
                    } else {
                        showFocusSeason = null
                        screen = Screen.Show(show, current)
                    }
                }
            },
            onItem = { screen = Screen.Detail(it, current) },
            onShow = {
                showFocusSeason = null
                screen = Screen.Show(it, current)
            },
            onItemMenu = { item, requester -> openItemWatchMenu(item, requester) },
            onShowMenu = { show, requester -> openShowWatchMenu(show, requester) },
        )
        Screen.ArrangeHome -> ArrangeHomeView(
            session = session,
            draft = homeEditDraft,
            catalog = homeCatalog,
            rendered = homeSections,
            focusedIndex = homeEditIndex.coerceIn(0, maxOf(homeEditDraft.lastIndex, 0)),
            grabbed = homeEditGrabbed,
            onFocusIndex = { index -> if (!homeEditGrabbed) homeEditIndex = index },
            onToggleGrab = { homeEditGrabbed = !homeEditGrabbed },
            onMove = { from, to ->
                homeEditDraft = moveSection(homeEditDraft, from, to)
                homeEditIndex = to
            },
            onRemove = { index ->
                homeEditDraft = homeEditDraft.filterIndexed { position, _ -> position != index }
                homeEditIndex = index.coerceAtMost(maxOf(homeEditDraft.lastIndex, 0))
                homeEditGrabbed = false
            },
            onAdd = { homeShelvesOpen = true },
            onOpenActions = { index ->
                homeEditIndex = index
                homeActionsIndex = index
            },
            onOptions = { index ->
                homeOptionsSection = homeEditDraft.getOrNull(index)
                homeOptionsIndex = index
            },
            onDone = { session?.let { finishHomeArrange(it) } },
        )
        Screen.Watchlist -> WatchlistView(
            session = session,
            libraries = libraries,
            libraryMovies = watchlistMovies,
            libraryShows = watchlistTvShows,
            completedItems = completedItems,
            completedShows = completedShows,
            watchlistItems = watchlistItems,
            watchlistShows = watchlistShows,
            error = error,
            showUpdate = updateAvailable,
            onHome = { session?.let { loadHome(it) } },
            onLibrary = { lib -> session?.let { loadLibraryPage(lib, it) } },
            onWatchlist = {
                session?.let { refreshWatchlist(it) }
                screen = Screen.Watchlist
            },
            onHistory = { screen = Screen.History },
            onDiscover = { screen = Screen.Discover },
            onSearch = ::openSearch,
            onUpdates = { updateDialogOpen = true },
            onScan = ::scanLibraries,
            onLogout = ::logout,
            onItem = { screen = Screen.Detail(it, current) },
            onShow = {
                showFocusSeason = null
                screen = Screen.Show(it, current)
            },
            onItemMenu = { item, requester -> openItemWatchMenu(item, requester) },
            onShowMenu = { show, requester -> openShowWatchMenu(show, requester) },
        )
        Screen.Discover -> AppChrome(
            selected = "discover",
            session = session,
            libraries = libraries,
            showUpdate = updateAvailable,
            onHome = { session?.let { loadHome(it) } },
            onLibrary = { library -> session?.let { loadLibraryPage(library, it) } },
            onWatchlist = {
                session?.let { refreshWatchlist(it) }
                screen = Screen.Watchlist
            },
            onHistory = { screen = Screen.History },
            onDiscover = { screen = Screen.Discover },
            onSearch = ::openSearch,
            onUpdates = { updateDialogOpen = true },
            onScan = ::scanLibraries,
            onLogout = ::logout,
        ) {
            session?.let { active ->
                DiscoverView(active, discover, appVisible, requestsRevision,
                    onPerson = { screen = Screen.Filmography(it, Screen.Discover) },
                    onWatchlistChanged = { refreshWatchlist(active) }, onOpenShow = {
                    showFocusSeason = null
                    screen = Screen.Show(it, Screen.Discover)
                }) { item ->
                    screen = Screen.Detail(item, Screen.Discover)
                }
            }
        }
        Screen.History -> HistoryView(
            session = session,
            libraries = libraries,
            showUpdate = updateAvailable,
            onHome = { session?.let { loadHome(it) } },
            onLibrary = { library -> session?.let { loadLibraryPage(library, it) } },
            onWatchlist = {
                session?.let { refreshWatchlist(it) }
                screen = Screen.Watchlist
            },
            onHistory = { screen = Screen.History },
            onDiscover = { screen = Screen.Discover },
            onSearch = ::openSearch,
            onUpdates = { updateDialogOpen = true },
            onScan = ::scanLibraries,
            onLogout = ::logout,
            onWatchlistChanged = { session?.let { refreshWatchlist(it) } },
            onFind = { query ->
                discover.tab = DiscoverTab.Browse
                discover.search = query
                discover.browseKind = BrowseKind.All
                discover.index = 0
                discover.restore = false
                screen = Screen.Discover
            },
            onItem = { screen = Screen.Detail(it, current) },
        )
        is Screen.LibraryPage -> LibraryPageView(
            session = session,
            libraries = libraries,
            activeLibrary = current.library,
            browser = browser,
            completedItems = completedItems,
            completedShows = completedShows,
            watchlistItems = watchlistItems,
            watchlistShows = watchlistShows,
            initialFocusKey = libraryFocusKey,
            showUpdate = updateAvailable,
            onHome = { session?.let { loadHome(it) } },
            onLibrary = { lib -> session?.let { loadLibraryPage(lib, it) } },
            onWatchlist = {
                session?.let { refreshWatchlist(it) }
                screen = Screen.Watchlist
            },
            onHistory = { screen = Screen.History },
            onDiscover = { screen = Screen.Discover },
            onSearch = ::openSearch,
            onUpdates = { updateDialogOpen = true },
            onScan = ::scanLibraries,
            onLogout = ::logout,
            onFilters = { sort, seen, rating, genre, decades ->
                session?.let { loadLibraryPage(current.library, it, LibraryQuery(current.library, genre, sort, rating, seen, decades)) }
            },
            onItem = {
                libraryFocusKey = it.id
                screen = Screen.Detail(it, current)
            },
            onShow = {
                libraryFocusKey = showFocusKey(it)
                showFocusSeason = null
                screen = Screen.Show(it, current)
            },
            onItemMenu = { item, requester -> openItemWatchMenu(item, requester) },
            onShowMenu = { show, requester -> openShowWatchMenu(show, requester) },
        )
        Screen.Search -> SearchView(
            session = session,
            initialQuery = searchQuery,
            completedItems = completedItems,
            completedShows = completedShows,
            watchlistItems = watchlistItems,
            watchlistShows = watchlistShows,
            onQueryChange = { searchQuery = it },
            onBack = ::closeSearch,
            onItem = { screen = Screen.Detail(it, current) },
            onShow = {
                showFocusSeason = null
                screen = Screen.Show(it, current)
            },
            onItemMenu = { item, requester -> openItemWatchMenu(item, requester) },
            onShowMenu = { show, requester -> openShowWatchMenu(show, requester) },
        )
        is Screen.ItemShelf -> ItemShelfView(
            session = session,
            title = current.title,
            items = current.items,
            completedItems = completedItems,
            watchlistItems = watchlistItems,
            onBack = { screen = current.returnTo ?: Screen.Home },
            // Back from the detail belongs to the shelf that opened it, not to
            // wherever the shelf itself was opened from.
            onItem = { screen = Screen.Detail(it, current) },
            onItemMenu = { item, requester -> openItemWatchMenu(item, requester) },
        )
        is Screen.Show -> ShowView(
            session = session,
            show = current.show,
            libraries = libraries,
            showUpdate = updateAvailable,
            initialSeasonFocus = showFocusSeason,
            initialEpisodeFocus = seasonFocusEpisode,
            // Back from an episode's detail page or the player: land on that
            // episode, not on the season tab.
            startWithEpisodes = seasonFocusEpisode != null,
            completedItems = completedItems,
            watchlistItems = watchlistItems,
            showWatched = completedShows.contains(showKey(current.show)),
            showWatchlisted = watchlistShows.contains(showKey(current.show)),
            recommendationExcluded = recommendationExclusionKeys.contains("show:${current.show.libraryId.trim().lowercase()}:${current.show.title.trim().lowercase()}"),
            refreshToken = visibleContentRefresh,
            onHome = { screen = Screen.Home },
            onLibrary = { library -> session?.let { loadLibraryPage(library, it) } },
            onWatchlist = { screen = Screen.Watchlist },
            onHistory = { screen = Screen.History },
            onDiscover = { screen = Screen.Discover },
            onSearch = ::openSearch,
            onUpdates = { updateDialogOpen = true },
            onScan = ::scanLibraries,
            onLogout = ::logout,
            onShowWatchlistChange = {
                session?.let { active -> setShowWatchlisted(active, current.show, !watchlistShows.contains(showKey(current.show))) }
            },
            onPreferenceChange = { preference -> session?.let { active -> setShowPreference(active, current.show, preference) } },
            onSeason = { season ->
                showFocusSeason = season.seasonNumber
                seasonFocusEpisode = null
            },
            onSeasonMenu = { season, requester -> openSeasonWatchMenu(season, requester) },
            // Recorded on click/play only: writing app-level state on every
            // focus move recomposed the whole app per D-pad press.
            onEpisodeFocus = {},
            onPlayEpisode = { item ->
                seasonFocusEpisode = item.id
                playEpisode(item, current)
            },
            onEpisode = { item ->
                lastDetail = null
                seasonFocusEpisode = item.id
                screen = Screen.Detail(item, current)
            },
            onEpisodeMenu = { episode, requester -> openItemWatchMenu(episode, requester) },
        )
        is Screen.Detail -> DetailView(
            item = current.item,
            session = session,
            libraries = libraries,
            showUpdate = updateAvailable,
            watched = completedItems.contains(current.item.id),
            watchlisted = watchlistItems.contains(current.item.id),
            recommendationExcluded = current.item.kind == "movie" && recommendationExclusionKeys.contains("item:${current.item.id}"),
            onPlay = { audioIndex, subtitleIndex, startPositionMs ->
                lastDetail = current
                lastPlayerReturnScreen = current
                screen = Screen.Player(current.item, audioIndex, subtitleIndex, startPositionMs, tracksChosen = true)
            },
                onTrailer = { localTrailer ->
                    if (localTrailer) {
                        val title = if (current.item.kind == "episode") current.item.episodeTitle.ifBlank { current.item.title } else current.item.title
                        screen = Screen.SidecarPlayer(trailerUrl(session, current.item.id), "$title Trailer", current)
                    } else if (session != null) {
                        val item = current.item
                        dev.popcorn.api.openTrailer(context, scope, session.server, session.token,
                            item.kind, item.tmdbId, item.showTitle.ifBlank { item.title }, item.year, german = true)
                    }
            },
            onWatchlistChange = { listed ->
                session?.let { setItemWatchlisted(it, current.item, listed) }
            },
            onPreferenceChange = { preference -> session?.let { setItemPreference(it, current.item, preference) } },
            onResetProgress = { session?.let { setItemWatched(it, current.item, false) } },
            userRating = userItemRatings[current.item.id] ?: 0,
            onRate = { value -> session?.let { setItemRating(it, current.item, value) } },
            onHome = { screen = Screen.Home },
            onLibrary = { library -> session?.let { loadLibraryPage(library, it) } },
            onDiscover = { screen = Screen.Discover },
            onSearch = ::openSearch,
            onWatchlist = { screen = Screen.Watchlist },
            onHistory = { screen = Screen.History },
            onUpdates = { updateDialogOpen = true },
            onScan = ::scanLibraries,
            onLogout = ::logout,
            onActor = { actor ->
                screen = Screen.Actor(actor, current)
            },
            onMoreLikeThis = { items ->
                screen = Screen.ItemShelf("More like this", items, returnTo = current)
            },
            onSimilarItem = { similarItem -> screen = Screen.Detail(similarItem, current) },
            completedItems = completedItems,
            watchlistItems = watchlistItems,
        )
        is Screen.Filmography -> key(current) {
            session?.let { active ->
                FilmographyView(active, current.person, current.state,
                    onBack = { screen = current.returnTo },
                    onPerson = { screen = Screen.Filmography(it, current) },
                    onOpen = { screen = Screen.Detail(it, current) },
                    onOpenShow = {
                        showFocusSeason = null
                        screen = Screen.Show(it, current)
                    },
                    onWatchlistChanged = { refreshWatchlist(active) })
            }
        }
        is Screen.Actor -> ActorView(
            onFilmography = { screen = Screen.Filmography(it, current) },
            session = session,
            actor = current.actor,
            completedItems = completedItems,
            completedShows = completedShows,
            watchlistItems = watchlistItems,
            watchlistShows = watchlistShows,
            onBack = { screen = current.returnTo },
            onItem = { screen = Screen.Detail(it, current) },
            onShow = {
                showFocusSeason = null
                screen = Screen.Show(it, current)
            },
            onItemMenu = { item, requester -> openItemWatchMenu(item, requester) },
            onShowMenu = { show, requester -> openShowWatchMenu(show, requester) },
        )
        is Screen.Player -> key(current.item.id, current.token) {
            PlayerScreen(
                item = current.item,
                session = session,
                deviceId = deviceId,
                remoteCommand = pendingPlayerCommand,
                initialAudioIndex = current.audioIndex,
                initialSubtitleIndex = current.subtitleIndex,
                initialStartPositionMs = current.startPositionMs,
                resolveTrackPrefs = !current.tracksChosen,
                initialBandwidthKbps = preferredBandwidthKbps,
                onBandwidthSelected = { kbps ->
                    preferredBandwidthKbps = kbps
                },
                onBack = ::returnFromPlayer,
                onRemoteStop = {
                    pendingPlayerCommand = null
                    // The phone sends "stop" and then "playItem" a moment later, so
                    // this teardown can finish after the next item is already on
                    // screen. Returning then would navigate away from a player that
                    // just started and leave the details page showing instead — the
                    // reason a remote play used to need pressing play twice.
                    if (screen === current) returnFromPlayer()
                },
                onRemoteCommandConsumed = { id ->
                    if (pendingPlayerCommand?.id == id) pendingPlayerCommand = null
                },
                onRestart = { position ->
                    screen = current.copy(startPositionMs = position, token = System.currentTimeMillis(), tracksChosen = true)
                },
                onPlayNext = { next ->
                    pendingPlayerCommand = null
                    if (next.kind == "episode") seasonFocusEpisode = next.id
                    screen = Screen.Player(next, null, null, 0L)
                },
            )
        }
            is Screen.SidecarPlayer -> SidecarPlayerScreen(
                url = current.url,
                title = current.title,
                session = session,
                onBack = { screen = current.returnScreen },
            )
    }
    }
    watchMenu?.let { menu ->
        WatchActionOverlay(
            title = menu.title,
            watched = menu.watched,
            watchlisted = menu.watchlisted,
            onMarkWatched = {
                closeWatchMenu(menu)
                menu.onMarkWatched()
            },
            onMarkUnwatched = {
                closeWatchMenu(menu)
                menu.onMarkUnwatched()
            },
            onAddWatchlist = {
                closeWatchMenu(menu)
                menu.onAddWatchlist?.invoke()
            },
            onRemoveWatchlist = {
                closeWatchMenu(menu)
                menu.onRemoveWatchlist?.invoke()
            },
            onDismiss = { closeWatchMenu(menu) },
        )
    }
    if (homeShelvesOpen) {
        TvCheckListShelf(
            title = "SHELVES",
            subtitle = "What home shows",
            rows = homeCatalog.filterNot { it.layout == "hero" }.map { type ->
                val count = homeEditDraft.count { it.type == type.type }
                if (type.repeatable) {
                    TvCheckRow(
                        key = type.type,
                        label = type.label,
                        description = if (count > 0) "$count on home · adds another" else type.description,
                        checked = count > 0,
                        onToggle = {
                            // A repeatable shelf means nothing until it is
                            // narrowed, so open its options rather than leaving
                            // an unconfigured row on the rail.
                            val added = withUniqueIds(addSection(homeEditDraft, type))
                            homeEditDraft = added
                            homeEditIndex = added.lastIndex
                            homeShelvesOpen = false
                            homeOptionsSection = added.lastOrNull()
                            homeOptionsIndex = added.lastIndex
                        },
                    )
                } else {
                    TvCheckRow(
                        key = type.type,
                        label = type.label,
                        description = type.description,
                        checked = count > 0,
                        onToggle = { homeEditDraft = withUniqueIds(toggleSectionType(homeEditDraft, type)) },
                    )
                }
            },
            onDismiss = { homeShelvesOpen = false },
        )
    }

    homeActionsIndex?.let { actionsIndex ->
        val section = homeEditDraft.getOrNull(actionsIndex)
        val definition = section?.let { current -> homeCatalog.firstOrNull { it.type == current.type } }
        if (section == null) {
            homeActionsIndex = null
        } else {
            ArrangeActionsShelf(
                title = sectionLabel(section, definition),
                canConfigure = definition?.params?.any { !it.hidden } == true,
                onMove = {
                    homeActionsIndex = null
                    homeGrabSnapshot = homeEditDraft
                    homeEditGrabbed = true
                },
                onOptions = {
                    homeActionsIndex = null
                    homeOptionsSection = section
                    homeOptionsIndex = actionsIndex
                },
                onRemove = {
                    homeActionsIndex = null
                    homeEditDraft = homeEditDraft.filterIndexed { position, _ -> position != actionsIndex }
                    homeEditIndex = actionsIndex.coerceAtMost(maxOf(homeEditDraft.lastIndex, 0))
                    homeEditGrabbed = false
                },
                onDismiss = { homeActionsIndex = null },
            )
        }
    }

    homeOptionsIndex?.let { optionsIndex ->
        val section = homeOptionsSection
        val definition = section?.let { current -> homeCatalog.firstOrNull { it.type == current.type } }
        val closeOptions = {
            val edited = homeOptionsSection
            if (edited != null) {
                homeEditDraft = updateSection(homeEditDraft, optionsIndex) { edited }
            }
            homeOptionsSection = null
            homeOptionsIndex = null
        }
        if (section == null || definition == null) {
            closeOptions()
        } else {
            TvOptionsShelf(
                title = "SHELF OPTIONS",
                subtitle = sectionLabel(section, definition),
                rows = definition.params.filterNot { it.hidden }.map { param ->
                    val value = section.params[param.name]?.ifBlank { null }
                        ?: param.default.takeIf { param.required || param.type != "string" }.orEmpty()
                    TvOptionRow(
                        key = param.name,
                        label = param.label.ifBlank { param.name },
                        value = paramValueLabel(param, value),
                        onCycle = {
                            when {
                                param.type == "string" -> {
                                    val kind = section.params["kind"] ?: "movies"
                                    session?.let { loadHomeFacets(it, kind) }
                                    homeFacetPicker = Triple(optionsIndex, param.name, kind)
                                }
                                else -> homeOptionsSection = cycleParam(section, param)
                            }
                        },
                    )
                },
                onDismiss = closeOptions,
            )
        }
    }

    homeFacetPicker?.let { (index, facet, kind) ->
        val working = homeOptionsSection
        val section = working ?: homeEditDraft.getOrNull(index)
        val definition = section?.let { current -> homeCatalog.firstOrNull { it.type == current.type } }
        val param = definition?.params?.firstOrNull { it.name == facet }
        val values = homeFacets[kind]?.get(facet).orEmpty()
        val applyToSection = { transform: (HomeLayoutSection) -> HomeLayoutSection ->
            if (working != null) {
                homeOptionsSection = transform(working)
            } else {
                homeEditDraft = updateSection(homeEditDraft, index, transform)
            }
        }
        if (section == null || param == null) {
            homeFacetPicker = null
        } else {
            val selected = splitParamValues(section.params[facet].orEmpty())
            val matchParam = definition.params.firstOrNull { it.name == param.matchParam }
            val matchValue = section.params[param.matchParam].orEmpty().ifBlank { matchParam?.default.orEmpty() }
            TvCheckListShelf(
                title = param.label.ifBlank { facet }.uppercase(),
                subtitle = when {
                    values.isEmpty() -> "Nothing to choose from"
                    param.multi -> "Pick as many as you like"
                    else -> "Pick a value"
                },
                modeRow = matchParam?.let { mode ->
                    TvOptionRow(
                        key = mode.name,
                        label = "MATCH",
                        value = if (matchValue == "all") "All of them" else "Any of them",
                        onCycle = { applyToSection { cycleParam(it, mode) } },
                    )
                },
                rows = listOf(
                    TvCheckRow(
                        key = "__any__",
                        label = "Any",
                        description = "No filter on this",
                        checked = selected.isEmpty(),
                        onToggle = {
                            applyToSection { it.copy(params = it.params - facet) }
                            if (!param.multi) homeFacetPicker = null
                        },
                    )
                ) + values.map { value ->
                    TvCheckRow(
                        key = value,
                        label = if (facet == "decades") "${value}s" else value,
                        description = "",
                        checked = selected.contains(value),
                        onToggle = {
                            if (param.multi) {
                                applyToSection { toggleParamValue(it, facet, value) }
                            } else {
                                applyToSection { it.copy(params = it.params + (facet to value)) }
                                homeFacetPicker = null
                            }
                        },
                    )
                },
                onDismiss = { homeFacetPicker = null },
            )
        }
    }

    if (updateDialogOpen) {
        UpdateApplyDialog(
            session = session,
            onDismiss = { updateDialogOpen = false },
            onUpdateStarted = { updateAvailable = false },
        )
    }

    // One app-wide message banner. Screens used to draw the error string
    // inside their content Box, where Home's opaque hero covered it and the
    // grids overlapped it — failures were effectively silent.
    val bannerVisible = screen !is Screen.Loading && screen !is Screen.Login && screen !is Screen.Player
    LaunchedEffect(error, bannerVisible) {
        if (error.isNotBlank() && bannerVisible) {
            delay(6_000)
            error = ""
        }
    }
    LaunchedEffect(notice) {
        if (notice.isNotBlank()) {
            delay(4_000)
            notice = ""
        }
    }
    if (bannerVisible) {
        MessageBanner(text = error.ifBlank { notice }, isError = error.isNotBlank())
    }
}

// ── Login ──

// ── Home ──
