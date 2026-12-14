package dev.popcorn.companion

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.Logout
import androidx.compose.material.icons.automirrored.filled.VolumeUp
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.Block
import androidx.compose.material.icons.filled.Cast
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.filled.Language
import androidx.compose.material.icons.filled.PhoneAndroid
import androidx.compose.material.icons.filled.QrCodeScanner
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.SystemUpdate
import androidx.compose.material.icons.filled.Subtitles
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.material3.IconButton
import androidx.compose.material3.TopAppBarScrollBehavior
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.material.icons.filled.Search
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// Where playback goes, and the means to change it: read by the top bar and,
// on pages that draw their artwork under the status bar instead of a bar, by
// the hero's own round button.
class PlaybackTargetControl(
    val playbackTarget: PlaybackTarget,
    val devices: List<Device>,
    val selectedDevice: Device?,
    val deviceStatus: String,
    val onSelectPhone: () -> Unit,
    val onSelectDevice: (Device) -> Unit,
    val onRefreshDevices: () -> Unit,
)

val LocalPlaybackTarget = compositionLocalOf<PlaybackTargetControl?> { null }

@Composable
fun PlaybackTargetSwitcher(control: PlaybackTargetControl, compact: Boolean, modifier: Modifier = Modifier) {
    var sheetOpen by remember { mutableStateOf(false) }
    val onPhone = control.playbackTarget == PlaybackTarget.Phone
    val icon = if (onPhone) Icons.Default.PhoneAndroid else Icons.Default.Cast
    val open = {
        control.onRefreshDevices()
        sheetOpen = true
    }
    if (compact) {
        HeroIconButton(icon, if (onPhone) "Playing on this phone. Choose playback device" else "Playing on the TV. Choose playback device", modifier, tint = Accent, onClick = open)
    } else {
        PlaybackTargetButton(
            label = if (onPhone) "This phone" else control.selectedDevice?.displayName() ?: "Choose TV",
            icon = icon,
            modifier = modifier,
            onClick = open,
        )
    }
    if (sheetOpen) {
        PlaybackTargetSheet(
            devices = control.devices,
            selectedDevice = control.selectedDevice,
            playbackTarget = control.playbackTarget,
            phoneStatus = "Play on this device",
            deviceStatus = control.deviceStatus,
            onDismiss = { sheetOpen = false },
            onSelectPhone = { sheetOpen = false; control.onSelectPhone() },
            onSelectDevice = { sheetOpen = false; control.onSelectDevice(it) },
        )
    }
}

// The round, scrimmed button that sits on artwork: back, and the playback
// device on hero pages.
@Composable
fun HeroIconButton(icon: ImageVector, description: String, modifier: Modifier = Modifier, tint: Color = Color.White, onClick: () -> Unit) {
    Box(
        modifier.size(40.dp).clip(CircleShape).background(Color.Black.copy(alpha = .58f))
            .border(1.dp, Color.White.copy(alpha = .13f), CircleShape).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = description, tint = tint, modifier = Modifier.size(20.dp))
    }
}

// The bar is the mark, search, the playback device and the user: the
// "Cinnamon" wordmark cost the device name its room, and search had to float
// over the posters for want of a place here. It slides away while scrolling
// down and comes back on the way up.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CompanionTopAppBar(
    session: Session,
    target: PlaybackTargetControl,
    scrollBehavior: TopAppBarScrollBehavior,
    onSearch: () -> Unit,
    onHistory: () -> Unit,
    onWatchlist: () -> Unit,
    onNotInterested: () -> Unit,
    onScan: () -> Unit,
    showUpdate: Boolean,
    onUpdate: () -> Unit,
    onSetMetadataLanguage: (String) -> Unit,
    onLogout: () -> Unit,
) {
    var userMenuOpen by remember { mutableStateOf(false) }
    var userMenuPage by remember { mutableStateOf(UserMenuPage.Root) }

    TopAppBar(
        title = { CinnamonBrand(showName = false, markSize = 28) },
        actions = {
            IconButton(onClick = onSearch) {
                Icon(Icons.Default.Search, contentDescription = "Search", tint = TextColor)
            }
            PlaybackTargetSwitcher(target, compact = false, modifier = Modifier.padding(start = 2.dp, end = 10.dp).widthIn(max = 200.dp))
            UserAvatar(
                session = session,
                size = 34,
                showUpdate = showUpdate,
                modifier = Modifier.padding(end = 10.dp).clickable {
                    userMenuPage = UserMenuPage.Root
                    userMenuOpen = true
                },
            )
        },
        scrollBehavior = scrollBehavior,
        colors = TopAppBarDefaults.topAppBarColors(containerColor = Bg, scrolledContainerColor = Surface1, titleContentColor = TextColor, actionIconContentColor = Muted),
    )

    if (userMenuOpen) {
        UserMenuSheet(
            session = session,
            page = userMenuPage,
            showUpdate = showUpdate,
            onPage = { userMenuPage = it },
            onDismiss = { userMenuOpen = false; userMenuPage = UserMenuPage.Root },
            onHistory = { userMenuOpen = false; userMenuPage = UserMenuPage.Root; onHistory() },
            onWatchlist = { userMenuOpen = false; userMenuPage = UserMenuPage.Root; onWatchlist() },
            onNotInterested = { userMenuOpen = false; userMenuPage = UserMenuPage.Root; onNotInterested() },
            onScan = { userMenuOpen = false; onScan() },
            onRefreshDevices = { userMenuOpen = false; target.onRefreshDevices() },
            onUpdate = { userMenuOpen = false; onUpdate() },
            onSetMetadataLanguage = { lang ->
                onSetMetadataLanguage(lang)
                userMenuPage = UserMenuPage.Root
            },
            onLogout = { userMenuOpen = false; onLogout() },
        )
    }
}

