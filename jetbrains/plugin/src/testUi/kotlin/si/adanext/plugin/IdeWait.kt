package si.adanext.plugin

import si.adanext.client.RequestTimeout
import java.nio.file.Files
import java.nio.file.Path
import java.util.concurrent.CancellationException
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference

internal enum class IdeStage(val label: String? = null) {
    PROJECTS, REQUESTS, LAUNCHER, RELEASE, READY, STOPPED, REMOTE_TOOLTIP,
    STARTING("Ada: Starting"), CONNECTED("Ada: Connected"), NOT_FOUND("Ada: Not found"), LOCAL_ONLY("Ada: Local only"),
}

internal fun ideDeadline(seconds: Long = 45) = System.nanoTime() + TimeUnit.SECONDS.toNanos(seconds)

internal class IdeWait(
    private val launcher: Path,
    private val release: Path,
) {
    private data class Failure(val outcome: String, val request: Int)
    private val firstFailure = AtomicReference<Failure>()
    private val opens = mutableListOf<CompletableFuture<Unit>>()

    fun track(open: CompletableFuture<Boolean>) {
        val request = opens.size + 1
        // Wait on the callback as well, so completion cannot race ahead of recording the failure.
        opens.add(open.handle { accepted, error ->
            val outcome = when {
                open.isCancelled -> "open-cancelled"
                error != null -> "open-failed"
                accepted != true -> "open-declined"
                else -> null
            }
            if (outcome != null) firstFailure.compareAndSet(null, Failure(outcome, request))
            Unit
        })
    }

    fun awaitRequests(deadline: (Long) -> Long = ::ideDeadline) {
        // Keep the original per-request budget while noticing failure of either request.
        opens.forEachIndexed { index, open ->
            until(IdeStage.REQUESTS, deadline = deadline(30), request = index + 1) { if (open.isDone) 1 else 0 }
        }
    }

    fun releaseLauncher() {
        until(IdeStage.RELEASE) {
            Files.writeString(release, "")
            1
        }
    }

    fun until(
        stage: IdeStage, expected: Int = 1, deadline: Long = ideDeadline(), request: Int = 0,
        tooltip: (() -> String)? = null, observe: () -> Int,
    ) {
        var observed = 0

        fun fail(outcome: String, failedRequest: Int = request): Nothing {
            val message = "Ada IDE stage=$stage outcome=$outcome request=$failedRequest observed=$observed expected=$expected " +
                "launcher=${Files.isRegularFile(launcher)} released=${Files.isRegularFile(release)}" +
                if (outcome == "timeout" && tooltip != null) " tooltip=${safeTooltip(tooltip)}" else ""
            // Driver can wrap failures and Gradle normally prints just their types and lines.
            System.err.println(message)
            throw AssertionError(message)
        }

        fun checkRequests() {
            firstFailure.get()?.let { fail(it.outcome, it.request) }
        }

        while (true) {
            checkRequests()
            observed = try {
                observe()
            } catch (interrupted: InterruptedException) {
                throw interrupted
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Throwable) {
                if (error !is Exception && error !is AssertionError) throw error
                checkRequests()
                if (stage != IdeStage.READY || error !is RequestTimeout) fail("observation-failed")
                0
            }
            checkRequests()
            if (observed == expected) return
            if (System.nanoTime() >= deadline) fail("timeout")
            Thread.sleep(100)
        }
    }

    // Exceptions can contain local paths. Only fixed widget messages belong in the CI log.
    private fun safeTooltip(read: () -> String): String = try {
        when (val text = read()) {
            "Looking for adad", "Connected to adad", "Starting adad",
            "Set Ada coordinator path in Settings to the absolute path of adad.",
            "Ada is unavailable in remote development.", "Ada could not connect to adad.",
            "endpoint handshake timed out", "endpoint authentication failed", "adad did not answer in time" -> text
            else -> "redacted"
        }
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (interrupted: InterruptedException) {
        throw interrupted
    } catch (_: Exception) {
        "unavailable"
    } catch (_: AssertionError) {
        "unavailable"
    }
}
