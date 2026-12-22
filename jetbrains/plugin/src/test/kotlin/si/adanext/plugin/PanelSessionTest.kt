package si.adanext.plugin

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.concurrent.Executor

class PanelSessionTest {
    // Runs what the session queued only when the test says so, so an answer can come late.
    private class Queue : Executor {
        val tasks = ArrayDeque<Runnable>()
        override fun execute(command: Runnable) { tasks.addLast(command) }
        fun runAll() { while (tasks.isNotEmpty()) tasks.removeFirst().run() }
    }

    private class Calls(val answer: (String?) -> String = { """{"ok":true,"value":null}""" }) : PanelCalls {
        val log = mutableListOf<String>()
        override fun handle(method: JsonElement?, args: JsonElement?): JsonObject {
            log += "$method $args"
            return Json.parseToJsonElement(answer(method.toString())) as JsonObject
        }
        override fun drop() { log += "drop" }
        override fun close() { log += "close" }
    }

    private val queue = Queue()
    private val closer = Queue()
    private val told = mutableListOf<String>()
    private val tasks = object : PanelTasks {
        override fun follow(taskId: String) { told += "follow $taskId" }
        override fun refresh() { told += "refresh" }
    }
    private val posted = mutableListOf<String>()
    private fun session(calls: PanelCalls, trusted: () -> Boolean = { true }) =
        PanelSession(calls, tasks, trusted, { posted += it.toString() }, queue, queue, closer)

    @Test
    fun `a call is answered under its own id`() {
        val calls = Calls()
        val session = session(calls)
        session.receive("""{"type":"call","id":4,"method":"getTask","args":["t1"]}""")
        queue.runAll()
        assertEquals(listOf("\"getTask\" [\"t1\"]"), calls.log)
        assertEquals(listOf("""{"type":"result","id":4,"result":{"ok":true,"value":null}}"""), posted)
    }

    @Test
    fun `a message with no usable id is dropped`() {
        val calls = Calls()
        val session = session(calls)
        for (message in listOf(
            "", "null", "7", "\"call\"", "[]", "{", """{"type":"result","id":1}""", """{"type":"call"}""",
            """{"type":"call","id":"1","method":"listTasks","args":[]}""", """{"type":"call","id":0,"method":"listTasks","args":[]}""",
            """{"type":"call","id":1.5,"method":"listTasks","args":[]}""",
            """{"type":"call","id":9007199254740992,"method":"listTasks","args":[]}""",
        )) session.receive(message)
        queue.runAll()
        assertTrue(calls.log.isEmpty())
        assertTrue(posted.isEmpty())
    }

    @Test
    fun `an untrusted project refuses import and starts before the dispatcher, and nothing else`() {
        val calls = Calls()
        var trusted = false
        val session = session(calls) { trusted }
        for (method in listOf("start", "refine", "chooseFolder", "inspectFolder", "importFolder", "snapshot"))
            session.receive("""{"type":"call","id":1,"method":"$method","args":[]}""")
        session.receive("""{"type":"call","id":1,"method":"decide","args":["a1","allow"]}""")
        queue.runAll()
        assertTrue(calls.log.isEmpty())
        assertEquals(7, posted.size)
        assertTrue(posted.all { "\"code\":\"restricted_mode\"" in it })
        posted.clear()
        session.receive("""{"type":"call","id":2,"method":"decide","args":["a1","deny"]}""")
        session.receive("""{"type":"call","id":3,"method":"cancel","args":["t1",1]}""")
        trusted = true
        session.receive("""{"type":"call","id":4,"method":"start","args":[]}""")
        queue.runAll()
        assertEquals(3, calls.log.size)
    }

    @Test
    fun `trust is read when the call is made, not when the panel opened`() {
        val calls = Calls()
        var trusted = true
        val session = session(calls) { trusted }
        trusted = false
        session.receive("""{"type":"call","id":1,"method":"start","args":["t1",1,{}]}""")
        queue.runAll()
        assertTrue(calls.log.isEmpty())
    }

    @Test
    fun `an answer to the page before a reload is dropped and the new page's call 1 is answered`() {
        val calls = Calls()
        val session = session(calls)
        session.receive("""{"type":"call","id":1,"method":"listTasks","args":[]}""")
        session.receive("""{"type":"loaded"}""")
        queue.runAll()
        assertTrue(posted.isEmpty())
        assertEquals("drop", calls.log.last())
        session.receive("""{"type":"call","id":1,"method":"listTasks","args":[]}""")
        queue.runAll()
        assertEquals(1, posted.size)
    }

    @Test
    fun `a subscription of the page before a reload is closed or never opened`() {
        val inFlight = object : PanelCalls {
            val log = mutableListOf<String>()
            var during: () -> Unit = {}
            override fun handle(method: JsonElement?, args: JsonElement?): JsonObject {
                log += "$method $args"
                during().also { during = {} }
                return JsonObject(mapOf("ok" to kotlinx.serialization.json.JsonPrimitive(true), "value" to JsonNull))
            }
            override fun drop() { log += "drop" }
            override fun close() {}
        }
        val session = session(inFlight)
        // The reload arrives while the subscription is being opened.
        inFlight.during = { session.receive("""{"type":"loaded"}""") }
        session.receive("""{"type":"call","id":1,"method":"subscribe","args":["old-1","a1"]}""")
        queue.runAll()
        assertEquals(listOf("\"subscribe\" [\"old-1\",\"a1\"]", "\"unsubscribe\" [\"old-1\"]", "drop"), inFlight.log)
        inFlight.log.clear()
        // The reload arrives before it is opened at all.
        session.receive("""{"type":"call","id":2,"method":"subscribe","args":["old-2","a1"]}""")
        session.receive("""{"type":"loaded"}""")
        queue.runAll()
        assertEquals(listOf("drop"), inFlight.log)
        assertTrue(posted.isEmpty())
    }

