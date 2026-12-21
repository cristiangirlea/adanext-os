package si.adanext.plugin

import com.intellij.driver.client.Driver
import com.intellij.driver.client.Remote
import com.intellij.driver.model.LockSemantics
import com.intellij.driver.model.OnDispatcher
import com.intellij.driver.sdk.Project
import com.intellij.driver.client.service
import com.intellij.driver.client.utility
import com.intellij.driver.sdk.getOpenProjects
import com.intellij.driver.sdk.singleProject
import com.intellij.ide.starter.project.LocalProjectInfo
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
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
import org.junit.jupiter.api.Test
import si.adanext.client.Caller
import si.adanext.client.Dispatcher
import java.nio.file.Files
import java.nio.file.Path
import java.util.zip.ZipEntry
import java.util.zip.ZipOutputStream
import kotlin.io.path.outputStream
import kotlin.io.path.writeText

// The project's actions, the folder popup and the followed task in a real IDE, against a real adad.
class TasksIdeTest : IdeFixture() {
    // The test's own way to adad, beside the IDE's.
    private val other = Dispatcher(client)
    private val me = object : Caller {
        override val id = "test"
        override fun alive() = true
        override fun push(subId: String, message: JsonObject) {}
    }

    private fun answer(method: String, vararg args: JsonElement) = other.handle(me, JsonPrimitive(method), JsonArray(args.toList()))
    private fun value(method: String, vararg args: JsonElement): JsonObject {
        val result = answer(method, *args)
        assertTrue(result.getValue("ok").jsonPrimitive.boolean, "$method: ${result["error"]}")
        return result.getValue("value").jsonObject
    }
    private fun task(id: String) = value("getTask", JsonPrimitive(id))
    private fun attempt(id: String) = task(id)["attempt"] as? JsonObject
    private fun ready(objective: String): String {
        val created = value("createTask", buildJsonObject {
            put("project", "project")
            put("objective", objective)
        })
        return value("ready", created.getValue("id"), created.getValue("revision")).text("id")
    }

    @Test
    fun `tasks start, cancel and are followed from the IDE, and a folder is imported by its popup`() {
        val requests = projects.resolve("adad-requests.log")
        fun posted(method: String, path: String) = Files.readAllLines(requests).count { it == "$method $path" }
        withCoordinator(requests) {
            run("testseed", "seed", location.stateDir)
            val roots = otherRoots()
            val folder = repository("tasks")
            launchIde("tasks", LocalProjectInfo(folder), trusted = false) {
                fixture.until(IdeStage.PROJECTS) { getOpenProjects().size }
                val project = singleProject()
                val ide = Ide(service<TasksRef>(project))
                await("the IDE never connected") { service<ConnectionRef>().`tooltip$adanext_jetbrains_plugin`() == "Connected to adad" }

                untrusted(ide, requests)
                utility<TrustRef>().setProjectTrusted(project, true)
                val held = startsReadonly(ide, ::posted)
                confirmsYolo(ide, ::posted)
                val panels = service<PanelsRef>(project)
                val panel = ProbedPanel(panels, service<ToolWindowsRef>(project)).also { it.open() }
                addRoots(project, roots)
                importsAFolder(ide, panel, project.getBasePath(), roots)
                refusesOtherChoices(ide, panel, panels)
                followsThePanel(ide, panel)
                followsAcrossARestart(ide, held, requests)
                panel.close()
            }
        }
    }

    // A start is refused before any call; a cancel and a follow are not.
    private fun untrusted(ide: Ide, requests: Path) {
        val running = ready("hold for the untrusted project")
        val matrix = value("capabilities").getValue("backends").jsonArray.first().jsonObject
        value("start", JsonPrimitive(running), task(running).getValue("revision"), buildJsonObject {
            put("backend", matrix.getValue("backend"))
            put("model", "")
            put("effort", "")
            put("mode", "readonly")
        })
        await("the task never ran") { task(running).text("state") == "running" }
        val before = Files.size(requests)
        ide.invoke("startTask")
        assertEquals("This project is not trusted: trust it to start a task.", ide.notice())
        assertEquals(before, Files.size(requests), "an untrusted start reached adad")
        ide.invoke("followTask")
        ide.choose("Follow a task", "hold for the untrusted project")
        ide.shows("Ada: running")
        ide.invoke("cancelTask")
        ide.choose("Cancel a task", "hold for the untrusted project")
        ide.shows("Ada: canceled")
        assertEquals("canceled", task(running).text("state"))
    }

