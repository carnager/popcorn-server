package dev.popcorn.tv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.ui.input.key.*
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.async

private sealed interface SearchResult {
    data class Show(val show: ShowSummary) : SearchResult
    data class Movie(val item: PopItem) : SearchResult
}

internal data class SearchOptions(
    val scope: String = "both",
    val fields: List<String> = listOf("title"),
)

@Composable
fun SearchView(
    session: Session?,
    initialQuery: String,
    completedItems: Set<Long>,
    completedShows: Set<String>,
    watchlistItems: Set<Long>,
    watchlistShows: Set<String>,
    onQueryChange: (String) -> Unit,
    onBack: () -> Unit,
    onItem: (PopItem) -> Unit,
    onShow: (ShowSummary) -> Unit,
    onItemMenu: (PopItem, FocusRequester?) -> Unit,
    onShowMenu: (ShowSummary, FocusRequester?) -> Unit,
) {
    var query by remember { mutableStateOf(initialQuery) }
    var movieResults by remember { mutableStateOf<List<PopItem>>(emptyList()) }
    var showResults by remember { mutableStateOf<List<ShowSummary>>(emptyList()) }
    var loading by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    val memory = LocalBrowseMemory.current
    var options by remember { mutableStateOf(memory.searchOptions) }
    var restoreKey by remember { mutableStateOf(memory.searchKey) }
    fun resultKey(result: SearchResult) = when (result) {
        is SearchResult.Show -> "show:${result.show.libraryId}:${result.show.title}"
        is SearchResult.Movie -> "movie:${result.item.id}"
    }
    val searchFocus = remember { FocusRequester() }
    val fields = options.fields.sorted().joinToString(",")
    val combinedResults: List<SearchResult> = remember(showResults, movieResults) {
        showResults.map { SearchResult.Show(it) } + movieResults.map { SearchResult.Movie(it) }
    }

    BackHandler(onBack = onBack)

    LaunchedEffect(Unit) {
        searchFocus.requestFocus()
        memory.searchKey = null
    }

    LaunchedEffect(query, session, fields, options.scope) {
        if (query != initialQuery || memory.searchOptions != options) restoreKey = null
        memory.searchOptions = options
        val active = session
        val q = query.trim()
        if (active == null || q.length < 2) {
            onQueryChange(query)
            movieResults = emptyList()
            showResults = emptyList()
            error = ""
            loading = false
            return@LaunchedEffect
        }
        // Debounce first and keep the previous results up meanwhile: setting
        // loading before the delay swapped the grid for a spinner per key.
        delay(250)
        // Stored for Back-to-search only after typing settles; writing it per
        // key recomposed the whole app from the root.
        onQueryChange(query)
        loading = combinedResults.isEmpty()
        runCatching {
            val api = Api(active)
            coroutineScope {
                val shows = async { if (options.scope != "movies") api.searchShows(q, fields) else emptyList() }
                val movies = async { if (options.scope != "tv") api.searchMovies(q, fields) else emptyList() }
                shows.await() to movies.await()
            }
        }
            .onSuccess { (shows, movies) ->
                showResults = shows
                movieResults = movies
                error = ""
            }
            .onFailure {
                if (it is kotlinx.coroutines.CancellationException) throw it
                error = it.message ?: "Search failed"
                movieResults = emptyList()
                showResults = emptyList()
            }
        loading = false
    }

    val focusManager = LocalFocusManager.current
    val controls: @Composable () -> Unit = {
        SearchInput(
            value = query,
            modifier = Modifier.fillMaxWidth().widthIn(max = 920.dp).focusRequester(searchFocus)
                .onPreviewKeyEvent {
                    if (!nova || it.type != KeyEventType.KeyDown) false else when (it.key) {
                        Key.DirectionDown -> focusManager.moveFocus(FocusDirection.Down)
                        Key.DirectionUp -> focusManager.moveFocus(FocusDirection.Up)
                        Key.DirectionRight -> combinedResults.isNotEmpty() && focusManager.moveFocus(FocusDirection.Right)
                        else -> false
                    }
                },
            onChange = { query = it },
        )
        Spacer(Modifier.height(10.dp))
        Column(
            Modifier.fillMaxWidth().widthIn(max = 1060.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            SearchOptionRow("Scope") {
                listOf("both" to "Movies & TV", "movies" to "Movies", "tv" to "TV shows").forEach { choice ->
                    SearchChoice(choice.second, active = options.scope == choice.first) {
                        options = options.copy(scope = choice.first)
                    }
                }
            }
            SearchOptionRow("Search in") {
                listOf(
                    "title" to "Title",
                    "original" to "Original title",
                    "people" to "People",
                    "description" to "Description",
                ).forEach { choice ->
                    SearchChoice(choice.second, active = choice.first in options.fields) {
                        val selected = if (choice.first in options.fields) options.fields - choice.first else options.fields + choice.first
                        if (selected.isNotEmpty()) options = options.copy(fields = selected)
                    }
                }
            }
        }
    }
    val results: @Composable () -> Unit = {
        when {
            query.trim().length < 2 -> SearchWelcome()
            loading -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = Accent, strokeWidth = 2.dp, modifier = Modifier.size(28.dp))
            }
            error.isNotBlank() -> EmptyState(error, error = true)
            combinedResults.isEmpty() -> SearchEmpty("Nothing found for \"${query.trim()}\"")
            else -> {
                BrowserHeader("Results", "${combinedResults.size} for \"${query.trim()}\"")
                PosterGrid(
                    entries = combinedResults,
                    initialFocusKey = restoreKey,
                    autoFocusOnEntry = restoreKey != null,
                    key = ::resultKey,
                ) { result, focusNow, _, _, _, focusRequester ->
                    when (result) {
                        is SearchResult.Show -> ShowCard(
                            session,
                            result.show,
                            watched = completedShows.contains("${result.show.libraryId}\n${result.show.title.lowercase()}"),
                            watchlisted = watchlistShows.contains("${result.show.libraryId}\n${result.show.title.lowercase()}"),
                            autoFocus = focusNow,
                            onFocus = { restoreKey = null },
                            focusRequester = focusRequester,
                            onClick = { memory.searchKey = resultKey(result); onShow(result.show) },
                            onLongClick = { requester -> onShowMenu(result.show, requester) },
                        )
                        is SearchResult.Movie -> ItemCard(
                            session,
                            result.item,
                            watched = completedItems.contains(result.item.id),
                            watchlisted = watchlistItems.contains(result.item.id),
                            autoFocus = focusNow,
                            onFocus = { restoreKey = null },
                            focusRequester = focusRequester,
                            onClick = { memory.searchKey = resultKey(result); onItem(result.item) },
                            onLongClick = { requester -> onItemMenu(result.item, requester) },
                        )
                    }
                }
            }
        }
    }
    if (nova) {
        Row(Modifier.fillMaxSize().background(Bg)) {
            Column(
                Modifier.width(300.dp).fillMaxHeight().background(Surface2.copy(alpha = .52f))
                    .padding(horizontal = 24.dp, vertical = 22.dp),
            ) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    NovaTab("Back", false, action = onBack)
                    Spacer(Modifier.weight(1f))
                    VoiceSearch { query = it }
                }
                Spacer(Modifier.height(18.dp))
                controls()
            }
            Column(Modifier.weight(1f).padding(top = 20.dp)) { results() }
        }
        return
    }

    Column(Modifier.fillMaxSize().background(Bg)) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 34.dp, vertical = 18.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(18.dp),
        ) {
            CinnamonBrand(markSize = 34, fontSize = 19)
            Spacer(Modifier.width(18.dp))
            Text("Search", color = TextColor, fontSize = 25.sp, fontWeight = FontWeight.Black)
            Spacer(Modifier.weight(1f))
            VoiceSearch { query = it }
            Pill("Back", selected = false, onClick = onBack)
        }

        Column(
            Modifier.fillMaxWidth().padding(horizontal = 62.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            controls()
        }
        Spacer(Modifier.height(8.dp))

        results()
    }
}

