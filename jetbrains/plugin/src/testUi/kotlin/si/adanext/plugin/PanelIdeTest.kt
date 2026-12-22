package si.adanext.plugin

import com.intellij.driver.client.Remote
import com.intellij.driver.client.service
import com.intellij.driver.client.utility
import com.intellij.driver.sdk.Project
import com.intellij.driver.sdk.getOpenProjects
import com.intellij.driver.sdk.singleProject
import com.intellij.ide.starter.project.LocalProjectInfo
import com.sun.net.httpserver.HttpServer
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.net.InetAddress
import java.net.InetSocketAddress
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.TimeUnit
import kotlin.io.path.readText
import kotlin.io.path.writeText

// The tool window's page in a real IDE, against a real adad.
class PanelIdeTest : IdeFixture() {
    @Test
    fun `the panel serves Ada, keeps to its page and refuses starts in an untrusted project`() {
        val control = Files.createDirectory(projects.resolve("control"))
        withCoordinator(control = control) {
            run("testseed", "seed", location.stateDir)
            // Untrusted first; the same IDE then trusts the project.
            launchIde("panel", LocalProjectInfo(project("panel")), trusted = false) {
                fixture.until(IdeStage.PROJECTS) { getOpenProjects().size }
                val project = singleProject()
                // Tool windows are registered a moment after the project opens.
                fixture.until(IdeStage.PROJECTS) { if (service<ToolWindowsRef>(project).getToolWindow("Ada") != null) 1 else 0 }
                val panel = Panel(service<PanelsRef>(project))
                panel.open()
                rendersUnderItsPolicy(panel)
                refusesStartsUntrusted(panel)
                utility<TrustRef>().setProjectTrusted(project, true)
                val task = decidesAndFollows(panel)
                refusesBeforeAdad(panel)
                reloadsCleanly(panel, control, task)
                staysOnItsPage(panel)
                closesItsStreams(panel, control, task)
                closesWithItsProject(panel, control, task)
            }
        }
    }

    private class Started(val task: String, val attempt: String)

    private fun rendersUnderItsPolicy(panel: Panel) {
        // The app renders once its first reads answer; its fonts and theme are then in use.
        var page = panel.ask("probe-state")
        val deadline = ideDeadline()
        while (page["rendered"] != JsonPrimitive(true) && System.nanoTime() < deadline) {
            Thread.sleep(250)
            page = panel.ask("probe-state")
        }
        val html = page.text("html")
        val seen = JsonObject(page - "html").toString()
        assertEquals(JsonPrimitive(true), page["rendered"], seen)
        assertTrue(page["theme"] in listOf(JsonPrimitive("light"), JsonPrimitive("dark")), seen)
        assertTrue(page.getValue("fonts").jsonArray.all { it.jsonPrimitive.int > 0 }, seen)
        assertEquals(JsonArray(emptyList()), page["violations"], seen)
        assertEquals(JsonPrimitive(true), page["secure"], seen)
        assertFalse(html.contains(state.resolve("adad.token").readText().trim()), "the page holds adad's token")
    }

    private fun refusesStartsUntrusted(panel: Panel) {
        for (method in listOf("chooseFolder", "inspectFolder", "importFolder", "snapshot", "start", "refine"))
            assertEquals("restricted_mode", panel.refusal(method), method)
        assertEquals("restricted_mode", panel.refusal("decide", "a1", "allow"))
        // A deny reaches adad, which knows no such attempt.
        val denied = panel.call("decide", "a1", "deny").getValue("error").jsonObject
        assertEquals(404, denied.getValue("status").jsonPrimitive.int, denied.toString())
    }

    // A start above the project's default waits for its actor, who allows it from the panel.
    private fun decidesAndFollows(panel: Panel): Started {
        val before = panel.value("listTasks").jsonArray.size
        val backend = panel.value("capabilities").jsonObject.getValue("backends").jsonArray.first().jsonObject.getValue("backend")
        val created = panel.value("createTask", buildJsonObject {
            put("project", "project")
            put("objective", "needs a decision")
        }).jsonObject
        val ready = panel.value("ready", created.text("id"), created.getValue("revision")).jsonObject
        val started = panel.value("start", ready.text("id"), ready.getValue("revision"), buildJsonObject {
            put("backend", backend)
            put("model", "")
            put("effort", "")
            put("mode", "auto")
        }).jsonObject
        val task = Started(started.text("id"), started.text("attempt_id"))
        fun attempt() = panel.value("getTask", task.task).jsonObject.getValue("attempt").jsonObject.text("state")
        assertEquals("pending", attempt())
        panel.value("decide", task.attempt, "allow")
        await("the allowed attempt stayed pending") { attempt() != "pending" }
        assertEquals(before + 1, panel.value("listTasks").jsonArray.size)

        panel.value("subscribe", "probe-1", task.attempt)
        await("no event reached the page") {
            panel.replies().any { it["subId"] == JsonPrimitive("probe-1") && it["message"]?.jsonObject?.get("type") == JsonPrimitive("event") }
        }
        panel.value("unsubscribe", "probe-1")
        return task
    }

