package si.adanext.client

import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Assumptions.assumeTrue
import java.io.IOException
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.attribute.PosixFilePermissions
import java.security.MessageDigest
import java.util.HexFormat
import java.util.UUID
import java.util.concurrent.TimeUnit

internal class Fixture(private val scratch: Path) {
    // Keep Unix socket paths within sun_path even when the runner's temp path is long.
    val state: Path = scratch.resolve("s")
    val location = CoordinatorLocation(state.toString(), "jt-${UUID.randomUUID().toString().take(13)}")
    val endpoint = endpoint(location)
    val client = AdaClient(endpoint)
    private val bins = System.getenv("ADANEXT_JETBRAINS_BIN")

    init {
        if (endpoint.windows) Files.createDirectory(state)
        else Files.createDirectory(state, PosixFilePermissions.asFileAttribute(PosixFilePermissions.fromString("rwx------")))
    }

    private fun binary(name: String): String {
        assumeTrue(bins != null, "Run scripts/test-jetbrains.sh to build the local fixtures")
        return Path.of(bins!!, name + if (endpoint.windows) ".exe" else "").toString()
    }

    fun fake(mode: String): Peer {
        val peer = start(binary("fakeendpoint"), endpoint.address, state.resolve("adad.token").toString(), mode)
        try {
            peer.await("ready")
            return peer
        } catch (error: Throwable) {
            peer.close()
            throw error
        }
    }

    fun coordinator(replay: Boolean = false): Peer {
        val commands = if (replay) listOf("seed", "replay") else listOf("seed")
        for (command in commands) {
            start(binary("testseed"), command, state.toString()).use { seed ->
                assertTrue(seed.process.waitFor(20, TimeUnit.SECONDS), "testseed took too long")
                seed.waitForOutput()
                assertTrue(seed.process.exitValue() == 0, seed.output())
            }
        }
        val engine = binary("fakeengine")
        val sha = HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(Files.readAllBytes(Path.of(engine))))
        val peer = start(binary("adad"), "-state-dir", state.toString(), "-name", location.name,
            "-engine", engine, "-engine-sha256", sha)
        try {
            eventually { check(peer.process.isAlive) { peer.output() }; client.probeCoordinator() }
            return peer
        } catch (error: Throwable) {
            peer.close()
            throw error
        }
    }

    private fun start(vararg args: String): Peer {
        val process = ProcessBuilder(*args).redirectErrorStream(true).start()
        return Peer(process)
    }
}

internal class Peer(val process: Process) : AutoCloseable {
    private val log = StringBuffer()
    private val reader = Thread.ofVirtual().start {
        try {
            process.inputStream.bufferedReader().useLines { lines ->
                lines.forEach { log.append(it + "\n") }
            }
        } catch (_: IOException) {
            // Destroying the process may close its output pipe while it is being drained.
        }
    }

    fun output(): String = log.toString()

    fun waitForOutput() {
        reader.join(5000)
        check(!reader.isAlive) { "fixture output did not close" }
    }

    fun await(line: String) = eventually {
        check(process.isAlive) { output() }
        output().lineSequence().any { it == line }
    }

    override fun close() {
        process.destroy()
        if (!process.waitFor(2, TimeUnit.SECONDS)) {
            process.destroyForcibly()
            check(process.waitFor(5, TimeUnit.SECONDS)) { "fixture process did not exit" }
        }
        waitForOutput()
    }
}

internal fun eventually(message: () -> String = { "fixture condition did not become true" }, check: () -> Boolean) {
    val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(10)
    while (!check()) {
        check(System.nanoTime() < deadline, message)
        Thread.sleep(10)
    }
}
