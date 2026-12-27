package dev.popcorn.tv

import dev.popcorn.api.TvTarget

import dev.popcorn.api.Requests

import android.content.Context
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.io.OutputStreamWriter
import java.security.MessageDigest
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

// A response the server actually sent, as opposed to not reaching it. Only a
// 401 means the token is gone; anything else is worth retrying.
class HttpException(val code: Int, message: String) : Exception(message)

internal fun accountCacheKey(session: Session): String {
    val account = if (session.userId > 0) "user:${session.userId}" else "session:${session.token}"
    return MessageDigest.getInstance("SHA-256")
        .digest("${session.server.trimEnd('/')}\n$account".toByteArray())
        .joinToString("") { "%02x".format(it) }
}

object AppCache {
    fun readLibraries(context: Context, session: Session): List<Library> {
        return runCatching {
            val arr = JSONArray(cacheFile(context, session, "libraries").readText())
            (0 until arr.length()).map { jsonToLibrary(arr.getJSONObject(it)) }
        }.getOrDefault(emptyList())
    }

    fun writeLibraries(context: Context, session: Session, libraries: List<Library>) {
        runCatching {
            val arr = JSONArray()
            libraries.forEach { arr.put(libraryToJson(it)) }
            val file = cacheFile(context, session, "libraries")
            file.writeText(arr.toString())
            // Per-library item/show caches were written on every page load but
            // never read; drop what older versions left behind.
            file.parentFile?.listFiles { f -> f.name.startsWith("items_") || f.name.startsWith("shows_") }?.forEach { it.delete() }
        }
    }

    fun readHomeSections(context: Context, session: Session): List<HomeSection> {
        return runCatching {
            jsonToHomeSections(JSONArray(cacheFile(context, session, "home_sections").readText()))
        }.getOrDefault(emptyList())
    }

    fun writeHomeSections(context: Context, session: Session, sectionsJson: String) {
        runCatching { cacheFile(context, session, "home_sections").writeText(sectionsJson) }
    }

    private fun cacheFile(context: Context, session: Session, name: String): File {
        val dir = File(context.filesDir, "popcorn-cache/accounts/${accountCacheKey(session)}").apply { mkdirs() }
        return File(dir, "${name.replace(Regex("[^A-Za-z0-9_.-]"), "_")}.json")
    }
}

private fun jsonToLibrary(o: JSONObject): Library {
    return Library(o.getString("id"), o.getString("name"), o.optString("type", "movies"))
}

private fun libraryToJson(library: Library): JSONObject {
    return JSONObject()
        .put("id", library.id)
        .put("name", library.name)
        .put("type", library.type)
}

private fun jsonToUser(o: JSONObject): User {
    return User(
        id = o.optLong("id"),
        username = o.optString("username"),
        displayName = o.optString("displayName"),
        isAdmin = o.optBoolean("isAdmin"),
        avatar = o.optString("avatar"),
    )
}

private fun jsonToShow(o: JSONObject): ShowSummary {
    return ShowSummary(
        sortTitle = o.optString("sortTitle"),
        tmdbId = o.optString("tmdbId"),
        libraryId = o.getString("libraryId"),
        title = o.getString("title"),
        episodeCount = o.optInt("episodeCount"),
        seasonCount = o.optInt("seasonCount"),
        posterItemId = o.optLong("posterItemId"),
        posterMtimeUnix = o.optLong("posterMtimeUnix"),
        backdropItemId = o.optLong("backdropItemId"),
        backdropMtimeUnix = o.optLong("backdropMtimeUnix"),
        overview = o.optString("overview"),
        genres = o.optString("genres"),
        rating = o.optDouble("rating"),
        year = o.optInt("year"),
        endYear = o.optInt("endYear"),
    )
}

private fun jsonToHomeLayout(o: JSONObject): HomeLayout {
    val arr = o.optJSONArray("sections") ?: JSONArray()
    return HomeLayout(
        source = o.optString("source"),
        sections = (0 until arr.length()).map { index ->
            val row = arr.getJSONObject(index)
            val params = row.optJSONObject("params") ?: JSONObject()
            HomeLayoutSection(
                id = row.optString("id"),
                type = row.optString("type"),
                title = row.optString("title"),
                enabled = row.optBoolean("enabled"),
                params = params.keys().asSequence().associateWith { params.optString(it) },
            )
        },
    )
}

private fun jsonToHomeSections(arr: JSONArray): List<HomeSection> = (0 until arr.length()).map { index ->
    val o = arr.getJSONObject(index)
    val items = o.optJSONArray("items") ?: JSONArray()
    val shows = o.optJSONArray("shows") ?: JSONArray()
    val entries = o.optJSONArray("entries") ?: JSONArray()
    HomeSection(
        id = o.optString("id"),
        type = o.optString("type"),
        layout = o.optString("layout"),
        kind = o.optString("kind"),
        title = o.optString("title"),
        subtitle = o.optString("subtitle"),
        more = o.optString("more"),
        params = (o.optJSONObject("params") ?: JSONObject()).let { params ->
            params.keys().asSequence().associateWith { params.optString(it) }
        },
        items = (0 until items.length()).map { jsonToItem(items.getJSONObject(it)) },
        shows = (0 until shows.length()).map { jsonToShow(shows.getJSONObject(it)) },
        entries = (0 until entries.length()).map { index ->
            val row = entries.getJSONObject(index)
            Recommendation(
                key = row.optString("key"),
                reason = row.optString("reason"),
                source = row.optString("source"),
                item = row.optJSONObject("item")?.let(::jsonToItem),
                show = row.optJSONObject("show")?.let(::jsonToShow),
            )
        },
    )
}

