package dev.popcorn.tv

import dev.popcorn.api.TvTarget
import dev.popcorn.api.Requests
import kotlin.concurrent.thread
import kotlinx.coroutines.runBlocking
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test
import java.net.ServerSocket
import java.net.InetAddress
import java.util.concurrent.LinkedBlockingQueue

class DiscoverTest {
    @Test
    fun recentSectionsKeepEachKindsOrderAndOriginalFocusPositions() {
        val movie = discoverTitle(JSONObject("""{"kind":"movie","tmdbId":1,"imdbRating":8.2}"""))
        val show = discoverTitle(JSONObject("""{"kind":"tv","tmdbId":1}"""))
        assertEquals(8.2, movie.imdbRating, 0.001)
        assertEquals(listOf(BrowseKind.Movies to listOf(1), BrowseKind.Shows to listOf(0, 2)),
            recentSections(listOf(show, movie, show.copy(tmdbId = 2))))
        assertEquals(listOf(BrowseKind.Shows to listOf(0)), recentSections(listOf(show)))
    }

    @Test
    fun firstRequestUsesV1AndCheckingDoesNotSubmit() = runBlocking {
        val calls = LinkedBlockingQueue<Triple<String, String, String>>()
        val server = ServerSocket(0, 8, InetAddress.getByName("127.0.0.1"))
        val show = """{"kind":"tv","title":"A & B","tmdbId":123}"""
        thread(isDaemon = true) {
            while (!server.isClosed) {
                val socket = runCatching { server.accept() }.getOrNull() ?: break
                socket.use {
                    val input = socket.getInputStream().bufferedReader(Charsets.ISO_8859_1)
                    val route = input.readLine().substringBeforeLast(" ")
                    val headers = generateSequence { input.readLine() }.takeWhile { it.isNotEmpty() }
                        .associate { it.substringBefore(":").lowercase() to it.substringAfter(":").trim() }
                    val body = CharArray(headers["content-length"]?.toInt() ?: 0)
                    var offset = 0
                    while (offset < body.size) {
                        val count = input.read(body, offset, body.size - offset)
                        if (count < 0) break
                        offset += count
                    }
                    calls.add(Triple(route, headers["authorization"].orEmpty(), String(body)))
                    val response = when (route) {
                        "GET /api/v1/requests/recent", "GET /api/requests/search?q=A+%26+B&kind=all" -> "[$show]"
                        "GET /api/v1/requests/ratings?kind=tv&tmdbId=123" -> """{"imdbRating":8.1}"""
                        "POST /api/v1/requests/availability" -> """{"state":"missing","message":"No matches","autoApprove":false}"""
                        "POST /api/requests" -> JSONObject(show).put("status", "pending").toString()
                        "GET /caramel/api/v1/tmdb/trailer/movie/42?language=de-DE" -> """{"key":"abc_DEF-123"}"""
                        "GET /caramel/api/v1/tmdb/movie/42?language=de-DE" ->
                            """{"overview":"Ein Film","genres":[{"name":"Drama"},{"name":"Komödie"},{"name":"Drama"},{"name":""}]}"""
                        "GET /caramel/api/v1/tmdb/person/7?language=de-DE" ->
                            """{"combined_credits":{"cast":[{"media_type":"movie","id":1,"title":"Film","character":"Lead"},{"media_type":"movie","id":42,"title":"Title","character":"Guest"}]}}"""
                        "GET /caramel/api/v1/catalog" -> """{"preferences":{"language":"de-DE"}}"""
                        "GET /caramel/api/v1/wishlist" -> """["movie/1","tv/3"]"""
                        "GET /caramel/api/v1/tmdb/saved" -> """{"tv/3":{"name":"Saved show","poster":"/saved.jpg"}}"""
                        "GET /caramel/api/v1/tmdb/browse?kind=movie&list=trending&language=de-DE" ->
                            """{"results":[{"id":42,"title":"Film","poster_path":"/film.jpg","release_date":"2026-03-03"}]}"""
                        "GET /caramel/api/v1/tmdb/mix?ids=10,22&language=de-DE" ->
                            """{"results":[{"id":1,"title":"Film","reason":"Ähnlich wie Regen + Sonne · Drama","release_date":"1998-02-01"}]}"""
                        "POST /api/caramel/library" -> """{"1":{"libraryId":"movies","libraryItemId":61}}"""
                        "GET /api/history?limit=120" ->
                            """{"items":[{"kind":"episode","target":"tv/3/1/5","title":"Pilot","showTitle":"Series"}]}"""
                        "GET /caramel/api/v1/history" ->
                            """{"plays":[{"id":6,"target":"tv/3/1/5","name":"Show","watched":"2026-12-01T10:00:00Z"}],"ratings":{}}"""
                        "GET /api/requests?mine=1" -> """[{"kind":"movie","tmdbId":42,"id":9,"status":"pending"}]"""
                        else -> "{}"
                    }.toByteArray()
                    val output = socket.getOutputStream()
                    output.write("HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: ${response.size}\r\n\r\n".toByteArray())
                    output.write(response)
                }
            }
        }
        try {
            val api = Api(Session("http://127.0.0.1:${server.localPort}", "test-token"))
            val title = api.discover(DiscoverTab.Browse, "", false).single()
            assertEquals(title, api.discover(DiscoverTab.Browse, "A & B", false).single())
            assertEquals(8.1, api.discoverRatings(title).imdbRating, 0.001)
            assertEquals("missing", api.availability(title).state)
            assertEquals(4, calls.size)
            assertTrue(calls.all { it.second == "Bearer test-token" })
            val check = JSONObject(calls.last().third)
            assertEquals(2, check.length())
            assertEquals("tv", check.getString("kind"))
            assertEquals(123, check.getInt("tmdbId"))
            val sent = api.createRequest(title, listOf(2, 4), "  original language  ")
            assertFalse(sent.canRequest)
            assertEquals(5, calls.size)
            val body = JSONObject(calls.last().third)
            assertEquals("[2,4]", body.getJSONArray("seasons").toString())
            assertEquals("original language", body.getString("note"))
            val wanted = api.missingWatchlist()
            assertEquals(3, wanted.single().tmdbId)
            assertTrue(wanted.single().saved)
            val trending = api.discover(DiscoverTab.Trending, "", false).single()
            assertEquals(42, trending.tmdbId)
            val details = api.discoverDetails(trending)
            assertEquals(listOf("Drama", "Komödie"), details.genres)
            assertEquals("Ein Film", details.overview)
            api.setWatchlisted(trending, true)
            assertEquals("PUT /caramel/api/v1/wishlist/movie/42", calls.last().first)
            assertEquals("/film.jpg", JSONObject(calls.last().third).getString("poster"))
            api.setWatchlisted(trending, false)
            assertEquals("DELETE /caramel/api/v1/wishlist/movie/42", calls.last().first)
            val play = api.watchHistory().items.single().discovery!!
            assertEquals("Watched · S1 E5", play.reason)
            assertEquals("Series", play.title)
            assertEquals(3, play.tmdbId)
            assertTrue(play.canRequest)
            assertTrue(calls.all { it.second == "Bearer test-token" })
            val mine = api.discover(DiscoverTab.Requests, "", alternate = true)
            assertEquals(9L, mine.single().requestId)
            val before = calls.size
            assertTrue(api.discover(DiscoverTab.Mixer, "", false).isEmpty())
            assertEquals(before, calls.size)
            val mix = api.discover(DiscoverTab.Mixer, "", false, mix = listOf(10, 22)).single()
            assertTrue(mix.saved && mix.inLibrary)
            assertEquals(61L, mix.libraryItemId)
            assertEquals(1998, mix.year)
            assertEquals("Ähnlich wie Regen + Sonne · Drama", mix.reason)
            assertTrue(DiscoverAction.Hide in mix.actions(DiscoverTab.Mixer, Session("test", "token")))
            assertFalse(calls.drop(before).any { it.first.startsWith("POST /api/requests") })
            val credits = api.filmography(7)
            assertTrue(credits.first().title.inLibrary)
            assertEquals(61L, credits.first().title.libraryItemId)
            assertEquals("pending", credits.last().title.status)
            assertFalse(credits.last().title.canRequest)
            assertFalse(calls.drop(before).any { it.first.startsWith("POST /api/requests") })
            val caramel = dev.popcorn.api.Caramel("http://127.0.0.1:${server.localPort}", "test-token")
            assertEquals("https://www.youtube.com/watch?v=abc_DEF-123", caramel.trailerUrl("movie", "42", "Film", 2026, true))
            assertEquals("https://www.youtube.com/results?search_query=A+%26+B+2015+TV+series+trailer",
                caramel.trailerUrl("tv", "3", "A & B", 2015, false))
        } finally {
            server.close()
        }
    }

