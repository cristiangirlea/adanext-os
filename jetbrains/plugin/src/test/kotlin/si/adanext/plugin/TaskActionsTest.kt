package si.adanext.plugin

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class TaskActionsTest {
    private class Host(
        var tasks: String = "[]",
        val capabilities: String = """{"ok":true,"value":{"backends":[]}}""",
        val write: String = """{"ok":true,"value":{}}""",
        val trusted: Boolean = true,
        val confirms: Boolean = true,
        // Answers each pick by its label; null dismisses it.
        val choose: (Shown) -> String? = { it.labels.first() },
    ) : ActionHost {
        class Shown(val title: String, val labels: List<String>, val active: Int?)
        val calls = mutableListOf<String>()
        val picks = mutableListOf<Shown>()
        val notes = mutableListOf<String>()
        val questions = mutableListOf<String>()
        var followed: String? = null

        override fun call(method: String, vararg args: JsonElement): JsonObject {
            calls += "$method ${args.toList()}"
            return Json.parseToJsonElement(when (method) {
                "listTasks" -> if (tasks.startsWith("{")) tasks else """{"ok":true,"value":$tasks}"""
                "capabilities" -> capabilities
                else -> write
            }) as JsonObject
        }
        override fun <T : Any> pick(title: String, items: List<PickItem<T>>, active: Int?): T? {
            val shown = Shown(title, items.map { it.label }, active)
            picks += shown
            val label = choose(shown) ?: return null
            return items.single { it.label == label }.value
        }
        override fun trusted() = trusted
        override fun info(message: String) { notes += "info: $message" }
        override fun error(message: String) { notes += "error: $message" }
        override fun follow(taskId: String) { followed = taskId }
        override fun confirm(message: String, button: String): Boolean {
            questions += message
            return confirms
        }
    }

    private fun task(id: String, state: String, attempt: String = "null") =
        """{"id":"$id","objective":"do $id","state":"$state","revision":3,"attempt":$attempt}"""

    private val offered = """{"ok":true,"value":{"backends":[
        {"backend":"claude","installed":{"available":false},"modes":[]},
        {"backend":"codex","installed":{"available":true},"modes":[{"mode":"readonly","offered":true},{"mode":"auto","offered":false},{"mode":"yolo","offered":true}]}
    ]}}"""

    @Test
    fun `a start offers the ready tasks, then the backend's modes with readonly preselected`() {
        val host = Host("[${task("t1", "running")},${task("t2", "ready")}]", offered)
        startTask(host)
        assertEquals(listOf(listOf("do t2"), listOf("readonly", "yolo")), host.picks.map { it.labels })
        assertEquals(listOf(null, 0), host.picks.map { it.active })
        assertEquals("""start ["t2", 3, {"backend":"codex","model":"","effort":"","mode":"readonly"}]""", host.calls.last())
        assertEquals("t2", host.followed)
        assertTrue(host.questions.isEmpty())
    }

    @Test
    fun `yolo is never preselected, and starts only on a second yes`() {
        val only = """{"ok":true,"value":{"backends":[{"backend":"claude","installed":{"available":true},"modes":[{"mode":"yolo","offered":true}]}]}}"""
        val refused = Host("[${task("t2", "ready")}]", only, confirms = false)
        startTask(refused)
        assertNull(refused.picks.last().active)
        assertEquals(1, refused.questions.size)
        assertEquals(2, refused.calls.size)
        assertNull(refused.followed)
        val confirmed = Host("[${task("t2", "ready")}]", only)
        startTask(confirmed)
        assertTrue("\"mode\":\"yolo\"" in confirmed.calls.last())
    }

    @Test
    fun `every mode is offered when the matrix cannot be read`() {
        val host = Host("[${task("t2", "ready")}]", """{"ok":false,"error":{"code":"x","status":500,"message":"no"}}""")
        startTask(host)
        assertEquals(listOf("readonly", "auto", "yolo"), host.picks.last().labels)
        assertEquals(0, host.picks.last().active)
    }

    @Test
    fun `a dismissed pick starts nothing`() {
        for (dismissed in listOf("Start a task", "Start \"do t2\"")) {
            val host = Host("[${task("t2", "ready")}]") { shown -> shown.labels.first().takeUnless { shown.title == dismissed } }
            startTask(host)
            assertTrue(host.calls.none { it.startsWith("start ") }, dismissed)
            assertNull(host.followed)
        }
    }

    @Test
    fun `an untrusted project makes no call for a start, but cancels and follows`() {
        val host = Host("[${task("t1", "running")}]", trusted = false)
        startTask(host)
        assertTrue(host.calls.isEmpty())
        assertTrue(host.notes.single().startsWith("error: "))
        cancelTask(host)
        assertEquals("""cancel ["t1", 3]""", host.calls.last())
        assertEquals("t1", host.followed)
        host.followed = null
        followTask(host)
        assertEquals("t1", host.followed)
    }

    @Test
    fun `a cancel offers only what runs or waits to start`() {
        val host = Host("[${task("t1", "ready")},${task("t2", "verifying")},${task("t3", "preparing", """{"id":"a","state":"pending"}""")}]")
        cancelTask(host)
        assertEquals(listOf("do t2", "do t3"), host.picks.single().labels)
    }

    @Test
    fun `nothing to offer and refusals are said`() {
        for ((action, note) in listOf<Pair<(ActionHost) -> Unit, String>>(
            ::startTask to "No task is ready", ::cancelTask to "No task is running", ::followTask to "There is no task yet",
        )) {
            val host = Host()
            action(host)
            assertTrue(note in host.notes.single(), host.notes.toString())
            assertTrue(host.picks.isEmpty())
        }
        val refused = Host("[${task("t2", "ready")}]", write = """{"ok":false,"error":{"code":"stale_revision","status":409,"message":"changed"}}""")
        startTask(refused)
        assertEquals("error: Ada could not start the task: changed", refused.notes.single())
        assertNull(refused.followed)
        val unreachable = Host("""{"ok":false,"error":{"code":"x","status":0,"message":"adad is not running"}}""")
        followTask(unreachable)
        assertEquals("error: Ada could not list the tasks: adad is not running", unreachable.notes.single())
    }

    @Test
    fun `only the project's local content roots are offered for an import`() {
        val roots = listOf(
            ProjectRoot("app", "file", "E:/work/app"),
            ProjectRoot("jar", "jar", "E:/work/lib.jar!/"),
            ProjectRoot("share", "file", "//server/share/app"),
            ProjectRoot("share too", "file", "\\\\server\\share\\app"),
            ProjectRoot("wsl", "file", "//wsl$/Ubuntu/app"),
            ProjectRoot("wsl too", "file", "//wsl.localhost/Ubuntu/app"),
            ProjectRoot("other", "file", "Z:/mapped"),
        )
        val host = Host { "other" }
        assertEquals("Z:/mapped", chooseRoot(host, roots))
        assertEquals(listOf("app", "other"), host.picks.single().labels)
        assertEquals(0, host.picks.single().active)
        assertNull(chooseRoot(Host { null }, roots))
        for (none in listOf(emptyList(), roots.slice(1..5))) {
            val warned = Host()
            assertNull(chooseRoot(warned, none))
            assertTrue(warned.picks.isEmpty())
            assertEquals(1, warned.notes.size)
        }
    }

    @Test
    fun `text from an agent shows as inert text`() {
        assertEquals("a<U+202E>b<U+000A>c", inert("a\u202Eb\nc"))
        assertEquals("<b>x</b>", inert("<b>x</b>"))
        assertEquals("<U+003C>html><img src=x>", inert("<HTML><img src=x>"))
        assertEquals("<U+E0001>", inert(String(Character.toChars(0xE0001))))
    }
}
