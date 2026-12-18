package si.adanext.client

import kotlinx.serialization.json.*
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.condition.EnabledOnOs
import org.junit.jupiter.api.condition.OS
import org.junit.jupiter.api.io.TempDir
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.ByteBuffer
import java.nio.channels.ServerSocketChannel
import java.nio.file.Files
import java.nio.file.FileSystemException
import java.nio.file.Path
import java.nio.file.attribute.PosixFilePermissions
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

class AdadTest {
    @TempDir
    internal lateinit var scratch: Path

    @Test
    fun `probe distinguishes absence, authentication and incompatible answers`() {
        val fixture = Fixture(scratch)
        assertFalse(fixture.client.probeCoordinator())
        fixture.fake("wrong").use { peer ->
            val error = assertThrows(EndpointAuthenticationError::class.java) { fixture.client.probeCoordinator() }
            assertEquals("endpoint_authentication_failed", error.code)
            peer.await("closed without HTTP")
        }
        fixture.fake("object").use {
            assertThrows(BadResponse::class.java) { fixture.client.probeCoordinator() }
        }
    }

    @Test
    fun `probe accepts a slow valid proof without a second connection`() {
        val fixture = Fixture(scratch)
        var connections = 0
        fixture.fake("good").use {
            val client = AdaClient(fixture.endpoint) { endpoint, deadline ->
                connections++
                val transport = connect(endpoint, deadline)
                object : Transport by transport {
                    var first = true
                    override fun read(data: ByteBuffer, deadline: Deadline): Int {
                        if (first) {
                            first = false
                            Thread.sleep(750)
                        }
                        return transport.read(data, deadline)
                    }
                }
            }
            assertTrue(client.probeCoordinator())
            assertEquals(1, connections)
        }
    }

    @Test
    fun `probe refuses EOF before proof without sending HTTP`() {
        val fixture = Fixture(scratch)
        // Count writes at the transport. Closing a Windows pipe immediately after
        // the greeting can discard it before the other end gets to read it.
        val token = Files.write(fixture.state.resolve("adad.token"), ByteArray(32))
        if (!fixture.endpoint.windows) Files.setPosixFilePermissions(token, PosixFilePermissions.fromString("rw-------"))
        var writes = 0
        var closed = false
        val client = AdaClient(fixture.endpoint) { _, _ ->
            object : Transport {
                override fun write(data: ByteBuffer, deadline: Deadline) {
                    writes++
                    data.position(data.limit())
                }
                override fun read(data: ByteBuffer, deadline: Deadline) = -1
                override fun close() { closed = true }
            }
        }
        val error = assertThrows(EndpointAuthenticationError::class.java) { client.probeCoordinator() }
        assertEquals("endpoint_authentication_failed", error.code)
        assertEquals(1, writes)
        assertTrue(closed)
    }

    @Test
    fun `malformed proof closes the connection before HTTP`() {
        val fixture = Fixture(scratch)
        fixture.fake("malformed").use { peer ->
            val error = assertThrows(EndpointAuthenticationError::class.java) { fixture.client.call(Call("GET", "/v1/tasks")) }
            assertEquals("endpoint_authentication_failed", error.code)
            peer.await("closed without HTTP")
        }
    }

    @Test
    fun `a proof arriving one byte at a time cannot extend the probe deadline`() {
        val fixture = Fixture(scratch)
        var delivered = 0
        fixture.fake("good").use {
            val client = AdaClient(fixture.endpoint) { endpoint, deadline ->
                val transport = connect(endpoint, deadline)
                object : Transport by transport {
                    override fun read(data: ByteBuffer, deadline: Deadline): Int {
                        if (delivered > 0) Thread.sleep(25)
                        val limit = data.limit()
                        data.limit(data.position() + 1)
                        val count = try { transport.read(data, deadline) } finally { data.limit(limit) }
                        if (count > 0) delivered += count
                        return count
                    }
                }
            }
            val error = assertThrows(EndpointAuthenticationError::class.java) { client.probeCoordinator(300) }
            assertEquals("endpoint_handshake_timeout", error.code)
            assertTrue(delivered in 1 until 65, "expected a partial proof, received $delivered bytes")
        }
    }

