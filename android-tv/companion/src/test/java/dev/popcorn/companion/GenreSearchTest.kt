package dev.popcorn.companion

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class GenreSearchTest {
    private val choices = genreChoices(mapOf(
        "movie" to mapOf(18 to "Drama", 28 to "Action", 878 to "Science Fiction"),
        "tv" to mapOf(18 to "Drama", 10759 to "Action & Adventure", 10765 to "Sci-Fi & Fantasy"),
    ))

    @Test fun combinesSharedNamesButKeepsFormatsSeparate() {
        assertEquals(mapOf("movie" to 18, "tv" to 18), choices.suggestions(" drA ", "all").single().ids)
        assertEquals(listOf("Action"), choices.suggestions("action", "movie").map { it.name })
        assertEquals(listOf("Action & Adventure"), choices.suggestions("action", "tv").map { it.name })
        assertEquals(2, choices.suggestions("sci", "all").size)
        assertEquals("Science Fiction", choices.suggestions("fiction", "all").single().name)
        assertTrue(choices.suggestions("xyz", "tv").isEmpty())
    }

    @Test fun mapsGenrePageToSearchCards() {
        val response = JSONObject("""{"results":[
            {"id":5,"title":"Film","name":"Show","release_date":"2022-01-02","first_air_date":"2025-03-04",
             "genre_ids":[18,42],"poster_path":"/photo.jpg","overview":"Synopsis"},
            {"id":6,"adult":true,"title":"Excluded"}, {"id":0,"title":"Invalid"}, null]}""")
        val film = genreRows(response, "movie", mapOf(18 to "Drama")).single()
        assertEquals("Film", film.getString("title"))
        assertEquals(2022, film.getInt("year"))
        assertEquals("Drama", film.getString("genres"))
        assertEquals("https://image.tmdb.org/t/p/w500/photo.jpg", film.getString("posterUrl"))
        val show = genreRows(response, "tv", emptyMap()).single()
        assertEquals("Show", show.getString("title"))
        assertEquals(2025, show.getInt("year"))
        assertEquals("Synopsis", show.getString("overview"))
    }
}
