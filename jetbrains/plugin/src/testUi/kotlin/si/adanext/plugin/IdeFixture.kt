package si.adanext.plugin

import com.intellij.driver.client.Driver
import com.intellij.driver.client.Remote
import com.intellij.driver.client.service
import com.intellij.driver.sdk.ui.ui
import com.intellij.ide.starter.config.ConfigurationStorage
import com.intellij.ide.starter.config.splitMode
import com.intellij.ide.starter.di.di
import com.intellij.ide.starter.driver.driver.remoteDev.RemDevDriverRunner
import com.intellij.ide.starter.driver.engine.DriverRunner
import com.intellij.ide.starter.driver.engine.runIdeWithDriver
import com.intellij.ide.starter.ide.DefaultIdeDistributionFactory
import com.intellij.ide.starter.ide.IDERemDevTestContext
import com.intellij.ide.starter.ide.IDEStartConfig
import com.intellij.ide.starter.ide.IDETestContext
import com.intellij.ide.starter.ide.IdeInstaller
import com.intellij.ide.starter.ide.IdeProductProvider
import com.intellij.ide.starter.ide.InstalledIde
import com.intellij.ide.starter.models.IdeInfo
import com.intellij.ide.starter.models.TestCase
import com.intellij.ide.starter.models.VMOptions
import com.intellij.ide.starter.path.GlobalPaths
import com.intellij.ide.starter.plugins.PluginConfigurator
import com.intellij.ide.starter.project.ProjectInfoSpec
import com.intellij.ide.starter.runner.Starter
import java.nio.file.FileSystemException
import java.nio.file.Files
import java.nio.file.Path
import java.security.MessageDigest
import java.util.HexFormat
import java.util.concurrent.TimeUnit
import kotlin.io.path.exists
import kotlin.io.path.readText
import kotlin.io.path.writeText
import kotlin.time.Duration.Companion.minutes
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.io.TempDir
import org.kodein.di.DI
import org.kodein.di.bindSingleton
import si.adanext.client.AdaClient
import si.adanext.client.Call
import si.adanext.client.coordinatorLocation
import si.adanext.client.endpoint

// The IDE, coordinator and settings that the tests in a real IDE share.
abstract class IdeFixture {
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
    lateinit var temporary: Path

    // The folder's full name: Windows may give a short one, and the IDE looks a stored trust answer
    // up by the path it opens.
    protected val projects: Path by lazy { temporary.toRealPath() }

    protected val location = coordinatorLocation()
    protected val windows = System.getProperty("os.name").startsWith("Windows")
    protected val state = Path.of(location.stateDir)
    protected val client = AdaClient(endpoint(location))
    protected val launcherLog = Path.of(checkNotNull(System.getenv("ADANEXT_JETBRAINS_BIN"))).resolve("launcher.log")
    protected val release = launcherLog.resolveSibling("launcher.release")
    internal val fixture = IdeWait(launcherLog, release)