    private fun startsReadonly(ide: Ide, posted: (String, String) -> Int): String {
        val objective = "hold until cancelled"
        val held = ready(objective)
        // The task pick preselects nothing: accepted as it opens, it starts nothing. The empty text
        // input Linux sends an opened popup is no choice either.
        ide.invoke("startTask")
        assertEquals(-1, ide.popup("Start a task").selected)
        ide.input("")
        assertEquals(-1, ide.popup("Start a task").selected, "an empty text input chose a task")
        ide.forgetAnswers()
        ide.accept()
        assertEquals(null, ide.answer("Start a task"), "accepted as it opened, the task pick chose a task")
        // The next action's popup comes after the one before has returned.
        ide.invoke("startTask")
        ide.popup("Start a task")
        assertEquals(0, posted("POST", "/v1/tasks/$held/start"), "a start with nothing chosen reached adad")
        ide.input("hold")
        assertEquals(0, ide.popup("Start a task").selected, "typing did not select the first match")
        ide.input("")
        assertEquals(0, ide.popup("Start a task").selected, "an empty text input took back the person's choice")
        ide.choose("Start a task", objective)
        val modes = ide.popup("Start \"$objective\"")
        assertEquals("readonly", modes.labels.first())
        assertEquals(0, modes.selected)
        // Accepted as offered, with no choice made.
        ide.accept()
        await("the start made no attempt") { attempt(held) != null }
        assertEquals("readonly", attempt(held)!!.text("mode"))
        ide.shows("Ada: running")
        ide.invoke("cancelTask")
        val cancels = ide.popup("Cancel a task")
        assertEquals(listOf(objective), cancels.labels)
        assertEquals(-1, cancels.selected)
        ide.input("")
        assertEquals(-1, ide.popup("Cancel a task").selected, "an empty text input chose a task")
        ide.forgetAnswers()
        ide.accept()
        assertEquals(null, ide.answer("Cancel a task"), "accepted as it opened, the task pick chose a task")
        ide.invoke("cancelTask")
        ide.popup("Cancel a task")
        assertEquals(0, posted("POST", "/v1/tasks/$held/cancel"), "a cancel with nothing chosen reached adad")
        ide.choose("Cancel a task", objective)
        ide.shows("Ada: canceled")

        val finishing = "complete a task from the IDE"
        val finished = ready(finishing)
        ide.invoke("startTask")
        ide.choose("Start a task", finishing)
        ide.popup("Start \"$finishing\"")
        ide.accept()
        await("the task never ended") { attempt(finished)?.text("state")?.startsWith("ended") == true }
        await("the status bar never showed the result; it says ${ide.status()}") {
            ide.status() == "Ada: " + task(finished).text("state").replace('_', ' ')
        }
        return held
    }

    private fun confirmsYolo(ide: Ide, posted: (String, String) -> Int) {
        val objective = "never started with yolo"
        val id = ready(objective)
        ide.invoke("startTask")
        ide.choose("Start a task", objective)
        val title = "Start \"$objective\""
        assertTrue("yolo" in ide.popup(title).labels)
        ide.choose(title, "yolo")
        await("no second question for yolo") { ide.dialog().isNotEmpty() }
        assertEquals(listOf("Cancel", "Start with yolo"), ide.dialog())
        ide.press("Cancel")
        await("the question stayed") { ide.dialog().isEmpty() }
        ide.invoke("startTask")
        ide.popup("Start a task")
        ide.dismiss()
        assertEquals(0, posted("POST", "/v1/tasks/$id/start"), "a cancelled yolo start reached adad")
        assertEquals(null, attempt(id))
        assertEquals("ready", task(id).text("state"))
    }

