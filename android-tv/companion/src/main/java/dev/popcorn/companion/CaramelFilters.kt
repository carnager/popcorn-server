package dev.popcorn.companion

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONArray

internal fun genreDictionary(rows: JSONArray): Map<Int, String> = buildMap {
    for (i in 0 until rows.length()) {
        val row = rows.optJSONObject(i) ?: continue
        val id = row.optInt("id")
        val name = row.optString("name", "").trim()
        if (id > 0 && name.isNotEmpty()) put(id, name)
    }
}

internal fun feedGenres(ids: JSONArray?, names: Map<Int, String>): String = if (ids == null) "" else
    (0 until ids.length()).mapNotNull { names[ids.optInt(it)] }.distinct().joinToString(" · ")

internal fun genreTags(value: String): List<String> =
    value.split(',', ';', '·').map(String::trim).filter(String::isNotEmpty).distinct()

internal enum class Ownership(val label: String) { All("All"), Owned("In library"), Missing("Missing") }

internal data class CaramelFilter(val genre: String = "", val ownership: Ownership = Ownership.All) {
    val active get() = genre.isNotBlank() || ownership != Ownership.All
    fun accepts(tags: List<String>, owned: Boolean): Boolean =
        (genre.isEmpty() || genre in tags) && when (ownership) {
            Ownership.All -> true
            Ownership.Owned -> owned
            Ownership.Missing -> !owned
        }
}

// Filtering only reads the current list and metadata already loaded by the cards.
internal class TitleFilters(private val metadata: CaramelMetadata) {
    var selection by mutableStateOf(CaramelFilter())
        private set
    var open by mutableStateOf(false)

    @Composable
    fun <T> applyTo(
        rows: List<T>,
        attributes: (T) -> Pair<List<String>, Boolean>,
    ): List<T> {
        if (!open && !selection.active) return rows
        val tags = remember(rows, metadata.revision) { rows.map(attributes) }
        val visible = remember(rows, tags, selection) {
            rows.filterIndexed { i, _ -> selection.accepts(tags[i].first, tags[i].second) }
        }
        if (open) CaramelFilterSheet(selection, tags,
            onFilter = { selection = it; open = false }, dismiss = { open = false })
        if (selection.active) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                val label = listOfNotNull(selection.genre.takeIf { it.isNotBlank() },
                    selection.ownership.takeUnless { it == Ownership.All }?.label).joinToString(" · ")
                Text("$label · ${visible.size} of ${rows.size}", Modifier.weight(1f).clickable { open = true },
                    color = Accent, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                IconButton(onClick = { selection = CaramelFilter() }) { Icon(Icons.Default.Close, "Clear filters", tint = TextColor) }
            }
        }
        return visible
    }

    @Composable
    fun searchResults(rows: List<RequestSearchHit>) =
        applyTo(rows) { genreTags(it.genres).ifEmpty { metadata.cachedGenres(it.kind, it.tmdbId) } to it.inLibrary }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CaramelFilterSheet(
    initial: CaramelFilter,
    titles: List<Pair<List<String>, Boolean>>,
    onFilter: (CaramelFilter) -> Unit,
    dismiss: () -> Unit,
) {
    var filter by remember { mutableStateOf(initial) }
    val tags = titles.map { it.first }
    val matches = titles.count { (genres, owned) -> filter.accepts(genres, owned) }
    val genres = tags.flatten().distinct().sorted()
    val unknown = tags.count { it.isEmpty() }
    ModalBottomSheet(onDismissRequest = dismiss, containerColor = Surface1,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp).padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Filter titles", color = TextColor, fontSize = 21.sp, fontWeight = FontWeight.Bold,
                    modifier = Modifier.weight(1f))
                if (filter.active) DiscoverPill("Clear", false) { filter = CaramelFilter() }
                IconButton(onClick = dismiss) { Icon(Icons.Default.Close, "Close filters", tint = Muted) }
            }
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text("Library", color = Muted, fontWeight = FontWeight.SemiBold)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Ownership.entries.forEach { option ->
                        DiscoverPill(option.label, option == filter.ownership) { filter = filter.copy(ownership = option) }
                    }
                }
                Text("Genre", color = Muted, fontWeight = FontWeight.SemiBold)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    DiscoverPill("All genres", filter.genre.isEmpty()) { filter = filter.copy(genre = "") }
                    genres.forEach { genre ->
                        DiscoverPill(genre, genre == filter.genre) {
                            filter = filter.copy(genre = if (genre == filter.genre) "" else genre)
                        }
                    }
                }
                if (unknown > 0) Text("Genre unavailable for $unknown of ${tags.size} titles. All genres includes them.",
                    color = Muted, fontSize = 13.sp)
            }
            DiscoverPill(if (matches == 1) "Show 1 title" else "Show $matches titles", true) { onFilter(filter) }
        }
    }
}
