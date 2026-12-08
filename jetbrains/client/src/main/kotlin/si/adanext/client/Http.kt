package si.adanext.client

import java.io.ByteArrayOutputStream
import java.io.EOFException
import java.io.IOException
import java.io.InputStream
import java.nio.ByteBuffer
import java.util.Locale

private const val headerLimit = 64 * 1024
private val responseLine = Regex("HTTP/1\\.[01] ([1-5][0-9]{2})(?: [^\\r\\n]*)?")
private val headerName = Regex("[!#$%&'*+.^_`|~0-9A-Za-z-]+")
private val contentLength = Regex("[0-9]+")
private val chunkSize = Regex("[A-Fa-f0-9]+")

internal class UnreachableEndpoint(cause: IOException) : IOException(cause.message, cause)

internal class HttpResponse(
    val status: Int,
    val headers: Map<String, String>,
    val body: InputStream,
    private val transport: Transport,
) : AutoCloseable {
    override fun close() = transport.close()
}

internal fun request(
    endpoint: Endpoint,
    method: String,
    path: String,
    headers: Map<String, String>,
    body: ByteArray?,
    deadline: Deadline,
    authenticationDeadline: Deadline,
    openTransport: (Endpoint, Deadline) -> Transport = ::connect,
): HttpResponse {
    require(method in setOf("GET", "POST", "PUT", "PATCH", "DELETE")) { "invalid HTTP method" }
    require(path.startsWith('/') && path.all { it in '!'..'~' }) { "invalid HTTP request target" }
    for (value in headers.values) {
        require(value.all { it == '\t' || it in ' '..'~' || it in '\u0080'..'\u00ff' }) { "invalid HTTP header value" }
    }
    val head = buildString {
        append("$method $path HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n")
        for ((key, value) in headers) append("$key: $value\r\n")
        append("\r\n")
    }.toByteArray(Charsets.ISO_8859_1)

    val transport = openTransport(endpoint, authenticationDeadline)
    var statusRead = false
    try {
        authenticate(endpoint, transport, authenticationDeadline)
        transport.write(ByteBuffer.wrap(head), deadline)
        if (body != null) transport.write(ByteBuffer.wrap(body), deadline)
        val input = WireInput(transport, deadline)
        while (true) {
            val budget = LineBudget(input)
            val status = responseLine.matchEntire(budget.line())?.groupValues?.get(1)?.toInt()
                ?: throw BadResponse("invalid HTTP status line")
            statusRead = true
            val fields = budget.headers()
            if (status == 101) throw BadResponse("unexpected HTTP protocol switch")
            if (status < 200) continue
            return HttpResponse(status, fields, responseBody(input, status, fields), transport)
        }
    } catch (error: Throwable) {
        closeAfterFailure(transport, error)
        if (!statusRead && error is IOException && error !is RequestTimeout &&
            error !is EndpointAuthenticationError && error !is BadResponse) {
            throw UnreachableEndpoint(error)
        }
        if (error is EOFException) throw BadResponse("adad's answer ended before its headers were complete", error)
        throw error
    }
}

private fun responseBody(input: WireInput, status: Int, headers: Map<String, String>): InputStream {
    if (status == 204 || status == 304) return FixedBody(input, 0)
    val transfer = headers["transfer-encoding"]
    val length = headers["content-length"]
    if (transfer != null) {
        if (!transfer.equals("chunked", ignoreCase = true) || length != null) {
            throw BadResponse("invalid HTTP transfer encoding")
        }
        return ChunkedBody(input)
    }
    if (length != null) {
        val size = length.takeIf(contentLength::matches)?.toLongOrNull() ?: throw BadResponse("invalid HTTP content length")
        return FixedBody(input, size)
    }
    // HTTP/1.x also permits a body delimited by the end of the connection.
    return input
}

private class WireInput(private val transport: Transport, private val deadline: Deadline) : InputStream() {
    private val buffer = ByteBuffer.allocate(8192).apply { limit(0) }

    private fun fill(): Boolean {
        if (!buffer.hasRemaining()) {
            buffer.clear()
            var count: Int
            do {
                count = transport.read(buffer, deadline)
            } while (count == 0)
            buffer.flip()
        }
        return buffer.hasRemaining()
    }

    override fun read(): Int = if (fill()) buffer.get().toInt() and 0xff else -1

