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
import si.adanext.client.AdaClient
import si.adanext.client.coordinatorLocation
import si.adanext.client.endpoint
import si.adanext.client.findOrStart
import java.nio.file.Path
import java.util.concurrent.CancellationException
import java.util.concurrent.CompletableFuture
import java.util.concurrent.Executor

internal const val WIDGET_ID = "AdaCoordinator"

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
                }
            }
        },
    )

    internal val status: ConnectionStatus get() = connector.status

    internal fun tooltip(): String = connector.tooltip()

    internal fun connect(retryWhenBusy: Boolean = false): CompletableFuture<ConnectionStatus> = connector.connect(retryWhenBusy)
}

// One attempt at a time; the product mode is read first, so a remote role never probes or launches.
internal class Connector(
    executor: Executor,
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

    @Volatile
    private var failure: String? = null

    fun tooltip(): String = failure ?: status.tooltip

    fun connect(retryWhenBusy: Boolean = false): CompletableFuture<ConnectionStatus> = first.run(retryWhenBusy) {
        failure = null
        show(ConnectionStatus.CHECKING)
        val result = connectionResult({ error ->
            failure = error.message
            logger.warn("Ada could not connect to adad", error)
        }) {
            discover(local = isLocalMode(productMode()), probe = probe, binary = binary, start = start, report = ::show)
        }
        show(result)
        result
    }

    private fun show(next: ConnectionStatus) {
        status = next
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
        service<CoordinatorConnection>().connect()
    }
}