    @Test
    fun `a stalled handshake times out and releases the connection for the next call`() {
        val fixture = Fixture(scratch)
        fixture.fake("stalled").use { peer ->
            val start = System.nanoTime()
            val request = Call("GET", "/v1/tasks", timeoutMs = 300)
            val error = assertThrows(EndpointAuthenticationError::class.java) { fixture.client.call(request) }
            assertInstanceOf(RequestTimeout::class.java, error.cause)
            assertEquals("endpoint_handshake_timeout", error.code)
            assertEquals("endpoint handshake timed out", error.message)
            assertTrue(TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - start) < 3_000)
            peer.await("closed without HTTP")
            peer.await("rearmed")
            assertEquals(JsonArray(emptyList()), fixture.client.call(Call("GET", "/v1/tasks")))
        }
    }

    @Test
    fun `a peer that hangs up before its status line is unreachable`() {
        val fixture = Fixture(scratch)
        fixture.fake("hangup").use { peer ->
            Dispatcher(fixture.client).use { dispatcher ->
                val caller = object : Caller {
                    override val id = "test"
                    override fun alive() = true
                    override fun push(subId: String, message: JsonObject) = Unit
                }
                val reply = dispatcher.handle(caller, JsonPrimitive("listTasks"), JsonArray(emptyList()))
                val error = reply.getValue("error").jsonObject
                assertEquals(JsonPrimitive("coordinator_unreachable"), error["code"])
                assertEquals(JsonPrimitive("adad is not reachable at ${fixture.endpoint.address}"), error["message"])
                peer.await("closed after HTTP request")
            }
        }
    }

    @Test
    @EnabledOnOs(OS.WINDOWS)
    fun `pipe connection requires a finite deadline`() {
        val fixture = Fixture(scratch)
        fixture.fake("good").use {
            assertThrows(IllegalArgumentException::class.java) {
                connect(fixture.endpoint, Deadline.none).close()
            }
        }
    }

    @Test
    @EnabledOnOs(OS.WINDOWS)
    fun `interrupting pipe connection retries or a pending read preserves the flag`() {
        val fixture = Fixture(scratch)
        fixture.fake("duplex").use {
            connect(fixture.endpoint, Deadline.after(2000)).use { holding ->
                assertInterrupted { connect(fixture.endpoint, Deadline.after(3000)).close() }
                assertInterrupted { holding.read(ByteBuffer.allocate(1), Deadline.none) }
            }
        }
    }

    private fun assertInterrupted(operation: () -> Unit) {
        val started = CountDownLatch(1)
        val result = LinkedBlockingQueue<Pair<Exception, Boolean>>()
        val worker = Thread.ofPlatform().daemon().start {
            started.countDown()
            try {
                operation()
            } catch (error: Exception) {
                result.add(error to Thread.currentThread().isInterrupted)
            }
        }
        assertTrue(started.await(2, TimeUnit.SECONDS))
        worker.interrupt()
        val (error, interrupted) = requireNotNull(result.poll(2, TimeUnit.SECONDS))
        assertInstanceOf(InterruptedException::class.java, error)
        assertTrue(interrupted, "interrupt flag was cleared")
        worker.join()
    }

    @Test
    @EnabledOnOs(OS.WINDOWS)
    fun `a call waits for the busy pipe instance to become available`() {
        val fixture = Fixture(scratch)
        fixture.fake("busy").use { peer ->
            connect(fixture.endpoint, Deadline.after(2000)).use {
                peer.await("busy")
                assertEquals(JsonArray(emptyList()), fixture.client.call(Call("GET", "/v1/tasks", timeoutMs = 2000)))
            }
        }
    }

    @Test
    @EnabledOnOs(OS.WINDOWS)
    fun `a busy pipe gives up at the connection deadline with its last error`() {
        val fixture = Fixture(scratch)
        fixture.fake("busy").use { peer ->
            connect(fixture.endpoint, Deadline.after(2000)).use {
                peer.await("busy")
                val start = System.nanoTime()
                assertThrows(FileSystemException::class.java) {
                    fixture.client.call(Call("GET", "/v1/tasks", timeoutMs = 100))
                }
                val elapsed = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - start)
                assertTrue(elapsed in 90..2000, "busy call returned after $elapsed ms")
            }
        }
    }

    @Test
    @EnabledOnOs(OS.WINDOWS)
    fun `named pipe overlaps read and write and closes with a pending read`() {
        val fixture = Fixture(scratch)
        fixture.fake("duplex").use { peer ->
            val connection = connect(fixture.endpoint, Deadline.after(2000))
            val read = LinkedBlockingQueue<Any>()
            val worker = Thread.ofVirtual().start {
                try {
                    val buffer = ByteBuffer.allocate(1)
                    check(connection.read(buffer, Deadline.after(2000)) == 1)
                    read.put(buffer.get(0))
                    connection.read(ByteBuffer.allocate(1), Deadline.after(5000))
                    read.put("unexpected read")
                } catch (error: Exception) {
                    read.put(error)
                }
            }
            connection.use {
                // The server can't answer until the client writes while the read is pending.
                assertNull(read.poll(100, TimeUnit.MILLISECONDS))
                connection.write(ByteBuffer.wrap(byteArrayOf(42)), Deadline.after(2000))
                assertEquals(42.toByte(), read.poll(2, TimeUnit.SECONDS))
                assertNull(read.poll(100, TimeUnit.MILLISECONDS))
                assertThrows(FileSystemException::class.java) {
                    fixture.client.call(Call("GET", "/v1/tasks", timeoutMs = 100))
                }
            }
            assertInstanceOf(java.nio.channels.AsynchronousCloseException::class.java, read.poll(2, TimeUnit.SECONDS))
            worker.join()
            peer.await("closed without HTTP")
        }
    }

    @Test
    @EnabledOnOs(OS.LINUX, OS.MAC)
    fun `Unix refuses a group readable token before sending a nonce`() =
        invalidUnixToken { token -> Files.setPosixFilePermissions(token, PosixFilePermissions.fromString("rw-r-----")) }

    @Test
    @EnabledOnOs(OS.LINUX, OS.MAC)
    fun `Unix refuses a symlink token before sending a nonce`() = invalidUnixToken { token ->
        val moved = Files.move(token, token.resolveSibling("original"))
        Files.createSymbolicLink(token, moved)
    }

    @Test
    @EnabledOnOs(OS.LINUX, OS.MAC)
    fun `Unix refuses a state directory with mode other than 0700`() =
        invalidUnixToken { token -> Files.setPosixFilePermissions(token.parent, PosixFilePermissions.fromString("rwxr-x---")) }

    @Test
    @EnabledOnOs(OS.LINUX, OS.MAC)
    fun `Unix refuses a state directory symlink before sending a nonce`() = invalidUnixToken { token ->
        val dir = token.parent
        val moved = Files.move(dir, dir.resolveSibling("original"))
        Files.createSymbolicLink(dir, moved)
    }

    @Test
    @EnabledOnOs(OS.LINUX, OS.MAC)
    fun `Unix refuses a FIFO token without waiting for a writer`() = invalidUnixToken { token ->
        Files.delete(token)
        val fifo = ProcessBuilder("mkfifo", "-m", "600", token.toString()).start()
        assertTrue(fifo.waitFor(2, TimeUnit.SECONDS))
        assertEquals(0, fifo.exitValue())
    }

    @Test
    @EnabledOnOs(OS.LINUX)
    fun `Linux refuses a different state directory opened after the path check`() {
        val fixture = Fixture(scratch)
        val state = fixture.state
        val permissions = PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rw-------"))
        var swapped = false
        assertThrows(EndpointAuthenticationError::class.java) {
            readUnixToken(state) { path ->
                Files.move(path, path.resolveSibling("original"))
                Files.createDirectory(path, PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rwx------")))
                val token = Files.createFile(path.resolve("adad.token"), permissions)
                Files.write(token, ByteArray(32))
                swapped = true
                Files.newDirectoryStream(path)
            }
        }
        assertTrue(swapped)
    }

    @Test
    @EnabledOnOs(OS.LINUX, OS.MAC)
    fun `Unix treats a socket with no listener as absent`() {
        val fixture = Fixture(scratch)
        val address = Path.of(fixture.endpoint.address)
        Files.createDirectory(address.parent)
        ServerSocketChannel.open(StandardProtocolFamily.UNIX).use { server ->
            server.bind(UnixDomainSocketAddress.of(address))
        }
        assertTrue(Files.exists(address))
        assertFalse(fixture.client.probeCoordinator())
    }

    private fun invalidUnixToken(change: (Path) -> Unit) {
        val fixture = Fixture(scratch)
        fixture.fake("good").use { peer ->
            change(fixture.state.resolve("adad.token"))
            val error = assertThrows(EndpointAuthenticationError::class.java) { fixture.client.probeCoordinator() }
            assertFalse(error.cause is RequestTimeout, "invalid state must be rejected before the deadline")
            peer.await("closed without nonce")
        }
    }

    @Test
    fun `oversized and truncated JSON fail in both HTTP framings`() {
        val fixture = Fixture(scratch)
        fixture.fake("answers").use {
            for (framing in listOf("length", "chunked")) {
                assertEquals(JsonArray(listOf(JsonPrimitive(42))), fixture.client.call(Call("GET", "/$framing")))
                val over = assertThrows(BadResponse::class.java) { fixture.client.call(Call("GET", "/$framing", limit = 3)) }
                assertEquals("bad_response", over.code)
                assertThrows(BadResponse::class.java) { fixture.client.call(Call("GET", "/short-$framing")) }
            }
            assertThrows(BadResponse::class.java) { fixture.client.call(Call("GET", "/huge-headers")) }
            assertThrows(BadResponse::class.java) { fixture.client.call(Call("GET", "/invalid-json")) }
            assertThrows(BadResponse::class.java) { fixture.client.call(Call("GET", "/invalid-json-string")) }
            assertThrows(BadResponse::class.java) { fixture.client.call(Call("GET", "/empty")) }
            assertNull(fixture.client.call(Call("GET", "/empty", emptyOk = true)))
        }
    }

    @Test
    fun `request headers, refusals and raw check log match the editor client`() {
        val clientFixture = Fixture(scratch)
        val client = clientFixture.client
        clientFixture.fake("answers").use {
            val request = Call("POST", "/inspect", body = JsonPrimitive("café"), revision = 7, idempotent = true)
            var headers = emptyMap<String, String>()
            val first = client.call(request.copy(onHeaders = { headers = it }))!!.jsonObject
            val second = client.call(request)!!.jsonObject
            for ((key, expected) in mapOf("host" to "localhost", "connection" to "close", "accept" to "application/json",
                "type" to "application/json", "length" to "7", "revision" to "\"7\"", "body" to "\"café\"")) {
                assertEquals(expected, first.getValue(key).jsonPrimitive.content, key)
            }
            UUID.fromString(first.getValue("key").jsonPrimitive.content)
            assertNotEquals(first["key"], second["key"])
            assertEquals("application/json", headers["content-type"])

            val refusal = assertThrows(Refusal::class.java) { client.call(Call("GET", "/refusal")) }
            assertEquals("busy", refusal.code)
            assertEquals(409, refusal.status)
            assertEquals("try later", refusal.message)
            assertEquals("trace", refusal.requestId)
            assertEquals(mapOf("running" to JsonPrimitive(2), "path" to JsonPrimitive("foo")), refusal.details)
            assertEquals("http_503", assertThrows(Refusal::class.java) { client.call(Call("GET", "/bad-refusal")) }.code)

            val log = "/v1/tasks/t/checks/c/log"
            assertEquals(TextAnswer("first\nsecond\n", truncated = true, partial = false), client.callText(log, 13))
            assertEquals(TextAnswer("first", truncated = true, partial = true), client.callText(log, 5))
            assertEquals("busy", assertThrows(Refusal::class.java) { client.callText("/refusal", 5) }.code)
        }
    }

    @Test
    fun `the call deadline covers an incomplete HTTP response and closes it`() {
        val fixture = Fixture(scratch)
        fixture.fake("answers").use { peer ->
            assertThrows(RequestTimeout::class.java) { fixture.client.call(Call("GET", "/http-stall", timeoutMs = 500)) }
            peer.await("HTTP peer closed")
        }
    }

    @Test
    fun `real adad serves calls while replaying task events on a separate connection`() {
        val fixture = Fixture(scratch)
        fixture.coordinator(replay = true).use {
            val messages = LinkedBlockingQueue<StreamMessage>()
            val continueStream = CountDownLatch(1)
            fixture.client.openEventStream(StreamOptions("replay-attempt", { message ->
                messages.put(message)
                if (message is StreamMessage.Event && message.seq == 1.0) {
                    check(continueStream.await(5, TimeUnit.SECONDS)) { "the parallel request stalled" }
                }
            })).use {
                try {
                    assertEquals(StreamMessage.Status("connected"), messages.poll(5, TimeUnit.SECONDS))
                    val first = assertInstanceOf(StreamMessage.Event::class.java, messages.poll(5, TimeUnit.SECONDS))
                    assertEquals(1.0, first.seq)
                    val tasks = fixture.client.call(Call("GET", "/v1/tasks", timeoutMs = 3000))!!.jsonArray
                    assertTrue(tasks.any { it.jsonObject["id"] == JsonPrimitive("replay") })
                } finally {
                    continueStream.countDown()
                }
                val second = assertInstanceOf(StreamMessage.Event::class.java, messages.poll(5, TimeUnit.SECONDS))
                assertEquals(2.0, second.seq)
            }
        }
    }
}
