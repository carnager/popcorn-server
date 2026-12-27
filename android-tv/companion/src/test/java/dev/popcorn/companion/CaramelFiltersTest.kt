package dev.popcorn.companion

import org.json.JSONArray
import org.junit.Assert.*
import org.junit.Test

class CaramelFiltersTest {
    @Test fun resolvesLocalizedGenresForUnseenTitles() {
        val dictionary = genreDictionary(JSONArray("""[
            {"id":35,"name":"Komödie"},{"id":18,"name":"Drama"},{"id":0,"name":"Invalid"}
        ]"""))
        assertEquals(listOf("Komödie", "Drama"), genreTags(feedGenres(JSONArray("[35,18,35,999]"), dictionary)))
        assertEquals("", feedGenres(null, dictionary))
    }

    @Test fun combinesGenreAndOwnershipWithoutDroppingUnclassifiedTitlesByDefault() {
        val tags = genreTags("Science Fiction, Drama · Western")
        val filter = CaramelFilter("Drama", Ownership.Missing)
        assertTrue(filter.accepts(tags, false))
        assertFalse(filter.accepts(tags, true))
        assertFalse(filter.accepts(emptyList(), false))
        assertTrue(CaramelFilter().accepts(emptyList(), true))
        assertTrue(CaramelFilter(ownership = Ownership.Owned).accepts(emptyList(), true))
        assertFalse(CaramelFilter("Science").accepts(tags, false))
    }
}
