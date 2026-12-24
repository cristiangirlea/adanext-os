package si.adanext.plugin

import com.intellij.driver.client.Remote
import com.intellij.driver.client.service
import com.intellij.driver.client.utility
import com.intellij.driver.model.RdTarget
import com.intellij.driver.sdk.Project
import com.intellij.driver.sdk.getOpenProjects
import com.intellij.driver.sdk.singleProject
import com.intellij.ide.starter.project.LocalProjectInfo
import com.intellij.ide.starter.project.NoProject
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import kotlin.io.path.exists
import kotlin.io.path.readLines
import kotlin.io.path.readText
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.condition.EnabledIfEnvironmentVariable

class CoordinatorIdeTest : IdeFixture() {
    @Test
    fun `uses a running coordinator and saves the setting in application configuration`() {
        val project = project("running")
        withCoordinator {
            val run = launchIde("running", LocalProjectInfo(project), setting = "invalid-relative-path") {
                assertStatus(IdeStage.CONNECTED)
                assertTrue(service<ConnectionRef>().`tooltip$adanext_jetbrains_plugin`() == "Connected to adad")
                service<SettingsRef>().setCoordinatorPath(binary("launcher"))
            }
            val options = run.paths.configDir.resolve("options/adanext.xml")
            assertTrue(options.readText().contains("name=\"coordinatorPath\""))
            assertTrue(options.readText().contains("launcher"))
            Files.walk(run.resolvedProjectHome.resolve(".idea")).use { settings ->
                assertFalse(settings.filter { Files.isRegularFile(it) && it.toString().endsWith(".xml") }
                    .anyMatch { it.readText().contains("AdaCoordinatorSettings") })
            }
            assertFalse(launcherLog.exists())
        }
    }

    @Test
    fun `launches once for two projects and survives IDE exit`() {
        val first = project("first")
        val second = project("second")
        withLauncher {
            launchIde("concurrent", NoProject, setting = binary("launcher")) {
                val driver = this
                val open = java.util.concurrent.Executors.newFixedThreadPool(2)
                try {
                    val opening = IdeWait(launcherLog, release)
                    for (project in listOf(first, second)) {
                        opening.track(CompletableFuture.supplyAsync({
                            driver.utility<ProjectOpener>().openOrImport(project.toString(), null, true) != null
                        }, open))
                    }
                    opening.until(IdeStage.PROJECTS, 2) { driver.getOpenProjects().size }
                    assertStatus(IdeStage.STARTING, 2, opening)
                    opening.releaseLauncher()
                    opening.awaitRequests()
                    assertStatus(IdeStage.CONNECTED, 2, opening)
                } finally {
                    open.shutdownNow()
                }
            }
            assertTrue(client.probeCoordinator(), "coordinator must survive IDE exit")
            val record = launcherLog.readLines().single()
            assertEquals(state.toRealPath(), Path.of(record.substringAfter(' ')).toRealPath())
            if (windows) assertEquals("false", record.substringBefore(' '), "launcher has a console window")
        }
    }

    @Test
    fun `a copied project setting cannot name an executable`() {
        val project = project("project-setting")
        val idea = project.resolve(".idea")
        writeSetting(idea.resolve("adanext.xml"), "project", binary("launcher"))
        launchIde("project-setting", LocalProjectInfo(project)) {
            assertStatus(IdeStage.NOT_FOUND)
        }
        assertFalse(client.probeCoordinator())
        assertFalse(launcherLog.exists())
    }

    @Test
    fun `applying the coordinator setting retries after not found`() {
        withLauncher {
            launchIde("settings-retry", LocalProjectInfo(project("settings-retry"))) {
                assertStatus(IdeStage.NOT_FOUND)
                service<SettingsRef>().setCoordinatorPath(binary("launcher"))
                assertStatus(IdeStage.STARTING)
                fixture.releaseLauncher()
                assertStatus(IdeStage.CONNECTED)
            }
        }
    }