    @Test
    fun calendarUsesSeriesForRatingsAndNeverRequestsAnEpisodeAsAShow() {
        val title = discoverTitle(JSONObject("""{"kind":"episode","tmdbId":12,"showTmdbId":34,"showTitle":"Series","season":3,"episode":5}"""))
        val episode = title.copy(overview = "Pilot").withDetails(JSONObject("""{"overview":"Series summary","genres":["Drama","Mystery"]}"""))
        assertEquals("Pilot", episode.overview)
        assertEquals(listOf("Drama", "Mystery"), episode.genres)
        assertEquals(episode, episode.withDetails(JSONObject()))
        assertEquals(34, title.tmdbId)
        assertEquals("S3 E5", title.episode)
        assertFalse(title.canRequest)
    }

    @Test
    fun ownershipAndTransferStatus() {
        val movie = discoverTitle(JSONObject("""{"kind":"movie","tmdbId":2,"inLibrary":true}"""))
        assertFalse(movie.canRequest)
        assertTrue(movie.copy(kind = "tv").canRequest)
        val copying = movie.copy(inLibrary = false, status = "copying", statusMessage = "Transcoding video", progress = 42)
        assertEquals("Transcoding 42%", copying.stage)
        assertFalse(copying.canRequest)
        assertTrue(copying.copy(status = "failed").canRequest)
    }

