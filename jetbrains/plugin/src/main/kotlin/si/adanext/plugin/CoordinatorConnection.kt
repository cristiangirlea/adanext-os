package si.adanext.plugin

import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.diagnostic.ControlFlowException
import com.intellij.openapi.project.Project
import com.intellij.openapi.project.ProjectManager
import com.intellij.openapi.startup.ProjectActivity
import com.intellij.openapi.util.SystemInfoRt
import com.intellij.openapi.wm.WindowManager
import com.intellij.platform.ide.productMode.IdeProductMode
import com.intellij.util.concurrency.AppExecutorUtil
import si.adanext.client.AdaClient
import si.adanext.client.coordinatorLocation
import si.adanext.client.endpoint
import si.adanext.client.findOrStart
import java.nio.file.Path
import java.util.concurrent.CancellationException

internal const val WIDGET_ID = "AdaCoordinator"

@Service(Service.Level.APP)
class CoordinatorConnection {
    private val first = FirstConnection(AppExecutorUtil.getAppExecutorService())

    @Volatile
    internal var status = ConnectionStatus.CHECKING
        private set

    @Volatile
    private var failure: String? = null

    internal fun tooltip(): String = failure ?: status.tooltip

    internal fun connect(retryWhenBusy: Boolean = false) {
        first.run(retryWhenBusy) {
            failure = null
            show(ConnectionStatus.CHECKING)
            val result = connectionResult({ failure = it }) {
                val env = System.getenv()
                val location by lazy { coordinatorLocation(env) }
                discover(
                    local = isLocalMode(IdeProductMode.getInstance().currentMode),
                    probe = { AdaClient(endpoint(location)).probeCoordinator() },
                    binary = {
                        resolveBinary(service<CoordinatorSettings>().coordinatorPath, env["ADANEXT_ADAD"], SystemInfoRt.isWindows)
                    },
                    start = { findOrStart(Path.of(it), location, env) },
                    report = ::show,
                )
            }
            show(result)
            result
        }
    }

    private fun show(next: ConnectionStatus) {
        status = next
        ApplicationManager.getApplication().invokeLater {
            val windows = WindowManager.getInstance()
            for (project in ProjectManager.getInstance().openProjects) {
                windows.getStatusBar(project)?.updateWidget(WIDGET_ID)
            }
        }
    }
}

internal inline fun connectionResult(reportFailure: (String?) -> Unit, connect: () -> ConnectionStatus): ConnectionStatus =
    try {
        connect()
    } catch (error: Throwable) {
        if (error is ControlFlowException || error is CancellationException) throw error
        if (error is InterruptedException) Thread.currentThread().interrupt()
        reportFailure(error.message)
        ConnectionStatus.FAILED
    }

class ConnectOnProjectOpen : ProjectActivity {
    override suspend fun execute(project: Project) {
        service<CoordinatorConnection>().connect()
    }
}
