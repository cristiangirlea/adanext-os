package si.adanext.client

import kotlinx.serialization.json.*
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import java.net.ConnectException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

class DispatcherTest {
    @Test
    fun `local folders follow the supplied OS`() {
        assertTrue(isLocalFolder("""C:\work\repo""", "win32"))
        assertTrue(isLocalFolder("d:/work/repo", "win32"))
        for (path in listOf("""\\server\share""", """\\?\C:\work""", "C:work", "/work/repo", "C:/bad\u0000path")) {
            assertFalse(isLocalFolder(path, "win32"), path)
        }
        assertTrue(isLocalFolder("/work/repo", "linux"))
        assertFalse(isLocalFolder("C:/work", "linux"))
        assertFalse(isLocalFolder("/bad\u0000path", "darwin"))
    }

    @Test
    fun `send maps an absent endpoint, an unreachable endpoint and an internal failure`() {
        Dispatcher(null).use { dispatcher ->
            assertError("listTasks", dispatcher, "coordinator_unreachable", "the shell was not told adad's pipe or socket")
        }
        val endpoint = Endpoint("fixture-endpoint", "", false)
        val unreachable = AdaClient(endpoint) { _, _ -> throw ConnectException("Connection refused") }
        Dispatcher(unreachable).use { dispatcher ->
            assertError("listTasks", dispatcher, "coordinator_unreachable", "adad is not reachable at fixture-endpoint")
        }
        val broken = AdaClient(endpoint) { _, _ -> error("fixture failure") }
        Dispatcher(broken).use { dispatcher ->
            assertError("listTasks", dispatcher, "internal", "fixture failure")
        }
        val timedOut = AdaClient(endpoint) { _, _ -> throw RequestTimeout() }
        Dispatcher(timedOut).use { dispatcher ->
            assertError("listTasks", dispatcher, "internal", "adad did not answer in time")
        }
    }

    @Test
    fun `a caller callback can block without holding the dispatcher lock`() {
        for (blockedCallback in listOf("alive", "push")) {
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            var pushed = 0
            fun block(callback: String) {
                if (callback == blockedCallback) {
                    entered.countDown()
                    check(release.await(5, TimeUnit.SECONDS))
                }
            }
            val caller = object : Caller {
                override val id = "caller"
                override fun alive(): Boolean {
                    block("alive")
                    return true
                }
                override fun push(subId: String, message: JsonObject) {
                    block("push")
                    pushed++
                }
            }
            lateinit var stream: FakeStream
            lateinit var other: FakeStream
            Dispatcher(streamClient(), openStream = { attempt, push ->
                if (attempt == "attempt") FakeStream(push).also { stream = it }
                else {
                    stream.push(StreamMessage.Status("connected"))
                    FakeStream(push).also { other = it }
                }
            }).use { dispatcher ->
                fun subscribe(id: String, attempt: String): JsonObject =
                    dispatcher.handle(caller, JsonPrimitive("subscribe"), JsonArray(listOf(JsonPrimitive(id), JsonPrimitive(attempt))))
                assertTrue(subscribe("sub", "attempt").ok())
                Executors.newVirtualThreadPerTaskExecutor().use { workers ->
                    val pushing = workers.submit<JsonObject> { subscribe("another", "other") }
                    try {
                        assertTrue(entered.await(2, TimeUnit.SECONDS))
                        workers.submit { dispatcher.drop(caller.id) }.get(500, TimeUnit.MILLISECONDS)
                        assertEquals(1, stream.closes)
                    } finally {
                        release.countDown()
                    }
                    assertTrue(pushing.get(2, TimeUnit.SECONDS).ok())
                    assertEquals(1, other.closes, "drop also closes a stream that is still opening")
                    assertEquals(if (blockedCallback == "alive") 0 else 1, pushed)
                }
            }
        }
    }

    @Test
    fun `a file path with an unpaired surrogate is refused before encoding`() {
        var wireCalls = 0
        val client = AdaClient(Endpoint("fixture-endpoint", "", false)) { _, _ ->
            wireCalls++
            error("unexpected request")
        }
        Dispatcher(client).use { dispatcher ->
            val result = TestCaller("caller").call(dispatcher, "files", "task", "\uD800")
            val error = result.getValue("error").jsonObject
            assertEquals(JsonPrimitive("internal"), error["code"])
            assertEquals(JsonPrimitive("URI malformed"), error["message"])
            assertEquals(0, wireCalls)
        }
    }