    @Test
    fun tvPickerTargetsOnePackOrEpisode() {
        val guide = Requests.availabilityBody("tv", 88)
        assertFalse(guide.has("season"))
        assertFalse(guide.has("episode"))
        assertEquals(0, Requests.availabilityBody("tv", 88, TvTarget(2)).getInt("episode"))
        val check = Requests.availabilityBody("tv", 88, TvTarget(2, 3))
        assertEquals(2, check.getInt("season"))
        assertEquals(3, check.getInt("episode"))
        val options = TvTarget.options(JSONObject("""{"tvOptions":[{"season":2,"episode":3,"resolution":"1080p"},{"season":1},{"season":2,"episode":1,"inLibrary":true}]}"""))
        assertEquals(listOf("Season 1 pack", "S02E01", "S02E03"), options.map { it.label })
        assertTrue(options[1].owned)
        assertEquals("1080p", options[2].resolution)
        val show = discoverTitle(JSONObject("""{"kind":"tv","tmdbId":123}"""))
        val episode = show.requestBody(listOf(2), "", 3)
        assertEquals(3, episode.getInt("episode"))
        assertEquals("[2]", episode.getJSONArray("seasons").toString())
        assertEquals(0, show.requestBody(listOf(1), "", 0).getInt("episode"))
        assertEquals(TvTarget(2, 3), TvTarget.parse("s02e03"))
        assertEquals(TvTarget(2), TvTarget.parse("2"))
        listOf("", "S00", "1, 2", "S02E00", "oops").forEach { assertNull(TvTarget.parse(it)) }
    }
}
