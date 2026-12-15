package dev.popcorn.tv

import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

// Player callbacks run on the main thread. Charge elapsed time to the state
// before each transition, so resuming after a long pause earns no watch time.
internal class PlaybackSession(startMs: Long) {
    private var sampledAt = startMs
    private var playing = false
    private var stopped = false
    private val writes = Mutex()
    var continuousMs = 0L
        private set

    fun sample(now: Long, isPlaying: Boolean) {
        if (playing) continuousMs += (now - sampledAt).coerceIn(0L, 12_000L)
        sampledAt = now
        playing = isPlaying
        if (playing) stopped = false
    }

    fun seek(now: Long) {
        continuousMs = 0
        sampledAt = now
    }

    fun shouldReport(state: String): Boolean {
        if (stopped) return false
        if (state == "stopped") stopped = true
        return true
    }

    // Serialize heartbeats and final saves even when the network is slow.
    suspend fun write(block: suspend () -> Unit) = writes.withLock { block() }
}