    override fun read(bytes: ByteArray, offset: Int, length: Int): Int {
        if (length == 0) return 0
        if (!fill()) return -1
        val size = minOf(length, buffer.remaining())
        buffer.get(bytes, offset, size)
        return size
    }
}

private class LineBudget(private val input: WireInput) {
    private var remaining = headerLimit

    fun line(): String {
        val line = ByteArrayOutputStream()
        while (true) {
            val byte = take()
            if (byte == '\r'.code) {
                if (take() != '\n'.code) throw BadResponse("invalid HTTP line ending")
                return line.toString(Charsets.ISO_8859_1)
            }
            if (byte == '\n'.code) throw BadResponse("invalid HTTP line ending")
            line.write(byte)
        }
    }

    private fun take(): Int {
        if (remaining-- == 0) throw BadResponse("adad's HTTP headers exceeded $headerLimit bytes")
        return input.read().also { if (it < 0) throw EOFException() }
    }

    fun headers(): Map<String, String> {
        val headers = mutableMapOf<String, String>()
        while (true) {
            val line = line()
            if (line.isEmpty()) return headers.toMap()
            val separator = line.indexOf(':')
            val key = line.substringBefore(':').lowercase(Locale.ROOT)
            if (separator <= 0 || !headerName.matches(key)) throw BadResponse("invalid HTTP header name")
            val value = line.substring(separator + 1).trim(' ', '\t')
            if (value.any { it < ' ' && it != '\t' || it == '\u007f' }) throw BadResponse("invalid HTTP header value")
            if (key == "content-length" && headers.containsKey(key)) throw BadResponse("duplicate HTTP content length")
            headers.merge(key, value) { previous, next -> "$previous, $next" }
        }
    }
}

private abstract class FramedBody(protected val input: WireInput) : InputStream() {
    override fun read(): Int {
        val byte = ByteArray(1)
        return if (read(byte, 0, 1) < 0) -1 else byte[0].toInt() and 0xff
    }

    protected fun readPart(bytes: ByteArray, offset: Int, length: Int, remaining: Long): Int =
        input.read(bytes, offset, minOf(length.toLong(), remaining).toInt()).also {
            if (it < 0) throw EOFException()
        }
}

private class FixedBody(input: WireInput, private var remaining: Long) : FramedBody(input) {
    override fun read(bytes: ByteArray, offset: Int, length: Int): Int {
        if (length == 0) return 0
        if (remaining == 0L) return -1
        val count = readPart(bytes, offset, length, remaining)
        remaining -= count
        return count
    }
}

private class ChunkedBody(input: WireInput) : FramedBody(input) {
    private var remaining = 0L
    private var afterChunk = false
    private var finished = false

    override fun read(bytes: ByteArray, offset: Int, length: Int): Int {
        if (length == 0) return 0
        if (finished) return -1
        if (remaining == 0L) {
            if (afterChunk && (input.read() != '\r'.code || input.read() != '\n'.code)) {
                throw BadResponse("invalid HTTP chunk ending")
            }
            val size = LineBudget(input).line().substringBefore(';').trimEnd(' ', '\t')
            remaining = size.takeIf(chunkSize::matches)?.toLongOrNull(16)
                ?: throw BadResponse("invalid HTTP chunk size")
            if (remaining == 0L) {
                LineBudget(input).headers()
                finished = true
                return -1
            }
            afterChunk = true
        }
        val count = readPart(bytes, offset, length, remaining)
        remaining -= count
        return count
    }
}

internal fun readBody(body: InputStream, limit: Int, allowPartial: Boolean): Pair<ByteArray, Boolean> {
    require(limit >= 0)
    val output = ByteArrayOutputStream()
    val buffer = ByteArray(8192)
    try {
        while (true) {
            val room = limit - output.size()
            val count = body.read(buffer, 0, minOf(buffer.size.toLong(), room.toLong() + 1).toInt())
            if (count < 0) return output.toByteArray() to false
            if (count > room) {
                if (!allowPartial) throw BadResponse("adad's answer exceeded $limit bytes")
                output.write(buffer, 0, room)
                return output.toByteArray() to true
            }
            output.write(buffer, 0, count)
        }
    } catch (error: BadResponse) {
        throw error
    } catch (error: RequestTimeout) {
        throw error
    } catch (error: IOException) {
        throw BadResponse("adad's answer ended before its body was complete", error)
    }
}
