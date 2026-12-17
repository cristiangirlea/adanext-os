package si.adanext.client

import java.io.IOException
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.attribute.PosixFilePermissions
import java.util.concurrent.TimeUnit

private const val launchWaitMs = 75_000L
private const val servingWaitMs = 15_000L

internal data class LauncherExit(val code: Int, val at: Long)

fun findOrStart(binary: Path, location: CoordinatorLocation, env: Map<String, String> = System.getenv()) {
    val endpoint = endpoint(location)
    require(binary.isAbsolute && (!endpoint.windows || Regex("^[A-Za-z]:[/\\\\]").containsMatchIn(binary.toString()))) {
        "the coordinator binary must be an absolute path"
    }
    val stateDir = Path.of(endpoint.stateDir)
    val client = AdaClient(endpoint)
    findOrStart(stateDir, client::probeCoordinator, {
        val args = mutableListOf(binary.toString(), "-state-dir", endpoint.stateDir, "-name", location.name, "-detach")
        env["ADANEXT_ENGINE"]?.takeIf(String::isNotEmpty)?.let { args.addAll(listOf("-engine", it)) }
        env["ADANEXT_ENGINE_SHA256"]?.takeIf(String::isNotEmpty)?.let { args.addAll(listOf("-engine-sha256", it)) }
        if (endpoint.windows) Files.createDirectories(stateDir)
        else Files.createDirectories(stateDir, PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rwx------")))

        // On Windows OpenJDK sets CREATE_NO_WINDOW when its parent JVM has no console window,
        // as with the IDE's GUI launcher.
        // On every platform adad's -detach starts the serving process independently.
        val launcher = ProcessBuilder(args)
            .directory(stateDir.toFile())
            .redirectInput(ProcessBuilder.Redirect.from(Path.of(if (endpoint.windows) "NUL" else "/dev/null").toFile()))
            .redirectOutput(ProcessBuilder.Redirect.DISCARD)
            .redirectError(ProcessBuilder.Redirect.DISCARD)
            .start()
        val exited = launcher.onExit().thenApply { LauncherExit(it.exitValue(), clockMs()) }
        val readExit: () -> LauncherExit? = { exited.getNow(null) }
        readExit
    })
}

private fun clockMs(): Long = TimeUnit.NANOSECONDS.toMillis(System.nanoTime())

internal fun findOrStart(
    stateDir: Path,
    probe: (Long) -> Boolean,
    launch: () -> (() -> LauncherExit?),
    timeoutMs: Long = servingWaitMs,
    now: () -> Long = ::clockMs,
    sleep: (Long) -> Unit = Thread::sleep,
) {
    val probeTimeoutMs = minOf(handshakeTimeoutMs, timeoutMs)
    if (probe(probeTimeoutMs)) return
    val launchDeadline = now() + launchWaitMs
    val exit = launch()
    val log = "its start-up log is ${stateDir.resolve("startup.log")}"
    var last: RequestTimeout? = null
    while (true) {
        val ended = exit()?.takeIf { it.at <= launchDeadline }
        if (ended != null && ended.code != 0) {
            throw IOException("adad's launcher failed (exit code ${ended.code}); $log")
        }
        val deadline = ended?.let { it.at + timeoutMs } ?: launchDeadline
        val remaining = deadline - now()
        if (remaining <= 0) {
            if (ended == null) throw IOException("timed out waiting for adad's launcher to finish; $log")
            if (last != null) {
                throw IOException("timed out waiting for adad to start: the endpoint accepted connections but did not answer; $log", last)
            }
            throw IOException("timed out waiting for adad to start; $log")
        }
        try {
            if (probe(minOf(probeTimeoutMs, remaining))) return
        } catch (error: RequestTimeout) {
            last = error
        }
        sleep((deadline - now()).coerceIn(0L, 100L))
    }
}
