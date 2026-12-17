package dev.popcorn.companion

import android.content.Context
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.LocalConfiguration
import android.content.res.Configuration
import android.content.pm.ActivityInfo
import android.os.Build
import android.view.View
import android.view.WindowInsets
import android.view.WindowInsetsController
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Cast
import androidx.compose.material.icons.filled.Forward30
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.LiveTv
import androidx.compose.material.icons.filled.MusicNote
import androidx.compose.material.icons.filled.Pause
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.PhoneAndroid
import androidx.compose.material.icons.filled.Replay30
import androidx.compose.material.icons.filled.SkipNext
import androidx.compose.material.icons.filled.Speed
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.filled.FullscreenExit
import androidx.compose.ui.graphics.Brush
import androidx.compose.material.icons.filled.SubdirectoryArrowRight
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.ElevatedCard
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Slider
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.common.Player
import androidx.media3.common.VideoSize
import androidx.media3.ui.PlayerView
import coil.compose.AsyncImage
import kotlinx.coroutines.delay

private fun boundarySeekTarget(currentMs: Long, forward: Boolean): Long {
    val step = 30_000L
    return if (forward) {
        ((currentMs / step) + 1L) * step
    } else {
        (((currentMs - 1L).coerceAtLeast(0L) / step) * step).coerceAtLeast(0L)
    }
}

private fun boundarySeekDelta(currentMs: Long, forward: Boolean): Long = boundarySeekTarget(currentMs, forward) - currentMs