    private fun importsAFolder(ide: Ide, panel: ProbedPanel, base: String, roots: List<Root>) {
        val asked = panel.send("probe-call") {
            put("method", "chooseFolder")
            put("args", JsonArray(emptyList()))
        }
        // The project's content roots on the local file system, and nothing else.
        val offered = ide.popup("Import a repository")
        val seen = ide.roots()
        assertEquals(listOf("tasks") + roots.filter { it.offered }.map { it.name }, offered.labels, "the IDE had $seen")
        for (root in roots.filter { !it.offered }) {
            assertTrue(seen.any(root.seen), "the IDE never had the ${root.name} root, so leaving it out shows nothing: $seen")
        }
        ide.accept()
        val chosen = panel.reply(asked).getValue("result").jsonObject.getValue("value").jsonObject
        assertEquals(Path.of(base).toRealPath(), Path.of(chosen.text("path")).toRealPath())
        val handle = chosen.text("handle")
        // The handle is this panel's alone.
        assertEquals("false", answer("inspectFolder", JsonPrimitive(handle)).text("ok"))
        panel.value("inspectFolder", handle)
        panel.value("importFolder", handle, "from the IDE")
        assertEquals("path_refused", panel.refusal("importFolder", buildJsonObject { put("path", base) }, "sent"))
        // Dismissed, it answers nothing.
        val again = panel.send("probe-call") {
            put("method", "chooseFolder")
            put("args", JsonArray(emptyList()))
        }
        ide.popup("Import a repository")
        ide.dismiss()
        assertEquals(JsonNull, panel.reply(again).getValue("result").jsonObject["value"])
        // A root that is no repository reaches adad, and its refusal reaches the page.
        val plain = choose(ide, panel, "plain")
        assertTrue(panel.value("inspectFolder", plain).toString().contains("not_git_repository"))
        assertEquals("import_blocked", panel.refusal("importFolder", plain, "plain"))
    }

    private fun choose(ide: Ide, panel: ProbedPanel, label: String): String {
        val asked = panel.send("probe-call") {
            put("method", "chooseFolder")
            put("args", JsonArray(emptyList()))
        }
        ide.choose("Import a repository", label)
        return panel.reply(asked).getValue("result").jsonObject.getValue("value").jsonObject.text("handle")
    }

    // A choice serves the panel that made it, until it expires: another project's panel and an
    // expired choice are both refused.
    private fun Driver.refusesOtherChoices(ide: Ide, panel: ProbedPanel, panels: PanelsRef) {
        val handle = choose(ide, panel, "tasks")
        val first = singleProject()
        // Trusted before it opens, so the IDE asks nothing.
        val path = project("other")
        service<TrustedPathsRef>().addTrustedPath(path.toString())
        utility<ProjectOpener>().openOrImport(path.toString(), null, true)
        fixture.until(IdeStage.PROJECTS, 2) { getOpenProjects().size }
        val other = getOpenProjects().single { it.getBasePath() != first.getBasePath() }
        val elsewhere = ProbedPanel(service<PanelsRef>(other), service<ToolWindowsRef>(other)).also { it.open() }
        assertEquals("folder_expired", elsewhere.refusal("inspectFolder", handle))
        elsewhere.closeProject()
        await("the other project stayed open") { getOpenProjects().size == 1 }
        panel.value("inspectFolder", handle)
        panels.ageFoldersForTest(15 * 60 * 1000L)
        assertEquals("folder_expired", panel.refusal("inspectFolder", handle))
    }

    // What the user opens in the page, and a write there that adds no event.
    private fun followsThePanel(ide: Ide, panel: ProbedPanel) {
        val created = panel.value("createTask", buildJsonObject {
            put("project", "project")
            put("objective", "opened in the page")
        }).jsonObject
        panel.send("probe-opened") { put("task", created.text("id")) }
        ide.shows("Ada: draft")
        panel.value("ready", created.text("id"), created.getValue("revision").jsonPrimitive.int)
        ide.shows("Ada: ready")
    }

    private fun followsAcrossARestart(ide: Ide, before: String, requests: Path) {
        ide.invoke("followTask")
        ide.choose("Follow a task", task(before).text("objective"))
        ide.shows("Ada: canceled")
        val objective = "hold across a restart"
        val id = ready(objective)
        ide.invoke("startTask")
        ide.choose("Start a task", objective)
        ide.popup("Start \"$objective\"")
        ide.accept()
        ide.shows("Ada: running")
        restartCoordinator()
        // Its attempt ended with the first adad; the widget reads that from the second.
        await("the attempt outlived adad") { task(id).text("state") != "running" }
        await("the status bar never showed the state after the restart; it says ${ide.status()}") {
            ide.status() == "Ada: " + task(id).text("state").replace('_', ' ')
        }
        // A finished task is not read on a timer: only the reconnection reads it again.
        ide.invoke("followTask")
        ide.choose("Follow a task", task(before).text("objective"))
        ide.shows("Ada: canceled")
        val read = "GET /v1/tasks/$before"
        fun reads() = Files.readAllLines(requests).count { it == read }
        // Opening the stream replays the attempt's past events, each read once more: wait for the
        // reads to stop before taking the mark.
        var last = -1
        await("the task's reads never settled") {
            val now = reads()
            (now > 0 && now == last).also { last = now; if (!it) Thread.sleep(1000) }
        }
        val mark = Files.readAllLines(requests).size
        restartCoordinator()
        await("the widget did not read its task again after reconnecting") { Files.readAllLines(requests).drop(mark).contains(read) }
    }

