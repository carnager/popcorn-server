package dev.popcorn.tv

import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.channels.trySendBlocking
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.buffer
import kotlinx.coroutines.channels.Channel
import okhttp3.*
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit

internal data class LibraryEvent(val id: String, val topic: String, val libraryId: String) {
    val catalogChanged get() = topic in setOf("library.item.added", "library.item.updated",
        "library.item.removed", "metadata.updated", "reset")
}

// The initial cursor and idle heartbeats carry an id but no event.
internal class EventDecoder {
    private var id = ""
    private var topic = ""
    private val data = StringBuilder()

    fun line(value: String): LibraryEvent? {
        when {
            value.startsWith("id:") -> id = value.substringAfter(':').trim()
            value.startsWith("event:") -> topic = value.substringAfter(':').trim()
            value.startsWith("data:") -> data.appendLine(value.substringAfter(':'))
            value.isEmpty() -> {
                val library = if (data.isEmpty()) "" else JSONObject(data.toString()).optString("libraryId")
                val event = LibraryEvent(id, topic, library)
                topic = ""
                data.clear()
                return event
            }
        }
        return null
    }
}

private val eventClient = OkHttpClient.Builder().connectTimeout(8, TimeUnit.SECONDS)
    .readTimeout(45, TimeUnit.SECONDS).build()

internal fun libraryEvents(session: Session, cursor: String) = callbackFlow {
    val request = Request.Builder().url(session.server + "/api/v1/events")
        .header("Authorization", "Bearer ${session.token}")
        .header("Accept", "text/event-stream")
        .apply { if (cursor.isNotEmpty()) header("Last-Event-ID", cursor) }
        .build()
    val call = eventClient.newCall(request)
    call.enqueue(object : Callback {
        override fun onFailure(call: Call, e: IOException) { close(e) }
        override fun onResponse(call: Call, response: Response) {
            try {
                response.use {
                    if (!it.isSuccessful) throw IOException("Events HTTP ${it.code}")
                    val source = it.body?.source() ?: throw IOException("Empty event stream")
                    val decoder = EventDecoder()
                    while (!call.isCanceled()) {
                        val event = decoder.line(source.readUtf8Line() ?: break) ?: continue
                        if (!trySendBlocking(event).isSuccess) break
                    }
                }
                close()
            } catch (e: Exception) {
                close(e)
            }
        }
    })
    awaitClose { call.cancel() }
}.buffer(Channel.BUFFERED)
