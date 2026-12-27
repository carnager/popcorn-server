package dev.popcorn.tv

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class NovaWallTest {
    @Test fun streamerShowsEightPostersAcross() {
        assertEquals(8, NovaWallLayout.columns(960f - 68, 540f * .59f))
    }

    @Test fun twoRowsFitIncludingFocusInsetsAndGaps() {
        for (height in listOf(450f, 480f, 540f, 600f, 720f)) {
            val width = height * 16 / 9 - 68
            val gridHeight = height * .59f
            val columns = NovaWallLayout.columns(width, gridHeight)
            val posterWidth = (width - 23 - 62 - (columns - 1) * 12) / columns - 6
            val viewport = NovaWallLayout.viewport(width, columns)
            assertTrue(viewport + 6 + 15 <= gridHeight)
            assertEquals(2 * (posterWidth * 1.5f + 6) + 10 + 6, viewport, .01f)
        }
    }
}
