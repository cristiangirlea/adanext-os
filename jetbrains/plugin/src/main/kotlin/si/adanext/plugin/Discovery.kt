package si.adanext.plugin

import com.intellij.platform.runtime.product.ProductMode
import java.util.concurrent.CompletableFuture
import java.util.concurrent.Executor

internal enum class ConnectionStatus(val text: String, val tooltip: String) {
    CHECKING("Ada: Checking", "Looking for adad"),
    CONNECTED("Ada: Connected", "Connected to adad"),
    STARTING("Ada: Starting", "Starting adad"),
    NOT_FOUND("Ada: Not found", "Set Ada coordinator path in Settings to the absolute path of adad."),
    REMOTE("Ada: Local only", "Ada is unavailable in remote development."),
    FAILED("Ada: Connection failed", "Ada could not connect to adad."),
    LOST("Ada: Disconnected", "Ada lost its connection to adad."),
}

private val drivePath = Regex("^[A-Za-z]:[/\\\\]")

internal fun resolveBinary(setting: String?, environment: String?, windows: Boolean): String? {
    val value = setting?.takeIf(String::isNotEmpty) ?: environment ?: return null
    if ('\u0000' in value || value != value.trim()) return null
    return value.takeIf { if (windows) drivePath.containsMatchIn(it) else it.startsWith('/') }
}

internal fun isLocalMode(mode: ProductMode): Boolean = mode == ProductMode.MONOLITH

internal fun widgetOpened(status: ConnectionStatus, connect: () -> Unit) {
    // The thin client's status bar can be created without running the project startup activity.
    if (status == ConnectionStatus.CHECKING) connect()
}

internal fun projectOpened(status: ConnectionStatus, look: () -> Unit) {
    // The status widget may have connected just before: asking adad again would say nothing new.
    if (status != ConnectionStatus.CONNECTED) look()
}

internal fun widgetClick(status: ConnectionStatus, retry: () -> Unit, openSettings: () -> Unit) {
    if (status == ConnectionStatus.FAILED || status == ConnectionStatus.LOST) retry() else openSettings()
}

internal fun discover(
    local: Boolean,
    probe: () -> Boolean,
    binary: () -> String?,
    start: (String) -> Unit,
    report: (ConnectionStatus) -> Unit,
): ConnectionStatus {
    if (!local) return ConnectionStatus.REMOTE
    if (probe()) return ConnectionStatus.CONNECTED
    val executable = binary() ?: return ConnectionStatus.NOT_FOUND
    report(ConnectionStatus.STARTING)
    start(executable)
    return ConnectionStatus.CONNECTED
}

internal class FirstConnection(private val executor: Executor) {
    private var attempt: CompletableFuture<ConnectionStatus>? = null
    private var retryRequested = false

    // Replaces what the last attempt found; false while one runs, or before the first.
    @Synchronized
    fun settle(status: ConnectionStatus): Boolean {
        if (attempt?.isDone != true) return false
        attempt = CompletableFuture.completedFuture(status)
        return true
    }

    @Synchronized
    fun run(retryWhenBusy: Boolean = false, connect: () -> ConnectionStatus): CompletableFuture<ConnectionStatus> {
        val previous = attempt
        if (previous != null) {
            if (!previous.isDone) {
                retryRequested = retryRequested || retryWhenBusy
                return previous
            }
            if (!previous.isCompletedExceptionally && previous.getNow(null) == ConnectionStatus.CONNECTED) return previous
        }

        val future = CompletableFuture<ConnectionStatus>()
        attempt = future
        try {
            executor.execute {
                try {
                    do {
                        val status = connect()
                        val retry = synchronized(this) {
                            val again = retryRequested && status != ConnectionStatus.CONNECTED
                            retryRequested = false
                            if (!again) future.complete(status)
                            again
                        }
                    } while (retry)
                } catch (error: Throwable) {
                    synchronized(this) {
                        retryRequested = false
                        future.completeExceptionally(error)
                    }
                    throw error
                }
            }
        } catch (error: Throwable) {
            future.completeExceptionally(error)
            throw error
        }
        return future
    }
}
