package si.adanext.plugin

import com.intellij.driver.client.service
import com.intellij.driver.sdk.getOpenProjects
import com.intellij.driver.sdk.singleProject
import com.intellij.ide.starter.project.LocalProjectInfo
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.nio.file.Files
import java.nio.file.LinkOption
import java.nio.file.Path
import java.security.MessageDigest
import java.util.HexFormat
import java.util.concurrent.TimeUnit
import kotlin.io.path.writeText

private const val OBJECTIVE = "complete the diff view"
private const val NAMES = "complete the names in the IDE"
private const val LINES = "the first line\nthe second line\nthe third line\nthe fourth line\nthe fifth line\nthe sixth line\n"

// A task's changes in the IDE's diff view, against a real adad whose engine is editengine: the
// files below are what it changes for this objective (desktop/e2e/editengine, diffEdits).
class ChangesIdeTest : ActionsFixture() {
    private val linux = System.getProperty("os.name").startsWith("Linux")
    private val committed = mapOf("src/edit.txt" to "one\n", "src/old-name.txt" to LINES, "src/remove.txt" to "removed by the agent\n")

    @Test
    fun `a task's changes open read-only in the IDE's diff view`() {
        val control = Files.createDirectory(projects.resolve("control"))
        withCoordinator(control = control, engine = editEngine()) {
            run("testseed", "seed", location.stateDir)
            val folder = repository("changes", committed)
            val checkout = snapshotOf(folder)
            launchIde("changes", LocalProjectInfo(folder)) {
                fixture.until(IdeStage.PROJECTS) { getOpenProjects().size }
                val project = singleProject()
                val tasks = service<TasksRef>(project)
                val ide = Ide(tasks)
                val panel = ProbedPanel(service<PanelsRef>(project), service<ToolWindowsRef>(project)).also { it.open() }
                val (imported, snapshot) = import(ide, panel)
                val named = finished(panel, imported, snapshot, NAMES)
                val task = finished(panel, imported, snapshot, OBJECTIVE)
                showsItsFiles(ide, tasks, task)
                showsNamesInert(ide, tasks)
                refusesAMixedDiff(ide, tasks, panel, control, task)
                assertNotEquals(named, task)
                panel.close()
            }
            assertEquals(checkout, snapshotOf(folder), "the checkout changed")
        }
    }

    private fun showsItsFiles(ide: Ide, tasks: TasksRef, task: String) {
        ide.invoke("followTask")
        ide.choose("Follow a task", OBJECTIVE)
        await("the task was not followed") { ide.status() == "Ada: " + task(task).text("state").replace('_', ' ') }
        ide.invoke("showChanges")
        val offered = ide.popup("Show a task's changes")
        assertEquals(OBJECTIVE, offered.labels[offered.selected], "the followed task is preselected")
        ide.accept()
        val shown = diffs(tasks, OBJECTIVE)
        val prefix = "Ada: the changes of \"$OBJECTIVE\": "
        assertEquals(mapOf(
            "src/edit.txt" to listOf("Base: src/edit.txt", "Agent: src/edit.txt", "one\n", "one\ntwo, from the agent\n"),
            "src/new-name.txt" to listOf("Base: src/old-name.txt", "Agent: src/new-name.txt", LINES, LINES + "and one line more\n"),
            "src/added.txt" to listOf("Not in the base", "Agent: src/added.txt", null, "added by the agent\n"),
            "src/remove.txt" to listOf("Base: src/remove.txt", "Deleted by the agent", "removed by the agent\n", null),
        ), shown.associate { diff ->
            diff.text("title").removePrefix(prefix) to
                (diff.getValue("names").jsonArray + diff.getValue("texts").jsonArray).map { it.jsonPrimitive.contentOrNull }
        })
        val notice = ide.notice()
        assertTrue(notice.startsWith("Not opened: ") && "src/big.txt (over the 1 MiB read limit)" in notice && "src/image.bin (binary)" in notice, notice)
        // The IDE's own diff editors hold a side, and none takes an edit.
        await("the IDE opened no diff editor") { editors(tasks).isNotEmpty() }
        assertTrue(editors(tasks).all { it.getValue("viewer").jsonPrimitive.boolean })
    }

    // This task's names and types (desktop/e2e/editengine, namesEdits): a right-to-left override in
    // a name, an archive and a class file holding text, and a submodule; on Linux also a name with
    // markup, a name that is not UTF-8 and a symbolic link.
    private fun showsNamesInert(ide: Ide, tasks: TasksRef) {
        ide.invoke("showChanges")
        ide.choose("Show a task's changes", NAMES)
        val shown = diffs(tasks, NAMES)
        val titles = shown.map { it.text("title") }
        assertTrue(titles.any { it.endsWith("notes/rtl<U+202E>txt.md") }, titles.toString())
        assertTrue(titles.none { '\u202e' in it })
        // The IDE would open these from a copy written to disk; here both sides stay in memory.
        for ((name, text) in mapOf("src/lib.jar" to "not an archive\n", "src/Main.class" to "not a class file\n")) {
            val diff = shown.singleOrNull { it.text("title").endsWith(": $name") } ?: error("$name did not open: $titles")
            assertTrue(diff.getValue("disk").jsonArray.none { it.jsonPrimitive.boolean }, "$name was opened from a file on disk")
            assertEquals(text, diff.getValue("texts").jsonArray[1].jsonPrimitive.contentOrNull, "$name does not show its bytes")
        }
        val notice = ide.notice()
        assertTrue("vendor/module (a submodule)" in notice, notice)
        if (linux) {
            assertTrue(titles.any { it.endsWith(": <U+003C>html><i>bold.md") }, titles.toString())
            assertTrue(shown.flatMap { it.getValue("names").jsonArray }.any { it.jsonPrimitive.content == "Agent: <U+003C>html><i>bold.md" })
            assertTrue(titles.none { "<html" in it }, titles.toString())
            assertTrue("notes/link (a symbolic link)" in notice && "(its name is not UTF-8)" in notice, notice)
        }
    }

