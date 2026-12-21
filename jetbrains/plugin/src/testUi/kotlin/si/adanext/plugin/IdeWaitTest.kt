package si.adanext.plugin

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import si.adanext.client.RequestTimeout
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.CompletableFuture

class IdeWaitTest {
    @Test
    fun `a status timeout identifies the awaited status and the widget's tooltip`() {
        val failure = assertThrows(AssertionError::class.java) {
            waitFor().until(IdeStage.STARTING, 2, System.nanoTime(), tooltip = { "endpoint handshake timed out" }) { 0 }
        }
        assertEquals("Ada IDE stage=STARTING outcome=timeout request=0 observed=0 expected=2 launcher=false released=false tooltip=endpoint handshake timed out", failure.message)
    }

    @Test
    fun `the CI filter forwards a known timeout without accepting free text`() {
        val failure = assertThrows(AssertionError::class.java) {
            waitFor().until(IdeStage.STARTING, 2, System.nanoTime(), tooltip = { RequestTimeout().message!! }) { 0 }
        }
        val prefix = "Ada IDE stage=STARTING outcome=timeout request=0 observed=0 expected=2 launcher=false released=false tooltip="
        assertEquals(prefix + "adad did not answer in time", failure.message)
        val allowed = Regex(System.getProperty("adanext.ideDiagnosticPattern"))
        assertEquals(true, allowed.matches(failure.message!!))
        assertEquals(false, allowed.matches(prefix + "cannot open $dir"))
        assertEquals(false, allowed.matches(prefix + "Starting adad\nprivate details"))
    }

    @Test
    fun `tooltip lookup preserves interruption and cancellation`() {
        for (error in listOf(InterruptedException(), java.util.concurrent.CancellationException())) {
            assertThrows(error.javaClass) {
                waitFor().until(IdeStage.STARTING, deadline = System.nanoTime(), tooltip = { throw error }) { 0 }
            }
        }
    }

    @Test
    fun `a failed or private tooltip cannot hide the timeout or expose a path`() {
        fun message(tooltip: () -> String) = assertThrows(AssertionError::class.java) {
            waitFor().until(IdeStage.CONNECTED, deadline = System.nanoTime(), tooltip = tooltip) { 0 }
        }.message
        val prefix = "Ada IDE stage=CONNECTED outcome=timeout request=0 observed=0 expected=1 launcher=false released=false tooltip="
        assertEquals(prefix + "redacted", message { "cannot open $dir" })
        assertEquals(prefix + "unavailable", message { error("no driver") })
        assertEquals(prefix + "unavailable", message { throw AssertionError("no service") })
        assertEquals(prefix + "Starting adad", message { "Starting adad" })
        var reads = 0
        waitFor().until(IdeStage.CONNECTED, tooltip = { reads++; "Connected to adad" }) { 1 }
        assertEquals(0, reads)
    }

    @TempDir
    lateinit var dir: Path

    private fun waitFor(vararg opens: CompletableFuture<Boolean>) =
        IdeWait(dir.resolve("launcher.log"), dir.resolve("launcher.release")).also { wait -> opens.forEach(wait::track) }

    @Test
    fun `each request gets its own thirty seconds after release`() {
        val requests = listOf(CompletableFuture<Boolean>(), CompletableFuture<Boolean>())
        val wait = waitFor(*requests.toTypedArray())
        var index = 0
        wait.awaitRequests { seconds ->
            assertEquals(30L, seconds)
            requests[index++].complete(true)
            ideDeadline(seconds)
        }
        assertEquals(2, index)
    }

    @Test
    fun `a pending second request identifies its own deadline`() {
        val wait = waitFor(CompletableFuture.completedFuture(true), CompletableFuture())
        val failure = assertThrows(AssertionError::class.java) {
            wait.awaitRequests { System.nanoTime() }
        }
        assertEquals("Ada IDE stage=REQUESTS outcome=timeout request=2 observed=0 expected=1 launcher=false released=false", failure.message)
    }

