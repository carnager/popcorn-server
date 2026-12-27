package dev.popcorn.tv

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.*
import androidx.compose.ui.unit.*
import kotlinx.coroutines.*
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

fun serverAddress(value: String): String? {
    val input = value.trim()
    val address = (if ("://" in input) input else "http://$input").toHttpUrlOrNull() ?: return null
    if (address.username.isNotEmpty() || address.password.isNotEmpty() ||
        address.query != null || address.fragment != null) return null
    return address.toString().trimEnd('/')
}

@Composable
fun Login(saved: String, signIn: (Session) -> Unit) {
    var address by remember { mutableStateOf(saved) }
    var name by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val fields = remember { List(3) { FocusRequester() } }
    fun submit() {
        if (busy) return
        val server = serverAddress(address)
        if (server == null || name.isBlank() || password.isBlank()) {
            error = "Enter a server address, username and password."
            return
        }
        busy = true
        error = ""
        scope.launch {
            try {
                signIn(Api(Session(server, "")).login(name.trim(), password))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = if (e is HttpException && e.code == 401) "Check your username and password."
                    else "Could not sign in. Check your server address and connection."
            } finally { busy = false }
        }
    }
    Stage()
    Row(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(horizontal = 64.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Brand()
            Spacer(Modifier.height(18.dp))
            Text("House lights\ndown.", color = Paper, fontSize = 52.sp, lineHeight = 52.sp,
                fontWeight = FontWeight.Black, letterSpacing = (-2).sp)
            Text("Sign in to your Popcorn server.", color = Haze, fontSize = 16.sp)
        }
        Surface(color = Night.copy(.9f), shape = androidx.compose.foundation.shape.RoundedCornerShape(24.dp)) {
            Column(Modifier.width(360.dp).padding(28.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Caption("Your server")
                listOf(address, name, password).forEachIndexed { index, text ->
                    OutlinedTextField(text, {
                        when (index) {
                            0 -> address = it
                            1 -> name = it
                            else -> password = it
                        }
                    }, Modifier.fillMaxWidth().focusRequester(fields[index]), singleLine = true,
                        label = { Text(listOf("Server URL", "Username", "Password")[index]) },
                        placeholder = { if (index == 0) Text("http://server:8097") },
                        visualTransformation = if (index == 2) PasswordVisualTransformation() else VisualTransformation.None,
                        keyboardOptions = KeyboardOptions(
                            keyboardType = listOf(KeyboardType.Uri, KeyboardType.Text, KeyboardType.Password)[index],
                            imeAction = if (index == 2) ImeAction.Done else ImeAction.Next),
                        keyboardActions = KeyboardActions(onNext = { fields[index + 1].requestFocus() }, onDone = { submit() }))
                }
                if (error.isNotEmpty()) Text(error, color = Peach, fontSize = 13.sp)
                Spacer(Modifier.height(3.dp))
                FocusButton(if (busy) "Connecting…" else "Sign in", false, Modifier.fillMaxWidth(), ::submit)
            }
        }
    }
    LaunchedEffect(Unit) { fields[if (saved.isBlank()) 0 else 1].requestFocus() }
}

@Composable
fun Settings(session: Session, user: User, refresh: () -> Unit, signOut: () -> Unit) {
    val context = LocalContext.current
    val first = remember { FocusRequester() }
    Stage()
    Row(Modifier.fillMaxSize().padding(54.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            Brand()
            Text(user.displayName.ifBlank { user.username }, fontSize = 32.sp, fontWeight = FontWeight.Bold)
            Text(session.server, color = Haze, fontSize = 15.sp)
        }
        Column(Modifier.width(360.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Caption("Playback")
            FocusButton("Engine    ·    " + if (PlaybackPrefs.useMpv) "libmpv" else "ExoPlayer",
                false, Modifier.fillMaxWidth().focusRequester(first)) {
                PlaybackPrefs.setEngine(context, if (PlaybackPrefs.useMpv) "exo" else "mpv")
            }
            Preference("Audio", listOf("" to "Track default") + prefLanguageChoices, PlaybackPrefs.audioLang) {
                PlaybackPrefs.setAudio(context, it)
            }
            Preference("Subtitles", subtitlePrefChoices, PlaybackPrefs.subtitleLang) {
                PlaybackPrefs.setSubtitle(context, it)
            }
            Spacer(Modifier.height(8.dp))
            Caption("Account")
            FocusButton("Refresh library", false, Modifier.fillMaxWidth(), refresh)
            FocusButton("Sign out", false, Modifier.fillMaxWidth(), signOut)
        }
    }
    LaunchedEffect(Unit) { first.requestFocus() }
}

@Composable
private fun Preference(label: String, values: List<Pair<String, String>>, selected: String, set: (String) -> Unit) {
    val index = values.indexOfFirst { it.first == selected }.coerceAtLeast(0)
    FocusButton("$label    ·    ${values[index].second}", false, Modifier.fillMaxWidth()) {
        set(values[(index + 1) % values.size].first)
    }
}
