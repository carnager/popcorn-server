package dev.popcorn.tv

import android.os.Bundle
import android.view.KeyEvent
import android.view.WindowInsets
import android.view.WindowInsetsController
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.core.content.edit
import kotlinx.coroutines.*

class MarqueeActivity : ComponentActivity() {
    // Forward remote events to the embedded PlayerView before Compose handles focus.
    @android.annotation.SuppressLint("RestrictedApi")
    override fun dispatchKeyEvent(event: KeyEvent) =
        PlayerBackBridge.dispatch(event) || PlayerOsdBridge.dispatch(event) || super.dispatchKeyEvent(event)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (android.os.Build.VERSION.SDK_INT >= 30) {
            window.decorView.windowInsetsController?.apply {
                hide(WindowInsets.Type.systemBars())
                systemBarsBehavior = WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            }
        }
        PlaybackPrefs.load(this)
        val prefs = getSharedPreferences("account", MODE_PRIVATE)
        val server = prefs.getString("server", "").orEmpty()
        val token = prefs.getString("token", "").orEmpty()
        setContent {
            MaterialTheme(colorScheme = darkColorScheme(primary = Peach, surface = Night, onSurface = Paper)) {
                var session by remember { mutableStateOf(if (token.isBlank()) null else Session(server, token, userId = prefs.getLong("user", 0))) }
                Surface(Modifier.fillMaxSize(), color = Night) {
                    val current = session
                    if (current == null) {
                        Login(prefs.getString("server", "").orEmpty()) {
                            prefs.edit { putString("server", it.server); putString("token", it.token); putLong("user", it.userId) }
                            session = it
                        }
                    } else key(current.token) {
                        Theatre(current) {
                            prefs.edit { remove("token"); remove("user") }
                            session = null
                        }
                    }
                }
            }
        }
    }
}

private class Showing(val item: PopItem, val start: Long)

@Composable
private fun Theatre(session: Session, signOut: () -> Unit) {
    val api = remember { Api(session) }
    val browse = remember { BrowseState() }
    var home by remember { mutableStateOf<HomePayload?>(null) }
    var selected by remember { mutableStateOf<Title?>(null) }
    var showing by remember { mutableStateOf<Showing?>(null) }
    var bandwidth by remember { mutableStateOf<Int?>(null) }
    var revision by remember { mutableIntStateOf(0) }
    var failure by remember { mutableStateOf<String?>(null) }
    var lastPlayed by remember { mutableStateOf<Long?>(null) }

    LaunchedEffect(revision) {
        failure = null
        try {
            if (lastPlayed != null) delay(600) // allow the player's final progress write to arrive
            home = api.home()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failure = if (e is HttpException && e.code == 401) "Please sign in again." else
                e.message ?: "Unable to reach the server"
        }
    }
    val movie = showing
    val data = home
    val target = selected
    val error = failure
    when {
        movie != null -> key(movie) {
            fun leave() {
                if (showing !== movie) return
                lastPlayed = movie.item.id
                showing = null
                revision++
            }
            PlayerScreen(
                item = movie.item, session = session, deviceId = "", remoteCommand = null,
                initialAudioIndex = null, initialSubtitleIndex = null, initialStartPositionMs = movie.start,
                resolveTrackPrefs = true, initialBandwidthKbps = bandwidth, onBandwidthSelected = { bandwidth = it },
                onBack = ::leave, onRemoteStop = ::leave, onRemoteCommandConsumed = {},
                onPlayNext = { showing = Showing(it, 0) },
                onRestart = { showing = Showing(movie.item, it) }
            )
        }
        error != null -> Status(error, { revision++ }, signOut)
        data == null -> Status("Opening your library…")
        target != null -> {
            BackHandler { selected = null }
            Details(session, api, data, target, lastPlayed,
                play = { item, position -> showing = Showing(item, position) },
                update = { home = it })
        }
        else -> Browse(session, api, data, browse, open = {
            lastPlayed = null
            selected = it
        }, refresh = { revision++ }, signOut = signOut)
    }
}
