package dev.popcorn.tv

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.*
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.*
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.*
import coil.compose.AsyncImage
import coil.request.ImageRequest
import kotlinx.coroutines.delay

val Night = Color(0xff100f19)
val Paper = Color(0xfffff6ec)
val Peach = Color(0xffffa080)
val Haze = Color(0xffc7c1d3)
val Plum = Color(0xff292536)

@Composable
fun Brand() {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Canvas(Modifier.size(24.dp)) {
            for (i in 0..2) {
                val x = size.width * (.12f + i * .30f)
                drawLine(Peach, Offset(x, size.height * .83f), Offset(x + size.width * .16f,
                    size.height * if (i == 1) .38f else .17f), size.width * .19f, StrokeCap.Round)
            }
        }
        Text("marquee", color = Paper, fontSize = 21.sp, fontWeight = FontWeight.Black, letterSpacing = (-1).sp)
    }
}

@Composable
fun Caption(text: String, color: Color = Peach) {
    Text(text.uppercase(), color = color, fontSize = 11.sp, fontWeight = FontWeight.Bold,
        letterSpacing = 1.6.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
}

@Composable
fun FocusButton(label: String, primary: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) {
    var focus by remember { mutableStateOf(false) }
    Box(modifier.clip(CircleShape)
        .background(if (focus) Peach else if (primary) Paper else Plum)
        .onFocusChanged { focus = it.isFocused }.clickable(onClick = onClick)
        .padding(horizontal = 18.dp, vertical = 10.dp), contentAlignment = Alignment.Center) {
        Text(label, color = if (focus || primary) Night else Paper, fontSize = 14.sp,
            fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
fun Artwork(title: Title, session: Session, wide: Boolean, modifier: Modifier) {
    val context = LocalContext.current
    val url = title.art(session, wide)
    if (url.isEmpty()) return
    val request = remember(session, url) {
        val key = "${accountCacheKey(session)}:$url"
        ImageRequest.Builder(context).data(url).addHeader("Authorization", "Bearer ${session.token}")
            .memoryCacheKey(key).diskCacheKey(key).crossfade(if (wide) 260 else 100).build()
    }
    AsyncImage(request, null, modifier, contentScale = ContentScale.Crop)
}

// A projection of curved light remains visible when a title has no fan art.
@Composable
fun Stage(session: Session? = null, title: Title? = null) {
    var backdrop by remember { mutableStateOf(title) }
    LaunchedEffect(title) {
        delay(130)
        backdrop = title
    }
    Box(Modifier.fillMaxSize().background(Night)) {
        Canvas(Modifier.fillMaxSize()) {
            val center = Offset(size.width * .87f, size.height * .29f)
            drawRect(Brush.radialGradient(listOf(Color(0xffb65351), Color(0xff5d3767), Night),
                center, size.width * .68f))
            repeat(32) {
                drawCircle(Paper.copy(alpha = .14f), size.width * (.12f + it * .012f),
                    center, style = Stroke(width = 1.dp.toPx()))
            }
        }
        if (session != null) backdrop?.let { Artwork(it, session, true, Modifier.fillMaxSize()) }
        Box(Modifier.fillMaxSize().background(Brush.horizontalGradient(
            0f to Night, .35f to Night.copy(.86f), .82f to Night.copy(.03f))))
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(
            0f to Night.copy(.76f), .22f to Color.Transparent, .48f to Night.copy(.2f), .88f to Night)))
    }
}

@Composable
fun Summary(title: Title, modifier: Modifier, details: Boolean = false) {
    Column(modifier, verticalArrangement = Arrangement.spacedBy(7.dp)) {
        Text(title.name, color = Paper, fontSize = if (title.name.length > 29) 32.sp else 43.sp,
            lineHeight = 44.sp, fontWeight = FontWeight.Black, letterSpacing = (-1.4).sp,
            maxLines = 2, overflow = TextOverflow.Ellipsis)
        if (title.metadata.isNotBlank()) Text(title.metadata, color = Peach, fontSize = 14.sp,
            fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (title.synopsis.isNotBlank()) Text(title.synopsis, color = Paper.copy(.9f), fontSize = 15.sp,
            lineHeight = 21.sp, maxLines = if (details) 5 else 3, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
fun Status(message: String, retry: (() -> Unit)? = null, signOut: (() -> Unit)? = null) {
    val focus = remember { FocusRequester() }
    Column(Modifier.fillMaxSize().padding(48.dp), verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally) {
        if (retry == null) CircularProgressIndicator(color = Peach)
        Spacer(Modifier.height(16.dp))
        Text(message, color = Paper, fontSize = 18.sp, maxLines = 3)
        Spacer(Modifier.height(16.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            if (retry != null) {
                FocusButton("Try again", false, Modifier.focusRequester(focus), retry)
                LaunchedEffect(Unit) { focus.requestFocus() }
            }
            if (signOut != null) FocusButton("Sign out", false, onClick = signOut)
        }
    }
}