private enum class UserMenuPage { Root, Audio, Subtitles, SynopsisLanguage }

private val synopsisLanguageOptions = listOf(
    "en-US" to "English",
    "de-DE" to "Deutsch",
    "fr-FR" to "Français",
    "es-ES" to "Español",
    "it-IT" to "Italiano",
    "nl-NL" to "Nederlands",
    "pl-PL" to "Polski",
    "pt-BR" to "Português",
    "tr-TR" to "Türkçe",
    "ja-JP" to "日本語",
    "ko-KR" to "한국어",
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun UserMenuSheet(
    session: Session,
    page: UserMenuPage,
    showUpdate: Boolean,
    onPage: (UserMenuPage) -> Unit,
    onDismiss: () -> Unit,
    onHistory: () -> Unit,
    onWatchlist: () -> Unit,
    onNotInterested: () -> Unit,
    onScan: () -> Unit,
    onRefreshDevices: () -> Unit,
    onUpdate: () -> Unit,
    onSetMetadataLanguage: (String) -> Unit,
    onLogout: () -> Unit,
) {
    val context = LocalContext.current
    val audioOptions = listOf("" to "Track default") + prefLanguageChoices
    val subtitleOptions = listOf(
        PlaybackPrefs.SUBS_OFF to "Off",
        PlaybackPrefs.TRACK_DEFAULT to "Track default",
    ) + prefLanguageChoices
    val currentSynopsisLang = session.metadataLanguage.ifBlank { "en-US" }
    PopcornBottomSheet(onDismiss) {
        Column(Modifier.fillMaxWidth().padding(start = 20.dp, end = 20.dp, bottom = 24.dp)) {
            Text(
                when (page) {
                    UserMenuPage.Root -> "USER MENU"
                    UserMenuPage.Audio -> "PREFERRED AUDIO"
                    UserMenuPage.Subtitles -> "PREFERRED SUBTITLES"
                    UserMenuPage.SynopsisLanguage -> "SYNOPSIS LANGUAGE"
                },
                color = Accent,
                fontSize = 10.sp,
                fontWeight = FontWeight.Black,
                letterSpacing = 1.4.sp,
            )
            Spacer(Modifier.height(7.dp))
            Text(
                when (page) {
                    UserMenuPage.Root -> session.displayName.ifBlank { session.username }.ifBlank { "Cinnamon user" }
                    UserMenuPage.SynopsisLanguage -> "Remote metadata (synced)"
                    else -> "Playback languages"
                },
                color = TextColor,
                fontSize = 22.sp,
                fontWeight = FontWeight.Black,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (page == UserMenuPage.Root) {
                val server = android.net.Uri.parse(session.server)
                val host = server.host.orEmpty()
                val port = if (server.port > 0) ":${server.port}" else ""
                Text(
                    "Cinnamon ${BuildConfig.VERSION_NAME}  ·  popcornd $host$port",
                    color = Muted,
                    fontSize = 12.sp,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.height(18.dp))
            when (page) {
                UserMenuPage.Root -> {
                    UserMenuAction("Watchlist", Icons.Default.Bookmark, onClick = onWatchlist)
                    UserMenuAction("Watch history", Icons.Default.History, onClick = onHistory)
                    UserMenuAction("Not interested", Icons.Default.Block, onClick = onNotInterested)
                    UserMenuAction(
                        "Synopsis language",
                        Icons.Default.Language,
                        detail = synopsisLanguageOptions.firstOrNull { it.first.equals(currentSynopsisLang, ignoreCase = true) }?.second ?: currentSynopsisLang,
                        onClick = { onPage(UserMenuPage.SynopsisLanguage) },
                    )
                    UserMenuAction(
                        "Preferred audio",
                        Icons.AutoMirrored.Filled.VolumeUp,
                        detail = audioOptions.firstOrNull { it.first == PlaybackPrefs.audioLang }?.second.orEmpty(),
                        onClick = { onPage(UserMenuPage.Audio) },
                    )
                    UserMenuAction(
                        "Preferred subtitles",
                        Icons.Default.Subtitles,
                        detail = subtitleOptions.firstOrNull { it.first == PlaybackPrefs.subtitleLang }?.second.orEmpty(),
                        onClick = { onPage(UserMenuPage.Subtitles) },
                    )
                    UserMenuAction("Scan QR code", Icons.Default.QrCodeScanner, onClick = onScan)
                    UserMenuAction("Refresh devices", Icons.Default.Refresh, onClick = onRefreshDevices)
                    if (showUpdate) UserMenuAction("Update app", Icons.Default.SystemUpdate, tint = Accent, onClick = onUpdate)
                    UserMenuAction("Logout", Icons.AutoMirrored.Filled.Logout, onClick = onLogout)
                }
                UserMenuPage.SynopsisLanguage -> {
                    UserMenuAction("Back", Icons.AutoMirrored.Filled.ArrowBack, onClick = { onPage(UserMenuPage.Root) })
                    synopsisLanguageOptions.forEach { option ->
                        UserMenuAction(
                            option.second,
                            Icons.Default.Language,
                            selected = currentSynopsisLang.equals(option.first, ignoreCase = true),
                            onClick = { onSetMetadataLanguage(option.first) },
                        )
                    }
                }
                UserMenuPage.Audio -> {
                    UserMenuAction("Back", Icons.AutoMirrored.Filled.ArrowBack, onClick = { onPage(UserMenuPage.Root) })
                    audioOptions.forEach { option ->
                        UserMenuAction(
                            option.second,
                            Icons.AutoMirrored.Filled.VolumeUp,
                            selected = PlaybackPrefs.audioLang == option.first,
                            onClick = {
                                PlaybackPrefs.setAudio(context, option.first)
                                onPage(UserMenuPage.Root)
                            },
                        )
                    }
                }
                UserMenuPage.Subtitles -> {
                    UserMenuAction("Back", Icons.AutoMirrored.Filled.ArrowBack, onClick = { onPage(UserMenuPage.Root) })
                    subtitleOptions.forEach { option ->
                        UserMenuAction(
                            option.second,
                            Icons.Default.Subtitles,
                            selected = PlaybackPrefs.subtitleLang == option.first,
                            onClick = {
                                PlaybackPrefs.setSubtitle(context, option.first)
                                onPage(UserMenuPage.Root)
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun UserMenuAction(label: String, icon: ImageVector, tint: Color = Muted, detail: String = "", selected: Boolean = false, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().height(54.dp).clickable(onClick = onClick).padding(horizontal = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(20.dp))
        Text(label, color = if (tint == Accent) Accent else TextColor, fontSize = 14.sp, fontWeight = FontWeight.Bold, modifier = Modifier.weight(1f))
        if (detail.isNotBlank()) Text(detail, color = Muted, fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (selected) Icon(Icons.Default.Check, contentDescription = "Selected", tint = Accent, modifier = Modifier.size(18.dp))
    }
}

@Composable
private fun UserAvatar(session: Session, size: Int, modifier: Modifier = Modifier, showUpdate: Boolean = false) {
    val label = session.displayName.ifBlank { session.username }.ifBlank { "User" }
    val initials = label.split(Regex("\\s+")).filter { it.isNotBlank() }.take(2).joinToString("") { it.take(1).uppercase() }.ifBlank { "C" }
    val avatarUrl = if (session.userId > 0 && session.avatar.isNotBlank()) "${session.server}/api/users/${session.userId}/avatar?v=${session.avatar}" else ""
    Box(modifier.size(size.dp)) {
        Box(
            Modifier.fillMaxWidth().height(size.dp).clip(CircleShape).background(Surface3).border(1.dp, if (showUpdate) Accent else Line, CircleShape),
            contentAlignment = Alignment.Center,
        ) {
            if (avatarUrl.isNotBlank()) {
                AuthAsyncImage(session, avatarUrl, label, Modifier.fillMaxWidth().height(size.dp), ContentScale.Crop)
            } else {
                Text(initials, color = Accent, fontSize = (size * .34f).sp, fontWeight = FontWeight.Black)
            }
        }
        if (showUpdate) Box(Modifier.align(Alignment.TopEnd).size(10.dp).clip(CircleShape).background(Accent).border(2.dp, Bg, CircleShape))
    }
}
