package si.adanext.client

import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.condition.EnabledOnOs
import org.junit.jupiter.api.condition.OS
import org.junit.jupiter.api.io.TempDir
import java.nio.file.Path
import java.nio.ByteBuffer
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

class SseTest {
    @TempDir
    internal lateinit var scratch: Path

    @Test
    fun `parser handles split CRLF, multiple data lines, comments, and fields without data`() {
        val messages = mutableListOf<SseMessage>()
        val retries = mutableListOf<Long>()
        val parser = SseParser({ messages.add(it) }, { retries.add(it) })
        listOf("id: 1\r", "\nevent:accepted\r\ndata: {", "}\n\n",
            "retry: 2000\nretry: invalid\n:ping\n\n",
            "id: 7\nevent: x\n\nid:\u00003\rdata:one\rdata: two\r\r",
            "\n").forEach(parser::feed)
        assertEquals(listOf(2000L), retries)
        assertEquals(listOf(SseMessage("1", "accepted", "{}"), SseMessage(null, "", "one\ntwo")), messages)
    }

    @Test
    fun `stream resumes with its last id then resets its cursor and stops on close`() {
        val fixture = Fixture(scratch)
        fixture.fake("stream").use { peer ->
            val messages = LinkedBlockingQueue<StreamMessage>()
            val scheduled = LinkedBlockingQueue<Pair<Long, () -> Unit>>()
            val stream = fixture.client.openEventStream(StreamOptions("a/b ü", messages::put,
                schedule = { fn, ms -> scheduled.put(ms to fn); {} }))
            stream.use {
                assertEquals(StreamMessage.Status("connected"), messages.next())
                assertEquals(StreamMessage.Event(1.0, "accepted", JsonPrimitive("café")), messages.next())
                assertEquals(StreamMessage.Event(2.0, "progress", JsonPrimitive("half")), messages.next())
                assertEquals(StreamMessage.Status("reconnecting"), messages.next())
                val (delay, reconnect) = scheduled.next()
                assertEquals(20L, delay)
                reconnect()
                assertEquals(StreamMessage.Status("connected"), messages.next())
                assertEquals(StreamMessage.Reset(1.0), messages.next())
                assertEquals(StreamMessage.Status("connected"), messages.next())
                assertEquals(StreamMessage.Event(1.0, "accepted", JsonPrimitive(true)), messages.next())
                assertEquals(StreamMessage.Status("reconnecting"), messages.next())
                val (_, blocked) = scheduled.next()
                stream.close()
                blocked()
                assertNull(messages.poll(150, TimeUnit.MILLISECONDS))
                assertNull(scheduled.poll())
            }
            assertEquals(
                listOf("stream /v1/attempts/a%2Fb%20%C3%BC/events []",
                    "stream /v1/attempts/a%2Fb%20%C3%BC/events [2]", "stream /v1/attempts/a%2Fb%20%C3%BC/events []"),
                peer.output().lineSequence().filter { it.startsWith("stream ") }.toList(),
            )
        }
    }

    @Test
    fun `stream doubles empty connection delays up to ten seconds and reports refusal codes`() {
        val fixture = Fixture(scratch)
        fixture.fake("backoff").use {
            val messages = LinkedBlockingQueue<StreamMessage>()
            val scheduled = LinkedBlockingQueue<Pair<Long, () -> Unit>>()
            fixture.client.openEventStream(StreamOptions("a", messages::put,
                schedule = { fn, ms -> scheduled.put(ms to fn); {} })).use {
                assertEquals(StreamMessage.Status("reconnecting", "too_many_streams"), messages.next())
                for (delay in listOf(500L, 1000, 2000, 4000, 8000, 10000, 10000)) {
                    val (next, reconnect) = scheduled.next()
                    assertEquals(delay, next)
                    reconnect()
                    assertEquals(StreamMessage.Status("connected"), messages.next())
                    assertEquals(StreamMessage.Status("reconnecting"), messages.next())
                }
                assertEquals(7L, scheduled.next().first)
            }
        }
    }

    @Test
    fun `stream retries absence but a failed handshake ends the stream`() {
        val fixture = Fixture(scratch)
        val messages = LinkedBlockingQueue<StreamMessage>()
        val scheduled = LinkedBlockingQueue<Long>()
        val unavailable = AtomicInteger()
        val options = StreamOptions("a", messages::put, onUnavailable = { unavailable.incrementAndGet() },
            schedule = { _, ms -> scheduled.put(ms); {} })
        fixture.client.openEventStream(options).use {
            assertEquals(StreamMessage.Status("unreachable", "coordinator_unreachable"), messages.next())
            assertEquals(500L, scheduled.next())
        }
        fixture.fake("wrong").use {
            fixture.client.openEventStream(options).use {
                assertEquals(StreamMessage.Status("unreachable", "endpoint_authentication_failed"), messages.next())
                assertNull(scheduled.poll(150, TimeUnit.MILLISECONDS))
            }
        }
        assertEquals(1, unavailable.get())
    }

    @Test
    @EnabledOnOs(OS.WINDOWS)
    fun `closing a stream does not wait for a busy pipe`() {
        val fixture = Fixture(scratch)
        fixture.fake("duplex").use {
            val holding = connect(fixture.endpoint, Deadline.after(2000))
            val stream = try {
                holding.write(ByteBuffer.wrap(byteArrayOf(42)), Deadline.after(2000))
                assertEquals(1, holding.read(ByteBuffer.allocate(1), Deadline.after(2000)))
                fixture.client.openEventStream(StreamOptions("attempt", {}))
            } catch (failure: Throwable) {
                holding.close()
                throw failure
            }
            val stopped = CountDownLatch(1)
            // The one pipe instance stays occupied until the assertion is done.
            Thread.sleep(150)
            val closer = Thread.ofPlatform().daemon().start {
                stream.close()
                stopped.countDown()
            }
            try {
                assertTrue(stopped.await(500, TimeUnit.MILLISECONDS), "close waited for the pipe open")
            } finally {
                holding.close()
                closer.join(6000)
            }
        }
    }

    @Test
    fun `a consumer exception schedules a reconnect`() {
        val fixture = Fixture(scratch)
        fixture.fake("stream").use {
            val messages = LinkedBlockingQueue<StreamMessage>()
            val scheduled = LinkedBlockingQueue<() -> Unit>()
            val calls = AtomicInteger()
            val options = StreamOptions("attempt", { message ->
                if (calls.getAndIncrement() == 0) error("once")
                messages.put(message)
            }, schedule = { action, _ -> scheduled.put(action); {} })
            fixture.client.openEventStream(options).use {
                assertEquals(StreamMessage.Status("unreachable", "coordinator_unreachable"), messages.next())
                scheduled.next().invoke()
                assertEquals(StreamMessage.Status("connected"), messages.next())
            }
        }
    }
}

private fun <T> LinkedBlockingQueue<T>.next(): T = requireNotNull(poll(5, TimeUnit.SECONDS)) { "stream did not deliver" }
