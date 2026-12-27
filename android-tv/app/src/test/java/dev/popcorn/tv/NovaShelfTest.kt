package dev.popcorn.tv

import org.junit.Assert.*
import org.junit.Test

class NovaShelfTest {
    private val shows = (1..HomeShelfLimit + 2).map {
        ShowSummary("tv", "Show $it", 12, 1, it.toLong(), 0, 0, 0, "", "", 0.0)
    }
    private val section = HomeSection("featured", "", "row", "tv", "Shows", "", "",
        emptyMap(), emptyList(), shows, emptyList())

    @Test fun restoreByIdentityAfterRefresh() {
        val reordered = section.copy(shows = listOf(shows[1], shows[0], shows[1]))
        val rows = novaShelves(listOf(section.copy(shows = emptyList()), reordered))
        val row = rows.single()
        assertEquals(2, row.slots)
        assertEquals(1, row.index(showFocusKey(shows[0])))
        assertEquals(0, row.index(showFocusKey(shows.last())))
        assertEquals(0, row.index(NovaShelf.MoreKey))
    }

    @Test fun viewAllIsOnlyPresentOnOverflowingRows() {
        val row = novaShelves(listOf(section)).single()
        assertTrue(row.hasMore)
        assertEquals(HomeShelfLimit + 1, row.slots)
        assertEquals(HomeShelfLimit, row.index(NovaShelf.MoreKey))
        val hero = novaShelves(listOf(section.copy(layout = "hero"))).single()
        assertFalse(hero.hasMore)
        assertEquals(shows.size, hero.slots)
    }
}