@Composable
private fun SearchInput(value: String, modifier: Modifier = Modifier, onChange: (String) -> Unit) {
    var focused by remember { mutableStateOf(false) }
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        modifier = modifier.onFocusChanged { focused = it.isFocused },
        singleLine = true,
        shape = RoundedCornerShape(14.dp),
        leadingIcon = { Icon(Icons.Filled.Search, contentDescription = null, tint = if (focused) Accent else Muted) },
        placeholder = { Text(if (nova) "Search library" else "Search movies and TV shows", color = Muted) },
        colors = OutlinedTextFieldDefaults.colors(
            focusedTextColor = TextColor,
            unfocusedTextColor = TextColor,
            cursorColor = Accent,
            focusedBorderColor = Accent,
            unfocusedBorderColor = Line,
            focusedContainerColor = Color.Transparent,
            unfocusedContainerColor = Color.Transparent,
        ),
    )
}

@Composable
private fun SearchOptionRow(label: String, content: @Composable () -> Unit) {
    if (nova) {
        Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Spacer(Modifier.height(5.dp))
            NovaLabel(label)
            content()
        }
        return
    }
    Row(
        Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(label.uppercase(), color = Muted, fontSize = 12.sp, fontWeight = FontWeight.Black, modifier = Modifier.width(72.dp))
        content()
    }
}

@Composable
private fun SearchChoice(label: String, active: Boolean, onClick: () -> Unit) {
    var focused by remember { mutableStateOf(false) }
    Row(
        Modifier
            .then(if (nova) Modifier.fillMaxWidth() else Modifier)
            .clip(RoundedCornerShape(10.dp))
            .background(if (nova && focused) Accent.copy(alpha = .20f) else Color.Transparent)
            .border(1.dp, if (focused) Accent else Color.Transparent, RoundedCornerShape(10.dp))
            .onFocusChanged { focused = it.isFocused }
            .tvActivate(onClick)
            .padding(horizontal = 11.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(
            Icons.Filled.Check,
            contentDescription = null,
            tint = if (active) Teal else Color.Transparent,
            modifier = Modifier.size(14.dp),
        )
        Text(label, color = if (active || focused) TextColor else Muted, fontSize = 12.sp, fontWeight = FontWeight.Medium)
    }
}

@Composable
private fun SearchWelcome() {
    Column(
        Modifier.fillMaxSize().padding(bottom = 30.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(Icons.Filled.Search, contentDescription = null, tint = Teal.copy(alpha = .75f), modifier = Modifier.size(46.dp))
        Spacer(Modifier.height(14.dp))
        Text("Search your library", color = TextColor, fontSize = 22.sp, fontWeight = FontWeight.Bold)
        Spacer(Modifier.height(6.dp))
        Text("Titles are searched by default. Add other fields only when you need them.", color = Muted, fontSize = 12.sp)
    }
}

@Composable
private fun SearchEmpty(message: String) {
    Column(
        Modifier.fillMaxSize().padding(bottom = 30.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(Icons.Filled.Search, contentDescription = null, tint = Muted, modifier = Modifier.size(38.dp))
        Spacer(Modifier.height(12.dp))
        Text(message, color = TextColor, fontSize = 18.sp, fontWeight = FontWeight.SemiBold)
        Spacer(Modifier.height(5.dp))
        Text("Try another phrase or include another search field.", color = Muted, fontSize = 12.sp)
    }
}