    @Test
    fun `a stopped adad stays stopped until the user connects again`() {
        fun launches() = if (launcherLog.exists()) launcherLog.readLines().size else 0
        withLauncher {
            withCoordinator {
                run("testseed", "seed", location.stateDir)
                launchIde("reconnect", LocalProjectInfo(project("reconnect")), setting = binary("launcher")) {
                    assertStatus(IdeStage.CONNECTED)
                    val project = singleProject()
                    val panel = ProbedPanel(service<PanelsRef>(project), service<ToolWindowsRef>(project))
                    val tasks = service<TasksRef>(project)
                    val ide = Ide(tasks)
                    fun widget(text: String) = await("the widget never showed \"$text\"; it says ${tasks.widgetText()}") { tasks.widgetText() == text }
                    panel.open()
                    val created = panel.value("createTask", buildJsonObject {
                        put("project", "project")
                        put("objective", "hold until adad stops")
                    }).jsonObject
                    val ready = panel.value("ready", created.text("id"), created.getValue("revision")).jsonObject
                    val backend = panel.value("capabilities").jsonObject.getValue("backends").jsonArray.first().jsonObject.getValue("backend")
                    panel.value("start", ready.text("id"), ready.getValue("revision"), buildJsonObject {
                        put("backend", backend)
                        put("model", "")
                        put("effort", "")
                        put("mode", "readonly")
                    })
                    widget("Ada: running")

                    // Nothing is asked here: the followed task's stream and reads notice the stop. The
                    // reads go on every five seconds and must not start adad.
                    stopFixture()
                    widget("Ada: Disconnected")
                    assertEquals("Ada lost its connection to adad.", panel.note())
                    Thread.sleep(12_000)
                    assertEquals(0, launches(), "the plugin started an adad the user had stopped")
                    assertEquals("Ada: Disconnected", tasks.widgetText())

                    tasks.clickWidget()
                    widget("Ada: Starting")
                    assertEquals("Starting adad", panel.note())
                    fixture.releaseLauncher()
                    await("the bar stayed after the reconnection") { panel.note().isEmpty() }
                    assertEquals(1, launches())
                    assertEquals("hold until adad stops", panel.value("getTask", created.text("id")).jsonObject.text("objective"))
                    assertEquals(1, panel.loads(), "a page in use loaded again")

                    stopFixture()
                    assertEquals("coordinator_unreachable", panel.refusal("listTasks"))
                    await("the panel never showed the loss") { panel.note().isNotEmpty() }
                    panel.tryAgain()
                    await("the bar stayed after \"Try again\"") { panel.note().isEmpty() }
                    assertEquals(2, launches())
                    panel.value("listTasks")
                    assertEquals(1, panel.loads(), "a page in use loaded again")

                    // An action under way when adad stops fails; begun again, it starts adad.
                    val waiting = panel.value("createTask", buildJsonObject {
                        put("project", "project")
                        put("objective", "never started")
                    }).jsonObject
                    panel.value("ready", waiting.text("id"), waiting.getValue("revision"))
                    ide.invoke("startTask")
                    ide.popup("Start a task")
                    stopFixture()
                    ide.choose("Start a task", "never started")
                    ide.popup("Start \"never started\"")
                    ide.accept()
                    assertEquals("Ada could not start the task: Ada lost its connection to adad.", ide.notice())
                    assertEquals(2, launches(), "an action's later call started an adad the user had stopped")
                    ide.invoke("startTask")
                    ide.popup("Start a task")
                    ide.dismiss()
                    assertEquals(3, launches())

                    // A panel opened on a stop no one has noticed (a draft has no stream) only looks.
                    val draft = panel.value("createTask", buildJsonObject {
                        put("project", "project")
                        put("objective", "a draft")
                    }).jsonObject
                    panel.send("probe-opened") { put("task", draft.text("id")) }
                    widget("Ada: draft")
                    panel.close()
                    stopFixture()
                    panel.show()
                    await("the panel never said adad is gone; it says ${panel.note()}") { panel.note() == "Ada lost its connection to adad." }
                    assertEquals(3, launches(), "opening the panel started an adad the user had stopped")
                    // Its note gives way to the page however the connection comes back.
                    tasks.clickWidget()
                    panel.loaded()
                    assertEquals(4, launches())
                    assertTrue(panel.value("listTasks").jsonArray.isNotEmpty())
                    assertEquals("", panel.note())

                    // The note's own "Try again".
                    panel.close()
                    stopFixture()
                    panel.show()
                    await("the panel never said adad is gone; it says ${panel.note()}") { panel.note() == "Ada lost its connection to adad." }
                    panel.tryAgain()
                    panel.loaded()
                    assertEquals(5, launches())
                }
            }
        }
    }

    // The thin client needs a JetBrains licence on the machine; without one a modal activation dialog blocks it.
    @Test
    @EnabledIfEnvironmentVariable(named = "ADANEXT_JETBRAINS_REMOTE", matches = "1")
    fun `remote development backend makes no coordinator request`() = assertRemoteOnly("backend", RdTarget.BACKEND)

    @Test
    @EnabledIfEnvironmentVariable(named = "ADANEXT_JETBRAINS_REMOTE", matches = "1")
    fun `remote development frontend makes no coordinator request`() = assertRemoteOnly("frontend", RdTarget.FRONTEND)

    private fun assertRemoteOnly(role: String, target: RdTarget) {
        val requests = projects.resolve("adad-requests.log")
        withCoordinator(requests) {
            assertTrue(Files.size(requests) > 0, "the readiness probe must reach the fixture")
            val before = Files.size(requests)
            launchIde("remote-$role", LocalProjectInfo(project(role)), setting = binary("launcher"), split = true) {
                assertTrue(isRemDevMode)
                val connection = service<ConnectionRef>(target)
                fixture.until(IdeStage.REMOTE_TOOLTIP) {
                    if (connection.`tooltip$adanext_jetbrains_plugin`() == "Ada is unavailable in remote development.") 1 else 0
                }
                assertStatus(IdeStage.LOCAL_ONLY)
            }
            assertEquals(before, Files.size(requests), "the IDE made a coordinator request")
            assertFalse(launcherLog.exists())
        }
    }

    private fun withLauncher(test: () -> Unit) {
        Files.deleteIfExists(launcherLog)
        Files.deleteIfExists(release)
        try {
            test()
        } finally {
            try {
                // End a launcher still waiting for the test to release it before stopping adad.
                for (name in listOf("launcher", "adad")) {
                    val executable = Path.of(binary(name))
                    val processes = ProcessHandle.allProcesses().use { all ->
                        all.filter { process ->
                            process.info().command().map { Path.of(it) == executable }.orElse(false)
                        }.toList()
                    }
                    try {
                        if (name == "adad") stopFixture()
                    } finally {
                        for (process in processes) {
                            process.destroyForcibly()
                            process.onExit().get(5, TimeUnit.SECONDS)
                        }
                    }
                }
            } finally {
                Files.deleteIfExists(launcherLog)
                Files.deleteIfExists(release)
            }
        }
    }
}

@Remote("si.adanext.plugin.CoordinatorSettings", plugin = "si.adanext")
interface SettingsRef {
    fun setCoordinatorPath(path: String)
}

@Remote("com.intellij.ide.impl.ProjectUtil")
interface ProjectOpener {
    fun openOrImport(path: String, projectToClose: Project?, forceOpenInNewFrame: Boolean): Project?
}
