package si.adanext.plugin

import com.intellij.driver.client.Driver
import com.intellij.driver.client.Remote
import com.intellij.driver.client.service
import com.intellij.driver.client.utility
import com.intellij.driver.model.RdTarget
import com.intellij.driver.sdk.Project
import com.intellij.driver.sdk.getOpenProjects
import com.intellij.driver.sdk.ui.ui
import com.intellij.ide.starter.config.ConfigurationStorage
import com.intellij.ide.starter.config.splitMode
import com.intellij.ide.starter.di.di
import com.intellij.ide.starter.driver.driver.remoteDev.RemDevDriverRunner
import com.intellij.ide.starter.driver.engine.DriverRunner
import com.intellij.ide.starter.driver.engine.runIdeWithDriver
import com.intellij.ide.starter.ide.DefaultIdeDistributionFactory
import com.intellij.ide.starter.ide.IdeInstaller
import com.intellij.ide.starter.ide.IdeProductProvider
import com.intellij.ide.starter.ide.IDETestContext
import com.intellij.ide.starter.ide.IDERemDevTestContext
import com.intellij.ide.starter.ide.IDEStartConfig
import com.intellij.ide.starter.ide.InstalledIde
import com.intellij.ide.starter.models.IdeInfo
import com.intellij.ide.starter.models.TestCase
import com.intellij.ide.starter.models.VMOptions
import com.intellij.ide.starter.path.GlobalPaths
import com.intellij.ide.starter.plugins.PluginConfigurator
import com.intellij.ide.starter.project.LocalProjectInfo
import com.intellij.ide.starter.project.NoProject
import com.intellij.ide.starter.project.ProjectInfoSpec
import com.intellij.ide.starter.runner.Starter
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.condition.EnabledIfEnvironmentVariable
import org.junit.jupiter.api.io.TempDir
import si.adanext.client.AdaClient
import si.adanext.client.Call
import si.adanext.client.coordinatorLocation
import si.adanext.client.endpoint
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import kotlin.io.path.exists
import kotlin.io.path.readLines
import kotlin.io.path.readText
import kotlin.io.path.writeText
import kotlin.time.Duration.Companion.minutes
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.kodein.di.DI
import org.kodein.di.bindSingleton

class CoordinatorIdeTest {
    init {
        di = DI {
            extend(di)
            bindSingleton<GlobalPaths>(overrides = true) {
                val root = Path.of(checkNotNull(System.getProperty("adanext.starterOutput")))
                val cache = Path.of(checkNotNull(System.getProperty("agent.persistent.cache")))
                object : GlobalPaths(root) {
                    override val localCacheDirectory: Path get() = Files.createDirectories(cache)
                }
            }
        }
    }

    @TempDir
    lateinit var projects: Path

    private val location = coordinatorLocation()
    private val windows = System.getProperty("os.name").startsWith("Windows")
    private val state = Path.of(location.stateDir)
    private val client = AdaClient(endpoint(location))
    private val launcherLog = Path.of(checkNotNull(System.getenv("ADANEXT_JETBRAINS_BIN"))).resolve("launcher.log")
    private val release = launcherLog.resolveSibling("launcher.release")
    private val fixture = IdeWait(launcherLog, release)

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

    private fun launchIde(
        name: String, project: ProjectInfoSpec, setting: String? = null, split: Boolean = false, test: Driver.() -> Unit,
    ): IDETestContext {
        val ideHome = Path.of(checkNotNull(System.getProperty("adanext.ideHome")))
        assertNoInstallerFiles()
        val ide = IdeProductProvider.IU.copy(getInstaller = {
            object : IdeInstaller {
                // Starter's ExistingIdeInstaller copies the distribution into its builds cache.
                override suspend fun install(ideInfo: IdeInfo): Pair<String, InstalledIde> {
                    val installed = DefaultIdeDistributionFactory.installIDE(ideHome.toFile(), ideInfo.executableFileName)
                    val executable = if (windows) "${ideInfo.executableFileName}64.exe"
                        else ideInfo.executableFileName
                    val launchPath = ideHome.resolve("bin").resolve(executable)
                    check(launchPath.exists()) { "Pinned IDE launcher is missing: $launchPath" }
                    return installed.build to object : InstalledIde by installed {
                        // Keep the patched options outside Gradle's immutable artifact transform.
                        override val patchedVMOptionsFile = projects.resolve("ide-${if (ideInfo.isFrontend) "frontend" else "backend"}.vmoptions")
                        override fun startConfig(vmOptions: VMOptions, logsDir: Path): IDEStartConfig {
                            vmOptions.writeIntelliJVmOptionFile(patchedVMOptionsFile)
                            return object : IDEStartConfig {
                                override val workDir = ideHome
                                override val commandLine = listOf(launchPath.toString())
                                override val environmentVariables
                                    get() = super.environmentVariables + (
                                        (if (ideInfo.isFrontend) "JETBRAINS_CLIENT_VM_OPTIONS" else "IDEA_VM_OPTIONS") to
                                            patchedVMOptionsFile.toString()
                                        )
                                override fun vmOptionsDiff() = vmOptions.diffIntelliJVmOptionFile(patchedVMOptionsFile)
                            }
                        }
                    }
                }
            }
        })
        val testCase = TestCase(ide, project)
        val previousDi = di
        ConfigurationStorage.splitMode(split)
        try {
            if (split) di = DI {
                extend(previousDi)
                bindSingleton<DriverRunner> { RemDevDriverRunner() }
            }
            val context = Starter.newContext(name, testCase)
            val roles = if (context is IDERemDevTestContext) listOf(context, context.frontendIDEContext) else listOf(context)
            for (role in roles) {
                assertEquals(ideHome.toRealPath(), role.ide.installationPath.toRealPath())
                PluginConfigurator(role).installPluginFromPath(Path.of(checkNotNull(System.getProperty("path.to.build.plugin"))))
                if (setting != null) writeSetting(role.paths.configDir.resolve("options/adanext.xml"), "application", setting)
            }
            context.apply {
                applyVMOptionsPatch {
                    withXmx(1024)
                    addSystemProperty("idea.trust.all.projects", true)
                    addSystemProperty("ide.show.tips.on.startup.default.value", false)
                }
            }
            val result = context.runIdeWithDriver(runTimeout = 5.minutes).useDriverAndCloseIde { test() }
            result.failureError?.let { throw it }
            return context
        } finally {
            di = previousDi
            ConfigurationStorage.splitMode(false)
            assertNoInstallerFiles()
        }
    }