    @Test
    fun `a release write failure does not expose its path`() {
        Files.createDirectory(dir.resolve("launcher.release"))
        val failure = assertThrows(AssertionError::class.java) { waitFor().releaseLauncher() }
        assertEquals("Ada IDE stage=RELEASE outcome=observation-failed request=0 observed=0 expected=1 launcher=false released=false", failure.message)
    }

    @Test
    fun `a failed second open wins over a pending first without exposing the exception`() {
        val wait = waitFor(CompletableFuture(), CompletableFuture.failedFuture(IllegalStateException("private details")))
        val failure = assertThrows(AssertionError::class.java) {
            wait.until(IdeStage.PROJECTS, 2) { error("should not poll the driver") }
        }
        assertEquals("Ada IDE stage=PROJECTS outcome=open-failed request=2 observed=0 expected=2 launcher=false released=false", failure.message)
    }

    @Test
    fun `a declined or cancelled open during polling is reported even if the labels match`() {
        for (outcome in listOf("declined", "cancelled")) {
            val first = CompletableFuture<Boolean>()
            val wait = waitFor(first, CompletableFuture.completedFuture(true))
            val failure = assertThrows(AssertionError::class.java) {
                wait.until(IdeStage.STARTING, 2) {
                    if (outcome == "declined") first.complete(false) else first.cancel(false)
                    2
                }
            }
            assertEquals("Ada IDE stage=STARTING outcome=open-$outcome request=1 observed=2 expected=2 launcher=false released=false", failure.message)
        }
    }

    @Test
    fun `the first failed open wins even when both fail between polls`() {
        val first = CompletableFuture<Boolean>()
        val second = CompletableFuture<Boolean>()
        val wait = waitFor(first, second)
        val failure = assertThrows(AssertionError::class.java) {
            wait.until(IdeStage.PROJECTS, 2) {
                second.completeExceptionally(IllegalStateException("private details"))
                first.complete(false)
                error("private observation")
            }
        }
        assertEquals("Ada IDE stage=PROJECTS outcome=open-failed request=2 observed=0 expected=2 launcher=false released=false", failure.message)
    }

    @Test
    fun `readiness tolerates a slow reply within its deadline`() {
        var probes = 0
        waitFor().until(IdeStage.READY) {
            if (++probes == 1) throw RequestTimeout()
            1
        }
        assertEquals(2, probes)
        val failure = assertThrows(AssertionError::class.java) {
            waitFor().until(IdeStage.READY, deadline = System.nanoTime()) { throw RequestTimeout() }
        }
        assertEquals("Ada IDE stage=READY outcome=timeout request=0 observed=0 expected=1 launcher=false released=false", failure.message)
    }

    @Test
    fun `an assertion during observation cannot leak driver details`() {
        val failure = assertThrows(AssertionError::class.java) {
            waitFor().until(IdeStage.STARTING) { throw AssertionError("private details") }
        }
        assertEquals("Ada IDE stage=STARTING outcome=observation-failed request=0 observed=0 expected=1 launcher=false released=false", failure.message)
    }

    @Test
    fun `a failed readiness check reports only the stage and safe counts`() {
        val failure = assertThrows(AssertionError::class.java) {
            waitFor().until(IdeStage.READY) { error("private details") }
        }
        assertEquals("Ada IDE stage=READY outcome=observation-failed request=0 observed=0 expected=1 launcher=false released=false", failure.message)
    }

    @Test
    fun `a widget timeout distinguishes a partial update after launch from a pending request`() {
        Files.createFile(dir.resolve("launcher.log"))
        Files.createFile(dir.resolve("launcher.release"))
        val wait = waitFor(CompletableFuture.completedFuture(true), CompletableFuture.completedFuture(true))
        val failure = assertThrows(AssertionError::class.java) {
            wait.until(IdeStage.CONNECTED, 2, deadline = System.nanoTime()) { 1 }
        }
        assertEquals("Ada IDE stage=CONNECTED outcome=timeout request=0 observed=1 expected=2 launcher=true released=true", failure.message)
    }
}
