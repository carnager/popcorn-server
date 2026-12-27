package dev.popcorn.tv

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class FilmographyTest {
    @Test fun mergeJobsButKeepMovieAndTvIdsDistinct() {
        val credits = parseCredits(JSONObject("""{
          "cast":[
            {"id":5,"media_type":"movie","title":"A","character":"One","release_date":"1998-01-03","poster_path":null},
            {"id":5,"media_type":"movie","title":"A","character":"Two"},
            {"id":5,"media_type":"tv","name":"B","character":"Guest","first_air_date":"2026-03-04"},
            {"id":7,"media_type":"movie","title":"Excluded","adult":true},
            {"id":9,"media_type":"person","name":"Invalid"}],
          "crew":[
            {"id":5,"media_type":"movie","title":"A","job":"Director"},
            {"id":5,"media_type":"movie","title":"A","job":"Screenplay","department":"Writing"},
            {"id":6,"media_type":"movie","title":"C","job":"Director","release_date":null},
            {"id":8,"media_type":"movie","title":"Other","job":"Producer"}]
        }"""))
        assertEquals(listOf("tv/5", "movie/5", "movie/6"), credits.map { it.key })
        assertEquals(2026, credits[0].title.year)
        assertEquals("One / Two", credits[1].roles[CreditJob.Acting])
        assertEquals("Director", credits[1].roles[CreditJob.Directing])
        assertEquals("Screenplay", credits[1].roles[CreditJob.Writing])
        assertEquals("", credits[1].title.posterUrl)
        assertEquals("", credits.last().title.releaseDate)
    }

    @Test fun seasonRequestDoesNotBlockOtherSeasons() {
        val title = discoverTitle(JSONObject("""{"kind":"tv","tmdbId":123,"title":"B"}"""))
        val next = title.withRequest(title.copy(requestedPart = "S2", status = "pending"))
        assertTrue(next.canRequest)
        assertTrue(next.statusMessage.contains("S2"))
    }

    @Test fun castUsesPersonIdsNotNames() {
        val cast = titleCast(JSONObject("""{"credits":{"cast":[{"id":7,"name":"Alex"},
            {"id":7,"name":"Alex"},{"id":8,"name":"Alex"},{"name":"Nobody"}]}}"""))
        assertEquals(listOf(7, 8), cast.map { it.id })
    }
}
