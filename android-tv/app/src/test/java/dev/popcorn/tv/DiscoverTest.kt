package dev.popcorn.tv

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
                        "GET /api/trakt/live/watchlist?refresh=1" ->
                            """{"entries":[{"kind":"movie","tmdbId":1},{"kind":"show","tmdbId":2,"inLibrary":true},{"kind":"show","tmdbId":3}]}"""
                        "GET /api/requests?mine=1" -> """[{"kind":"movie","id":9,"status":"pending"}]"""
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
            val wanted = api.discover(DiscoverTab.Wanted, "", alternate = true, refresh = true)
            assertEquals(3, wanted.single().tmdbId)
            val mine = api.discover(DiscoverTab.Requests, "", alternate = true)
            assertEquals(9L, mine.single().requestId)
        } finally {
            server.close()
        }
    }

    @Test
    fun calendarUsesSeriesForRatingsAndNeverRequestsAnEpisodeAsAShow() {
        val title = discoverTitle(JSONObject("""{"kind":"episode","tmdbId":12,"showTmdbId":34,"showTitle":"Series","season":3,"episode":5}"""))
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
    fun seasonInputDoesNotSilentlyExpandToAll() {
        assertEquals(emptyList<Int>(), parseSeasons(""))
        assertEquals(listOf(1, 3), parseSeasons("S3, 1; s3"))
        assertNull(parseSeasons("1, oops"))
        assertNull(parseSeasons(","))
        assertNull(parseSeasons("0"))
    }
}
