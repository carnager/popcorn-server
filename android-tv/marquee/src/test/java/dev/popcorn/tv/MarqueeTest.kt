package dev.popcorn.tv

import org.json.JSONArray
import org.junit.Assert.*
import org.junit.Test

class MarqueeTest {
    @Test fun serverAddressPreservesHttpsAndBasePath() {
        assertEquals("https://tv.example/media", serverAddress(" https://tv.example/media/ "))
        assertEquals("http://box:8097", serverAddress("box:8097"))
        assertNull(serverAddress("https://user:pass@box/"))
        assertNull(serverAddress("file:///data"))
        assertNull(serverAddress(""))
    }

    @Test fun gridMaintainsColumnAcrossPageBoundaries() {
        assertNull(verticalStep(6, -1, pageSize, 0, true))
        assertEquals(GridPosition(1, 6), verticalStep(pageSize - 2, 1, pageSize, 0, true))
        assertEquals(GridPosition(0, pageSize - 2), verticalStep(6, -1, 7, 1, false))
        assertEquals(GridPosition(0, 10), verticalStep(7, 1, 11, 0, false))
        assertEquals(GridPosition(0, 9), verticalStep(9, 1, 11, 0, false))
    }

    @Test fun resumeFollowsPlayerThresholdsEvenOnRewatch() {
        val progress = PlaybackProgress(1, 30_000, 900_000, true)
        assertEquals(30_000L, progress.resumeAt())
        assertEquals(0L, progress.copy(positionMs = 29_999).resumeAt())
        assertEquals(0L, progress.copy(positionMs = 850_000).resumeAt())
        assertEquals(0L, (null as PlaybackProgress?).resumeAt())
    }

    @Test fun showPrefersInProgressThenUnwatchedThenReplay() {
        val rows = Api(Session("", "")).libraryRows(LibraryQuery(Library("tv", "TV", "movies")),
            JSONArray("""[{"libraryId":"tv","kind":"episode","id":1,"title":"Pilot"},{"libraryId":"tv","kind":"episode","id":2,"title":"Return"}]"""))
        val done = PlaybackProgress(1, 900_000, 900_000, true)
        val partial = PlaybackProgress(2, 60_000, 900_000, false)
        assertEquals(2L, nextEpisode(rows.items, mapOf(2L to partial))?.id)
        assertEquals(2L, nextEpisode(rows.items, mapOf(1L to done))?.id)
        assertEquals(1L, nextEpisode(rows.items, mapOf(1L to done, 2L to done.copy(itemId = 2)))?.id)
        assertNull(nextEpisode(emptyList(), emptyMap()))
    }
}
