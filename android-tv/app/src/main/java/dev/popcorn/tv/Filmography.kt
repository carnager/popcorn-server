package dev.popcorn.tv

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CancellationException
import java.time.LocalDate

@Composable
internal fun FilmographyView(
    session: Session, person: FilmPerson, state: CreditSelection,
    onBack: () -> Unit, onPerson: (FilmPerson) -> Unit, onOpen: (PopItem) -> Unit,
    onOpenShow: (ShowSummary) -> Unit, onWatchlistChanged: () -> Unit,
) {
    val api = remember(session) { Api(session) }
    var credits by remember { mutableStateOf<List<FilmCredit>?>(null) }
    var failed by remember { mutableStateOf(false) }
    var attempt by remember { mutableIntStateOf(0) }
    val first = remember { FocusRequester() }
    val scopeFocus = remember { FocusRequester() }
    val today = remember { LocalDate.now().toString() }
    LaunchedEffect(attempt) {
        failed = false
        try {
            credits = api.filmography(person.id)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            failed = true
        }
    }
    val visible = remember(credits, state.scope, state.kind, state.job) {
        val filtered = credits.orEmpty().filter {
            (state.kind == BrowseKind.All || it.title.kind == state.kind.kind) &&
                (state.job == null || state.job in it.roles) && when (state.scope) {
                    CreditScope.All -> true
                    CreditScope.Library -> it.title.inLibrary
                    CreditScope.Upcoming -> it.title.releaseDate > today
                }
        }
        if (state.scope == CreditScope.Upcoming) filtered.sortedBy { it.title.releaseDate } else filtered
    }
    var initial by remember { mutableStateOf(true) }
    LaunchedEffect(failed, credits, visible.isEmpty()) {
        if (initial && (failed || credits != null && visible.isEmpty())) {
            first.requestFocus()
            initial = false
        }
    }
    Column(Modifier.fillMaxSize().padding(top = 22.dp)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 32.dp), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            Pill("Back", false, modifier = Modifier.focusRequester(first), onClick = onBack)
            Text(person.name, color = TextColor, fontSize = 25.sp, fontWeight = FontWeight.Black,
                modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (credits != null) Text("${visible.size} titles", color = Muted, fontSize = 14.sp)
        }
        Spacer(Modifier.height(10.dp))
        if (!credits.isNullOrEmpty()) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 32.dp).horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                CreditScope.entries.forEach { option ->
                    val active = option == state.scope
                    Pill(option.label, active, modifier = if (active) Modifier.focusRequester(scopeFocus) else Modifier) {
                        state.scope = option
                    }
                }
                Spacer(Modifier.width(10.dp))
                listOf(BrowseKind.Movies, BrowseKind.Shows).forEach { kind ->
                    Pill(kind.label, kind == state.kind) {
                        state.kind = if (kind == state.kind) BrowseKind.All else kind
                    }
                }
                Spacer(Modifier.width(10.dp))
                CreditJob.entries.forEach { job ->
                    Pill(job.label, job == state.job) { state.job = if (job == state.job) null else job }
                }
            }
        }
        when {
            failed -> Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.Center,
                horizontalAlignment = Alignment.CenterHorizontally) {
                Text("Couldn’t load the TMDB filmography.", color = Muted)
                Pill("Retry", false) { first.requestFocus(); initial = true; attempt++ }
            }
            credits == null -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = Accent)
            }
            visible.isEmpty() -> EmptyState(if (credits.isNullOrEmpty()) "No credits found" else "No matching credits")
            else -> key(state.scope, state.kind, state.job) {
                val start = remember { if (initial) state.focused else null }
                PosterGrid(entries = visible, key = { it.key }, initialFocusKey = start,
                    autoFocusOnEntry = initial) { credit, auto, _, firstRow, _, requester ->
                    val title = credit.title
                    CardShell(autoFocus = auto, focusRequester = requester,
                        onFocus = { state.focused = credit.key; initial = false },
                        onUp = if (firstRow) ({ scopeFocus.requestFocus() }) else null,
                        onClick = { state.opened = credit.key }) {
                        DiscoverPoster(session, title, Modifier.fillMaxWidth())
                        Text(title.title, color = TextColor, fontWeight = FontWeight.Bold,
                            fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(listOf(if (title.kind == "tv") "TV" else "Movie", title.year.takeIf { it > 0 })
                            .filterNotNull().joinToString(" · "), color = Muted, fontSize = 12.sp)
                        Text(credit.roles[state.job] ?: title.reason, color = TextColor,
                            fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(when {
                            title.inLibrary -> "In library"
                            title.stage.isNotBlank() -> title.stage
                            title.statusMessage.isNotBlank() -> title.statusMessage
                            title.releaseDate > today -> "Upcoming"
                            else -> ""
                        }, color = if (title.inLibrary) Teal else Accent,
                            fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
    }
    val opened = state.opened ?: return
    val current = credits?.firstOrNull { it.key == opened } ?: return
    fun update(title: DiscoverTitle) {
        credits = credits.orEmpty().map { if (it.key == opened) it.copy(title = title) else it }
    }
    DiscoverDialog(api, session, null, current.title, onDismiss = { state.opened = null },
        onOpen = { state.opened = null; onOpen(it) }, onOpenShow = { state.opened = null; onOpenShow(it) },
        onWatchlist = { update(current.title.copy(saved = it)); onWatchlistChanged() },
        onAction = {}, onPerson = onPerson, onSent = { update(current.title.withRequest(it)) })
}
