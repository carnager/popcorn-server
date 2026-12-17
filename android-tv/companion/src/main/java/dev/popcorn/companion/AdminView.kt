package dev.popcorn.companion

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Composable
internal fun AdminPage(api: Api, pending: Int, refreshRequests: () -> Unit, requests: @Composable () -> Unit) {
    var inbox by rememberSaveable { mutableStateOf(false) }
    var revision by remember { mutableIntStateOf(0) }
    LaunchedEffect(inbox) { if (!inbox) refreshRequests() }
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            DiscoverPill(if (pending > 0) "Requests ($pending)" else "Requests", !inbox) { inbox = false }
            DiscoverPill("Inbox", inbox) { inbox = true }
            Spacer(Modifier.weight(1f))
            IconButton(onClick = { if (inbox) revision++ else refreshRequests() }) {
                Icon(Icons.Default.Refresh, "Refresh", tint = TextColor)
            }
        }
        if (inbox) InboxPage(api, revision) else requests()
    }
}

@Composable
private fun InboxPage(api: Api, revision: Int) {
    var state by remember(api) { mutableStateOf<InboxState?>(null) }
    var selected by remember { mutableStateOf<String?>(null) }
    var jobs by rememberSaveable { mutableStateOf(false) }
    var change by remember { mutableIntStateOf(0) }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    fun perform(action: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                action()
                change++
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.message ?: "Action failed"
            } finally { busy = false }
        }
    }

    LaunchedEffect(api, revision, change) {
        try {
            do {
                val next = api.inbox()
                state = next
                error = next.error
                if (!next.scanning && next.jobs.none { it.active }) break
                delay(4000)
            } while (true)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: "Could not load inbox"
        }
    }

    selected?.let { id ->
        ReleaseSheet(api, id, onClose = { selected = null; change++ }, onQueued = {
            selected = null
            jobs = true
            change++
        })
    }
    val data = state
    if (error.isNotBlank()) Text(error, Modifier.padding(16.dp), color = MaterialTheme.colorScheme.error)
    if (data == null) {
        if (error.isBlank()) LinearProgressIndicator(Modifier.fillMaxWidth())
        return
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        DiscoverPill("Incoming (${data.releases.size})", !jobs, small = true) { jobs = false }
        DiscoverPill("Jobs", jobs, small = true) { jobs = true }
        Spacer(Modifier.weight(1f))
        TextButton(enabled = !busy && !data.scanning, onClick = { perform { api.scanInbox() } }) {
            Text(if (data.scanning) "Scanning…" else "Scan")
        }
    }
    if (data.scanning || busy) LinearProgressIndicator(Modifier.fillMaxWidth())
    key(jobs) {
        LazyColumn(contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (jobs) {
                if (data.jobs.isEmpty()) item { Text("No recent imports", color = Muted) }
                items(data.jobs, key = { it.id }) { job ->
                    Column(Modifier.fillMaxWidth().background(Surface1, RoundedCornerShape(14.dp)).padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(job.title, color = TextColor, fontWeight = FontWeight.Bold)
                        Text(job.message, color = if (job.status == "failed") MaterialTheme.colorScheme.error else Muted)
                        if (job.active) {
                            if (job.progress == null) LinearProgressIndicator(Modifier.fillMaxWidth())
                            else LinearProgressIndicator(progress = { job.progress }, modifier = Modifier.fillMaxWidth())
                        }
                        if (job.status == "queued") TextButton(enabled = !busy,
                            onClick = { perform { api.cancelImport(job.id) } }) { Text("Cancel queued import") }
                    }
                }
            } else {
                if (data.releases.isEmpty() && !data.scanning) item { Text("No incoming titles", color = Muted) }
                items(data.releases, key = { it.id }) { release ->
                    InboxRow(release.match, release.title, release.entry, release.summary) { selected = release.id }
                }
            }
        }
    }
}

@Composable
private fun InboxRow(match: InboxMatch?, fallback: String, entry: String, status: String, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().background(Surface1, RoundedCornerShape(14.dp)).clickable(onClick = onClick).padding(12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
        if (match != null && match.poster.isNotBlank()) {
            AsyncImage("https://image.tmdb.org/t/p/w185/${match.poster.trimStart('/')}", null,
                Modifier.width(54.dp).height(81.dp), contentScale = ContentScale.Crop)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(match?.title ?: fallback, color = TextColor, fontWeight = FontWeight.SemiBold)
            if (entry.isNotBlank()) Text(entry, color = Muted, fontSize = 12.sp, maxLines = 3)
            Text(status, color = Accent, fontSize = 13.sp)
        }
    }
}

@Composable
private fun ImportField(icon: ImageVector, label: String, value: String) {
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Icon(icon, null, tint = Muted, modifier = Modifier.size(20.dp))
        Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(label, style = MaterialTheme.typography.labelMedium, color = Muted)
            Text(value.replace(".", ".\u200B"), style = MaterialTheme.typography.bodyMedium, fontSize = 13.sp, color = TextColor)
        }
    }
}