private fun jsonToItem(o: JSONObject): PopItem {
    val actors = o.optJSONArray("actors") ?: JSONArray()
    return PopItem(
        sortTitle = o.optString("sortTitle"),
        id = o.getLong("id"),
        libraryId = o.getString("libraryId"),
        kind = o.optString("kind"),
        title = o.optString("title"),
        originalTitle = o.optString("originalTitle"),
        year = o.optInt("year"),
        durationMs = o.optLong("durationMs"),
        videoCodec = o.optString("videoCodec"),
        audioCodec = o.optString("audioCodec"),
        imdbId = o.optString("imdbId"),
        tmdbId = o.optString("tmdbId"),
        tvdbId = o.optString("tvdbId"),
        width = o.optInt("width"),
        height = o.optInt("height"),
        posterPath = o.optString("posterPath"),
        posterMtimeUnix = o.optLong("posterMtimeUnix"),
        backdropPath = o.optString("backdropPath"),
        backdropMtimeUnix = o.optLong("backdropMtimeUnix"),
        overview = o.optString("overview"),
        tagline = o.optString("tagline"),
        officialRating = o.optString("officialRating"),
        genres = o.optString("genres"),
        tags = o.optString("tags"),
        studios = o.optString("studios"),
        directors = o.optString("directors"),
        writers = o.optString("writers"),
        countries = o.optString("countries"),
        premiered = o.optString("premiered"),
        rating = o.optDouble("rating"),
        showTitle = o.optString("showTitle"),
        seasonNumber = o.optInt("seasonNumber"),
        episodeNumber = o.optInt("episodeNumber"),
        episodeTitle = o.optString("episodeTitle"),
        actors = (0 until actors.length()).map { i ->
            val actor = actors.getJSONObject(i)
            Actor(
                name = actor.optString("name"),
                role = actor.optString("role"),
                thumb = actor.optString("thumb"),
            )
        },
    )
}

private fun jsonToActor(o: JSONObject): Actor {
    return Actor(
        name = o.optString("name"),
        role = o.optString("role"),
        thumb = o.optString("thumb"),
    )
}

private fun jsonToActorInfo(o: JSONObject): ActorInfo {
    return ActorInfo(
        name = o.optString("name"),
        tmdbId = o.optString("tmdbId"),
        imdbId = o.optString("imdbId"),
        biography = o.optString("biography"),
        birthday = o.optString("birthday"),
        deathday = o.optString("deathday"),
        placeOfBirth = o.optString("placeOfBirth"),
        knownForDepartment = o.optString("knownForDepartment"),
        profilePath = o.optString("profilePath"),
        source = o.optString("source"),
    )
}

fun JSONObject.optIntOrNull(name: String): Int? {
    return if (has(name) && !isNull(name)) optInt(name) else null
}

fun JSONObject.optLongOrNull(name: String): Long? {
    return if (has(name) && !isNull(name)) optLong(name) else null
}

class Api(private val session: Session) {
    suspend fun login(username: String, password: String): Session = withContext(Dispatchers.IO) {
        val body = JSONObject().put("username", username).put("password", password).toString()
        val json = request("/api/v1/auth/login", "POST", body)
        val user = json.optJSONObject("user")
        Session(
            server = session.server,
            token = json.getString("token"),
            username = user?.optString("username").orEmpty(),
            isAdmin = user?.optBoolean("isAdmin") ?: false,
            userId = user?.optLong("id") ?: 0L,
            avatar = user?.optString("avatar").orEmpty(),
            displayName = user?.optString("displayName").orEmpty(),
        )
    }

    suspend fun me(): User = withContext(Dispatchers.IO) {
        jsonToUser(request("/api/v1/auth/me"))
    }

    suspend fun startQrLogin(deviceName: String): QRLoginStart = withContext(Dispatchers.IO) {
        val json = request("/api/auth/qr/start", "POST", JSONObject().put("deviceName", deviceName).toString())
        QRLoginStart(json.getString("code"), json.optString("expiresAt"))
    }

    suspend fun approveQrLogin(code: String) = withContext(Dispatchers.IO) {
        request("/api/auth/qr/complete", "POST", JSONObject().put("code", code).toString())
    }

    suspend fun pollQrLogin(code: String): Session? = withContext(Dispatchers.IO) {
        val json = request("/api/auth/qr/poll?code=${enc(code)}")
        if (json.optString("status") != "approved") return@withContext null
        val user = json.optJSONObject("user")
        Session(
            server = session.server,
            token = json.getString("token"),
            username = user?.optString("username").orEmpty(),
            isAdmin = user?.optBoolean("isAdmin") ?: false,
            userId = user?.optLong("id") ?: 0L,
            avatar = user?.optString("avatar").orEmpty(),
            displayName = user?.optString("displayName").orEmpty(),
        )
    }