    // The task is refined while the first side of each file is being read.
    private fun refusesAMixedDiff(ide: Ide, tasks: TasksRef, panel: ProbedPanel, control: Path, task: String) {
        val before = attempt(task)!!.text("tested_commit")
        val opened = tasks.diffs()
        val hold = control.resolve("hold")
        hold.writeText("/v1/tasks/$task/files")
        try {
            ide.invoke("showChanges")
            ide.choose("Show a task's changes", OBJECTIVE)
            // A side's read is waiting in adad before the task is refined.
            await("no side's read was held") { Files.exists(control.resolve("held")) }
            // The test engine adds a line for this finding, so the refine commits a change of its own.
            panel.value("addFinding", task, "add one more line to src/edit.txt")
            val refine = JsonObject(policy(panel) + ("acknowledge_provider_changes" to JsonPrimitive(false)))
            panel.value("refine", task, task(task).getValue("revision"), refine)
            await("the refine never ended") { task(task).text("state") == "awaiting_review" && attempt(task)!!.text("tested_commit") != before }
        } finally {
            deleteControl(hold)
        }
        val notice = ide.notice()
        assertTrue("(the task has newer changes)" in notice, notice)
        assertEquals(opened, tasks.diffs(), "a diff opened across two attempts")
    }

    private fun diffs(tasks: TasksRef, objective: String): List<JsonObject> {
        var shown = emptyList<JsonObject>()
        await("the changes of \"$objective\" never opened") {
            shown = Json.parseToJsonElement(tasks.diffs()).jsonArray.map { it.jsonObject }
            shown.isNotEmpty() && shown.all { "\"$objective\"" in it.text("title") }
        }
        return shown
    }

    private fun editors(tasks: TasksRef) = Json.parseToJsonElement(tasks.diffEditors()).jsonArray.map { it.jsonObject }

    private fun import(ide: Ide, panel: ProbedPanel): Pair<String, String> {
        val asked = panel.send("probe-call") {
            put("method", "chooseFolder")
            put("args", buildJsonArray {})
        }
        ide.popup("Import a repository")
        ide.accept()
        val handle = panel.reply(asked).getValue("result").jsonObject.getValue("value").jsonObject.text("handle")
        panel.value("inspectFolder", handle)
        val project = panel.value("importFolder", handle, "changes").jsonObject.text("id")
        val snapshot = panel.value("snapshot", handle, buildJsonObject {
            put("untracked", buildJsonArray {})
            put("include_sensitive", buildJsonArray {})
        }).jsonObject.text("id")
        return project to snapshot
    }

    private fun policy(panel: ProbedPanel) = buildJsonObject {
        put("backend", panel.value("capabilities").jsonObject.getValue("backends").jsonArray.first().jsonObject.getValue("backend"))
        put("model", "")
        put("effort", "")
        put("mode", "readonly")
    }

    // A task run to its review.
    private fun finished(panel: ProbedPanel, project: String, snapshot: String, objective: String): String {
        val created = panel.value("createTask", buildJsonObject {
            put("project", project)
            put("objective", objective)
            put("snapshot", snapshot)
        }).jsonObject
        val id = created.text("id")
        val ready = panel.value("ready", id, created.getValue("revision")).jsonObject
        panel.value("start", id, ready.getValue("revision"), policy(panel))
        await("\"$objective\" never reached its review") { panel.value("getTask", id).jsonObject.text("state") == "awaiting_review" }
        return id
    }

    // editengine in front of the fake engine, which its own config file names.
    private fun editEngine(): Path {
        val source = Path.of(binary("editengine"))
        val engine = Files.copy(source, projects.resolve(source.fileName.toString()), java.nio.file.StandardCopyOption.COPY_ATTRIBUTES)
        Path.of("$engine.json").writeText(buildJsonObject { put("Engine", binary("fakeengine")) }.toString())
        return engine
    }

    // The checkout as its user sees it: every file's bytes but git's own and the IDE's project files
    // (.idea and the module file), the commit, and git's status with every untracked file.
    private fun snapshotOf(folder: Path): String {
        fun read(vararg args: String): String {
            val process = ProcessBuilder("git", *args).directory(folder.toFile()).start()
            val out = process.inputStream.readAllBytes().decodeToString()
            check(process.waitFor(30, TimeUnit.SECONDS) && process.exitValue() == 0) { "git ${args.toList()} failed" }
            return out
        }
        val module = "${folder.fileName}.iml"
        val files = Files.walk(folder).use { paths ->
            paths.filter { Files.isRegularFile(it, LinkOption.NOFOLLOW_LINKS) || Files.isSymbolicLink(it) }
                .map { folder.relativize(it).toString().replace('\\', '/') }
                .filter { !it.startsWith(".git/") && !it.startsWith(".idea/") && it != module }
                .sorted().toList()
        }
        val digest = MessageDigest.getInstance("SHA-256")
        return files.joinToString("\n") { "$it ${HexFormat.of().formatHex(digest.digest(Files.readAllBytes(folder.resolve(it))))}" } +
            "\n" + read("rev-parse", "HEAD") +
            read("status", "--porcelain", "--untracked-files=all", "--branch", "--", ".", ":(exclude).idea", ":(exclude)$module")
    }
}