@Composable
private fun ImportReview(detail: InboxDetail, busy: Boolean, changeMatch: () -> Unit) {
    val release = detail.release
    val match = release.match
    Row(horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.width(88.dp).aspectRatio(2f / 3f).clip(RoundedCornerShape(10.dp)).background(Surface3),
            contentAlignment = Alignment.Center) {
            Icon(if (release.kind == "tv") Icons.Default.LiveTv else Icons.Default.Movie, null,
                tint = Muted, modifier = Modifier.size(34.dp))
            if (match != null && match.poster.isNotBlank()) {
                AsyncImage("https://image.tmdb.org/t/p/w185/${match.poster.trimStart('/')}", null,
                    Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
            }
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(match?.title ?: release.title, style = MaterialTheme.typography.titleLarge)
            Text(release.summary, style = MaterialTheme.typography.bodyMedium, color = Muted)
            if (release.status != "busy") {
                OutlinedButton(onClick = changeMatch, enabled = !busy, shape = RoundedCornerShape(10.dp),
                    contentPadding = PaddingValues(horizontal = 12.dp)) {
                    Icon(Icons.Default.Search, null, Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text(if (match == null) "Find match" else "Change match")
                }
            }
        }
    }
    Column(Modifier.fillMaxWidth().background(Surface2, RoundedCornerShape(16.dp)).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp)) {
        ImportField(Icons.Default.Description, "Source", release.entry)
        if (detail.destination.isNotBlank()) {
            HorizontalDivider(color = Line)
            ImportField(Icons.Default.Folder, "Destination", detail.destination)
        }
    }
    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
        val color = if (detail.ready) Teal else Gold
        Icon(if (detail.ready) Icons.Default.CheckCircle else Icons.Default.Info, null, tint = color, modifier = Modifier.size(22.dp))
        Column {
            Text(if (detail.ready) "Ready to import" else "Import blocked", color = color, style = MaterialTheme.typography.labelLarge)
            Text(detail.counts, color = Muted, style = MaterialTheme.typography.bodyMedium)
        }
    }
    if (detail.blockers.isNotBlank()) Text(detail.blockers, color = Gold, style = MaterialTheme.typography.bodyMedium)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ReleaseSheet(api: Api, id: String, onClose: () -> Unit, onQueued: () -> Unit) {
    var detail by remember(id) { mutableStateOf<InboxDetail?>(null) }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }
    var query by remember { mutableStateOf("") }
    var kind by remember { mutableStateOf("movie") }
    var hits by remember { mutableStateOf<List<InboxMatch>?>(null) }
    val scope = rememberCoroutineScope()
    fun perform(action: suspend () -> Unit) {
        if (busy) return
        busy = true
        error = ""
        scope.launch {
            try { action() }
            catch (e: CancellationException) { throw e }
            catch (e: Exception) { error = e.message ?: "Could not update release" }
            finally { busy = false }
        }
    }
    LaunchedEffect(id) { perform { detail = api.inboxDetail(id) } }
    val current = detail
    fun back() {
        if (busy) return
        if (editing) {
            error = ""
            editing = false
        } else onClose()
    }
    val sheet = rememberModalBottomSheetState(skipPartiallyExpanded = true,
        confirmValueChange = { it != SheetValue.Hidden || !busy })
    ModalBottomSheet(
        onDismissRequest = { if (!busy) onClose() }, sheetState = sheet, containerColor = Bg, contentColor = TextColor,
        properties = ModalBottomSheetProperties(shouldDismissOnBackPress = !editing && !busy),
        dragHandle = { Box(Modifier.padding(top = 10.dp).size(38.dp, 4.dp).background(Line, RoundedCornerShape(50))) },
    ) {
        BackHandler(enabled = editing || busy, onBack = ::back)
        Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp).padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                if (editing) IconButton(onClick = ::back, enabled = !busy) {
                    Icon(Icons.AutoMirrored.Filled.ArrowBack, "Back")
                }
                Text(if (editing) "Choose a match" else "Review import", Modifier.weight(1f),
                    style = MaterialTheme.typography.titleMedium)
                if (!editing) IconButton(onClick = ::back, enabled = !busy) {
                    Icon(Icons.Default.Close, "Close", tint = Muted)
                }
            }
            if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            key(editing) {
                Column(Modifier.weight(1f, fill = false).fillMaxWidth().verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(18.dp)) {
                    if (error.isNotBlank()) Text(error, color = ErrorRed)
                    if (current != null) {
                        val release = current.release
                        if (!editing) {
                            ImportReview(current, busy) {
                                query = release.title
                                kind = if (release.kind == "tv") "tv" else "movie"
                                hits = null
                                error = ""
                                editing = true
                            }
                        } else {
                            Text(release.entry, color = Muted, style = MaterialTheme.typography.bodyMedium)
                            OutlinedTextField(query, { query = it; hits = null }, enabled = !busy,
                                modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(12.dp),
                                label = { Text("Search TMDb") }, singleLine = true)
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                                DiscoverPill("Movie", kind == "movie", true) { if (!busy) { kind = "movie"; hits = null } }
                                DiscoverPill("TV", kind == "tv", true) { if (!busy) { kind = "tv"; hits = null } }
                                Spacer(Modifier.weight(1f))
                                Button(enabled = !busy && query.isNotBlank(), onClick = {
                                    perform { hits = api.searchInbox(query.trim(), kind) }
                                }) { Text("Search", color = Bg) }
                            }
                            if (hits?.isEmpty() == true) Text("No matches found", color = Muted)
                            for (match in hits ?: current.candidates.filter { it.kind == kind }) {
                                InboxRow(match, "", "", "Use this match") {
                                    perform {
                                        detail = api.matchInbox(current, match)
                                        editing = false
                                    }
                                }
                            }
                        }
                    }
                }
            }
            if (!editing && current?.ready == true) {
                Button(enabled = !busy, onClick = { perform { api.importInbox(id); onQueued() } },
                    modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp), shape = RoundedCornerShape(12.dp),
                    colors = ButtonDefaults.buttonColors(contentColor = Bg)) {
                    Icon(Icons.Default.MoveToInbox, null, Modifier.size(21.dp))
                    Spacer(Modifier.width(8.dp))
                    Text("Import", style = MaterialTheme.typography.titleMedium)
                }
            }
        }
    }
}