@Composable
fun MiniPlayer(session: Session, state: PlayerState, onPhone: Boolean, onPlayPause: () -> Unit, onSeek: (Long) -> Unit, onClick: () -> Unit) {
    val targetFraction = if (state.durationMs > 0) (state.positionMs.toFloat() / state.durationMs.toFloat()).coerceIn(0f, 1f) else 0f
    val fraction by animateFloatAsState(targetValue = targetFraction, animationSpec = tween(350), label = "miniProgress")
    ElevatedCard(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 7.dp).border(1.dp, Line.copy(alpha = .75f), RoundedCornerShape(15.dp)).animateContentSize(tween(180)),
        colors = CardDefaults.elevatedCardColors(containerColor = Surface1),
        elevation = CardDefaults.elevatedCardElevation(defaultElevation = 0.dp),
        shape = RoundedCornerShape(15.dp),
    ) {
        LinearProgressIndicator(progress = { fraction }, modifier = Modifier.fillMaxWidth().height(3.dp), color = MaterialTheme.colorScheme.primary, trackColor = Line)
        Row(
            Modifier
                .fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 12.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(48.dp).clip(RoundedCornerShape(9.dp)).background(Surface2).border(1.dp, Line, RoundedCornerShape(9.dp)), contentAlignment = Alignment.Center) {
                if (state.itemId > 0) {
                    AuthAsyncImage(session, imageUrl(session, state.itemId, 0, width = ArtworkThumb), contentDescription = null, modifier = Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                } else {
                    Text("♪", color = Muted, fontSize = 20.sp)
                }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(state.title, color = TextColor, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                // State and time, which is what this line is for. Where it
                // plays is the icon; the device name filled the line before
                // and pushed both off it.
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Icon(if (onPhone) Icons.Default.PhoneAndroid else Icons.Default.Cast, contentDescription = if (onPhone) "On this phone" else "On the TV", tint = Muted, modifier = Modifier.size(13.dp))
                    Text(
                        "${state.state.ifBlank { "idle" }.replaceFirstChar { it.uppercase() }} · ${formatTime(state.positionMs)} / ${formatTime(state.durationMs)}",
                        color = Muted,
                        fontSize = 12.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            IconButton(onClick = { onSeek(boundarySeekDelta(state.positionMs, forward = false)) }) {
                Icon(Icons.Default.Replay30, contentDescription = "Back 30 seconds", tint = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            IconButton(onClick = onPlayPause) {
                Icon(if (state.state == "playing") Icons.Default.Pause else Icons.Default.PlayArrow, contentDescription = "Play or pause", tint = Accent)
            }
            IconButton(onClick = { onSeek(boundarySeekDelta(state.positionMs, forward = true)) }) {
                Icon(Icons.Default.Forward30, contentDescription = "Forward 30 seconds", tint = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

@Composable
fun RemotePage(
    session: Session,
    state: PlayerState,
    devices: List<Device>,
    selectedDevice: Device?,
    playbackTarget: PlaybackTarget,
    onSelectPhone: () -> Unit,
    onSelectDevice: (Device) -> Unit,
    onBack: () -> Unit,
    onPause: () -> Unit,
    onResume: () -> Unit,
    onStop: () -> Unit,
    onSeek: (Long) -> Unit,
    onSeekTo: (Long) -> Unit,
    onJump: () -> Unit,
    selectedBandwidth: Int?,
    onBandwidth: (Int?) -> Unit,
) {
    val duration = state.durationMs.coerceAtLeast(0)
    val position = state.positionMs.coerceIn(0, if (duration > 0) duration else Long.MAX_VALUE)
    var scrub by remember(state.title, duration) { mutableStateOf(position.toFloat()) }
    var dragging by remember(state.title, duration) { mutableStateOf(false) }
    var showBandwidthDialog by remember { mutableStateOf(false) }
    var showTargetDialog by remember { mutableStateOf(false) }
    LaunchedEffect(position) {
        if (!dragging) scrub = position.toFloat()
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize().background(Bg).statusBarsPadding().navigationBarsPadding().animateContentSize(tween(180)),
        contentPadding = PaddingValues(horizontal = 22.dp, vertical = 26.dp),
        verticalArrangement = Arrangement.spacedBy(22.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        item {
            Box(Modifier.fillMaxWidth()) {
                Text("⌄", color = TextColor, fontSize = 34.sp, modifier = Modifier.align(Alignment.CenterStart).clickable(onClick = onBack).padding(8.dp))
                PlaybackTargetButton(
                    label = selectedDevice?.displayName() ?: "Choose TV",
                    icon = Icons.Default.LiveTv,
                    modifier = Modifier.align(Alignment.Center).widthIn(max = 210.dp),
                    onClick = { showTargetDialog = true },
                )
            }
        }
        item {
            Box(Modifier.fillMaxWidth(.78f).aspectRatio(1f).clip(RoundedCornerShape(26.dp)).background(Surface2), contentAlignment = Alignment.Center) {
                if (state.itemId > 0) {
                    AuthAsyncImage(session, imageUrl(session, state.itemId, 0, width = ArtworkFull), contentDescription = null, modifier = Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
                } else {
                    Text("♪", color = Muted, fontSize = 56.sp)
                }
            }
        }
        item {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(state.title.ifBlank { "${selectedDevice?.displayName() ?: "TV"} idle" }, color = TextColor, fontSize = 26.sp, fontWeight = FontWeight.Black, maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text("${state.state.ifBlank { "idle" }} on ${selectedDevice?.displayName() ?: "TV"}", color = Muted, fontSize = 17.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        item {
            Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Slider(
                    value = scrub,
                    onValueChange = {
                        dragging = true
                        scrub = it
                    },
                    onValueChangeFinished = {
                        dragging = false
                        onSeekTo(scrub.toLong())
                    },
                    valueRange = 0f..duration.coerceAtLeast(1).toFloat(),
                )
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text(formatTime(if (dragging) scrub.toLong() else position), color = Muted, fontSize = 13.sp, fontWeight = FontWeight.Bold)
                    Text(formatTime(duration), color = Muted, fontSize = 13.sp, fontWeight = FontWeight.Bold)
                }
            }
        }
        item {
            Row(horizontalArrangement = Arrangement.SpaceEvenly, verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                IconButton(onClick = { onSeek(boundarySeekDelta(position, forward = false)) }, modifier = Modifier.size(64.dp)) {
                    Icon(Icons.Default.Replay30, contentDescription = "Back 30 seconds", tint = MaterialTheme.colorScheme.onBackground, modifier = Modifier.size(38.dp))
                }
                Surface(
                    modifier = Modifier.size(92.dp),
                    shape = RoundedCornerShape(999.dp),
                    color = MaterialTheme.colorScheme.primary,
                    contentColor = MaterialTheme.colorScheme.onPrimary,
                ) {
                    Box(
                        Modifier
                            .fillMaxSize()
                            .pointerInput(state.state) {
                                detectTapGestures(
                                    onTap = { if (state.state == "playing") onPause() else onResume() },
                                    onLongPress = { onStop() },
                                )
                            },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(if (state.state == "playing") Icons.Default.Pause else Icons.Default.PlayArrow, contentDescription = "Play or pause. Long press to stop.", modifier = Modifier.size(44.dp))
                    }
                }
                IconButton(onClick = { onSeek(boundarySeekDelta(position, forward = true)) }, modifier = Modifier.size(64.dp)) {
                    Icon(Icons.Default.Forward30, contentDescription = "Forward 30 seconds", tint = MaterialTheme.colorScheme.onBackground, modifier = Modifier.size(38.dp))
                }
            }
        }
        item {
            Row(horizontalArrangement = Arrangement.SpaceEvenly, modifier = Modifier.fillMaxWidth()) {
                PlayerMaterialIconButton("Jump", Icons.Default.SubdirectoryArrowRight, onJump)
                PlayerMaterialIconButton(BandwidthOptions.firstOrNull { it.kbps == selectedBandwidth }?.label ?: "Direct", Icons.Default.Speed, { showBandwidthDialog = true })
            }
        }
    }

    if (showBandwidthDialog) {
        BandwidthDialog(
            selectedBandwidth = selectedBandwidth,
            onDismiss = { showBandwidthDialog = false },
            onBandwidth = {
                onBandwidth(it)
                showBandwidthDialog = false
            },
        )
    }
    if (showTargetDialog) {
        PlaybackTargetSheet(
            devices = devices,
            selectedDevice = selectedDevice,
            playbackTarget = playbackTarget,
            phoneStatus = "Control phone playback",
            deviceStatus = state.state.ifBlank { "idle" },
            onDismiss = { showTargetDialog = false },
            onSelectPhone = { showTargetDialog = false; onSelectPhone() },
            onSelectDevice = { showTargetDialog = false; onSelectDevice(it) },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun LocalPlayerPage(
    session: Session,
    api: Api,
    player: ExoPlayer,
    item: PopItem,
    state: PhonePlaybackState,
    selectedAudio: Int?,
    selectedSubtitle: Int?,
    selectedBandwidth: Int?,
    devices: List<Device>,
    selectedDevice: Device?,
    onSelectDevice: (Device) -> Unit,
    onAudio: (Int?) -> Unit,
    onSubtitle: (Int?) -> Unit,
    onBandwidth: (Int?) -> Unit,
    onBack: () -> Unit,
    onStop: () -> Unit,
    onSeekTo: (Long) -> Unit,
    onError: (String) -> Unit,
    nextEpisode: PopItem? = null,
    upNextDismissed: Boolean = false,
    onDismissUpNext: () -> Unit = {},
    onPlayNext: () -> Unit = {},
) {
    val context = LocalContext.current
    var streams by remember(item.id) { mutableStateOf<List<StreamInfo>>(emptyList()) }
    var scrub by remember(item.id) { mutableStateOf(state.positionMs.toFloat()) }
    var dragging by remember(item.id) { mutableStateOf(false) }
    var showQuality by remember { mutableStateOf(false) }
    var showAudio by remember { mutableStateOf(false) }
    var showSubtitles by remember { mutableStateOf(false) }
    var fullscreen by remember { mutableStateOf(false) }
    // Fullscreen from the button holds landscape; from turning the phone it
    // follows the phone, so turning it back upright leaves fullscreen again.
    var lockLandscape by remember { mutableStateOf(false) }
    var rotatedIntoFullscreen by remember { mutableStateOf(false) }
    val orientation = LocalConfiguration.current.orientation
    // Double-taps add up and seek once they stop: a seek on a transcoded
    // stream restarts it, so five taps should not mean five restarts.
    var pendingSeekMs by remember(item.id) { mutableStateOf(0L) }
    // In the PiP window only the video shows.
    val inPip = PipState.inPip
    var videoAspect by remember { mutableStateOf(player.videoSize.let { pipAspect(it.width, it.height, it.pixelWidthHeightRatio) }) }
    var controlsVisible by remember { mutableStateOf(true) }
    var showTargetDialog by remember { mutableStateOf(false) }
    val audioTracks = streams.filter { it.type == "audio" }
    val subtitleTracks = streams.filter { it.type == "subtitle" }
    val duration = state.durationMs.coerceAtLeast(item.durationMs).coerceAtLeast(0)
    val position = state.positionMs.coerceIn(0, if (duration > 0) duration else Long.MAX_VALUE)
    val menuOpen = showQuality || showAudio || showSubtitles

    fun revealControls() {
        controlsVisible = true
    }

    BackHandler(onBack = onBack)

    DisposableEffect(fullscreen, lockLandscape) {
        setImmersive(context, fullscreen, lockLandscape)
        onDispose { setImmersive(context, false, false) }
    }

    DisposableEffect(player) {
        val listener = object : Player.Listener {
            override fun onVideoSizeChanged(videoSize: VideoSize) {
                videoAspect = pipAspect(videoSize.width, videoSize.height, videoSize.pixelWidthHeightRatio)
            }
        }
        player.addListener(listener)
        onDispose { player.removeListener(listener) }
    }

    // Leaving the app shrinks the video into a window while it plays here;
    // paused, or off this page, leaving is just leaving.
    val pipWanted = state.state == "playing" || state.state == "buffering"
    DisposableEffect(pipWanted, videoAspect) {
        val activity = context as? ComponentActivity
        PipState.allowed = pipWanted
        PipState.aspect = videoAspect
        activity?.updatePipParams()
        onDispose {
            PipState.allowed = false
            activity?.updatePipParams()
        }
    }

    LaunchedEffect(orientation) {
        if (orientation == Configuration.ORIENTATION_LANDSCAPE) {
            if (!fullscreen) {
                fullscreen = true
                rotatedIntoFullscreen = true
            }
        } else if (rotatedIntoFullscreen) {
            fullscreen = false
            rotatedIntoFullscreen = false
        }
    }

    val currentPosition by rememberUpdatedState(position)
    val currentDuration by rememberUpdatedState(duration)
    LaunchedEffect(pendingSeekMs) {
        if (pendingSeekMs == 0L) return@LaunchedEffect
        delay(650)
        val upper = if (currentDuration > 0) currentDuration else Long.MAX_VALUE
        onSeekTo((currentPosition + pendingSeekMs).coerceIn(0, upper))
        pendingSeekMs = 0L
    }

    LaunchedEffect(item.id) {
        runCatching { api.streams(item.id) }
            .onSuccess { streams = it }
            .onFailure { onError(it.message ?: "Could not load streams") }
    }

    LaunchedEffect(position) {
        if (!dragging) scrub = position.toFloat()
    }

    LaunchedEffect(controlsVisible, state.state, dragging, menuOpen) {
        if (controlsVisible && state.state == "playing" && !dragging && !menuOpen) {
            delay(3000)
            if (state.state == "playing" && !dragging && !menuOpen) controlsVisible = false
        }
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .then(if (fullscreen || inPip) Modifier else Modifier.statusBarsPadding().navigationBarsPadding())
            .pointerInput(Unit) {
                detectTapGestures(
                    onTap = { controlsVisible = !controlsVisible },
                    onDoubleTap = { offset ->
                        pendingSeekMs += if (offset.x < size.width / 2f) -DoubleTapSeekMs else DoubleTapSeekMs
                    },
                )
            },
    ) {
        Column(Modifier.fillMaxSize()) {
            AnimatedVisibility(
                visible = controlsVisible && !fullscreen && !inPip,
                enter = fadeIn(animationSpec = tween(140)),
                exit = fadeOut(animationSpec = tween(180)),
            ) {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .background(Color.Black.copy(alpha = .72f))
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    OutlinedButton(onClick = onBack) { Text("Back") }
                    Column(Modifier.weight(1f)) {
                        Text(displayTitle(item), color = TextColor, fontWeight = FontWeight.Black, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text("Playing on phone · ${BandwidthOptions.firstOrNull { it.kbps == selectedBandwidth }?.label ?: "Direct"}", color = Muted, fontSize = 12.sp)
                    }
                    PlaybackTargetButton("This phone", Icons.Default.PhoneAndroid) { showTargetDialog = true }
                }
            }
            AndroidView(
                modifier = Modifier.weight(1f).fillMaxWidth().background(Color.Black),
                factory = { ctx ->
                    PlayerView(ctx).apply {
                        useController = false
                        keepScreenOn = true
                        this.player = player
                    }
                },
                update = { it.player = player },
            )
        }

        AnimatedVisibility(
            visible = (controlsVisible || !player.isPlaying || dragging || menuOpen) && !inPip,
            enter = fadeIn(animationSpec = tween(140)),
            exit = fadeOut(animationSpec = tween(180)),
            modifier = Modifier.align(Alignment.BottomCenter),
        ) {
            val compact = LocalConfiguration.current.screenWidthDp >= 480 && (fullscreen || orientation == Configuration.ORIENTATION_LANDSCAPE)
            Column(
                Modifier.fillMaxWidth()
                    .background(Brush.verticalGradient(listOf(Color.Transparent, Color.Black.copy(alpha = .85f))))
                    .padding(horizontal = 16.dp, vertical = if (compact) 6.dp else 14.dp),
                verticalArrangement = Arrangement.spacedBy(if (compact) 0.dp else 8.dp),
            ) {
                val elapsed = if (dragging) scrub.toLong() else position
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(formatTime(elapsed), color = TextColor, fontSize = 12.sp)
                    Slider(
                        modifier = Modifier.weight(1f),
                        thumb = { Box(Modifier.size(12.dp).background(Accent, RoundedCornerShape(50))) },
                        track = { slider ->
                            Box(Modifier.fillMaxWidth().height(4.dp).clip(RoundedCornerShape(50)).background(Color.White.copy(alpha = .32f))) {
                                Box(Modifier.fillMaxWidth((slider.value / duration.coerceAtLeast(1)).coerceIn(0f, 1f)).height(4.dp).background(Accent))
                            }
                        },
                        value = scrub.coerceIn(0f, duration.coerceAtLeast(1).toFloat()),
                        onValueChange = {
                            revealControls()
                            dragging = true
                            scrub = it
                        },
                        onValueChangeFinished = {
                            dragging = false
                            onSeekTo(scrub.toLong())
                        },
                        valueRange = 0f..duration.coerceAtLeast(1).toFloat(),
                    )
                    Text(formatTime(duration), color = TextColor, fontSize = 12.sp)
                }
                @Composable
                fun option(label: String, icon: ImageVector, action: () -> Unit) {
                    if (compact) IconButton(onClick = action) {
                        Icon(icon, contentDescription = label, tint = TextColor)
                    } else PlayerMaterialIconButton(label, icon, action)
                }
                @Composable
                fun options() {
                    option(BandwidthOptions.firstOrNull { it.kbps == selectedBandwidth }?.label ?: "Direct", Icons.Default.Speed, { revealControls(); showQuality = true })
                    option(shortTrackLabel(audioTracks.firstOrNull { it.index == selectedAudio }, "Audio"), Icons.Default.MusicNote, { revealControls(); showAudio = true })
                    option(shortTrackLabel(subtitleTracks.firstOrNull { it.index == selectedSubtitle }, "Subs"), Icons.Default.SubdirectoryArrowRight, { revealControls(); showSubtitles = true })
                    option(if (fullscreen) "Window" else "Full", if (fullscreen) Icons.Default.FullscreenExit else Icons.Default.LiveTv, {
                        revealControls()
                        fullscreen = !fullscreen
                        lockLandscape = fullscreen && orientation != Configuration.ORIENTATION_LANDSCAPE
                        rotatedIntoFullscreen = false
                    })
                    if (nextEpisode != null) option("Next", Icons.Default.SkipNext, { revealControls(); onPlayNext() })
                }
                @Composable
                fun transport() {
                    Row(
                        if (compact) Modifier else Modifier.fillMaxWidth(),
                        horizontalArrangement = if (compact) Arrangement.Start else Arrangement.SpaceEvenly,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconButton(onClick = { revealControls(); onSeekTo(boundarySeekTarget(position, forward = false)) }) {
                            Icon(Icons.Default.Replay30, contentDescription = "Back 30 seconds", tint = TextColor, modifier = Modifier.size(if (compact) 24.dp else 34.dp))
                        }
                        Surface(
                            modifier = Modifier.size(if (compact) 48.dp else 76.dp),
                            shape = RoundedCornerShape(999.dp),
                            color = MaterialTheme.colorScheme.primary,
                            contentColor = MaterialTheme.colorScheme.onPrimary,
                        ) {
                            Box(
                                Modifier.fillMaxSize().clickable {
                                    revealControls()
                                    player.playWhenReady = !player.isPlaying
                                },
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(if (player.isPlaying) Icons.Default.Pause else Icons.Default.PlayArrow, contentDescription = "Play or pause", modifier = Modifier.size(if (compact) 28.dp else 40.dp))
                            }
                        }
                        IconButton(onClick = { revealControls(); onSeekTo(boundarySeekTarget(position, forward = true)) }) {
                            Icon(Icons.Default.Forward30, contentDescription = "Forward 30 seconds", tint = TextColor, modifier = Modifier.size(if (compact) 24.dp else 34.dp))
                        }
                    }
                }
                if (compact) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        transport()
                        Text(displayTitle(item), Modifier.weight(1f).padding(horizontal = 10.dp), color = TextColor,
                            fontSize = 14.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        options()
                        option("Stop phone playback", Icons.Default.Stop) { onStop() }
                    }
                } else {
                    transport()
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) { options() }
                    OutlinedButton(onClick = onStop, modifier = Modifier.fillMaxWidth()) { Text("Stop phone playback") }
                }
            }
        }

        if (pendingSeekMs != 0L && !inPip) {
            Text(
                "${if (pendingSeekMs > 0) "+" else "−"}${kotlin.math.abs(pendingSeekMs) / 1000}s",
                color = Color.White,
                fontWeight = FontWeight.Black,
                fontSize = 20.sp,
                modifier = Modifier
                    .align(if (pendingSeekMs > 0) Alignment.CenterEnd else Alignment.CenterStart)
                    .padding(horizontal = 36.dp)
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color.Black.copy(alpha = .55f))
                    .padding(horizontal = 18.dp, vertical = 10.dp),
            )
        }

        // The last 25 seconds of an episode: what comes next, with the choice
        // to start it now or stay. Left alone, the episode's end starts it.
        val remainingMs = duration - position
        val upNext = nextEpisode?.takeIf { !upNextDismissed && duration > 0 && remainingMs in 1..UpNextLeadMs }
        AnimatedVisibility(
            visible = upNext != null && !menuOpen && !inPip,
            enter = fadeIn(animationSpec = tween(180)),
            exit = fadeOut(animationSpec = tween(160)),
            modifier = Modifier.align(Alignment.TopEnd).padding(top = if (fullscreen) 16.dp else 64.dp, end = 16.dp),
        ) {
            val next = upNext ?: nextEpisode
            if (next != null) {
                UpNextCard(next, secondsLeft = ((remainingMs + 999) / 1000).toInt().coerceAtLeast(0), onPlay = onPlayNext, onDismiss = onDismissUpNext)
            }
        }
    }

    if (showQuality) {
        BandwidthDialog(
            selectedBandwidth = selectedBandwidth,
            onDismiss = { showQuality = false },
            onBandwidth = {
                showQuality = false
                onBandwidth(it)
            },
        )
    }
    if (showAudio) {
        TrackDialog("Audio", audioTracks, selectedAudio, "Default", { showAudio = false }, {
            showAudio = false
            onAudio(it)
        })
    }
    if (showSubtitles) {
        TrackDialog("Subtitles", subtitleTracks, selectedSubtitle, "Off", { showSubtitles = false }, {
            showSubtitles = false
            onSubtitle(it)
        })
    }
    if (showTargetDialog) {
        PlaybackTargetSheet(
            devices = devices,
            selectedDevice = selectedDevice,
            playbackTarget = PlaybackTarget.Phone,
            phoneStatus = state.state.ifBlank { "idle" },
            onDismiss = { showTargetDialog = false },
            onSelectPhone = { showTargetDialog = false },
            onSelectDevice = { showTargetDialog = false; onSelectDevice(it) },
        )
    }
}

private const val UpNextLeadMs = 25_000L

@Composable
private fun UpNextCard(episode: PopItem, secondsLeft: Int, onPlay: () -> Unit, onDismiss: () -> Unit) {
    Column(
        Modifier.widthIn(max = 280.dp).clip(RoundedCornerShape(12.dp)).background(Surface1.copy(alpha = .94f))
            .border(1.dp, Line, RoundedCornerShape(12.dp)).padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text("UP NEXT · ${secondsLeft}s", color = Accent, fontSize = 10.sp, fontWeight = FontWeight.Black, letterSpacing = 1.2.sp)
        Text(
            listOf("S%02dE%02d".format(episode.seasonNumber, episode.episodeNumber), episode.episodeTitle).filter { it.isNotBlank() }.joinToString(" · "),
            color = TextColor,
            fontWeight = FontWeight.Bold,
            fontSize = 14.sp,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(
                onClick = onPlay,
                colors = ButtonDefaults.buttonColors(containerColor = Accent, contentColor = Color.White),
                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                shape = RoundedCornerShape(8.dp),
            ) { Text("Play now", fontWeight = FontWeight.Bold, fontSize = 13.sp) }
            TextButton(onClick = onDismiss) { Text("Cancel", color = Muted, fontSize = 13.sp) }
        }
    }
}

@Composable
fun PlaybackTargetButton(label: String, icon: ImageVector, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Row(
        modifier.clip(RoundedCornerShape(7.dp)).background(Surface1).border(1.dp, Line, RoundedCornerShape(7.dp)).clickable(onClick = onClick).padding(horizontal = 10.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(5.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, contentDescription = null, tint = Accent, modifier = Modifier.size(16.dp))
        Text(label, color = TextColor, fontSize = 11.sp, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
        Icon(Icons.Default.KeyboardArrowDown, contentDescription = "Choose playback device", tint = Muted, modifier = Modifier.size(15.dp))
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PopcornBottomSheet(
    onDismiss: () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = Bg,
        contentColor = TextColor,
        tonalElevation = 0.dp,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        dragHandle = {
            Box(Modifier.padding(top = 11.dp, bottom = 5.dp).size(width = 38.dp, height = 4.dp).clip(RoundedCornerShape(99.dp)).background(Line))
        },
        content = content,
    )
}

@Composable
internal fun CastButton(onCast: (Device) -> Unit, modifier: Modifier) {
    val control = LocalPlaybackTarget.current ?: return
    var open by remember { mutableStateOf(false) }
    HeroIconButton(Icons.Default.Cast, "Cast to TV", modifier, tint = Accent) {
        control.onRefreshDevices()
        open = true
    }
    if (open) AlertDialog(
        onDismissRequest = { open = false },
        title = { Text("Cast to TV") },
        text = {
            LazyColumn {
                item { Text("Open Popcorn on your TV, then select it here.", color = Muted) }
                control.devices.forEach { device ->
                    item(key = device.id) {
                        val offline = device.offline()
                        PlaybackTargetRow(device.displayName(), if (offline) "Offline" else "Play on TV",
                            Icons.Default.LiveTv, selected = false, enabled = !offline) {
                            open = false
                            onCast(device)
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = control.onRefreshDevices) { Text("Refresh TVs") } },
        dismissButton = { TextButton(onClick = { open = false }) { Text("Cancel") } },
    )
}

@Composable
fun PlaybackTargetSheet(
    devices: List<Device>,
    selectedDevice: Device?,
    playbackTarget: PlaybackTarget,
    phoneStatus: String = "Play on this device",
    deviceStatus: String = "",
    onDismiss: () -> Unit,
    onSelectPhone: () -> Unit,
    onSelectDevice: (Device) -> Unit,
) {
    PopcornBottomSheet(onDismiss) {
        Column(Modifier.fillMaxWidth().padding(start = 18.dp, end = 18.dp, bottom = 28.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text("PLAYBACK DESTINATION", color = Accent, fontSize = 10.sp, fontWeight = FontWeight.Black, letterSpacing = 1.2.sp)
            Spacer(Modifier.height(8.dp))
            PlaybackTargetRow("This phone", phoneStatus, Icons.Default.PhoneAndroid, playbackTarget == PlaybackTarget.Phone, onClick = onSelectPhone)
            devices.forEach { device ->
                val selected = playbackTarget == PlaybackTarget.Shield && selectedDevice?.id == device.id
                PlaybackTargetRow(device.displayName(), if (device.offline()) "Offline" else if (selected) deviceStatus else "Available", Icons.Default.LiveTv, selected) { onSelectDevice(device) }
            }
            if (devices.isEmpty()) Text("No TVs are currently available.", color = Muted, fontSize = 13.sp, modifier = Modifier.padding(vertical = 16.dp))
        }
    }
}

@Composable
private fun PlaybackTargetRow(title: String, subtitle: String, icon: ImageVector, selected: Boolean, enabled: Boolean = true, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable(enabled = enabled, onClick = onClick).padding(horizontal = 10.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, contentDescription = null, tint = if (selected) Accent else Muted, modifier = Modifier.size(23.dp))
        Column(Modifier.weight(1f)) {
            Text(title, color = TextColor, fontWeight = if (selected) FontWeight.Black else FontWeight.SemiBold)
            if (subtitle.isNotBlank()) Text(subtitle, color = Muted, fontSize = 11.sp)
        }
        if (selected) Icon(Icons.Default.Check, contentDescription = "Selected", tint = Accent, modifier = Modifier.size(20.dp))
    }
}

@Composable
fun BandwidthDialog(selectedBandwidth: Int?, onDismiss: () -> Unit, onBandwidth: (Int?) -> Unit) {
    PopcornBottomSheet(onDismiss) {
        Column(Modifier.fillMaxWidth().padding(start = 18.dp, end = 18.dp, bottom = 28.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text("NOW PLAYING", color = Accent, fontSize = 10.sp, fontWeight = FontWeight.Black, letterSpacing = 1.3.sp)
            Spacer(Modifier.height(5.dp))
            Text("Target bitrate", color = TextColor, fontSize = 22.sp, fontWeight = FontWeight.Black)
            Text("Limit bandwidth by transcoding, or keep the original quality.", color = Muted, fontSize = 12.sp)
            Spacer(Modifier.height(10.dp))
            BandwidthOptions.forEach { option ->
                TrackChoice(
                    if (option.kbps == null) "Original quality (Direct)" else option.label,
                    selectedBandwidth == option.kbps,
                ) { onBandwidth(option.kbps) }
            }
        }
    }
}

// A bottom sheet rather than a dialog or an anchored dropdown: every other
// picker in the app (bandwidth, playback target, user menu) is a sheet, and
// real track labels like "German 5.1 DTS-HD MA" clip badly in a dropdown
// anchored under a full-width button.
@Composable
fun TrackDialog(title: String, tracks: List<StreamInfo>, selected: Int?, emptyLabel: String, onDismiss: () -> Unit, onSelect: (Int?) -> Unit) {
    PopcornBottomSheet(onDismiss) {
        Column(Modifier.fillMaxWidth().padding(start = 18.dp, end = 18.dp, bottom = 28.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(title.uppercase(java.util.Locale.US), color = Accent, fontSize = 10.sp, fontWeight = FontWeight.Black, letterSpacing = 1.3.sp)
            Spacer(Modifier.height(8.dp))
            TrackChoice(emptyLabel, selected == null) { onSelect(null) }
            tracks.forEach { track ->
                TrackChoice(track.label(), selected == track.index) { onSelect(track.index) }
            }
        }
    }
}

// Compact summary of a selected track, for the chips under the Play button.
@Composable
fun TrackChip(icon: ImageVector, label: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Row(
        modifier.clip(RoundedCornerShape(7.dp)).background(Surface1).border(1.dp, Line, RoundedCornerShape(7.dp))
            .clickable(onClick = onClick).padding(horizontal = 10.dp, vertical = 9.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, contentDescription = null, tint = Muted, modifier = Modifier.size(16.dp))
        Text(label, color = TextColor, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        Icon(Icons.Default.KeyboardArrowDown, contentDescription = null, tint = Muted, modifier = Modifier.size(15.dp))
    }
}

@Composable
fun PlayerMaterialIconButton(label: String, icon: ImageVector, onClick: () -> Unit) {
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(4.dp),
        modifier = Modifier.width(72.dp).clip(RoundedCornerShape(10.dp)).clickable(onClick = onClick).padding(vertical = 8.dp),
    ) {
        Icon(icon, contentDescription = label, tint = Muted, modifier = Modifier.size(28.dp))
        Text(label, color = Muted, fontSize = 10.sp, maxLines = 1, textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth())
    }
}

@Composable
fun JumpDialog(durationMs: Long, onDismiss: () -> Unit, onJump: (Long) -> Unit) {
    var value by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Jump to time") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                PopTextField(value, { value = it }, "hh:mm:ss, mm:ss, or minutes")
                if (durationMs > 0) Text("Runtime ${formatTime(durationMs)}", color = Muted, fontSize = 12.sp)
            }
        },
        confirmButton = {
            Button(onClick = { parseTimeToMs(value)?.let(onJump) }, colors = ButtonDefaults.buttonColors(containerColor = Accent, contentColor = Color.Black)) {
                Text("Jump")
            }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

private const val DoubleTapSeekMs = 10_000L

private fun setImmersive(context: Context, enabled: Boolean, lockLandscape: Boolean) {
    val activity = context as? ComponentActivity ?: return
    val window = activity.window
    if (enabled) {
        activity.requestedOrientation = if (lockLandscape) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        @Suppress("DEPRECATION")
        window.decorView.systemUiVisibility = (
            View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                or View.SYSTEM_UI_FLAG_FULLSCREEN
                or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                or View.SYSTEM_UI_FLAG_LAYOUT_STABLE
            )
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            window.insetsController?.hide(WindowInsets.Type.statusBars() or WindowInsets.Type.navigationBars())
            window.insetsController?.systemBarsBehavior = WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        }
    } else {
        activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        @Suppress("DEPRECATION")
        window.decorView.systemUiVisibility = View.SYSTEM_UI_FLAG_LAYOUT_STABLE
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            window.insetsController?.show(WindowInsets.Type.statusBars() or WindowInsets.Type.navigationBars())
        }
    }
}

fun formatTime(ms: Long): String {
    val total = (ms / 1000).coerceAtLeast(0)
    val h = total / 3600
    val m = (total % 3600) / 60
    val s = total % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, s) else "%d:%02d".format(m, s)
}

private fun parseTimeToMs(raw: String): Long? {
    val text = raw.trim()
    if (text.isBlank()) return null
    if (!text.contains(":")) {
        return text.replace(',', '.').toDoubleOrNull()?.let { (it * 60000).toLong() }
    }
    val parts = text.split(":").map { it.trim().toLongOrNull() ?: return null }
    val seconds = when (parts.size) {
        2 -> parts[0] * 60 + parts[1]
        3 -> parts[0] * 3600 + parts[1] * 60 + parts[2]
        else -> return null
    }
    return seconds * 1000
}

private fun shortTrackLabel(track: StreamInfo?, fallback: String): String {
    if (track == null) return fallback
    return track.language.takeIf { it.isNotBlank() }?.uppercase()
        ?: track.title.takeIf { it.isNotBlank() }?.take(10)
        ?: fallback
}
