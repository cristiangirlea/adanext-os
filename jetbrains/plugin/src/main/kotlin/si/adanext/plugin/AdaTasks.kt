package si.adanext.plugin

import com.intellij.ide.trustedProjects.TrustedProjects
import com.intellij.notification.NotificationGroupManager
import com.intellij.notification.NotificationType
import com.intellij.openapi.Disposable
import com.intellij.openapi.actionSystem.ActionUpdateThread
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.application.ReadAction
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.project.DumbAwareAction
import com.intellij.openapi.project.Project
import com.intellij.openapi.roots.ProjectRootManager
import com.intellij.openapi.ui.Messages
import com.intellij.openapi.ui.popup.JBPopupFactory
import com.intellij.openapi.ui.popup.JBPopupListener
import com.intellij.openapi.ui.popup.LightweightWindowEvent
import com.intellij.openapi.util.Disposer
import com.intellij.openapi.util.io.FileUtil
import com.intellij.openapi.wm.WindowManager
import com.intellij.ui.ColoredListCellRenderer
import com.intellij.ui.SimpleTextAttributes
import com.intellij.util.concurrency.AppExecutorUtil
import com.intellij.util.ui.UIUtil
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import si.adanext.client.AdaClient
import si.adanext.client.Caller
import si.adanext.client.Dispatcher
import si.adanext.client.coordinatorLocation
import si.adanext.client.endpoint
import java.awt.EventQueue
import java.awt.event.InputMethodEvent
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import javax.swing.JList

internal const val NOTIFICATIONS = "Ada"
private const val POLL_SECONDS = 5L

/** The project's actions and the task its status bar follows, through a dispatcher of their own. */
@Service(Service.Level.PROJECT)
internal class AdaTasks(private val project: Project) : ActionHost, PanelTasks, Disposable {
    @Volatile private var disposed = false
    @Volatile var status: TaskStatus? = null
        private set

    private val pushes = ConcurrentHashMap<String, (JsonObject) -> Unit>()
    private val subscriptions = AtomicInteger()
    private val caller = object : Caller {
        override val id = UUID.randomUUID().toString()
        override fun alive() = !disposed
        override fun push(subId: String, message: JsonObject) {
            service<CoordinatorConnection>().streamed(message)
            pushes[subId]?.invoke(message)
        }
    }
    private val dispatcher = lazy { Dispatcher(AdaClient(endpoint(coordinatorLocation(System.getenv())))) }

    private val follower = Follower(
        read = { send("getTask", JsonPrimitive(it)) },
        subscribe = { attempt, push ->
            val id = "follow-${subscriptions.incrementAndGet()}"
            pushes[id] = push
            val opened = send("subscribe", JsonPrimitive(id), JsonPrimitive(attempt)).accepted
            val close = {
                pushes.remove(id)
                if (opened) send("unsubscribe", JsonPrimitive(id))
            }
            close
        },
        show = {
            status = it
            ApplicationManager.getApplication().invokeLater({
                WindowManager.getInstance().getStatusBar(project)?.updateWidget(WIDGET_ID)
            }, project.disposed)
        },
        executor = AppExecutorUtil.createBoundedApplicationPoolExecutor("Ada followed task", 1),
        later = { run ->
            val timer = AppExecutorUtil.getAppScheduledExecutorService().schedule(run, POLL_SECONDS, TimeUnit.SECONDS)
            val cancel = { timer.cancel(false); Unit }
            cancel
        },
    )
    internal val test = if (isTestMode(System.getProperty("idea.is.integration.test"))) TasksTestView() else null

    // Only the first call of a user's action may start adad. Its later calls and the followed task's
    // reads never do: they would undo a stop the user asked for meanwhile.
    private inner class UserAction : ActionHost by this@AdaTasks {
        private val connecting = lazy { service<CoordinatorConnection>().reach() }

        override fun call(method: String, vararg args: JsonElement): JsonObject {
            if (!disposed) runCatching { connecting.value.join() }
            return this@AdaTasks.call(method, *args)
        }
    }

    fun run(action: AdaTasks.(ActionHost) -> Unit) = AppExecutorUtil.getAppExecutorService().execute {
        if (!disposed) action(UserAction())
    }

    override fun call(method: String, vararg args: JsonElement): JsonObject {
        val connection = service<CoordinatorConnection>()
        if (connection.status == ConnectionStatus.REMOTE) return unreachable(connection.tooltip())
        val answer = send(method, *args)
        // The connection's words say what the user can do about it.
        return if (reached(method, answer) == false && connection.status != ConnectionStatus.CONNECTED) unreachable(connection.tooltip()) else answer
    }

    private fun send(method: String, vararg args: JsonElement): JsonObject = try {
        if (disposed) unreachable("the project is closed")
        else service<CoordinatorConnection>().call(method) {
            dispatcher.value.handle(caller, JsonPrimitive(method), JsonArray(args.toList()))
        }
    } catch (error: Exception) {
        unreachable(error.message ?: "adad is not reachable")
    }

