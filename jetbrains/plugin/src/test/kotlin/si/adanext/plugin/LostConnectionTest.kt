package si.adanext.plugin

import com.intellij.platform.runtime.product.ProductMode
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.io.IOException
import java.util.concurrent.CompletableFuture

class LostConnectionTest {
    // adad and the binary that starts it, with every start counted.
    private class World(var running: Boolean = true, var binary: String? = "/bin/adad") {
        var starts = 0
        var failure: Exception? = null
        var refreshes = 0
        val work = ArrayDeque<Runnable>()
        val connector = Connector(
            { work += it }, { ProductMode.MONOLITH },
            probe = { failure?.let { throw it } ?: running }, binary = { binary },
            start = { starts++; running = true }, refresh = { refreshes++ },
        )

        fun connect() = ends(connector.connect())
        fun look() = ends(connector.look())
        fun reach() = ends(connector.reach())

        private fun ends(attempt: CompletableFuture<ConnectionStatus>): ConnectionStatus {
            while (work.isNotEmpty()) work.removeFirst().run()
            return attempt.join()
        }

        fun heard(reached: Boolean) = connector.heard(reached, connector.changes)
    }

    @Test
    fun `a call that finds adad gone marks the connection lost and starts nothing`() {
        val world = World().apply { connect() }
        world.running = false
        val refreshes = world.refreshes
        repeat(2) { world.heard(false) }
        assertEquals(ConnectionStatus.LOST, world.connector.status)
        assertEquals(ConnectionStatus.LOST.tooltip, world.connector.tooltip())
        assertEquals(refreshes + 1, world.refreshes, "the same loss was shown twice")
        assertEquals(0, world.starts)
    }

    @Test
    fun `a new attempt follows a loss, and none follows a connection that holds`() {
        val world = World().apply { connect() }
        world.running = false
        assertEquals(ConnectionStatus.CONNECTED, world.connect())
        assertEquals(0, world.starts)
        world.heard(false)
        assertEquals(ConnectionStatus.CONNECTED, world.connect())
        assertEquals(1, world.starts)
        assertEquals(ConnectionStatus.CONNECTED, world.connector.status)
    }

    @Test
    fun `a project or panel that opens finds a stopped adad gone and never starts it`() {
        val world = World().apply { connect() }
        world.running = false
        // The first notices the stop, the second already knows of it.
        repeat(2) { assertEquals(ConnectionStatus.LOST, world.look()) }
        assertEquals(0, world.starts)
        world.running = true
        assertEquals(ConnectionStatus.CONNECTED, world.look())
        world.failure = IOException("no answer")
        assertEquals(ConnectionStatus.LOST, world.look(), "an adad that does not answer")
        // The user's own attempt failed: another project that opens still starts nothing.
        assertEquals(ConnectionStatus.FAILED, world.connect())
        world.failure = null
        world.running = false
        assertEquals(ConnectionStatus.FAILED, world.look())
        assertEquals(0, world.starts)
    }

    @Test
    fun `the first project that opens connects, and so does one after an attempt that failed`() {
        val world = World(running = false, binary = null)
        assertEquals(ConnectionStatus.NOT_FOUND, world.look())
        world.binary = "/bin/adad"
        assertEquals(ConnectionStatus.CONNECTED, world.look())
        assertEquals(1, world.starts)
    }

    @Test
    fun `a connection first learned from an answer counts as one`() {
        val world = World().apply { failure = IOException("no answer") }
        assertEquals(ConnectionStatus.FAILED, world.connect())
        world.failure = null
        world.heard(true)
        assertEquals(ConnectionStatus.CONNECTED, world.connector.status)
        world.running = false
        world.heard(false)
        assertEquals(ConnectionStatus.LOST, world.look())
        assertEquals(0, world.starts)
    }

