package dev.popcorn.api

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.pm.PackageManager
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

fun openTrailer(
    context: Context, scope: CoroutineScope, server: String, token: String,
    kind: String, id: String, title: String, year: Int, german: Boolean = false,
) {
    scope.launch {
        val url = withContext(Dispatchers.IO) {
            Caramel(server, token).trailerUrl(kind, id, title, year, german)
        }
        val uri = Uri.parse(url)
        // Android TV may route unrestricted web links to a placeholder browser.
        if (context.packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK)) {
            for (app in tvTrailerPlayers) {
                if (context.launchVideo(uri, app)) return@launch
            }
        }
        if (!context.launchVideo(uri, null)) {
            Toast.makeText(context, "Install a YouTube player to open trailers", Toast.LENGTH_SHORT).show()
        }
    }
}

private val tvTrailerPlayers = listOf(
    "org.smarttube.stable", "org.smarttube.beta", "app.smarttube.fdroid",
    "com.liskovsoft.smarttubetv", "com.liskovsoft.smarttubetv.beta",
    "com.google.android.youtube.tv", "com.google.android.youtube",
)

private fun Context.launchVideo(uri: Uri, player: String?): Boolean = try {
    startActivity(Intent(Intent.ACTION_VIEW, uri).setPackage(player))
    true
} catch (_: ActivityNotFoundException) {
    false
} catch (_: SecurityException) {
    false
}
