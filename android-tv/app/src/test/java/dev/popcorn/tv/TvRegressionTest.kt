package dev.popcorn.tv

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.yield
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class TvRegressionTest {
    @Test fun cacheIsScopedToServerAndUser() {
        val a = Session("https://tv", "token-a", userId = 1)
        assertEquals(accountCacheKey(a), accountCacheKey(a.copy(token = "new")))
        assertNotEquals(accountCacheKey(a), accountCacheKey(a.copy(userId = 2)))
        assertNotEquals(accountCacheKey(a), accountCacheKey(a.copy(server = "https://tv2")))
        val unknown = a.copy(userId = 0)
        assertNotEquals(accountCacheKey(unknown), accountCacheKey(unknown.copy(token = "other")))
        assertFalse(accountCacheKey(unknown).contains(unknown.token))
    }

    @Test fun gridAndDpadShareTheSameColumnCount() {
        assertEquals(6, posterColumns(850f, 32f))
        assertEquals(5, posterColumns(850f, 74f))
        assertEquals(1, posterColumns(90f, 74f))
    }

    @Test fun pagingWaitsForAnEdgeAndCanMoveBackAfterAlphabetJump() {
        assertNull(nextPage(0, 17, 120, 0, 120, true))
        assertEquals(120, nextPage(85, 100, 120, 0, 120, true))
        assertNull(nextPage(85, 100, 120, 0, 120, false))
        assertEquals(1080, nextPage(12, 31, 120, 1200, 1320, true))
        assertEquals(0, nextPage(12, 31, 120, 20, 140, false))
    }

    @Test fun onlyUseAlphabetOffsetsWhenServerFiltersMatch() {
        val q = LibraryQuery(Library("abc", "Movies", "movies"), genre = "Action", decades = "1990")
        assertTrue(q.supportsAlphabet)
        assertFalse(q.copy(seen = "seen").supportsAlphabet)
        assertFalse(q.copy(minRating = 6.5).supportsAlphabet)
        assertFalse(q.copy(sort = "mtime").supportsAlphabet)
    }

    @Test fun playbackEvidenceExcludesPreparationPausesAndSeeks() {
        val session = PlaybackSession(0)
        session.sample(5000, true)
        session.sample(8000, false)
        session.sample(80000, true)
        assertEquals(3000L, session.continuousMs)
        session.seek(80500)
        session.sample(81500, true)
        assertEquals(1000L, session.continuousMs)
    }

    @Test fun stopIsSentOnceEvenWhenDisposalFollowsExit() {
        val session = PlaybackSession(0)
        session.sample(0, true)
        assertTrue(session.shouldReport("stopped"))
        session.sample(10, false)
        assertFalse(session.shouldReport("paused"))
        assertFalse(session.shouldReport("stopped"))
        session.sample(100, true)
        assertTrue(session.shouldReport("playing"))
        assertTrue(session.shouldReport("stopped"))
    }

    @Test fun slowHeartbeatCannotOvertakeFinalSave() = runBlocking {
        val session = PlaybackSession(0)
        val gate = CompletableDeferred<Unit>()
        val order = mutableListOf<Int>()
        val slow = launch { session.write { gate.await(); order.add(1) } }
        val final = launch { session.write { order.add(2) } }
        yield()
        assertTrue(order.isEmpty())
        gate.complete(Unit)
        slow.join()
        final.join()
        assertEquals(listOf(1, 2), order)
    }

    @Test fun resumeThresholds() {
        assertFalse(progressResumable(29999, 600000))
        assertTrue(progressResumable(30000, 600000))
        assertFalse(progressResumable(510000, 600000))
        assertFalse(progressResumable(45000, 0))
    }

    @Test fun languageAndForcedTrackRules() {
        val full = StreamInfo(1, "subtitle", "ass", "deu", "Non-forced", true, false)
        val forced = full.copy(index = 2, title = "German Forced", default = false)
        val tracks = listOf(forced, full)
        assertEquals(1, preferredSubtitleIndex(tracks, "de"))
        assertEquals(2, preferredSubtitleIndex(tracks, "forced:de"))
        assertNull(preferredSubtitleIndex(listOf(full), "forced:de"))
        assertNull(preferredSubtitleIndex(tracks, "off"))
        val audio = listOf(full.copy(type = "audio"), forced.copy(type = "audio", language = "eng"))
        assertEquals(2, preferredAudioIndex(audio, "en"))
        assertEquals(1, preferredAudioIndex(audio, "fr"))
    }

    @Test fun eventCursorSurvivesHeartbeatsAndReset() {
        val decoder = EventDecoder()
        fun frame(vararg lines: String): LibraryEvent {
            lines.forEach { assertNull(decoder.line(it)) }
            return decoder.line("")!!
        }
        assertFalse(frame("id: 42", ": connected").catalogChanged)
        val update = frame("id: 44", "event: library.item.updated", """data: {"libraryId":"kids"}""")
        assertTrue(update.catalogChanged)
        assertEquals("kids", update.libraryId)
        assertEquals("44", frame(": heartbeat").id)
        assertFalse(frame("event: playback.started", "data: {}").catalogChanged)
        assertTrue(frame("id: 3", "event: reset", "data: {}").catalogChanged)
    }

    @Test fun requestActionsRespectOwnerAndStatus() {
        val pending = discoverTitle(JSONObject("""{"kind":"tv","id":9,"userId":4,"status":"pending"}"""))
        val user = Session("http://server", "token", userId = 4)
        assertEquals(listOf(DiscoverAction.Cancel), pending.actions(DiscoverTab.Requests, user))
        assertTrue(pending.actions(DiscoverTab.Requests, user.copy(userId = 7)).isEmpty())
        val admin = user.copy(userId = 7, isAdmin = true)
        assertEquals(listOf(DiscoverAction.Approve, DiscoverAction.Decline), pending.actions(DiscoverTab.Requests, admin))
        assertTrue(pending.copy(status = "approved").actions(DiscoverTab.Requests, admin).isEmpty())
    }

    @Test fun nestedRoutesRetainTheirOwnParents() {
        val actor = Actor("Guest", "", "")
        val outer = Screen.Actor(actor, Screen.Discover)
        val shelf = Screen.ItemShelf("Related", emptyList(), outer)
        val inner = Screen.Actor(actor, shelf)
        assertSame(shelf, inner.returnTo)
        assertSame(outer, shelf.returnTo)
        assertSame(Screen.Discover, outer.returnTo)
    }
}