    // The project's module gets the other roots, as a user's own added roots reach it.
    private fun Driver.addRoots(project: Project, roots: List<Root>) {
        val files = roots.map { root ->
            checkNotNull(service<VirtualFilesRef>().refreshAndFindFileByUrl(root.url)) { "the IDE cannot find ${root.url}" }
        }
        withContext(OnDispatcher.EDT, LockSemantics.WRITE_ACTION) {
            val modules = service<ModulesRef>(project)
            val module = modules.getModules().firstOrNull() ?: modules.newModule("${project.getBasePath()}/roots.iml", "JAVA_MODULE")
            for (file in files) utility<ModuleRootsRef>().addContentRoot(module, file)
        }
    }

    // A committed repository that is the project's one content root.
    private fun repository(name: String): Path {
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
        // No README.md: the IDE would open it in its Markdown preview, a browser of its own.
        folder.resolve("notes.txt").writeText("a repository\n")
        git(folder, "init", "-q")
        git(folder, "add", "notes.txt")
        git(folder, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "first")
        return folder
    }

    // A content root beside the project's own, and whether the folder popup offers it.
    private class Root(val name: String, val url: String, val offered: Boolean, val seen: (JsonObject) -> Boolean)

    private fun url(path: Path) = path.toRealPath().toString().replace('\\', '/')

    // A plain folder, which is offered; a root inside a jar, which is not; and on Windows a share,
    // which is not either, when the machine reaches its own drive as one.
    private fun otherRoots(): List<Root> {
        val plain = Files.createDirectory(projects.resolve("plain")).also { it.resolve("notes.txt").writeText("not a repository\n") }
        val jar = projects.resolve("library.jar")
        ZipOutputStream(jar.outputStream()).use { zip ->
            zip.putNextEntry(ZipEntry("notes.txt"))
            zip.write("inside a jar\n".toByteArray())
            zip.closeEntry()
        }
        val roots = mutableListOf(
            Root("plain", "file://${url(plain)}", true) { false },
            Root("library.jar", "jar://${url(jar)}!/", false) { it.text("protocol") == "jar" },
        )
        if (windows) {
            val shared = Files.createDirectory(projects.resolve("shared")).toRealPath()
            val share = "//localhost/" + shared.root.toString().take(1) + "$/" + shared.root.relativize(shared).toString().replace('\\', '/')
            if (Files.isDirectory(Path.of(share))) roots += Root("shared", "file://$share", false) { it.text("path").startsWith("//") }
        }
        return roots
    }

    private class Popup(val title: String, val labels: List<String>, val selected: Int)

    private inner class Ide(private val tasks: TasksRef) {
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
}

@Remote("com.intellij.openapi.vfs.VirtualFileManager")
interface VirtualFilesRef {
    fun refreshAndFindFileByUrl(url: String): VirtualFileRef?
}

@Remote("com.intellij.openapi.vfs.VirtualFile")
interface VirtualFileRef {
    fun getUrl(): String
}

@Remote("com.intellij.ide.impl.TrustedPathsSettings")
interface TrustedPathsRef {
    fun addTrustedPath(path: String)
}

@Remote("com.intellij.openapi.module.ModuleManager")
interface ModulesRef {
    fun getModules(): Array<ModuleRef>
    fun newModule(filePath: String, moduleTypeId: String): ModuleRef
}

@Remote("com.intellij.openapi.module.Module")
interface ModuleRef

@Remote("com.intellij.openapi.roots.ModuleRootModificationUtil")
interface ModuleRootsRef {
    fun addContentRoot(module: ModuleRef, file: VirtualFileRef)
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
    fun status(): String
}
