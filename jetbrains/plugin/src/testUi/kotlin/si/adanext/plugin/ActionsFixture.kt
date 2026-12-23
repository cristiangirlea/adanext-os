package si.adanext.plugin

import com.intellij.driver.client.Remote
import java.nio.file.Files
import java.nio.file.Path
import kotlin.io.path.writeText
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
import org.junit.jupiter.api.Assertions.assertTrue
import si.adanext.client.Caller
import si.adanext.client.Dispatcher

// What the tests of the project's actions share: a way to adad beside the IDE's, a repository to
// open, and the IDE's popups, dialogs and notices.
abstract class ActionsFixture : IdeFixture() {
    // The test's own way to adad, beside the IDE's.
    protected val other = Dispatcher(client)
    protected val me = object : Caller {
        override val id = "test"
        override fun alive() = true
        override fun push(subId: String, message: JsonObject) {}
    }

    protected fun answer(method: String, vararg args: JsonElement) = other.handle(me, JsonPrimitive(method), JsonArray(args.toList()))
    protected fun value(method: String, vararg args: JsonElement): JsonObject {
        val result = answer(method, *args)
        assertTrue(result.getValue("ok").jsonPrimitive.boolean, "$method: ${result["error"]}")
        return result.getValue("value").jsonObject
    }
    protected fun task(id: String) = value("getTask", JsonPrimitive(id))
    protected fun attempt(id: String) = task(id)["attempt"] as? JsonObject
    protected fun ready(objective: String): String {
        val created = value("createTask", buildJsonObject {
            put("project", "project")
            put("objective", objective)
        })
        return value("ready", created.getValue("id"), created.getValue("revision")).text("id")
    }

    // A committed repository that is the project's one content root. No README.md: the IDE would open
    // it in its Markdown preview, a browser of its own.
    protected fun repository(name: String, files: Map<String, String> = mapOf("notes.txt" to "a repository\n")): Path {
        val folder = project(name)
        folder.resolve("$name.iml").writeText("""
            <?xml version="1.0" encoding="UTF-8"?>
            <module type="EMPTY_MODULE" version="4">
              <component name="NewModuleRootManager" inherit-compiler-output="true">
                <content url="file://${'$'}MODULE_DIR${'$'}" />
                <orderEntry type="sourceFolder" forTests="false" />
              </component>
            </module>
        """.trimIndent())
        folder.resolve(".idea/modules.xml").writeText("""
            <?xml version="1.0" encoding="UTF-8"?>
            <project version="4">
              <component name="ProjectModuleManager">
                <modules><module fileurl="file://${'$'}PROJECT_DIR${'$'}/$name.iml" filepath="${'$'}PROJECT_DIR${'$'}/$name.iml" /></modules>
              </component>
            </project>
        """.trimIndent())
        for ((path, text) in files) folder.resolve(path).also { Files.createDirectories(it.parent) }.writeText(text)
        git(folder, "init", "-q")
        git(folder, "config", "core.autocrlf", "false")
        // The IDE writes its project files while a snapshot is taken: ignored, as a user's would be.
        folder.resolve(".git/info/exclude").writeText(".idea/\n$name.iml\n")
        git(folder, "add", *files.keys.toTypedArray())
        git(folder, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "first")
        return folder
    }
}

internal class Popup(val title: String, val labels: List<String>, val selected: Int)

internal class Ide(private val tasks: TasksRef) {
    fun invoke(action: String) = tasks.invoke("si.adanext.$action")
    fun status(): String = tasks.status()
    fun shows(text: String) = await("the status bar never showed \"$text\"; it says ${status()}") { status() == text }
    fun dialog(): List<String> = Json.parseToJsonElement(tasks.dialog()).jsonArray.map { it.jsonPrimitive.content }
    fun press(button: String) = tasks.press(button)
    fun accept() = tasks.choose(-1)
    fun forgetAnswers() {
        while (tasks.answer().isNotEmpty()) Unit
    }

    // The answer of the next popup to close, which must be [title].
    fun answer(title: String): String? {
        var answer: JsonObject? = null
        await("no popup answered") { tasks.answer().takeIf { it.isNotEmpty() }?.let { answer = Json.parseToJsonElement(it).jsonObject } != null }
        assertEquals(title, answer!!.text("title"))
        return (answer!!["label"] as? JsonPrimitive)?.takeIf { it.isString }?.content
    }

    fun roots(): List<JsonObject> = Json.parseToJsonElement(tasks.roots()).jsonArray.map { it.jsonObject }
    fun input(text: String) = tasks.input(text)
    fun dismiss() = tasks.dismiss()

    fun notice(): String {
        var text = ""
        await("the IDE told nothing") { tasks.notice().also { text = it }.isNotEmpty() }
        return text
    }

    fun popup(title: String): Popup {
        var popup: Popup? = null
        await("\"$title\" never opened") {
            popup = tasks.popup().takeIf { it.isNotEmpty() }?.let { text ->
                val shown = Json.parseToJsonElement(text).jsonObject
                Popup(shown.text("title"), shown.getValue("labels").jsonArray.map { it.jsonPrimitive.content }, shown.getValue("selected").jsonPrimitive.int)
            }
            popup?.title == title
        }
        return checkNotNull(popup)
    }

    fun choose(title: String, label: String) {
        val index = popup(title).labels.indexOf(label)
        assertTrue(index >= 0, "\"$title\" does not offer \"$label\"")
        tasks.choose(index)
    }
}

@Remote("si.adanext.plugin.AdaTasksTest", plugin = "si.adanext")
interface TasksRef {
    fun invoke(action: String)
    fun popup(): String
    fun choose(index: Int)
    fun input(text: String)
    fun dismiss()
    fun notice(): String
    fun roots(): String
    fun answer(): String
    fun dialog(): String
    fun press(button: String)
    fun diffs(): String
    fun diffEditors(): String
    fun status(): String
    fun widgetText(): String
    fun clickWidget()
}