    private fun unreachable(message: String) = buildJsonObject {
        put("ok", false)
        put("error", buildJsonObject {
            put("code", "coordinator_unreachable")
            put("status", 0)
            put("message", message)
        })
    }

    override fun follow(taskId: String) = follower.follow(taskId)
    override fun refresh() = follower.refresh()
    val followed: String? get() = follower.followed

    fun showChanges(host: ActionHost) = showChanges(host, ChangesView(project, { followed }, test), AppExecutorUtil.getAppExecutorService())

    override fun trusted() = TrustedProjects.isProjectTrusted(project)

    // The dispatcher's folder chooser, the only way a path enters.
    fun chooseFolder(): String? {
        val roots = ReadAction.compute<List<ProjectRoot>, RuntimeException> {
            ProjectRootManager.getInstance(project).contentRoots.map { ProjectRoot(it.name, it.fileSystem.protocol, it.path) }
        }
        test?.sawRoots(roots)
        return chooseRoot(this, roots)?.let(FileUtil::toSystemDependentName)
    }

    override fun <T : Any> pick(title: String, items: List<PickItem<T>>, active: Int?): T? =
        answerOnEdt(ApplicationManager.getApplication()::invokeLater, null) { answer ->
            if (disposed) {
                answer.complete(null)
                return@answerOnEdt
            }
            val popup = JBPopupFactory.getInstance().createPopupChooserBuilder(items)
                .setTitle(title)
                .setRenderer(Row())
                .setNamerForFiltering { it.label }
                .setAutoSelectIfEmpty(false)
                .setItemChosenCallback {}
                .apply { if (active != null) setSelectedValue(items[active], true) }
                .createPopup()
            val list = checkNotNull(UIUtil.findComponentOfType(popup.content, JList::class.java))
            // On Linux an opened popup is sent an empty text input. The IDE's filter takes it for typing and
            // selects the first row, which Enter would then answer.
            if (active == null) list.addListSelectionListener {
                if ((EventQueue.getCurrentEvent() as? InputMethodEvent)?.let { it.text == null } == true) list.clearSelection()
            }
            popup.addListener(object : JBPopupListener {
                override fun onClosed(event: LightweightWindowEvent) {
                    val chosen = if (event.isOk) items.find { it === list.selectedValue } else null
                    test?.answered(title, chosen?.label)
                    answer.complete(chosen?.value)
                }
            })
            Disposer.register(this, popup)
            // Closed by its project instead, it tells no listener.
            Disposer.register(popup) { ApplicationManager.getApplication().invokeLater { answer.complete(null) } }
            popup.showCenteredInCurrentWindow(project)
            test?.shown(title, items.map { it.label }, popup, list)
        }

    // Rows are text runs, never HTML: an objective is an agent's or another user's text.
    private class Row<T> : ColoredListCellRenderer<PickItem<T>>() {
        override fun customizeCellRenderer(list: JList<out PickItem<T>>, item: PickItem<T>, index: Int, selected: Boolean, focus: Boolean) {
            append(item.label)
            item.detail?.let { append("  $it", SimpleTextAttributes.GRAYED_ATTRIBUTES) }
        }
    }

    override fun confirm(message: String, button: String): Boolean =
        answerOnEdt(ApplicationManager.getApplication()::invokeLater, false) { answer ->
            // Cancel is the default button, so Enter starts nothing.
            answer.complete(!disposed && Messages.showDialog(project, dialogHtml(message), "Ada", arrayOf(button, "Cancel"), 1, Messages.getWarningIcon()) == 0)
        }

    override fun info(message: String) = notify(message, NotificationType.INFORMATION)
    override fun error(message: String) = notify(message, NotificationType.ERROR)

    // A notification renders HTML, and the message may carry an agent's text.
    private fun notify(message: String, type: NotificationType) {
        test?.told(message)
        NotificationGroupManager.getInstance().getNotificationGroup(NOTIFICATIONS)
            .createNotification(noticeContent(message), type).notify(project)
    }

    override fun dispose() {
        disposed = true
        follower.close()
        AppExecutorUtil.getAppExecutorService().execute { if (dispatcher.isInitialized()) dispatcher.value.close() }
    }
}

internal abstract class AdaAction(private val action: AdaTasks.(ActionHost) -> Unit) : DumbAwareAction() {
    override fun getActionUpdateThread() = ActionUpdateThread.BGT

    override fun update(event: AnActionEvent) {
        event.presentation.isEnabled = event.project != null
    }

    override fun actionPerformed(event: AnActionEvent) {
        event.project?.service<AdaTasks>()?.run(action)
    }
}

internal class StartTaskAction : AdaAction({ startTask(it) })
internal class CancelTaskAction : AdaAction({ cancelTask(it) })
internal class FollowTaskAction : AdaAction({ followTask(it) })
internal class ShowChangesAction : AdaAction({ showChanges(it) })
