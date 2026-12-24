package si.adanext.plugin

import com.intellij.driver.client.Remote
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue

// The tool window's page as the tests drive it, through the probe that runs beside it.
internal class ProbedPanel(private val panels: PanelsRef, private val toolWindows: ToolWindowsRef) {
    private var refs = 0

    fun open() {
        // Tool windows are registered a moment after the project opens.
        await("the Ada tool window was never registered") { toolWindows.getToolWindow("Ada") != null }
        show()
        loaded()
    }

    // The panel alone, which shows a note instead of its page without a connection.
    fun show() = panels.openForTest(probeSource)

    fun loaded() {
        await("the page did not load") { loads() == 1 }
        awaitApp()
    }

    // The probe runs before the page's scripts, so its own messages can reach the plugin before
    // the page's "loaded": a call sent then would count as the page before. The app renders only
    // after it has said it loaded, and the page's messages arrive in order.
    fun awaitApp() = await("the app did not render") { ask("probe-state")["rendered"] == JsonPrimitive(true) }

    fun note() = panels.noteForTest()
    fun tryAgain() = panels.tryAgainForTest()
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

    fun send(type: String, fields: JsonObjectBuilder.() -> Unit = {}): JsonPrimitive {
        val ref = JsonPrimitive(++refs)
        panels.postForTest(buildJsonObject {
            put("type", type)
            put("ref", ref)
            fields()
        }.toString())
        return ref
    }

    fun ask(type: String, fields: JsonObjectBuilder.() -> Unit = {}): JsonObject {
        return reply(send(type, fields))
    }

    fun reply(ref: JsonPrimitive): JsonObject {
        var reply: JsonObject? = null
        await("message $ref was not answered") {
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

internal fun JsonObject.text(name: String) = getValue(name).jsonPrimitive.content

@Remote("si.adanext.plugin.AdaPanels", plugin = "si.adanext")
interface PanelsRef {
    fun openForTest(probe: String)
    fun closeForTest()
    fun closeProjectForTest()
    fun ageFoldersForTest(millis: Long)
    fun postForTest(json: String)
    fun repliesForTest(): String
    fun noteForTest(): String
    fun tryAgainForTest()
}