    @Test
    fun `the status bar's task follows what the page opens and what adad accepts`() {
        var ok = true
        val session = session(Calls { if (ok) """{"ok":true,"value":null}""" else """{"ok":false,"error":{"code":"x","status":409,"message":"no"}}""" })
        fun call(method: String) {
            session.receive("""{"type":"call","id":1,"method":"$method","args":["t1",1]}""")
            queue.runAll()
        }
        session.receive("""{"type":"opened","taskId":"t9"}""")
        for (bad in listOf("\"../t\"", "7", "\"\"")) session.receive("""{"type":"opened","taskId":$bad}""")
        assertEquals(listOf("follow t9"), told)
        told.clear()
        for (method in listOf("start", "refine", "cancel", "ready", "accept", "decide", "addFinding", "getTask", "createTask")) call(method)
        assertEquals(List(3) { "follow t1" } + List(4) { "refresh" }, told)
        told.clear()
        ok = false
        for (method in listOf("start", "ready")) call(method)
        assertTrue(told.isEmpty())
    }

    @Test
    fun `a subscription being opened as the panel closes is closed again, and nothing reaches the page`() {
        val inFlight = object : PanelCalls {
            val log = mutableListOf<String>()
            var during: () -> Unit = {}
            override fun handle(method: JsonElement?, args: JsonElement?): JsonObject {
                log += "$method $args"
                during().also { during = {} }
                return JsonObject(mapOf("ok" to kotlinx.serialization.json.JsonPrimitive(true), "value" to JsonNull))
            }
            override fun drop() { log += "drop" }
            override fun close() { log += "close" }
        }
        val session = session(inFlight)
        inFlight.during = { session.close() }
        session.receive("""{"type":"call","id":1,"method":"subscribe","args":["s-1","a1"]}""")
        queue.runAll()
        closer.runAll()
        assertEquals(listOf("\"subscribe\" [\"s-1\",\"a1\"]", "\"unsubscribe\" [\"s-1\"]", "drop", "close"), inFlight.log)
        assertTrue(posted.isEmpty())
    }

    @Test
    fun `closing drops the caller once, ahead of the calls still queued, which never reach adad`() {
        val calls = Calls()
        val session = session(calls)
        session.receive("""{"type":"call","id":1,"method":"start","args":["t1",1,{}]}""")
        session.close()
        session.close()
        session.receive("""{"type":"call","id":2,"method":"listTasks","args":[]}""")
        // The close does not wait for the queued call's turn.
        closer.runAll()
        assertEquals(listOf("drop", "close"), calls.log)
        queue.runAll()
        assertTrue(posted.isEmpty())
        assertEquals(listOf("drop", "close"), calls.log)
    }

    @Test
    fun `a subscription asked for as the panel closes is never opened`() {
        val calls = Calls()
        val session = session(calls)
        session.receive("""{"type":"call","id":1,"method":"subscribe","args":["s1-1","a1"]}""")
        session.close()
        queue.runAll()
        closer.runAll()
        assertEquals(listOf("drop", "close"), calls.log)
        assertTrue(posted.isEmpty())
    }

    @Test
    fun `each answer names the page that asked, so the page after a reload can drop it`() {
        val calls = Calls { method -> """{"ok":true,"value":$method}""" }
        val session = session(calls)
        session.receive("""{"type":"loaded","page":"page-1"}""")
        session.receive("""{"type":"call","id":1,"method":"getTask","args":["t1"]}""")
        queue.runAll()
        assertEquals(listOf("""{"type":"result","id":1,"result":{"ok":true,"value":"getTask"},"page":"page-1"}"""), posted)
        posted.clear()
        // The page after a reload has a name of its own.
        session.receive("""{"type":"loaded","page":"page-2"}""")
        session.receive("""{"type":"call","id":1,"method":"getTask","args":["t1"]}""")
        queue.runAll()
        assertEquals(listOf("""{"type":"result","id":1,"result":{"ok":true,"value":"getTask"},"page":"page-2"}"""), posted)
        posted.clear()
        // A name that is not one is not repeated back; the page then takes the answer as its own.
        for (name in listOf("\"bad name\"", "\"${"a".repeat(65)}\"", "7", "null")) {
            session.receive("""{"type":"loaded","page":$name}""")
            session.receive("""{"type":"call","id":1,"method":"listTasks","args":[]}""")
            queue.runAll()
        }
        assertEquals(4, posted.size)
        assertTrue(posted.none { "\"page\"" in it }, posted.toString())
    }

    @Test
    fun `a call that throws is settled without the exception's text`() {
        val session = session(Calls { error("a path on this machine") })
        session.receive("""{"type":"call","id":1,"method":"listTasks","args":[]}""")
        queue.runAll()
        assertTrue("\"code\":\"internal\"" in posted.single())
        assertFalse("machine" in posted.single())
    }
}
