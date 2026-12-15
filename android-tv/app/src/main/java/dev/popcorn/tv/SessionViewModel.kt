package dev.popcorn.tv

import android.app.Application
import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel

class SessionViewModel(app: Application) : AndroidViewModel(app) {
    val prefs = app.getSharedPreferences("popcorn", Context.MODE_PRIVATE)
    var session by mutableStateOf(prefs.getString("token", null)?.let { token ->
        Session(
            prefs.getString("server", null) ?: "http://10.0.2.2:8097", token,
            prefs.getString("username", null).orEmpty(), prefs.getBoolean("isAdmin", false),
            prefs.getLong("userId", 0), prefs.getString("avatar", null).orEmpty(),
            prefs.getString("displayName", null).orEmpty(),
        )
    })
        private set
    var loginMessage = ""
        private set
    internal var discover = DiscoverState()
        private set
    internal var memory = BrowseMemory()
        private set

    init {
        // Migrate the old device registration only for the signed-in account.
        session?.let { active ->
            val key = accountCacheKey(active)
            val id = prefs.getString("remoteDeviceId", null) ?: return@let
            prefs.edit().putString("remoteDeviceId.$key", id)
                .putLong("remoteCommandId.$key", prefs.getLong("remoteCommandId", 0L))
                .remove("remoteDeviceId").remove("remoteCommandId").apply()
        }
    }

    fun save(active: Session) {
        prefs.edit().putString("server", active.server).putString("token", active.token)
            .putString("username", active.username).putString("displayName", active.displayName)
            .putBoolean("isAdmin", active.isAdmin).putLong("userId", active.userId)
            .putString("avatar", active.avatar).apply()
        loginMessage = ""
        session = active
    }

    fun logout(message: String = "") {
        // Retain server and username so neither has to be retyped with a D-pad.
        prefs.edit().remove("token").remove("displayName").remove("isAdmin")
            .remove("userId").remove("avatar").apply()
        loginMessage = message
        memory = BrowseMemory()
        discover = DiscoverState()
        session = null
    }
}
