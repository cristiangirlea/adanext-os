package si.adanext.plugin

import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.diagnostic.ControlFlowException
import com.intellij.openapi.diagnostic.Logger
import com.intellij.openapi.project.Project
import com.intellij.openapi.project.ProjectManager
import com.intellij.openapi.startup.ProjectActivity
import com.intellij.openapi.util.SystemInfoRt
import com.intellij.openapi.wm.WindowManager
import com.intellij.platform.ide.productMode.IdeProductMode
import com.intellij.platform.runtime.product.ProductMode
import com.intellij.util.concurrency.AppExecutorUtil
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull
import si.adanext.client.AdaClient
import si.adanext.client.coordinatorLocation
import si.adanext.client.endpoint
import si.adanext.client.findOrStart
import java.nio.file.Path
import java.util.concurrent.CancellationException
import java.util.concurrent.CompletableFuture
import java.util.concurrent.Executor

internal const val WIDGET_ID = "AdaCoordinator"
internal const val NOT_RUNNING =
    "adad is not running. Start Ada, or set Ada coordinator path in Settings to the absolute path of adad."

@Service(Service.Level.APP)
class CoordinatorConnection {
    private val connector = Connector(
        AppExecutorUtil.getAppExecutorService(),
        { IdeProductMode.getInstance().currentMode },
        probe = { AdaClient(endpoint(coordinatorLocation(System.getenv()))).probeCoordinator() },
        binary = { resolveBinary(service<CoordinatorSettings>().coordinatorPath, System.getenv("ADANEXT_ADAD"), SystemInfoRt.isWindows) },
        start = { findOrStart(Path.of(it), coordinatorLocation(System.getenv())) },
        refresh = {
            ApplicationManager.getApplication().invokeLater {
                val windows = WindowManager.getInstance()
                for (project in ProjectManager.getInstance().openProjects) {
                    windows.getStatusBar(project)?.updateWidget(WIDGET_ID)
                    project.getServiceIfCreated(AdaPanels::class.java)?.connectionChanged()
                }
            }
        },
    )

    internal val status: ConnectionStatus get() = connector.status

    internal fun tooltip(): String = connector.tooltip()

    internal fun connect(retryWhenBusy: Boolean = false): CompletableFuture<ConnectionStatus> = connector.connect(retryWhenBusy)
    internal fun look(): CompletableFuture<ConnectionStatus> = connector.look()
    internal fun reach(): CompletableFuture<ConnectionStatus> = connector.reach()

    // A call to adad: its answer, or that none came, also says whether the connection still holds.
    internal fun call(method: String?, send: () -> JsonObject): JsonObject {
        val asked = connector.changes
        return send().also { answer -> reached(method, answer)?.let { connector.heard(it, asked) } }
    }

    // What an event stream says of the connection as it opens, drops and retries.
    internal fun streamed(message: JsonObject) {
        reached(message)?.let { connector.heard(it, connector.changes) }
    }
}

// These the dispatcher answers itself.
private val localMethods = setOf("subscribe", "unsubscribe", "chooseFolder")

// Whether an answer shows adad reached or gone; null when it says neither.
internal fun reached(method: String?, answer: JsonObject): Boolean? {
    val error = answer.child("error")
    return when {
        answer.accepted -> true.takeIf { method !in localMethods }
        ((error?.get("status") as? JsonPrimitive)?.intOrNull ?: 0) > 0 -> true
        error?.string("code") == "coordinator_unreachable" -> false
        else -> null
    }
}

internal fun reached(message: JsonObject): Boolean? = when {
    message.string("type") != "status" -> null
    message.string("status") == "connected" -> true
    message.string("status") == "unreachable" && message.string("code") == "coordinator_unreachable" -> false
    else -> null
}

// One attempt at a time; the product mode is read first, so a remote role never probes or launches.
internal class Connector(
    private val executor: Executor,
    private val productMode: () -> ProductMode,
    private val probe: () -> Boolean,
    private val binary: () -> String?,
    private val start: (String) -> Unit,
    private val refresh: () -> Unit,
    private val logger: Logger = Logger.getInstance(CoordinatorConnection::class.java),
) {
    private val first = FirstConnection(executor)

    @Volatile
    var status = ConnectionStatus.CHECKING
        private set

    // Counts the status changes, so a call that overlapped one can tell.
    @Volatile
    var changes = 0
        private set

    @Volatile
    private var failure: String? = null

    @Volatile
    private var connected = false

    fun tooltip(): String = failure ?: status.tooltip

    fun connect(retryWhenBusy: Boolean = false): CompletableFuture<ConnectionStatus> = first.run(retryWhenBusy) {
        failure = null
        show(ConnectionStatus.CHECKING)
        var result = connectionResult({ error ->
            failure = error.message
            logger.warn("Ada could not connect to adad", error)
        }) {
            discover(local = isLocalMode(productMode()), probe = probe, binary = binary, start = start, report = ::show)
        }
        connected = connected || result == ConnectionStatus.CONNECTED
        // Without a binary to start, a click must still look for an adad started elsewhere.
        if (result == ConnectionStatus.NOT_FOUND && connected) {
            failure = NOT_RUNNING
            result = ConnectionStatus.LOST
        }
        show(result)
        result
    }

    // As the panel or another project opens: once there was a connection it only looks for adad, since
    // starting it again would undo a stop the user asked for.
    fun look(): CompletableFuture<ConnectionStatus> {
        if (!connected || status == ConnectionStatus.CHECKING || status == ConnectionStatus.STARTING) return connect()
        return CompletableFuture.supplyAsync({
            val asked = changes
            heard(try { probe() } catch (_: Exception) { false }, asked)
            status
        }, executor)
    }

    // For the user's own action: it starts an adad that is gone.
    fun reach(): CompletableFuture<ConnectionStatus> =
        if (!connected) connect()
        else look().thenCompose { if (it == ConnectionStatus.CONNECTED) CompletableFuture.completedFuture(it) else connect() }

    // Takes note that adad was reached or not, by a call made when [changes] was [asked].
    @Synchronized
    fun heard(reached: Boolean, asked: Int) {
        val next = if (reached) ConnectionStatus.CONNECTED else ConnectionStatus.LOST
        if (asked != changes || status == next || !reached && status != ConnectionStatus.CONNECTED) return
        if (!first.settle(next)) return
        connected = true
        failure = null
        show(next)
    }

    @Synchronized
    private fun show(next: ConnectionStatus) {
        status = next
        changes++
        refresh()
    }
}

internal inline fun connectionResult(reportFailure: (Throwable) -> Unit, connect: () -> ConnectionStatus): ConnectionStatus =
    try {
        connect()
    } catch (error: Throwable) {
        if (error is ControlFlowException || error is CancellationException) throw error
        if (error is InterruptedException) Thread.currentThread().interrupt()
        reportFailure(error)
        ConnectionStatus.FAILED
    }

class ConnectOnProjectOpen : ProjectActivity {
    override suspend fun execute(project: Project) {
        val connection = service<CoordinatorConnection>()
        projectOpened(connection.status) { connection.look() }
    }
}
