package dev.popcorn.companion

import java.time.Instant
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PlaybackDeviceTest {
    private val now = Instant.parse("2026-12-17T18:27:11Z")
    private fun offline(timestamp: String) = Device("tv", "Living room", "tv", timestamp).offline(now)

    @Test fun staleTvCannotReceiveCast() {
        assertTrue(offline("2026-12-16 20:42:12"))
        assertTrue(offline("2026-12-17T18:26:40Z"))
        assertFalse(offline("2026-12-17 18:27:09"))
    }

    @Test fun olderServersWithoutHeartbeatRemainUsable() {
        assertFalse(offline(""))
    }
}
