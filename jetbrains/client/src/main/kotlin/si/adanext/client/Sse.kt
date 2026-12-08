package si.adanext.client

import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.put
import java.io.IOException
import java.io.InputStreamReader
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

data class SseMessage(val id: String?, val event: String, val data: String)

class SseParser(
    private val onMessage: (SseMessage) -> Unit,
    private val onRetry: (Long) -> Unit,
) {
    private val line = StringBuilder()
    private var trailingCr = false
    private var id: String? = null
    private var event = ""
    private val data = mutableListOf<String>()

    fun feed(chunk: CharSequence) {
        for (char in chunk) {
            if (trailingCr) {
                trailingCr = false
                finishLine()
                if (char == '\n') continue
            }
            when (char) {
                '\r' -> trailingCr = true
                '\n' -> finishLine()
                else -> line.append(char)
            }
        }
    }

    private fun finishLine() {
        val text = line.toString()
        line.clear()
        if (text.isEmpty()) {
            val message = if (data.isEmpty()) null else SseMessage(id, event, data.joinToString("\n"))
            id = null
            event = ""
            data.clear()
            if (message != null) onMessage(message)
            return
        }
        if (text.startsWith(':')) return
        val field = text.substringBefore(':')
        val value = text.substringAfter(':', "").removePrefix(" ")
        when (field) {
            "event" -> event = value
            "data" -> data.add(value)
            "id" -> if ('\u0000' !in value) id = value
            "retry" -> if (value.isNotEmpty() && value.all { it in '0'..'9' }) {
                onRetry(value.toLongOrNull() ?: Long.MAX_VALUE)
            }
        }
    }
}

sealed interface StreamMessage {
    data class Status(val status: String, val code: String? = null) : StreamMessage
    data class Event(val seq: Double, val kind: String, val payload: JsonElement) : StreamMessage
    data class Reset(val lastSequence: Double) : StreamMessage

    fun toJson(): JsonObject = buildJsonObject {
        when (val message = this@StreamMessage) {
            is Event -> {
                put("type", "event")
                put("event", buildJsonObject {
                    put("seq", jsonSequence(message.seq))
                    put("kind", message.kind)
                    put("payload", message.payload)
                })
            }
            is Reset -> {
                put("type", "reset")
                put("last_sequence", jsonSequence(message.lastSequence))
            }
            is Status -> {
                put("type", "status")
                put("status", message.status)
                message.code?.let { put("code", it) }
            }
        }
    }
}

// JSON.stringify emits null for a non-finite sequence number.
private fun jsonSequence(seq: Double): JsonElement = if (seq.isFinite()) JsonPrimitive(seq) else JsonNull

class StreamOptions(
    val attemptId: String,
    val onMessage: (StreamMessage) -> Unit,
    val initialDelayMs: Long = 500,
    val maxDelayMs: Long = 10_000,
    val onUnavailable: (() -> Unit)? = null,
    val schedule: ((() -> Unit, Long) -> () -> Unit) = ::scheduleRetry,
)

interface EventStream : AutoCloseable {
    override fun close()
}

private fun scheduleRetry(action: () -> Unit, delay: Long): () -> Unit {
    val effectiveDelay = if (delay in 1..Int.MAX_VALUE.toLong()) delay else 1
    val future = timers.schedule(action, effectiveDelay, TimeUnit.MILLISECONDS)
    return { future.cancel(false) }
}

internal fun startEventStream(endpoint: Endpoint, options: StreamOptions): EventStream =
    Subscription(endpoint, options).also { Thread.ofVirtual().name("adanext-events").start(it::run) }

private class Subscription(private val endpoint: Endpoint, private val options: StreamOptions) : EventStream {
    private val path = "/v1/attempts/${encodePathSegment(options.attemptId)}/events"
    private val lock = Any()
    @Volatile private var closed = false
    private var transport: Transport? = null
    private var waiting: CompletableFuture<Unit>? = null

    // The stream's worker is the sole writer of the cursor and retry state.
    private var lastId: String? = null
    private var retryMs: Long? = null
    private var backoff = options.initialDelayMs

    fun run() {
        while (!closed) {
            val action = try {
                subscribe()
            } catch (error: EndpointAuthenticationError) {
                emit(StreamMessage.Status("unreachable", error.code))
                return
            } catch (_: IOException) {
                if (closed) return
                unavailable()
            } catch (_: RuntimeException) {
                if (closed) return
                unavailable()
            } finally {
                synchronized(lock) { transport = null }
            }
            if (action == Next.RETRY) waitToReconnect()
        }
    }