    protected fun launchIde(
        name: String, project: ProjectInfoSpec, setting: String? = null, split: Boolean = false,
        trusted: Boolean = true, test: Driver.() -> Unit,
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
                writeTrialTabShown(role.paths.configDir.resolve("options/other.xml"), ideHome)
            }
            // A stored answer: the IDE opens the project in its safe mode without asking.
            if (!trusted) writeUntrusted(context.paths.configDir.resolve("options/trusted-paths.xml"), context.resolvedProjectHome)
            context.apply {
                applyVMOptionsPatch {
                    withXmx(1024)
                    if (trusted) addSystemProperty("idea.trust.all.projects", true)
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

    internal fun Driver.assertStatus(stage: IdeStage, count: Int = 1, wait: IdeWait = fixture) {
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

    protected fun project(name: String): Path = Files.createDirectory(projects.resolve(name)).also {
        Files.createDirectory(it.resolve(".idea"))
    }

    protected fun binary(name: String): String = launcherLog.resolveSibling(
        name + if (windows) ".exe" else "",
    ).toString()

    protected fun stopFixture() {
        if (runCatching { client.probeCoordinator() }.getOrNull() == false) return
        client.call(Call("POST", "/v1/coordinator/stop", body = buildJsonObject { put("others", 0) }, idempotent = true, emptyOk = true))
        fixture.until(IdeStage.STOPPED) { if (runCatching { client.probeCoordinator() }.getOrNull() == false) 1 else 0 }
    }

    private lateinit var launch: ProcessBuilder
    private lateinit var coordinator: Process

    protected fun withCoordinator(requests: Path? = null, control: Path? = null, engine: Path? = null, test: () -> Unit) {
        launch = ProcessBuilder(binary("adad"), "-state-dir", location.stateDir, "-name", location.name,
            "-engine", engine?.toString() ?: checkNotNull(System.getenv("ADANEXT_ENGINE")),
            "-engine-sha256", engine?.let(::sha256) ?: checkNotNull(System.getenv("ADANEXT_ENGINE_SHA256")))
            .redirectOutput(ProcessBuilder.Redirect.DISCARD)
            .redirectError(ProcessBuilder.Redirect.INHERIT)
        if (requests != null) launch.environment()["ADANEXT_TEST_REQUEST_LOG"] = requests.toString()
        if (control != null) launch.environment()["ADANEXT_TEST_CONTROL"] = control.toString()
        coordinator = launch.start()
        try {
            fixture.until(IdeStage.READY) { if (client.probeCoordinator()) 1 else 0 }
            test()
        } finally {
            endCoordinator()
        }
    }

    // The same state behind a new process, as after a crash or an update.
    protected fun restartCoordinator() {
        endCoordinator()
        coordinator = launch.start()
        fixture.until(IdeStage.READY) { if (runCatching { client.probeCoordinator() }.getOrNull() == true) 1 else 0 }
    }

    private fun sha256(file: Path) = HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(Files.readAllBytes(file)))

    private fun endCoordinator() {
        try {
            stopFixture()
        } finally {
            if (!coordinator.waitFor(5, TimeUnit.SECONDS)) {
                coordinator.destroyForcibly()
                check(coordinator.waitFor(5, TimeUnit.SECONDS)) { "coordinator fixture still running" }
            }
        }
    }

    // adad reads the test control files on every request, and Windows refuses to delete a file
    // that is open: the delete is tried again until it goes through.
    protected fun deleteControl(file: Path) {
        val deadline = System.nanoTime() + 10_000_000_000
        while (true) {
            try {
                Files.deleteIfExists(file)
                return
            } catch (error: FileSystemException) {
                if (System.nanoTime() > deadline) throw error
                Thread.sleep(20)
            }
        }
    }

    protected fun run(name: String, vararg args: String) {
        val process = ProcessBuilder(binary(name), *args).inheritIO().start()
        check(process.waitFor(30, TimeUnit.SECONDS) && process.exitValue() == 0) { "$name failed" }
    }

    protected fun git(folder: Path, vararg args: String) {
        val process = ProcessBuilder("git", *args).directory(folder.toFile()).inheritIO().start()
        check(process.waitFor(30, TimeUnit.SECONDS) && process.exitValue() == 0) { "git ${args.toList()} failed" }
    }

    protected fun writeSetting(file: Path, scope: String, path: String) {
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

    // A new IDE opens a tab about its trial once, a web page that takes the focus as it loads and so
    // closes an open popup. The IDE's own record says it was shown.
    private fun writeTrialTabShown(file: Path, ideHome: Path) {
        check(!file.exists()) { "the IDE's properties are already written: $file" }
        val product = Json.parseToJsonElement(ideHome.resolve("product-info.json").readText()).jsonObject
        val version = product.getValue("version").jsonPrimitive.content.split('.').take(2).joinToString(".")
        val shown = "${product.getValue("productCode").jsonPrimitive.content}-$version"
        Files.createDirectories(file.parent)
        file.writeText("""
            <application>
              <component name="PropertyService"><![CDATA[{"keyToStringList": {"trial.active.editor.tab.shown.versions": ["$shown"]}}]]></component>
            </application>
        """.trimIndent())
    }

    private fun writeUntrusted(file: Path, project: Path) {
        Files.createDirectories(file.parent)
        file.writeText("""
            <application>
              <component name="Trusted.Paths">
                <option name="TRUSTED_PROJECT_PATHS">
                  <map><entry key="${project.toRealPath().toString().replace('\\', '/')}" value="false" /></map>
                </option>
              </component>
            </application>
        """.trimIndent())
    }
}

@Remote("si.adanext.plugin.CoordinatorConnection", plugin = "si.adanext")
interface ConnectionRef {
    fun `tooltip$adanext_jetbrains_plugin`(): String
}

internal fun await(failure: String, done: () -> Boolean) {
    val deadline = ideDeadline()
    while (!done()) {
        assertTrue(System.nanoTime() < deadline, failure)
        Thread.sleep(100)
    }
}