    private fun refusesBeforeAdad(panel: Panel) {
        for ((method, args, code) in listOf(
            Triple("noSuchMethod", emptyList(), "malformed_call"),
            Triple("getTask", listOf(42), "malformed_call"),
            Triple("stop", listOf(0), "method_refused"),
            Triple("finishQuit", emptyList(), "method_refused"),
            Triple("importRoots", emptyList(), "method_refused"),
            Triple("setDefaultMode", listOf("project", "auto"), "method_refused"),
            Triple("createAccount", listOf(JsonObject(emptyMap())), "method_refused"),
            Triple("listSessions", emptyList(), "method_refused"),
            Triple("listener", emptyList(), "method_refused"),
            Triple("installDnsToken", listOf("0123456789abcdef0123456789abcdef"), "method_refused"),
        )) assertEquals(code, panel.refusal(method, *args.toTypedArray()), method)
        panel.value("listTasks")
    }

    private fun reloadsCleanly(panel: Panel, control: Path, task: Started) {
        panel.value("subscribe", "probe-2", task.attempt)
        val hold = control.resolve("hold")
        hold.writeText("/v1/tasks/${task.task}")
        try {
            panel.send("probe-late") {
                put("task", task.task)
                put("attempt", task.attempt)
                put("reload", true)
            }
            await("the page did not load again") { panel.loads() == 2 }
            panel.awaitApp()
            // The new page's first call has the id of the one still held.
            assertTrue(panel.value("listTasks") is JsonArray)
            // And the old one was still waiting in adad.
            await("the old page's call never reached adad") { Files.exists(control.resolve("held")) }
            assertEquals("/v1/tasks/${task.task}", control.resolve("held").readText())
        } finally {
            deleteControl(hold)
        }
        // Whatever the old page was owed has had its chance once this later read is answered.
        assertEquals(task.task, panel.value("getTask", task.task).jsonObject.text("id"))
        // The app itself follows no attempt here, so every stream left would be the old page's.
        await("a stream of the page before the reload stayed open") { streams(control) == 0 }
        panel.assertNoStrays()
    }

    private fun staysOnItsPage(panel: Panel) {
        val requests = ConcurrentLinkedQueue<String>()
        val server = HttpServer.create(InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0)
        server.createContext("/") { exchange ->
            requests += exchange.requestURI.toString()
            exchange.sendResponseHeaders(204, -1)
            exchange.close()
        }
        server.start()
        try {
            val frame = panel.ask("probe-frame")
            assertEquals("refused", frame.text("frame"), frame.toString())
            val tried = panel.ask("probe-escape") { put("url", "http://127.0.0.1:${server.address.port}/") }
            assertEquals("refused", tried.text("popup"), tried.toString())
            assertEquals(listOf("refused", "refused", "refused", "refused", "loaded"),
                tried.getValue("tries").jsonArray.map { it.jsonPrimitive.content })
            assertEquals(PAGE, tried.text("at"))
            // The page's download is a navigation, refused before the browser could treat it as a
            // download: none reached the download step.
            assertEquals(0, panel.replies().count { it["kind"] == JsonPrimitive("download") })
            // Still the same page, with its bridge.
            panel.value("listTasks")
            assertEquals(2, panel.loads())
            assertEquals(emptyList<String>(), requests.toList(), "the page reached the network")
            panel.assertNoStrays()
        } finally {
            server.stop(0)
        }
    }

    private fun closesItsStreams(panel: Panel, control: Path, task: Started) {
        panel.value("subscribe", "probe-3", task.attempt)
        await("no stream opened") { streams(control) == 1 }
        // A second one is asked for as the window closes.
        panel.send("probe-late") {
            put("task", task.task)
            put("attempt", task.attempt)
        }
        panel.close()
        await("a stream outlived the panel") { streams(control) == 0 }
        Thread.sleep(500)
        assertEquals(0, streams(control))
    }