    private fun assertNoInstallerFiles() {
        val output = Path.of(checkNotNull(System.getProperty("adanext.starterOutput")))
        val cache = Path.of(checkNotNull(System.getProperty("agent.persistent.cache")))
        val installers = output.resolve("out/ide-tests/installers")
        if (installers.exists()) Files.list(installers).use {
            assertFalse(it.findAny().isPresent, "Starter downloaded an IDE installer: $installers")
        }
        for (path in listOf(cache.resolve("7zip"), cache.resolve("builds"))) {
            assertFalse(path.exists(), "Starter used an installer or a separate IDE copy: $path")
        }
    }

    private fun Driver.assertStatus(stage: IdeStage, count: Int = 1, wait: IdeWait = fixture) {
        val text = requireNotNull(stage.label)
        val deadline = ideDeadline()
        // Share the widget deadline with its prerequisite so the log identifies which one stalled.
        if (stage == IdeStage.CONNECTED && release.exists()) {
            wait.until(IdeStage.READY, deadline = deadline) { if (client.probeCoordinator()) 1 else 0 }
        }
        // The widget reads this service even when its label has not appeared in either window.
        wait.until(stage, count, deadline, tooltip = { service<ConnectionRef>().`tooltip$adanext_jetbrains_plugin`() }) {
            ui.xx { byVisibleText(text) }.list().size
        }
        if (stage == IdeStage.STARTING) {
            wait.until(IdeStage.LAUNCHER, deadline = deadline) { if (launcherLog.exists()) 1 else 0 }
        }
    }

    private fun project(name: String): Path = Files.createDirectory(projects.resolve(name)).also {
        Files.createDirectory(it.resolve(".idea"))
    }

    private fun binary(name: String): String = launcherLog.resolveSibling(
        name + if (windows) ".exe" else "",
    ).toString()

    private fun stopFixture() {
        if (runCatching { client.probeCoordinator() }.getOrNull() == false) return
        client.call(Call("POST", "/v1/coordinator/stop", body = buildJsonObject { put("others", 0) }, idempotent = true, emptyOk = true))
        fixture.until(IdeStage.STOPPED) { if (runCatching { client.probeCoordinator() }.getOrNull() == false) 1 else 0 }
    }

    private fun withCoordinator(requests: Path? = null, test: () -> Unit) {
        val builder = ProcessBuilder(binary("adad"), "-state-dir", location.stateDir, "-name", location.name,
            "-engine", checkNotNull(System.getenv("ADANEXT_ENGINE")),
            "-engine-sha256", checkNotNull(System.getenv("ADANEXT_ENGINE_SHA256")))
            .redirectOutput(ProcessBuilder.Redirect.DISCARD)
            .redirectError(ProcessBuilder.Redirect.INHERIT)
        if (requests != null) builder.environment()["ADANEXT_TEST_REQUEST_LOG"] = requests.toString()
        val process = builder.start()
        try {
            fixture.until(IdeStage.READY) { if (client.probeCoordinator()) 1 else 0 }
            test()
        } finally {
            try {
                stopFixture()
            } finally {
                if (!process.waitFor(5, TimeUnit.SECONDS)) {
                    process.destroyForcibly()
                    check(process.waitFor(5, TimeUnit.SECONDS)) { "coordinator fixture still running" }
                }
            }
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

    private fun writeSetting(file: Path, scope: String, path: String) {
        Files.createDirectories(file.parent)
        val escaped = path.replace("&", "&amp;").replace("\"", "&quot;").replace("<", "&lt;")
        file.writeText("""
            <$scope>
              <component name="AdaCoordinatorSettings">
                <option name="coordinatorPath" value="$escaped" />
              </component>
            </$scope>
        """.trimIndent())
    }
}

@Remote("si.adanext.plugin.CoordinatorSettings", plugin = "si.adanext")
interface SettingsRef {
    fun setCoordinatorPath(path: String)
}

@Remote("si.adanext.plugin.CoordinatorConnection", plugin = "si.adanext")
interface ConnectionRef {
    fun `tooltip$adanext_jetbrains_plugin`(): String
}

@Remote("com.intellij.ide.impl.ProjectUtil")
interface ProjectOpener {
    fun openOrImport(path: String, projectToClose: Project?, forceOpenInNewFrame: Boolean): Project?
}
