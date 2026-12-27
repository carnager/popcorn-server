package dev.popcorn.companion

import java.util.Locale
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Test

class CaramelMetadataTest {
    @Test fun movieMetadata() {
        val facts = parseCaramelFacts(JSONObject("""{
            "genres":[{"name":"Science Fiction"},{"name":"Drama"},{"name":"Drama"}],
            "production_countries":[{"iso_3166_1":"GB"},{"iso_3166_1":"FR"}],
            "vote_average":7.8, "runtime":113, "release_date":"2025-03-16", "overview":"Full plot."
        }"""), Locale.US)
        assertEquals(CaramelFacts("Science Fiction · Drama", "United Kingdom · France", "Full plot.", 113, 2025, 7.8), facts)
    }

    @Test fun seriesOriginsAndEpisodeDuration() {
        val facts = parseCaramelFacts(JSONObject("""{
            "origin_country":["JP"], "production_countries":[{"iso_3166_1":"US"}],
            "episode_run_time":[45], "first_air_date":"2019-01-01"
        }"""), Locale.US)
        assertEquals(CaramelFacts(countries = "Japan", runtime = 45, year = 2019), facts)
    }

    @Test fun missingFieldsDoNotRenderNull() {
        assertEquals(CaramelFacts(), parseCaramelFacts(JSONObject("""{
            "genres":[null,{"name":null}],"overview":null,"origin_country":[null,"","invalid"],"runtime":null
        }""")))
    }
}