    @Test
    fun `push uses the bridge JSON shape and stops after the caller is gone or its stream closes`() {
        val first = TestCaller("first")
        val second = TestCaller("second")
        val streams = mutableListOf<FakeStream>()
        val dispatcher = Dispatcher(streamClient(), openStream = { _, push ->
            FakeStream(push).also(streams::add)
        })
        dispatcher.use {
            assertTrue(first.call(it, "subscribe", "sub", "attempt").ok())
            assertTrue(second.call(it, "subscribe", "sub", "another").ok())
            streams[0].push(StreamMessage.Event(4.0, "progress", JsonPrimitive("running")))
            streams[0].push(StreamMessage.Reset(3.0))
            streams[0].push(StreamMessage.Status("connected"))
            streams[0].push(StreamMessage.Status("reconnecting", "reason"))
            val messages = first.messages.map { (id, message) ->
                assertEquals("sub", id)
                message
            }
            assertEquals(JsonPrimitive("event"), messages[0]["type"])
            val event = messages[0].getValue("event").jsonObject
            assertEquals(setOf("type", "event"), messages[0].keys)
            assertEquals(setOf("seq", "kind", "payload"), event.keys)
            assertEquals(4.0, event.getValue("seq").jsonPrimitive.double)
            assertEquals(JsonPrimitive("progress"), event["kind"])
            assertEquals(JsonPrimitive("running"), event["payload"])
            assertEquals(setOf("type", "last_sequence"), messages[1].keys)
            assertEquals(JsonPrimitive("reset"), messages[1]["type"])
            assertEquals(3.0, messages[1].getValue("last_sequence").jsonPrimitive.double)
            assertEquals(Json.parseToJsonElement("""{"type":"status","status":"connected"}"""), messages[2])
            assertEquals(Json.parseToJsonElement("""{"type":"status","status":"reconnecting","code":"reason"}"""), messages[3])
            assertTrue(second.messages.isEmpty())

            first.present = false
            streams[0].push(StreamMessage.Status("connected"))
            assertEquals(4, first.messages.size)
            it.drop(first.id)
            assertEquals(1, streams[0].closes)
            assertEquals(0, streams[1].closes)

            first.present = true
            assertTrue(first.call(it, "subscribe", "sub", "replacement").ok())
            streams[0].push(StreamMessage.Status("connected"))
            assertEquals(4, first.messages.size)
            streams[2].push(StreamMessage.Status("connected"))
            assertEquals(5, first.messages.size)
        }
        assertEquals(listOf(1, 1, 1), streams.map { it.closes })
        streams[1].push(StreamMessage.Status("connected"))
        assertTrue(second.messages.isEmpty())
        assertError("stop", dispatcher, "internal", "the bridge is closed")
    }

    @Test
    fun `concurrent calls can only open one stream for the same caller and subscription`() {
        val start = CountDownLatch(1)
        val caller = TestCaller("same")
        Dispatcher(streamClient(), openStream = { _, push -> FakeStream(push) }).use { dispatcher ->
            Executors.newVirtualThreadPerTaskExecutor().use { workers ->
                val calls = List(8) {
                    workers.submit<JsonObject> {
                        start.await()
                        caller.call(dispatcher, "subscribe", "sub", "attempt")
                    }
                }
                start.countDown()
                val results = calls.map { it.get(2, TimeUnit.SECONDS) }
                assertEquals(1, results.count { it.ok() })
                assertEquals(7, results.count {
                    (it["error"] as? JsonObject)?.get("message") == JsonPrimitive("subscription sub is already open")
                })
            }
        }
    }

    private fun assertError(method: String, dispatcher: Dispatcher, code: String, message: String) {
        val actual = TestCaller("caller").call(dispatcher, method)
        assertEquals(buildJsonObject {
            put("ok", false)
            putJsonObject("error") {
                put("code", code)
                put("status", 0)
                put("message", message)
            }
        }, actual)
    }

    private class TestCaller(override val id: String) : Caller {
        val messages = mutableListOf<Pair<String, JsonObject>>()
        var present = true
        override fun alive() = present
        override fun push(subId: String, message: JsonObject) {
            messages += subId to message
        }

        fun call(dispatcher: Dispatcher, method: String, vararg args: String): JsonObject =
            dispatcher.handle(this, JsonPrimitive(method), JsonArray(args.map(::JsonPrimitive)))
    }

    private class FakeStream(val push: (StreamMessage) -> Unit) : EventStream {
        var closes = 0
            private set
        override fun close() { closes++ }
    }

    private fun streamClient() = AdaClient(Endpoint("fixture-endpoint", "", false)) { _, _ ->
        error("streams use the injected opener")
    }

    private fun JsonObject.ok() = this["ok"] == JsonPrimitive(true)
}