    // Closing the project, not only its tool window's content, ends the page's streams.
    private fun closesWithItsProject(panel: Panel, control: Path, task: Started) {
        panel.open()
        panel.value("subscribe", "probe-4", task.attempt)
        await("no stream opened") { streams(control) == 1 }
        panel.closeProject()
        await("a stream outlived its project") { streams(control) == 0 }
    }

    private fun streams(control: Path): Int =
        Files.list(control).use { files -> files.filter { it.fileName.toString().startsWith("stream-") }.count().toInt() }

    private fun run(name: String, vararg args: String) {
        val process = ProcessBuilder(binary(name), *args).inheritIO().start()
        check(process.waitFor(30, TimeUnit.SECONDS) && process.exitValue() == 0) { "$name failed" }
    }

    private fun await(failure: String, done: () -> Boolean) {
        val deadline = ideDeadline()
        while (!done()) {
            assertTrue(System.nanoTime() < deadline, failure)
            Thread.sleep(100)
        }
    }

    private inner class Panel(private val panels: PanelsRef) {
        private var refs = 0

        fun open() {
            panels.openForTest(probeSource)
            await("the page did not load") { loads() == 1 }
            awaitApp()
        }

        // The probe runs before the page's scripts, so its own messages can reach the plugin before
        // the page's "loaded": a call sent then would count as the page before. The app renders only
        // after it has said it loaded, and the page's messages arrive in order.
        fun awaitApp() = await("the app did not render") { ask("probe-state")["rendered"] == JsonPrimitive(true) }

        fun close() = panels.closeForTest()
        fun closeProject() = panels.closeProjectForTest()
        fun replies(): List<JsonObject> = Json.parseToJsonElement(panels.repliesForTest()).jsonArray.map { it.jsonObject }
        fun loads() = replies().count { it["kind"] == JsonPrimitive("loaded") }

        // The page drops an answer that names another page, so one owed to the page before a reload may
        // still arrive. A stray is one it would take: it names the page shown now, or none.
        fun assertNoStrays() {
            val page = checkNotNull(ask("probe-call") {
                put("method", "listTasks")
                put("args", JsonArray(emptyList()))
            }["named"]) { "an answer named no page" }
            assertEquals(emptyList<JsonObject>(), replies().filter { it["kind"] == JsonPrimitive("stray") && it.getOrDefault("named", page) == page })
        }

        fun send(type: String, fields: kotlinx.serialization.json.JsonObjectBuilder.() -> Unit = {}): JsonPrimitive {
            val ref = JsonPrimitive(++refs)
            panels.postForTest(buildJsonObject {
                put("type", type)
                put("ref", ref)
                fields()
            }.toString())
            return ref
        }

        fun ask(type: String, fields: kotlinx.serialization.json.JsonObjectBuilder.() -> Unit = {}): JsonObject {
            val ref = send(type, fields)
            var reply: JsonObject? = null
            await("$type was not answered") {
                reply = replies().find { it["ref"] == ref }
                reply != null
            }
            return checkNotNull(reply)
        }

        fun call(method: String, vararg args: Any): JsonObject = ask("probe-call") {
            put("method", method)
            put("args", JsonArray(args.map {
                when (it) {
                    is JsonElement -> it
                    is Int -> JsonPrimitive(it)
                    else -> JsonPrimitive(it.toString())
                }
            }))
        }.getValue("result").jsonObject

        fun value(method: String, vararg args: Any): JsonElement {
            val result = call(method, *args)
            assertTrue(result.getValue("ok").jsonPrimitive.boolean, "$method: ${result["error"]}")
            return result.getValue("value")
        }

        fun refusal(method: String, vararg args: Any): String {
            val result = call(method, *args)
            assertFalse(result.getValue("ok").jsonPrimitive.boolean, "$method was answered")
            return result.getValue("error").jsonObject.text("code")
        }
    }
}

private const val PAGE = "https://ada-panel.invalid/index.html"

private fun JsonObject.text(name: String) = getValue(name).jsonPrimitive.content

@Remote("si.adanext.plugin.AdaPanels", plugin = "si.adanext")
interface PanelsRef {
    fun openForTest(probe: String)
    fun closeForTest()
    fun closeProjectForTest()
    fun postForTest(json: String)
    fun repliesForTest(): String
}

@Remote("com.intellij.openapi.wm.ToolWindowManager")
interface ToolWindowsRef {
    fun getToolWindow(id: String): ToolWindowRef?
}

@Remote("com.intellij.openapi.wm.ToolWindow")
interface ToolWindowRef {
    fun isAvailable(): Boolean
}

@Remote("com.intellij.ide.trustedProjects.TrustedProjects")
interface TrustRef {
    fun setProjectTrusted(project: Project, trusted: Boolean)
}