    private fun subscribe(): Next {
        val headers = buildMap {
            put("Accept", "text/event-stream")
            lastId?.let { put("Last-Event-ID", it) }
        }
        val response = request(endpoint, "GET", path, headers, null, Deadline.none, Deadline.after(handshakeTimeoutMs)) { peer, deadline ->
            if (closed) throw IOException("event stream is closed")
            val connection = connect(peer, deadline)
            synchronized(lock) {
                if (closed) {
                    connection.close()
                    throw IOException("event stream is closed")
                }
                transport = connection
            }
            connection
        }
        var reset: StreamMessage.Reset? = null
        response.use {
            if (response.status != 200) {
                val body = try {
                    readJson(response, 64 * 1024)
                } catch (_: BadResponse) {
                    null
                }
                emit(StreamMessage.Status("reconnecting", errorCode(body, response.status)))
                return Next.RETRY
            }
            emit(StreamMessage.Status("connected"))
            val parser = SseParser({ message ->
                if (!closed && reset == null) {
                    backoff = options.initialDelayMs
                    if (message.event == "cursor_ahead") {
                        lastId = null
                        val payload = parseJson(message.data) as? JsonObject
                        val seq = payload?.get("last_sequence") as? JsonPrimitive
                        reset = StreamMessage.Reset(seq?.takeUnless { it.isString }?.doubleOrNull ?: 0.0)
                    } else if (message.id != null) {
                        lastId = message.id
                        val payload = parseJson(message.data) ?: JsonPrimitive(message.data)
                        emit(StreamMessage.Event(sequenceNumber(message.id), message.event, payload))
                    }
                }
            }, { retryMs = it })
            val reader = InputStreamReader(response.body, Charsets.UTF_8)
            val buffer = CharArray(4096)
            while (!closed && reset == null) {
                val count = try {
                    reader.read(buffer)
                } catch (_: IOException) {
                    break
                }
                if (count < 0) break
                parser.feed(java.nio.CharBuffer.wrap(buffer, 0, count))
            }
        }
        val cursor = reset
        if (cursor != null) {
            emit(cursor)
            return Next.IMMEDIATELY
        }
        emit(StreamMessage.Status("reconnecting"))
        return Next.RETRY
    }

    private fun emit(message: StreamMessage) {
        if (!closed) options.onMessage(message)
    }

    private fun unavailable(): Next {
        try {
            emit(StreamMessage.Status("unreachable", "coordinator_unreachable"))
        } catch (_: RuntimeException) {
            // A failing consumer still leaves a retry scheduled.
        }
        if (!closed) {
            try {
                options.onUnavailable?.invoke()
            } catch (error: InterruptedException) {
                Thread.currentThread().interrupt()
                throw error
            } catch (_: Exception) {
                // A failed availability action still leaves a retry scheduled.
            }
        }
        return Next.RETRY
    }

    private fun waitToReconnect() {
        val delay = retryMs ?: backoff
        if (retryMs == null) backoff = minOf(backoff.coerceAtMost(Long.MAX_VALUE / 2) * 2, options.maxDelayMs)
        val signal = CompletableFuture<Unit>()
        synchronized(lock) {
            if (closed) return
            waiting = signal
        }
        val cancel = options.schedule({ signal.complete(Unit) }, delay)
        try {
            signal.join()
        } finally {
            cancel()
            synchronized(lock) { waiting = null }
        }
    }

    override fun close() {
        val (active, signal) = synchronized(lock) {
            if (closed) return
            closed = true
            transport to waiting
        }
        try {
            active?.close()
        } finally {
            signal?.complete(Unit)
        }
    }

    private enum class Next { RETRY, IMMEDIATELY }
}

private fun sequenceNumber(value: String): Double {
    val id = value.trim().ifEmpty { return 0.0 }
    val base = when (id.take(2).lowercase()) {
        "0x" -> 16
        "0o" -> 8
        "0b" -> 2
        else -> return id.toDoubleOrNull() ?: Double.NaN
    }
    return id.drop(2).toBigIntegerOrNull(base)?.toDouble() ?: Double.NaN
}

internal fun encodePathSegment(value: String): String = buildString {
    val hex = "0123456789ABCDEF"
    for (byte in value.toByteArray(Charsets.UTF_8)) {
        val code = byte.toInt() and 0xff
        val char = code.toChar()
        if (char in 'A'..'Z' || char in 'a'..'z' || char in '0'..'9' || char in "-_.!~*'()") {
            append(char)
        } else {
            append('%').append(hex[code ushr 4]).append(hex[code and 0xf])
        }
    }
}