    suspend fun libraries(): List<Library> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/v1/libraries")
        (0 until arr.length()).map { i ->
            jsonToLibrary(arr.getJSONObject(i))
        }
    }

    suspend fun home(): HomePayload = withContext(Dispatchers.IO) {
        val json = request("/api/home")
        val libraries = json.optJSONArray("libraries") ?: JSONArray()
        val watchlistJson = json.optJSONObject("watchlist") ?: JSONObject()
        HomePayload(
            user = jsonToUser(json.optJSONObject("user") ?: JSONObject()),
            libraries = (0 until libraries.length()).map { i -> jsonToLibrary(libraries.getJSONObject(i)) },
            homeMovies = parseItems(json.optJSONArray("homeMovies") ?: JSONArray()),
            homeShows = parseShows(json.optJSONArray("homeShows") ?: JSONArray()),
            recentMovies = parseItems(json.optJSONArray("recentMovies") ?: JSONArray()),
            recentShows = parseShows(json.optJSONArray("recentShows") ?: JSONArray()),
            continueMovies = parseItems(json.optJSONArray("continueMovies") ?: JSONArray()),
            continueEpisodes = parseItems(json.optJSONArray("continueEpisodes") ?: JSONArray()),
            progress = parseProgressList(json.optJSONArray("progress") ?: JSONArray()),
            showProgress = parseShowProgressList(json.optJSONArray("showProgress") ?: JSONArray()),
            watchlist = parseWatchlist(watchlistJson),
            recommendations = parseRecommendations(json.optJSONArray("recommendations") ?: JSONArray()),
            excludedRecommendationKeys = jsonStringSet(json.optJSONArray("excludedRecommendationKeys") ?: JSONArray()),
            sections = jsonToHomeSections(json.optJSONArray("sections") ?: JSONArray()),
            sectionsJson = (json.optJSONArray("sections") ?: JSONArray()).toString(),
        )
    }

    suspend fun homeCatalog(): List<HomeSectionType> = withContext(Dispatchers.IO) {
        val arr = request("/api/home/catalog").optJSONArray("sections") ?: JSONArray()
        (0 until arr.length()).map { index ->
            val o = arr.getJSONObject(index)
            val params = o.optJSONArray("params") ?: JSONArray()
            HomeSectionType(
                type = o.optString("type"),
                label = o.optString("label"),
                description = o.optString("description"),
                layout = o.optString("layout"),
                kind = o.optString("kind"),
                repeatable = o.optBoolean("repeatable"),
                params = (0 until params.length()).map { paramIndex ->
                    val p = params.getJSONObject(paramIndex)
                    val options = p.optJSONArray("options") ?: JSONArray()
                    val choices = p.optJSONArray("choices") ?: JSONArray()
                    HomeSectionParam(
                        name = p.optString("name"),
                        label = p.optString("label"),
                        type = p.optString("type"),
                        options = (0 until options.length()).map { options.optString(it) },
                        choices = (0 until choices.length()).map { choices.optString(it) },
                        suffix = p.optString("suffix"),
                        multi = p.optBoolean("multi"),
                        matchParam = p.optString("matchParam"),
                        hidden = p.optBoolean("hidden"),
                        default = p.optString("default"),
                        required = p.optBoolean("required"),
                    )
                },
            )
        }
    }

    // The values a filter shelf's text parameters can take, so the TV can offer
    // a list where the browser offers a text field.
    suspend fun homeFacets(kind: String): Map<String, List<String>> = withContext(Dispatchers.IO) {
        val o = request("/api/home/facets?kind=${enc(kind)}")
        o.keys().asSequence().associateWith { key ->
            val arr = o.optJSONArray(key) ?: JSONArray()
            (0 until arr.length()).map { arr.optString(it) }.filter { it.isNotBlank() }
        }
    }

    suspend fun homeLayout(): HomeLayout = withContext(Dispatchers.IO) {
        jsonToHomeLayout(request("/api/home/layout"))
    }

    suspend fun saveHomeLayout(sections: List<HomeLayoutSection>): HomeLayout = withContext(Dispatchers.IO) {
        val arr = JSONArray()
        sections.forEach { section ->
            val params = JSONObject()
            section.params.forEach { (key, value) -> params.put(key, value) }
            arr.put(
                JSONObject()
                    .put("id", section.id)
                    .put("type", section.type)
                    .put("title", section.title)
                    .put("enabled", section.enabled)
                    .put("params", params)
            )
        }
        jsonToHomeLayout(request("/api/home/layout", "PUT", JSONObject().put("sections", arr).toString()))
    }

    suspend fun item(itemId: Long): PopItem = withContext(Dispatchers.IO) {
        jsonToItem(request("/api/v1/items/$itemId"))
    }

    internal fun libraryPage(query: LibraryQuery, offset: Int, limit: Int): JSONArray = with(query) {
        val route = if (tv) "tv/shows" else "items"
        val params = buildString {
            append("libraryId=${enc(library.id)}&limit=$limit&offset=$offset")
            if (genre.isNotBlank()) append("&genre=${enc(genre)}")
            if (sort.isNotBlank()) append("&sort=${enc(sort)}")
            if (minRating > 0) append("&minRating=$minRating")
            if (seen.isNotBlank()) append("&seen=${enc(seen)}")
            if (decades.isNotBlank()) append("&decades=${enc(decades)}")
        }
        requestArray("/api/v1/$route?$params")
    }

    internal fun libraryRows(query: LibraryQuery, json: JSONArray): LibraryRows =
        if (query.tv) LibraryRows(shows = parseShows(json)) else LibraryRows(items = parseItems(json))

    suspend fun similar(itemId: Long): List<PopItem> = withContext(Dispatchers.IO) {
        parseItems(requestArray("/api/items/$itemId/similar"))
    }

    suspend fun searchMovies(query: String, fields: String = "title"): List<PopItem> = withContext(Dispatchers.IO) {
        parseItems(requestItemsEnvelope("/api/v1/search?limit=500&kind=movie&q=${enc(query)}&fields=${enc(fields)}"))
    }

    suspend fun searchShows(query: String, fields: String = "title"): List<ShowSummary> = withContext(Dispatchers.IO) {
        parseShows(requestArray("/api/v1/tv/shows?limit=500&q=${enc(query)}&fields=${enc(fields)}"))
    }

    suspend fun genres(libraryId: String): List<String> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/genres?libraryId=${enc(libraryId)}")
        (0 until arr.length()).map { i -> arr.getString(i) }
    }

    suspend fun decades(libraryId: String, kind: String): List<Int> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/decades?libraryId=${enc(libraryId)}&kind=${enc(kind)}")
        (0 until arr.length()).map { i -> arr.optInt(i) }.filter { it > 0 }
    }

    suspend fun scanLibraries() = withContext(Dispatchers.IO) {
        requestText("/api/v1/scan", "POST", "{}")
    }

    suspend fun scanStatus(): List<ScanStatus> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/v1/scan")
        (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            ScanStatus(
                libraryId = o.optString("libraryId"),
                status = o.optString("status"),
                finishedAt = o.optString("finishedAt"),
                mediaFound = o.optLong("mediaFound"),
                itemsImported = o.optLong("itemsImported"),
                errors = o.optLong("errors"),
            )
        }
    }

    suspend fun alphabet(libraryId: String, kind: String, genre: String = "", decades: String = ""): List<AlphabetEntry> = withContext(Dispatchers.IO) {
        val genreParam = if (genre.isNotBlank()) "&genre=${enc(genre)}" else ""
        val decadesParam = if (decades.isNotBlank()) "&decades=${enc(decades)}" else ""
        val arr = requestArray("/api/alphabet?libraryId=${enc(libraryId)}&kind=${enc(kind)}$genreParam$decadesParam")
        (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            AlphabetEntry(
                letter = o.optString("letter"),
                offset = o.optInt("offset"),
                count = o.optInt("count"),
            )
        }
    }

    private fun parseShows(arr: JSONArray): List<ShowSummary> {
        return (0 until arr.length()).map { i ->
            jsonToShow(arr.getJSONObject(i))
        }
    }

    suspend fun seasons(libraryId: String, showTitle: String): List<SeasonSummary> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/v1/tv/seasons?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}")
        (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            SeasonSummary(
                libraryId = o.getString("libraryId"),
                showTitle = o.getString("showTitle"),
                seasonNumber = o.optInt("seasonNumber"),
                title = o.optString("title"),
                episodeCount = o.optInt("episodeCount"),
                durationMs = o.optLong("durationMs"),
                posterItemId = o.optLong("posterItemId"),
                posterMtimeUnix = o.optLong("posterMtimeUnix"),
                backdropItemId = o.optLong("backdropItemId"),
                overview = o.optString("overview"),
                rating = o.optDouble("rating"),
            )
        }
    }

    suspend fun showActors(libraryId: String, showTitle: String): List<Actor> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/tv/shows/actors?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}")
        (0 until arr.length()).map { i -> jsonToActor(arr.getJSONObject(i)) }
    }

    suspend fun episodes(libraryId: String, showTitle: String, season: Int): List<PopItem> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/v1/tv/episodes?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}&season=$season")
        parseItems(arr)
    }

    suspend fun episodes(libraryId: String, showTitle: String): List<PopItem> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/v1/tv/episodes?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}")
        parseItems(arr)
    }

    suspend fun streams(itemId: Long): List<StreamInfo> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/v1/items/$itemId/streams")
        (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            StreamInfo(
                index = o.getInt("index"),
                type = o.getString("type"),
                codec = o.optString("codec"),
                language = o.optString("language"),
                title = o.optString("title"),
                default = o.optBoolean("default"),
                forced = o.optBoolean("forced"),
                channels = o.optInt("channels"),
                profile = o.optString("profile"),
            )
        }
    }

    suspend fun playbackPlan(
        itemId: Long,
        startPositionMs: Long,
        audioIndex: Int?,
        subtitleIndex: Int?,
        bandwidthKbps: Int?,
        forceMode: String,
        profile: JSONObject,
    ): PlaybackPlan = withContext(Dispatchers.IO) {
        val body = JSONObject()
            .put("itemId", itemId)
            .put("startPositionMs", startPositionMs)
            .put("forceMode", forceMode)
            .put("profile", profile)
        if (audioIndex != null) body.put("audioIndex", audioIndex)
        if (subtitleIndex != null) body.put("subtitleIndex", subtitleIndex)
        if (bandwidthKbps != null) body.put("bandwidthKbps", bandwidthKbps)
        jsonToPlaybackPlan(request("/api/playback/plan", "POST", body.toString()))
    }

    suspend fun playbackFailure(itemId: Long, plan: PlaybackPlan, errorCode: String, message: String, positionMs: Long = 0L): PlaybackPlan? = withContext(Dispatchers.IO) {
        val body = JSONObject()
            .put("itemId", itemId)
            .put("planId", plan.planId)
            .put("mode", plan.mode)
            .put("client", "android-tv")
            .put("errorCode", errorCode)
            .put("message", message)
            .put("positionMs", positionMs)
        val json = request("/api/playback/failure", "POST", body.toString())
        if (!json.optBoolean("retry")) return@withContext null
        json.optJSONObject("plan")?.let(::jsonToPlaybackPlan)
    }

    suspend fun itemSidecars(itemId: Long): SidecarStatus = withContext(Dispatchers.IO) {
        val o = request("/api/items/$itemId/sidecars")
        SidecarStatus(trailer = o.optBoolean("trailer"), theme = o.optBoolean("theme"))
    }

    suspend fun showTheme(libraryId: String, showTitle: String): SidecarStatus = withContext(Dispatchers.IO) {
        val o = request("/api/tv/theme?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}")
        SidecarStatus(theme = o.optBoolean("theme"))
    }

    suspend fun progress(itemId: Long): PlaybackProgress = withContext(Dispatchers.IO) {
        val o = request("/api/v1/items/$itemId/progress")
        PlaybackProgress(
            itemId = o.optLong("itemId", itemId),
            positionMs = o.optLong("positionMs"),
            durationMs = o.optLong("durationMs"),
            completed = o.optBoolean("completed"),
        )
    }

    suspend fun ratings(itemId: Long): ExternalRatings = withContext(Dispatchers.IO) {
        parseRatings(request("/api/v1/items/$itemId/ratings"))
    }

    private val caramel = dev.popcorn.api.Caramel(session.server, session.token)

    suspend fun discover(
        tab: DiscoverTab,
        query: String,
        alternate: Boolean,
        refresh: Boolean = false,
        mix: List<Int> = emptyList(),
    ): List<DiscoverTitle> = withContext(Dispatchers.IO) {
        val rows = when (tab) {
            DiscoverTab.Mixer -> if (query.isBlank()) caramel.feed(dev.popcorn.api.Shelf.Mixer, false, mix)
                else requestArray(Requests.search(query, "movie"))
            DiscoverTab.Browse -> if (query.isBlank()) requestArray(Requests.recent)
                else requestArray(Requests.search(query))
            DiscoverTab.Requests -> requestArray(Requests.list(alternate))
            DiscoverTab.Upcoming -> {
                val path = if (alternate) "upcoming-recommendations?" else "upcoming?days=21&"
                request("/api/trakt/live/" + if (refresh) path + "refresh=1" else path.dropLast(1))
                    .optJSONArray("entries") ?: JSONArray()
            }
            else -> caramel.feed(requireNotNull(tab.shelf), alternate)
        }
        (0 until rows.length()).map { discoverTitle(rows.getJSONObject(it)) }
    }

    internal suspend fun discoverAction(title: DiscoverTitle, action: DiscoverAction) = withContext(Dispatchers.IO) {
        val path = "${Requests.queue}/${title.requestId}"
        when (action) {
            DiscoverAction.Approve -> requestText("$path/approve", "POST", "{}")
            DiscoverAction.Decline -> requestText("$path/decline", "POST", "{}")
            DiscoverAction.Cancel -> requestText(path, "DELETE", null)
            DiscoverAction.Hide -> caramel.hide(title.kind, title.tmdbId, title.title)
        }
        Unit
    }

    suspend fun missingWatchlist(): List<DiscoverTitle> = withContext(Dispatchers.IO) {
        caramel.missingWatchlist().map(::discoverTitle)
    }

    suspend fun onWatchlist(title: DiscoverTitle) = withContext(Dispatchers.IO) {
        "${title.kind}/${title.tmdbId}" in caramel.saved()
    }

    suspend fun setWatchlisted(title: DiscoverTitle, listed: Boolean) = withContext(Dispatchers.IO) {
        caramel.save(title.kind, title.tmdbId, title.title, title.year, title.posterUrl, listed)
    }

    suspend fun monitoring(id: Int): Boolean = withContext(Dispatchers.IO) {
        val rows = requestArray(Requests.monitored)
        (0 until rows.length()).any { i ->
            val row = rows.getJSONObject(i)
            row.optInt("tmdbId") == id && row.optBoolean("enabled")
        }
    }

    suspend fun setMonitoring(id: Int, title: String, enabled: Boolean): Boolean = withContext(Dispatchers.IO) {
        val body = JSONObject().put("tmdbId", id).put("title", title).put("enabled", enabled)
        request(Requests.monitored, "POST", body.toString()).getBoolean("enabled")
    }

    suspend fun availability(title: DiscoverTitle, target: TvTarget? = null): Availability = withContext(Dispatchers.IO) {
        val result = request(Requests.availability, "POST", Requests.availabilityBody(title.kind, title.tmdbId, target).toString())
        Availability(result.getString("state"), result.getString("message"), result.optBoolean("autoApprove"), TvTarget.options(result))
    }

    suspend fun createRequest(title: DiscoverTitle, seasons: List<Int>, note: String, episode: Int? = null): DiscoverTitle = withContext(Dispatchers.IO) {
        discoverTitle(request(Requests.queue, "POST", title.requestBody(seasons, note, episode).toString()))
    }

    suspend fun discoverDetails(title: DiscoverTitle): DiscoverTitle = withContext(Dispatchers.IO) {
        title.withDetails(caramel.details(title.kind, title.tmdbId))
    }

    suspend fun discoverRatings(title: DiscoverTitle): ExternalRatings = withContext(Dispatchers.IO) {
        parseRatings(request(Requests.ratings(title.kind, title.tmdbId)))
    }

    private fun parseRatings(o: JSONObject): ExternalRatings {
        return ExternalRatings(
            imdbId = o.optString("imdbId"),
            tmdbId = o.optString("tmdbId"),
            localRating = o.optDouble("localRating"),
            imdbRating = o.optDouble("imdbRating"),
            tmdbRating = o.optDouble("tmdbRating"),
            rottenTomatoesRating = o.optInt("rottenTomatoesRating"),
            metacriticRating = o.optInt("metacriticRating"),
        )
    }

    internal suspend fun filmography(id: Int): List<FilmCredit> = withContext(Dispatchers.IO) {
        val credits = parseCredits(caramel.person(id).getJSONObject("combined_credits"))
        val matches = credits.map { Requests.identity(it.title.kind, it.title.tmdbId) }
        caramel.matchTitles(matches)
        val mine = try {
            requestArray(Requests.list(true))
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Exception) {
            // Availability is checked again by the request dialog.
            JSONArray()
        }
        val requests = (0 until mine.length()).map { discoverTitle(mine.getJSONObject(it)) }
            .filter { it.status !in listOf("", "failed", "declined", "cancelled", "available") }
            .groupBy { it.kind to it.tmdbId }
        credits.mapIndexed { i, credit ->
            val match = matches[i]
            val pending = requests[credit.title.kind to credit.title.tmdbId]?.maxByOrNull { it.requestId }
            val title = credit.title.copy(
                inLibrary = match.optBoolean("inLibrary"),
                libraryId = match.optString("libraryId"),
                libraryItemId = match.optLong("libraryItemId"),
                libraryTitle = match.optString("libraryTitle"),
            )
            credit.copy(title = if (pending == null) title else title.withRequest(pending))
        }
    }

    suspend fun actorDetail(name: String): ActorDetail = withContext(Dispatchers.IO) {
        val o = request("/api/actors?name=${enc(name)}")
        val movies = o.optJSONArray("movies") ?: JSONArray()
        val shows = o.optJSONArray("shows") ?: JSONArray()
        ActorDetail(
            actor = jsonToActor(o.optJSONObject("actor") ?: JSONObject()),
            info = jsonToActorInfo(o.optJSONObject("info") ?: JSONObject()),
            profileUrl = o.optString("profileUrl"),
            movies = parseItems(movies),
            shows = parseShows(shows),
        )
    }

    suspend fun progressList(): List<PlaybackProgress> = withContext(Dispatchers.IO) {
        val out = mutableListOf<PlaybackProgress>()
        val limit = 500
        var offset = 0
        while (true) {
            val arr = requestArray("/api/progress?limit=$limit&offset=$offset")
            out.addAll(parseProgressList(arr))
            if (arr.length() < limit) break
            offset += limit
        }
        out
    }

    suspend fun newEpisodeCounts(): Map<String, Int> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/shows/new-episodes")
        (0 until arr.length()).associate { i ->
            val o = arr.getJSONObject(i)
            "${o.optString("libraryId")}\n${o.optString("showTitle").lowercase()}" to o.optInt("count")
        }.filterValues { it > 0 }
    }

    suspend fun showProgress(): List<ShowProgress> = withContext(Dispatchers.IO) {
        parseShowProgressList(requestArray("/api/progress/tv"))
    }

    suspend fun watchlist(): Watchlist = withContext(Dispatchers.IO) {
        parseWatchlist(request("/api/watchlist?limit=1000"))
    }

    suspend fun watchHistory(limit: Int = 120): WatchHistory = withContext(Dispatchers.IO) {
        val json = request("/api/history?limit=$limit")
        val rows = json.optJSONArray("items") ?: JSONArray()
        WatchHistory(
            items = (0 until rows.length()).map { index ->
                val row = rows.getJSONObject(index)
                WatchHistoryEntry(
                    id = row.optString("id"),
                    item = row.optJSONObject("item")?.let(::jsonToItem),
                    kind = row.optString("kind"),
                    title = row.optString("title"),
                    subtitle = row.optString("subtitle"),
                    year = row.optInt("year"),
                    watchedAt = row.optString("watchedAt"),
                    source = row.optString("source"),
                    discovery = if (row.isNull("item")) historyTitle(row) else null,
                )
            },
            source = json.optString("source", "local"),
            traktLinked = json.optBoolean("traktLinked"),
        )
    }

    suspend fun tvUpdate(currentVersionCode: Int): AppUpdateInfo = withContext(Dispatchers.IO) {
        val json = request("/api/app/tv/update?versionCode=$currentVersionCode")
        AppUpdateInfo(
            configured = json.optBoolean("configured", false),
            available = json.optBoolean("available", false),
            versionCode = json.optInt("versionCode"),
            versionName = json.optString("versionName"),
            notes = json.optString("notes"),
            apkUrl = json.optString("apkUrl"),
            sha256 = json.optString("sha256"),
            sizeBytes = json.optLong("sizeBytes"),
            error = json.optString("error"),
        )
    }

    suspend fun downloadTvUpdate(info: AppUpdateInfo, outFile: File): File = withContext(Dispatchers.IO) {
        outFile.parentFile?.mkdirs()
        val digest = MessageDigest.getInstance("SHA-256")
        val conn = openConnection(info.apkUrl)
        conn.requestMethod = "GET"
        val code = conn.responseCode
        if (code !in 200..299) {
            val text = conn.errorStream?.bufferedReader()?.use { it.readText() }.orEmpty()
            error(text.ifBlank { "HTTP $code" })
        }
        conn.inputStream.use { input ->
            FileOutputStream(outFile).use { output ->
                val buffer = ByteArray(64 * 1024)
                while (true) {
                    val n = input.read(buffer)
                    if (n < 0) break
                    digest.update(buffer, 0, n)
                    output.write(buffer, 0, n)
                }
            }
        }
        val actual = digest.digest().joinToString("") { "%02x".format(it) }
        if (info.sha256.isNotBlank() && !actual.equals(info.sha256, ignoreCase = true)) {
            outFile.delete()
            error("Downloaded APK checksum mismatch")
        }
        outFile
    }

    suspend fun saveProgress(itemId: Long, positionMs: Long, durationMs: Long, completed: Boolean, state: String, continuousMs: Long? = null) = withContext(Dispatchers.IO) {
        val payload = JSONObject()
            .put("positionMs", positionMs)
            .put("durationMs", durationMs)
            .put("completed", completed)
            .put("state", state)
        if (continuousMs != null) payload.put("continuousMs", continuousMs.coerceAtLeast(0))
        request("/api/v1/items/$itemId/progress", "PUT", payload.toString())
    }

    suspend fun markItemWatched(item: PopItem) = withContext(Dispatchers.IO) {
        val duration = if (item.durationMs > 0) item.durationMs else 1L
        saveProgress(item.id, duration, duration, true, "manual")
    }

    suspend fun unmarkItemWatched(itemId: Long) = withContext(Dispatchers.IO) {
        requestText("/api/items/$itemId/progress", "DELETE", null)
    }

    suspend fun markShowWatched(libraryId: String, showTitle: String) = withContext(Dispatchers.IO) {
        request("/api/progress/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "PUT", "{}")
    }

    suspend fun unmarkShowWatched(libraryId: String, showTitle: String) = withContext(Dispatchers.IO) {
        requestText("/api/progress/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "DELETE", null)
    }

    suspend fun markSeasonWatched(libraryId: String, showTitle: String, season: Int) = withContext(Dispatchers.IO) {
        request("/api/progress/tv/season?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}&season=$season", "PUT", "{}")
    }

    suspend fun unmarkSeasonWatched(libraryId: String, showTitle: String, season: Int) = withContext(Dispatchers.IO) {
        requestText("/api/progress/tv/season?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}&season=$season", "DELETE", null)
    }

    suspend fun userRatings(): List<UserRatingRow> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/ratings/user")
        (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            UserRatingRow(
                kind = o.optString("kind"),
                itemId = o.optLong("itemId"),
                libraryId = o.optString("libraryId"),
                showTitle = o.optString("showTitle"),
                rating = o.optInt("rating"),
            )
        }
    }

    suspend fun setItemRating(itemId: Long, rating: Int) = withContext(Dispatchers.IO) {
        request("/api/items/$itemId/rating", "PUT", "{\"rating\":$rating}")
    }

    suspend fun deleteItemRating(itemId: Long) = withContext(Dispatchers.IO) {
        requestText("/api/items/$itemId/rating", "DELETE", null)
    }

    suspend fun setShowRating(libraryId: String, showTitle: String, rating: Int) = withContext(Dispatchers.IO) {
        request("/api/ratings/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "PUT", "{\"rating\":$rating}")
    }

    suspend fun deleteShowRating(libraryId: String, showTitle: String) = withContext(Dispatchers.IO) {
        requestText("/api/ratings/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "DELETE", null)
    }

    suspend fun addItemWatchlist(itemId: Long) = withContext(Dispatchers.IO) {
        request("/api/items/$itemId/watchlist", "PUT", "{}")
    }

    suspend fun removeItemWatchlist(itemId: Long) = withContext(Dispatchers.IO) {
        requestText("/api/items/$itemId/watchlist", "DELETE", null)
    }

    suspend fun addShowWatchlist(libraryId: String, showTitle: String) = withContext(Dispatchers.IO) {
        request("/api/watchlist/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "PUT", "{}")
    }

    suspend fun removeShowWatchlist(libraryId: String, showTitle: String) = withContext(Dispatchers.IO) {
        requestText("/api/watchlist/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "DELETE", null)
    }

    suspend fun recommendationExclusions(): List<RecommendationExclusion> = withContext(Dispatchers.IO) {
        val rows = requestArray("/api/recommendations/exclusions")
        (0 until rows.length()).map { index ->
            val row = rows.getJSONObject(index)
            RecommendationExclusion(
                key = row.optString("key"),
                kind = row.optString("kind"),
                item = row.optJSONObject("item")?.let(::jsonToItem),
                show = row.optJSONObject("show")?.let(::jsonToShow),
                path = row.optString("path"),
                sizeBytes = row.optLong("sizeBytes"),
            )
        }
    }

    suspend fun excludeItemRecommendation(itemId: Long) = withContext(Dispatchers.IO) {
        request("/api/items/$itemId/recommendation-exclusion", "PUT", "{}")
    }

    suspend fun restoreItemRecommendation(itemId: Long) = withContext(Dispatchers.IO) {
        requestText("/api/items/$itemId/recommendation-exclusion", "DELETE", null)
    }

    suspend fun excludeShowRecommendation(libraryId: String, showTitle: String) = withContext(Dispatchers.IO) {
        request("/api/recommendations/exclusions/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "PUT", "{}")
    }

    suspend fun restoreShowRecommendation(libraryId: String, showTitle: String) = withContext(Dispatchers.IO) {
        requestText("/api/recommendations/exclusions/tv?libraryId=${enc(libraryId)}&showTitle=${enc(showTitle)}", "DELETE", null)
    }

    suspend fun registerDevice(existingId: String?, name: String): String = withContext(Dispatchers.IO) {
        val body = JSONObject()
            .put("id", existingId ?: "")
            .put("name", name)
            .put("kind", "tv")
            .toString()
        request("/api/devices/register", "POST", body).getString("id")
    }

    suspend fun remoteCommands(deviceId: String, after: Long): List<RemoteCommand> = withContext(Dispatchers.IO) {
        val arr = requestArray("/api/devices/${enc(deviceId)}/commands?after=$after")
        (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            RemoteCommand(
                id = o.optLong("id"),
                type = o.optString("type"),
                payload = o.optJSONObject("payload") ?: JSONObject(),
            )
        }
    }

    suspend fun putDeviceState(deviceId: String, itemId: Long, title: String, state: String, positionMs: Long, durationMs: Long) = withContext(Dispatchers.IO) {
        val body = JSONObject()
            .put("itemId", itemId)
            .put("title", title)
            .put("state", state)
            .put("positionMs", positionMs)
            .put("durationMs", durationMs)
            .toString()
        requestText("/api/devices/${enc(deviceId)}/state", "PUT", body)
    }

    suspend fun clientLog(body: JSONObject) = withContext(Dispatchers.IO) {
        requestText("/api/client/log", "POST", body.toString())
    }

    private fun parseItems(arr: JSONArray): List<PopItem> = (0 until arr.length()).map { i ->
        jsonToItem(arr.getJSONObject(i))
    }

    private fun parseRecommendations(arr: JSONArray): List<Recommendation> = (0 until arr.length()).map { index ->
        val row = arr.getJSONObject(index)
        Recommendation(
            key = row.optString("key"),
            reason = row.optString("reason"),
            source = row.optString("source"),
            item = row.optJSONObject("item")?.let(::jsonToItem),
            show = row.optJSONObject("show")?.let(::jsonToShow),
        )
    }

    private fun jsonStringSet(arr: JSONArray): Set<String> =
        (0 until arr.length()).mapNotNull { arr.optString(it).takeIf(String::isNotBlank) }.toSet()

    private fun parseProgressList(arr: JSONArray): List<PlaybackProgress> {
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            PlaybackProgress(
                itemId = o.optLong("itemId"),
                positionMs = o.optLong("positionMs"),
                durationMs = o.optLong("durationMs"),
                completed = o.optBoolean("completed"),
            )
        }
    }

    private fun parseShowProgressList(arr: JSONArray): List<ShowProgress> {
        return (0 until arr.length()).map { i ->
            val o = arr.getJSONObject(i)
            ShowProgress(
                libraryId = o.getString("libraryId"),
                showTitle = o.getString("showTitle"),
                episodeCount = o.optInt("episodeCount"),
                completedCount = o.optInt("completedCount"),
                completed = o.optBoolean("completed"),
            )
        }
    }

    private fun parseWatchlist(json: JSONObject): Watchlist {
        return Watchlist(
            items = parseItems(json.optJSONArray("items") ?: JSONArray()),
            shows = parseShows(json.optJSONArray("shows") ?: JSONArray()),
        )
    }

    private fun jsonToPlaybackPlan(o: JSONObject): PlaybackPlan {
        val selected = o.optJSONObject("selected") ?: JSONObject()
        val reasons = o.optJSONArray("reasons") ?: JSONArray()
        return PlaybackPlan(
            planId = o.optString("planId"),
            mode = o.optString("mode"),
            playable = o.optBoolean("playable", true),
            url = o.optString("url"),
            sessionId = o.optString("sessionId"),
            startPositionMs = o.optLong("startPositionMs"),
            durationMs = o.optLong("durationMs"),
            selectedAudioIndex = selected.optIntOrNull("audioIndex"),
            selectedSubtitleIndex = selected.optIntOrNull("subtitleIndex"),
            reasons = (0 until reasons.length()).map { reasons.optString(it) },
        )
    }

    private fun requestItemsEnvelope(path: String): JSONArray {
        val text = requestText(path, "GET", null)
        val trimmed = text.trim()
        if (trimmed.isBlank() || trimmed == "null") return JSONArray()
        if (trimmed.startsWith("[")) return JSONArray(trimmed)
        val json = JSONObject(trimmed)
        val items = json.optJSONArray("items")
        if (items != null) return items
        return JSONArray()
    }

    private fun requestArray(path: String): JSONArray {
        val text = requestText(path, "GET", null)
        val trimmed = text.trim()
        if (trimmed.isBlank() || trimmed == "null") return JSONArray()
        if (trimmed.startsWith("[")) return JSONArray(trimmed)
        val json = JSONObject(trimmed)
        return json.optJSONArray("items") ?: JSONArray()
    }

    private fun request(path: String, method: String = "GET", body: String? = null): JSONObject {
        return JSONObject(requestText(path, method, body))
    }

    private fun requestText(path: String, method: String, body: String?): String {
        val conn = openConnection(path)
        conn.requestMethod = method
        conn.connectTimeout = 8000
        conn.readTimeout = if (path == Requests.availability) 40000 else 20000
        if (session.token.isNotBlank()) conn.setRequestProperty("Authorization", "Bearer ${session.token}")
        if (body != null) {
            conn.setRequestProperty("Content-Type", "application/json")
            conn.doOutput = true
            OutputStreamWriter(conn.outputStream).use { it.write(body) }
        }
        val code = conn.responseCode
        val stream = if (code in 200..299) conn.inputStream else conn.errorStream
        val text = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
        if (code !in 200..299) throw HttpException(code, text.ifBlank { "HTTP $code" })
        return text
    }

    private fun openConnection(path: String): HttpURLConnection {
        val url = if (path.startsWith("http://") || path.startsWith("https://")) path else session.server + path
        val conn = URL(url).openConnection() as HttpURLConnection
        conn.connectTimeout = 8000
        conn.readTimeout = 20000
        if (session.token.isNotBlank()) conn.setRequestProperty("Authorization", "Bearer ${session.token}")
        return conn
    }

    private fun enc(value: String): String = URLEncoder.encode(value, "UTF-8")
}