    @Test
    fun `the user's action starts an adad that is gone, noticed or not, and only then`() {
        val world = World().apply { connect() }
        assertEquals(ConnectionStatus.CONNECTED, world.reach())
        assertEquals(0, world.starts)
        world.running = false
        assertEquals(ConnectionStatus.CONNECTED, world.reach())
        assertEquals(1, world.starts)
        world.running = false
        world.heard(false)
        assertEquals(ConnectionStatus.CONNECTED, world.reach())
        assertEquals(2, world.starts)
    }

    @Test
    fun `an adad back by itself is connected again without an attempt`() {
        val world = World().apply { connect() }
        world.heard(false)
        assertEquals(ConnectionStatus.LOST, world.connector.status)
        world.heard(true)
        assertEquals(ConnectionStatus.CONNECTED, world.connector.status)
        world.connector.connect()
        assertEquals(0, world.work.size, "a connection that holds was tried again")
    }

    @Test
    fun `a call sent before the status changed says nothing of the connection now`() {
        val world = World().apply { connect() }
        val asked = world.connector.changes
        world.heard(false)
        world.connector.heard(true, asked)
        assertEquals(ConnectionStatus.LOST, world.connector.status)
        val lost = world.connector.changes
        world.connect()
        world.connector.heard(false, lost)
        assertEquals(ConnectionStatus.CONNECTED, world.connector.status)
    }

    @Test
    fun `nothing heard counts before the first attempt or while one runs`() {
        val world = World(running = false)
        world.heard(true)
        assertEquals(ConnectionStatus.CHECKING, world.connector.status)
        world.running = true
        world.connect()
        world.heard(false)
        world.connector.connect()
        world.heard(true)
        assertEquals(ConnectionStatus.LOST, world.connector.status)
        assertEquals(ConnectionStatus.CONNECTED, world.connect())
    }

    @Test
    fun `without a binary a lost connection stays lost, so each click looks again`() {
        val world = World(binary = null).apply { connect() }
        world.running = false
        world.heard(false)
        assertEquals(ConnectionStatus.LOST, world.connect())
        assertEquals(NOT_RUNNING, world.connector.tooltip())
        world.running = true
        assertEquals(ConnectionStatus.CONNECTED, world.connect())
        assertEquals(ConnectionStatus.CONNECTED.tooltip, world.connector.tooltip())
        // Never connected, it is still "not found", where a click opens the setting.
        assertEquals(ConnectionStatus.NOT_FOUND, World(running = false, binary = null).connect())
    }

    @Test
    fun `an answer says adad was reached only when adad gave it`() {
        fun answer(json: String) = Json.parseToJsonElement(json).jsonObject
        val ok = answer("""{"ok":true,"value":null}""")
        assertEquals(true, reached("listTasks", ok))
        for (local in listOf("subscribe", "unsubscribe", "chooseFolder")) assertEquals(null, reached(local, ok), local)
        assertEquals(true, reached("getTask", answer("""{"ok":false,"error":{"code":"not_found","status":404}}""")))
        assertEquals(false, reached("getTask", answer("""{"ok":false,"error":{"code":"coordinator_unreachable","status":0}}""")))
        // Refused before adad, or a reply it did not finish.
        for (code in listOf("malformed_call", "internal", "bad_response"))
            assertEquals(null, reached("getTask", answer("""{"ok":false,"error":{"code":"$code","status":0}}""")), code)
    }

    @Test
    fun `a stream says adad is gone once it cannot open again`() {
        fun message(json: String) = reached(Json.parseToJsonElement(json).jsonObject)
        assertEquals(true, message("""{"type":"status","status":"connected"}"""))
        assertEquals(null, message("""{"type":"status","status":"reconnecting"}"""))
        assertEquals(false, message("""{"type":"status","status":"unreachable","code":"coordinator_unreachable"}"""))
        assertEquals(null, message("""{"type":"status","status":"unreachable","code":"endpoint_authentication_failed"}"""))
        assertEquals(null, message("""{"type":"event","event":{}}"""))
    }
}
