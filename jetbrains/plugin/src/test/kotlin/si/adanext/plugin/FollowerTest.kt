package si.adanext.plugin

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.concurrent.Executor

class FollowerTest {
    private inner class World {
        val queue = ArrayDeque<Runnable>()
        val timers = mutableListOf<() -> Unit>()
        val shown = mutableListOf<TaskStatus>()
        val reads = mutableListOf<String>()
        val streams = mutableMapOf<String, (JsonObject) -> Unit>()
        val closed = mutableListOf<String>()
        var answer = task("running")
        var during: () -> Unit = {}
        val follower = Follower(
            read = { id ->
                reads += id
                during().also { during = {} }
                Json.parseToJsonElement(answer) as JsonObject
            },
            subscribe = { attempt, push ->
                streams[attempt] = push;
                { closed += attempt }
            },
            show = { shown += it },
            executor = Executor { queue += it },
            later = { run ->
                timers += run;
                { timers.remove(run) }
            },
        )
        fun settle() { while (queue.isNotEmpty()) queue.removeFirst().run() }
        fun tick() {
            timers.toList().also { timers.clear() }.forEach { it() }
            settle()
        }
        fun follow(id: String) { follower.follow(id); settle() }
    }

    private fun task(state: String, attempt: String = """{"id":"a1","state":"running"}""") =
        """{"ok":true,"value":{"id":"t1","objective":"do it","state":"$state","attempt":$attempt}}"""
    private fun refusal(code: String, status: Int) = """{"ok":false,"error":{"code":"$code","status":$status,"message":"gone"}}"""
    private fun message(json: String) = Json.parseToJsonElement(json) as JsonObject

    @Test
    fun `the state is named in words, with a wait for a decision or a place in the queue`() {
        fun text(state: String, attempt: String) = taskStatus((message(task(state, attempt))["value"] as JsonObject)).text
        assertEquals("Ada: awaiting review", text("awaiting_review", "null"))
        assertEquals("Ada: waiting for a decision", text("preparing", """{"id":"a","state":"pending","decision":{"required":true}}"""))
        assertEquals("Ada: queued (2)", text("preparing", """{"id":"a","state":"pending","decision":{"required":true,"allowed":true},"queue_position":2}"""))
    }

    @Test
    fun `a task is read again on its events and its reconnection, not on a reconnecting notice`() {
        val w = World()
        w.follow("t1")
        assertEquals("Ada: running", w.shown.single().text)
        w.streams.getValue("a1")(message("""{"type":"status","status":"reconnecting"}"""))
        w.settle()
        assertEquals(1, w.reads.size)
        for (text in listOf("""{"type":"event"}""", """{"type":"status","status":"connected"}""")) {
            w.streams.getValue("a1")(message(text))
            w.settle()
        }
        assertEquals(3, w.reads.size)
        assertEquals(1, w.streams.size)
    }

    @Test
    fun `a burst of events costs one more read`() {
        val w = World()
        w.follow("t1")
        w.during = { repeat(20) { w.streams.getValue("a1")(message("""{"type":"event"}""")) } }
        w.streams.getValue("a1")(message("""{"type":"event"}"""))
        w.settle()
        assertEquals(3, w.reads.size)
    }

    @Test
    fun `an active task is read on its own, and a finished one is not`() {
        val w = World()
        w.follow("t1")
        w.answer = task("awaiting_review")
        w.tick()
        assertEquals("Ada: awaiting review", w.shown.last().text)
        assertTrue(w.timers.isEmpty())
    }

    @Test
    fun `another followed task closes the stream before it and drops its late answer`() {
        val w = World()
        w.follow("t1")
        w.during = { w.follower.follow("t2") }
        w.follower.refresh()
        w.settle()
        assertEquals(listOf("a1"), w.closed)
        assertEquals(listOf("t1", "t1", "t2"), w.reads)
        assertEquals(2, w.shown.size)
        assertEquals("t2", w.follower.followed)
        assertEquals(1, w.timers.size)
    }

    @Test
    fun `following another task returns before the stream before it is closed`() {
        val w = World()
        w.follow("t1")
        w.follower.follow("t2")
        assertTrue(w.closed.isEmpty())
        w.settle()
        assertEquals(listOf("a1"), w.closed)
    }

    @Test
    fun `an answer cancels the poll it was waiting for`() {
        val w = World()
        w.follow("t1")
        assertEquals(1, w.timers.size)
        w.streams.getValue("a1")(message("""{"type":"event"}"""))
        w.settle()
        assertEquals(2, w.reads.size)
        assertEquals(1, w.timers.size)
    }

    @Test
    fun `a new attempt gets its own stream`() {
        val w = World()
        w.follow("t1")
        w.answer = task("running", """{"id":"a2","state":"running"}""")
        w.follower.refresh()
        w.settle()
        assertEquals(listOf("a1"), w.closed)
        assertEquals(setOf("a1", "a2"), w.streams.keys)
    }

    @Test
    fun `a passing failure is retried, an unclear one once and a lasting one never`() {
        val passing = World().apply { answer = refusal("coordinator_unreachable", 0) }
        passing.follow("t1")
        assertEquals("Ada: task unavailable", passing.shown.single().text)
        repeat(3) { passing.tick() }
        assertEquals(4, passing.reads.size)
        val unclear = World().apply { answer = refusal("internal", 0) }
        unclear.follow("t1")
        repeat(3) { unclear.tick() }
        assertEquals(2, unclear.reads.size)
        val lasting = World().apply { answer = refusal("not_found", 404) }
        lasting.follow("t1")
        lasting.tick()
        assertEquals(1, lasting.reads.size)
    }

    @Test
    fun `closing ends the stream and the reads`() {
        val w = World()
        w.follower.refresh()
        assertNull(w.follower.followed)
        w.follow("t1")
        w.follower.close()
        w.streams.getValue("a1")(message("""{"type":"event"}"""))
        w.tick()
        assertEquals(1, w.reads.size)
        assertEquals(listOf("a1"), w.closed)
        assertNull(w.follower.followed)
    }

    @Test
    fun `a stream opened for a task no longer followed is closed at once`() {
        val closed = mutableListOf<String>()
        lateinit var follower: Follower
        follower = Follower(
            read = { message(task("awaiting_review")) },
            subscribe = { attempt, _ -> follower.close(); { closed += attempt } },
            show = {}, executor = Executor { it.run() }, later = { {} },
        )
        follower.follow("t1")
        assertEquals(listOf("a1"), closed)
    }
}
