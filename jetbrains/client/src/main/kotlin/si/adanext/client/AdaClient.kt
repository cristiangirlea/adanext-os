package si.adanext.client

import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import java.io.IOException
import java.util.UUID

class BadResponse(message: String, cause: Throwable? = null) : IOException(message, cause) {
    val code = "bad_response"
}

class Refusal(
    val code: String,
    val status: Int,
    message: String,
    val requestId: String? = null,
    val details: Map<String, JsonElement>? = null,
) : IOException(message)

const val listingLimit = 64 shl 20
private const val responseLimit = 1 shl 20
private const val requestTimeoutMs = 30_000L

data class Call(
    val method: String,
    val path: String,
    val body: JsonElement? = null,
    val revision: Long? = null,
    val idempotent: Boolean = false,
    val limit: Int = responseLimit,
    val emptyOk: Boolean = false,
    val onHeaders: ((Map<String, String>) -> Unit)? = null,
    val timeoutMs: Long = requestTimeoutMs,
)

data class TextAnswer(val text: String, val truncated: Boolean, val partial: Boolean)

/** One authenticated local connection per request. Methods block until the reply or deadline. */
class AdaClient internal constructor(
    private val endpoint: Endpoint,
    private val openTransport: (Endpoint, Deadline) -> Transport,
) {
    constructor(endpoint: Endpoint) : this(endpoint, ::connect)

    internal val address: String get() = endpoint.address

    fun call(request: Call): JsonElement? {
        require(request.limit >= 0)
        val payload = request.body?.toString()?.replace(unpairedSurrogate) { match ->
            "\\u" + match.value.single().code.toString(16)
        }?.toByteArray(Charsets.UTF_8)
        val headers = buildMap {
            put("Accept", "application/json")
            if (payload != null) {
                put("Content-Type", "application/json")
                put("Content-Length", payload.size.toString())
            }
            if (request.revision != null) put("If-Match", "\"${request.revision}\"")
            if (request.idempotent) put("Idempotency-Key", UUID.randomUUID().toString())
        }
        return open(request.method, request.path, headers, payload, request.timeoutMs).use { response ->
            if (!response.ok) throw refusal(response, request.limit)
            val body = readJson(response, request.limit)
            if (body == null && !request.emptyOk) throw BadResponse("adad answered ${response.status} without a body")
            request.onHeaders?.invoke(response.headers)
            body
        }
    }

    fun callText(path: String, limit: Int, timeoutMs: Long = requestTimeoutMs): TextAnswer {
        require(limit >= 0)
        val headers = mapOf("Accept" to "application/octet-stream, application/json")
        return open("GET", path, headers, null, timeoutMs).use { response ->
            if (!response.ok) throw refusal(response, responseLimit)
            val (bytes, partial) = readBody(response.body, limit, allowPartial = true)
            TextAnswer(bytes.toString(Charsets.UTF_8), response.headers["x-ada-truncated"] == "true", partial)
        }
    }

    fun probeCoordinator(timeoutMs: Long = handshakeTimeoutMs): Boolean {
        try {
            val tasks = call(Call("GET", "/v1/tasks", limit = listingLimit, timeoutMs = timeoutMs))
            if (tasks !is JsonArray) throw BadResponse("not a compatible coordinator task list")
            return true
        } catch (_: AbsentEndpoint) {
            return false
        }
    }

    fun openEventStream(options: StreamOptions): EventStream = startEventStream(endpoint, options)

    private fun open(method: String, path: String, headers: Map<String, String>, body: ByteArray?, timeoutMs: Long): HttpResponse {
        val deadline = Deadline.after(timeoutMs)
        val authentication = if (timeoutMs <= handshakeTimeoutMs) deadline else Deadline.after(handshakeTimeoutMs)
        return request(endpoint, method, path, headers, body, deadline, authentication, openTransport)
    }
}

private val HttpResponse.ok: Boolean get() = status in 200..299

// JVM regex matches a valid surrogate pair as one code point outside this range.
private val unpairedSurrogate = Regex("[\\uD800-\\uDFFF]")

private fun refusal(response: HttpResponse, limit: Int): Refusal {
    val status = response.status
    val body = try {
        readJson(response, limit) as? JsonObject
    } catch (error: BadResponse) {
        return Refusal("http_$status", status, "adad answered $status: ${error.message}")
    }
    val details = body?.filterKeys { it in detailKeys }?.takeIf { it.isNotEmpty() }
    return Refusal(errorCode(body, status), status, body.string("message") ?: "adad answered $status",
        body.string("request_id"), details)
}

private val detailKeys = setOf("blockers", "project", "tasks", "path", "provider_changes", "findings",
    "running", "queued", "others_running", "others_queued")

private fun JsonObject?.string(key: String): String? =
    (this?.get(key) as? JsonPrimitive)?.takeIf { it.isString }?.content

internal fun errorCode(body: JsonElement?, status: Int): String =
    (body as? JsonObject).string("error") ?: "http_$status"

internal fun readJson(response: HttpResponse, limit: Int): JsonElement? {
    val bytes = readBody(response.body, limit, allowPartial = false).first
    if (bytes.isEmpty()) return null
    return parseJson(bytes.toString(Charsets.UTF_8)) ?: throw BadResponse("adad's answer is not JSON")
}

private val jsonNumber = Regex("-?(?:0|[1-9][0-9]*)(?:\\.[0-9]+)?(?:[eE][+-]?[0-9]+)?")

internal fun parseJson(text: String): JsonElement? {
    if (!strictJsonTokens(text)) return null
    return try {
        Json.parseToJsonElement(text)
    } catch (_: SerializationException) {
        null
    }
}

private const val jsonSeparators = " \t\r\n{}[],:"

// JsonElement accepts raw control characters in strings and preserves arbitrary unquoted
// literals. Validate the original tokens, including fields a duplicate key might overwrite.
private fun strictJsonTokens(text: String): Boolean {
    var index = 0
    while (index < text.length) {
        val char = text[index++]
        if (char in jsonSeparators) continue
        if (char == '"') {
            var escaped = false
            while (index < text.length) {
                val next = text[index++]
                if (next < ' ') return false
                if (!escaped && next == '"') break
                escaped = !escaped && next == '\\'
            }
        } else {
            val start = index - 1
            while (index < text.length && text[index] !in jsonSeparators && text[index] != '"') index++
            val literal = text.substring(start, index)
            if (literal != "true" && literal != "false" && literal != "null" && !jsonNumber.matches(literal)) return false
        }
    }
    return true
}
