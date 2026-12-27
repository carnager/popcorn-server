package dev.popcorn.tv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.input.key.*
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
internal fun CaramelToolbar(
    state: DiscoverState,
    activeTab: FocusRequester,
    onReset: () -> Unit,
    onRefresh: () -> Unit,
) {
    val tab = state.tab
    val mixing = tab == DiscoverTab.Mixer
    val query = when (tab) {
        DiscoverTab.Browse -> state.search
        DiscoverTab.Mixer -> state.mixSearch
        else -> ""
    }
    val focusManager = LocalFocusManager.current
    val search = remember { FocusRequester() }
    val input = remember { FocusRequester() }
    var editing by remember { mutableStateOf(false) }
    var restoreIcon by remember { mutableStateOf(false) }
    fun type(text: String) {
        onReset()
        if (mixing) state.mixSearch = text else state.search = text
    }
    fun closeEditor() {
        editing = false
        restoreIcon = true
    }
    LaunchedEffect(state.mix.size) {
        if (mixing && editing && state.mix.size >= 4) closeEditor()
    }
    LaunchedEffect(editing) {
        if (editing) input.requestFocus()
        else if (restoreIcon) {
            restoreIcon = false
            search.requestFocus()
        }
    }
    BackHandler(enabled = editing) { closeEditor() }
    if (editing) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            TvTextField(query, if (mixing) "Add a movie · ${state.mix.size}/4" else "Search movies and TV shows",
                // The results use activeTab to return focus when adding a movie.
                modifier = Modifier.weight(1f).focusRequester(activeTab).focusRequester(input)
                    .onPreviewKeyEvent {
                        it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown &&
                            focusManager.moveFocus(FocusDirection.Down)
                    }, onChange = ::type)
            VoiceSearch(::type)
            if (query.isNotEmpty()) Pill("Clear", false) {
                type("")
                input.requestFocus()
            }
            ToolIcon(Icons.Filled.Close, "Close search", action = ::closeEditor)
        }
    } else {
        Row(Modifier.fillMaxWidth().onPreviewKeyEvent {
            it.type == KeyEventType.KeyDown && it.key == Key.DirectionUp && search.requestFocus()
        }, verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp)) {
            Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                DiscoverTab.entries.forEach { entry ->
                    val active = tab == entry
                    val label = if (entry == DiscoverTab.Browse && nova) "New this week" else entry.label
                    Section(label, active, if (active) Modifier.focusRequester(activeTab) else Modifier) {
                        if (active) onRefresh() else {
                            onReset()
                            state.alternate = false
                            state.tab = entry
                        }
                    }
                }
            }
            when (tab) {
                DiscoverTab.Mixer -> Text("${state.mix.size}/4", color = Muted, fontSize = 13.sp)
                DiscoverTab.Browse -> BrowseKind.entries.forEach { kind ->
                    Section(kind.label, state.browseKind == kind, secondary = true) {
                        onReset()
                        state.browseKind = kind
                    }
                }
                else -> {
                    val options = when (tab) {
                        DiscoverTab.Requests -> listOf("All requests", "Mine")
                        DiscoverTab.Upcoming -> listOf("Airing soon", "Upcoming picks")
                        else -> listOf("Movies", "Shows")
                    }
                    options.forEachIndexed { index, name ->
                        Section(name, state.alternate == (index == 1), secondary = true) {
                            onReset()
                            state.alternate = index == 1
                        }
                    }
                }
            }
            ToolIcon(Icons.Filled.Refresh, "Refresh", action = onRefresh)
            ToolIcon(Icons.Filled.Search, "Search Caramel", Modifier.focusRequester(search)) {
                if (tab != DiscoverTab.Browse && (!mixing || state.mix.size >= 4)) {
                    onReset()
                    state.tab = DiscoverTab.Browse
                    state.browseKind = BrowseKind.All
                    state.alternate = false
                }
                editing = true
            }
        }
    }

    if ((!editing && query.isNotBlank()) || (mixing && state.mix.isNotEmpty())) {
        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            if (!editing && query.isNotBlank()) Section("“$query”  ×", true) {
                search.requestFocus()
                type("")
            }
            if (mixing) state.mix.forEach { movie ->
                Section("${movie.title}  ×", true) {
                    if (editing) input.requestFocus() else activeTab.requestFocus()
                    onReset()
                    state.mix = state.mix - movie
                }
            }
        }
    }
}

@Composable
private fun Section(label: String, active: Boolean, modifier: Modifier = Modifier,
                    secondary: Boolean = false, action: () -> Unit) {
    var focus by remember { mutableStateOf(false) }
    Box(modifier.height(36.dp).widthIn(max = 224.dp).clip(RoundedCornerShape(8.dp))
        .background(if (focus) TextColor else Color.Transparent)
        .onFocusChanged { focus = it.isFocused }.clickable(onClick = action)
        .padding(horizontal = 8.dp), contentAlignment = Alignment.Center) {
        Text(label, color = when {
            focus -> Bg
            active -> if (secondary) Teal else Accent
            else -> Muted
        }, fontWeight = FontWeight.SemiBold, fontSize = if (secondary) 13.sp else 14.sp,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (active && !focus) Box(Modifier.align(Alignment.BottomCenter).width(20.dp).height(2.dp)
            .background(if (secondary) Teal else Accent, CircleShape))
    }
}

@Composable
private fun ToolIcon(icon: ImageVector, label: String, modifier: Modifier = Modifier, action: () -> Unit) {
    var focus by remember { mutableStateOf(false) }
    Icon(icon, label, modifier.size(36.dp).clip(CircleShape)
        .background(if (focus) TextColor else Color.Transparent)
        .onFocusChanged { focus = it.isFocused }.clickable(onClick = action).padding(8.dp),
        tint = if (focus) Bg else TextColor)
}
