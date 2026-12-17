package dev.popcorn.companion

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class InboxTest {
    private fun release(status: String = "new") = JSONObject()
        .put("id", "sample").put("entry", "sample.mkv").put("status", status)
        .put("match", JSONObject("""{"kind":"movie","id":42,"title":"Sample"}"""))
        .put("plan", JSONObject("""{"ready":true,"new":1}"""))

    @Test fun onlyReadyMatchedReleasesCanBeImported() {
        assertTrue(InboxDetail(release()).ready)
        assertFalse(InboxDetail(release("busy")).ready)
        assertFalse(InboxDetail(release("in_library")).ready)
        assertFalse(InboxDetail(release().apply { remove("match") }).ready)
        val blocked = InboxDetail(release().put("plan", JSONObject("""{"new":1,"blockers":["Still downloading"]}""")))
        assertFalse(blocked.ready)
        assertEquals("Still downloading", blocked.blockers)
    }

    @Test fun correctingMatchPreservesFileChoicesAndCompatibleLibrary() {
        val detail = InboxDetail(release().put("choice", JSONObject("""{"libraryId":"movies","files":{"a":{"excluded":true}}}""")))
        val tv = detail.withMatch(InboxMatch(JSONObject("""{"kind":"tv","id":5,"title":"Show"}""")))
        assertFalse(tv.has("libraryId"))
        assertEquals(5, tv.getInt("tmdbId"))
        assertTrue(tv.getJSONObject("files").getJSONObject("a").getBoolean("excluded"))
        assertEquals("movies", detail.withMatch(detail.release.match!!).getString("libraryId"))
    }

    @Test fun prioritizesReviewAndHandlesNullJobs() {
        val json = JSONObject().put("jobs", JSONObject.NULL)
        for (status in listOf("new", "ignored", "skipped", "in_library", "review")) json.append("releases", release(status))
        val inbox = InboxState(json)
        assertEquals(listOf("review", "new"), inbox.releases.map { it.status })
        assertTrue(inbox.jobs.isEmpty())
    }
}
