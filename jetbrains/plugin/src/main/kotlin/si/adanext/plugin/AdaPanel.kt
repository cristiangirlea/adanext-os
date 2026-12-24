package si.adanext.plugin

import com.intellij.ide.trustedProjects.TrustedProjects
import com.intellij.openapi.Disposable
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.project.DumbAware
import com.intellij.openapi.project.Project
import com.intellij.openapi.project.ProjectManager
import com.intellij.openapi.util.Disposer
import com.intellij.openapi.wm.ToolWindow
import com.intellij.openapi.wm.ToolWindowFactory
import com.intellij.openapi.wm.ToolWindowManager
import com.intellij.ui.components.ActionLink
import com.intellij.ui.components.JBLabel
import com.intellij.ui.content.ContentFactory
import com.intellij.ui.jcef.JBCefApp
import com.intellij.util.concurrency.AppExecutorUtil
import com.intellij.util.ui.JBUI
import com.intellij.util.ui.UIUtil
import kotlinx.serialization.json.Json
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
import java.awt.BorderLayout
import java.awt.GridBagLayout
import java.security.SecureRandom
import java.util.Base64
import java.util.UUID
import java.util.concurrent.CopyOnWriteArrayList
import javax.swing.JComponent
import javax.swing.JPanel

internal const val TOOL_WINDOW_ID = "Ada"
private const val BUNDLE = "/adanext-ui"
private const val TRY_AGAIN = "Try again"
internal const val NO_BROWSER =
    "Ada's panel needs the IDE's embedded browser, which is not available here."

class AdaToolWindowFactory : ToolWindowFactory, DumbAware {
    override fun createToolWindowContent(project: Project, toolWindow: ToolWindow) =
        project.service<AdaPanels>().open(toolWindow, probe = null)
}

/** The project's panel. Removing its content or closing the project ends the page and its streams. */
@Service(Service.Level.PROJECT)
class AdaPanels(private val project: Project) {
    private val panels = CopyOnWriteArrayList<AdaPanel>()
    @Volatile private var probed: AdaPanel? = null
    // How far ahead of the real clock the panels' folder choices are read; 0 outside the IDE tests.
    @Volatile private var clockAhead = 0L

    internal fun open(toolWindow: ToolWindow, probe: String?) {
        val panel = AdaPanel(project, probe) { System.currentTimeMillis() + clockAhead }
        val content = ContentFactory.getInstance().createContent(panel.component, null, false)
        content.isCloseable = false
        content.setDisposer(panel)
        panels += panel
        Disposer.register(panel) { panels -= panel }
        toolWindow.contentManager.addContent(content)
        probed = panel.takeIf { probe != null }
        panel.connect()
    }

    internal fun connectionChanged() = panels.forEach(AdaPanel::connectionChanged)

    // The IDE tests' view of the page: a script of theirs that runs before the page's own, and what
    // it posts back. The IDE's own test mode is the only one that has it.
    fun openForTest(probe: String) = onEdt {
        val toolWindow = checkNotNull(ToolWindowManager.getInstance(project).getToolWindow(TOOL_WINDOW_ID))
        toolWindow.show()
        toolWindow.contentManager.removeAllContents(true)
        open(toolWindow, probe)
    }

    fun closeForTest() = onEdt {
        checkNotNull(ToolWindowManager.getInstance(project).getToolWindow(TOOL_WINDOW_ID)).contentManager.removeAllContents(true)
    }

    // Ages every folder chosen in this project's panels by [millis].
    fun ageFoldersForTest(millis: Long) {
        requireTestMode()
        clockAhead += millis
    }

    // Later, not now: closing the project disposes this service.
    fun closeProjectForTest() {
        requireTestMode()
        ApplicationManager.getApplication().invokeLater { ProjectManager.getInstance().closeAndDispose(project) }
    }

    fun postForTest(json: String) {
        requireTestMode()
        checkNotNull(probed).post(json)
    }

    fun repliesForTest(): String {
        requireTestMode()
        return checkNotNull(probed).replies()
    }

    // What the panel says of the connection, empty over a page that has it.
    fun noteForTest(): String {
        var text = ""
        onEdt { text = checkNotNull(probed).note() }
        return text
    }

    fun tryAgainForTest() = onEdt { checkNotNull(probed).tryAgain() }

    private fun onEdt(run: () -> Unit) {
        requireTestMode()
        ApplicationManager.getApplication().invokeAndWait(run)
    }

    private fun requireTestMode() = check(isTestMode(System.getProperty("idea.is.integration.test"))) { "only the IDE's test mode has this view" }
}

internal fun isTestMode(property: String?) = property == "true"

// What the tool window shows once a connection attempt ends: the page, or a note with "Try again"
// where another attempt could help; null when the panel was closed meanwhile.
internal sealed interface PanelView {
    data object Page : PanelView
    data class Note(val text: String, val retry: Boolean) : PanelView
}

internal fun panelView(disposed: Boolean, status: ConnectionStatus?, tooltip: () -> String, browser: () -> Boolean): PanelView? = when {
    disposed -> null
    status != ConnectionStatus.CONNECTED -> PanelView.Note(tooltip(), retry = status != ConnectionStatus.REMOTE)
    !browser() -> PanelView.Note(NO_BROWSER, retry = false)
    else -> PanelView.Page
}

// The bar over a loaded page whose connection is gone.
internal fun panelBar(status: ConnectionStatus, tooltip: () -> String): PanelView.Note? = when (status) {
    ConnectionStatus.CONNECTED -> null
    ConnectionStatus.CHECKING, ConnectionStatus.STARTING -> PanelView.Note(tooltip(), retry = false)
    else -> PanelView.Note(tooltip(), retry = true)
}

internal class AdaPanel(private val project: Project, private val probe: String?, private val now: () -> Long) : Disposable.Parent {
    val component = JPanel(BorderLayout())
    @Volatile private var disposed = false
    private var browser: PanelBrowser? = null
    private var bar: JComponent? = null
    // A note stands in the page's place, and another attempt could end it.
    private var waiting = false
    private val replies = mutableListOf<JsonObject>()

    fun connect(again: Boolean = false) {
        val connection = service<CoordinatorConnection>()
        waiting = false
        show(message(ConnectionStatus.CHECKING.tooltip))
        (if (again) connection.connect(retryWhenBusy = true) else connection.look()).whenComplete { status, _ ->
            ApplicationManager.getApplication().invokeLater {
                when (val view = panelView(disposed, status, connection::tooltip, JBCefApp::isSupported)) {
                    null -> {}
                    is PanelView.Note -> {
                        show(message(view.text, view.retry))
                        waiting = view.retry
                        // It may be connected again already.
                        connectionChanged()
                    }
                    PanelView.Page -> load()
                }
            }
        }
    }

    private fun load() {
        lateinit var opened: PanelBrowser
        val connection = service<CoordinatorConnection>()
        val caller = object : Caller {
            override val id = UUID.randomUUID().toString()
            override fun alive() = !disposed
            override fun push(subId: String, message: JsonObject) {
                connection.streamed(message)
                opened.post(buildJsonObject {
                    put("type", "event")
                    put("subId", subId)
                    put("message", message)
                }.toString())
            }
        }
        val tasks = project.service<AdaTasks>()
        val dispatcher = Dispatcher(
            AdaClient(endpoint(coordinatorLocation(System.getenv()))),
            chooseFolder = { _, _ -> tasks.chooseFolder() },
            now = now,
        )
        val session = PanelSession(
            calls = object : PanelCalls {
                override fun handle(method: JsonElement?, args: JsonElement?) =
                    connection.call((method as? JsonPrimitive)?.content) { dispatcher.handle(caller, method, args) }
                override fun drop() = dispatcher.drop(caller.id)
                override fun close() = dispatcher.close()
            },
            tasks = tasks,
            trusted = { TrustedProjects.isProjectTrusted(project) },
            post = { opened.post(it.toString()) },
            streams = AppExecutorUtil.createBoundedApplicationPoolExecutor("Ada panel streams", 1),
            requests = AppExecutorUtil.createBoundedApplicationPoolExecutor("Ada panel requests", 8),
            closing = AppExecutorUtil.getAppExecutorService(),
        )
        val random = SecureRandom()
        val page = PanelPage(
            file = { path -> javaClass.getResourceAsStream("$BUNDLE/$path")?.use { it.readBytes() } },
            nonce = { Base64.getEncoder().encodeToString(ByteArray(18).also(random::nextBytes)) },
            probe = probe,
        )
        opened = PanelBrowser(
            page,
            receive = { text -> if (!probeReply(text)) session.receive(text) },
            refused = { if (probe != null) synchronized(replies) { replies += buildJsonObject { put("kind", "download") } } },
        )
        // The last registered goes first: the session ends before its browser.
        Disposer.register(this, opened)
        Disposer.register(this) { session.close() }
        browser = opened
        show(opened.component)
        opened.load()
        connectionChanged()
    }

    // On the event thread.
    fun connectionChanged() {
        if (disposed) return
        val connection = service<CoordinatorConnection>()
        val status = connection.status
        if (browser == null) {
            if (waiting && status == ConnectionStatus.CONNECTED) connect()
            return
        }
        bar?.let(component::remove)
        bar = panelBar(status, connection::tooltip)?.let { note ->
            // In a narrow tool window the text is cut short, never the link.
            JPanel(BorderLayout(JBUI.scale(8), 0)).apply {
                border = JBUI.Borders.empty(4, 12)
                add(JBLabel(note.text).apply { toolTipText = tooltipHtml(note.text) }, BorderLayout.CENTER)
                if (note.retry) add(ActionLink(TRY_AGAIN) { connection.connect(retryWhenBusy = true) }, BorderLayout.EAST)
            }.also { component.add(it, BorderLayout.NORTH) }
        }
        component.revalidate()
        component.repaint()
    }

    fun note(): String = UIUtil.findComponentOfType(component, JBLabel::class.java)?.text.orEmpty()
    fun tryAgain() = checkNotNull(UIUtil.findComponentOfType(component, ActionLink::class.java)) { "no \"$TRY_AGAIN\"" }.doClick()

    private fun probeReply(text: String): Boolean {
        if (probe == null) return false
        val reply = runCatching { Json.parseToJsonElement(text) }.getOrNull() as? JsonObject ?: return false
        if (reply["type"] != JsonPrimitive("probe")) return false
        synchronized(replies) { replies += reply }
        return true
    }

    fun replies(): String = synchronized(replies) { replies.joinToString(",", "[", "]") }
    fun post(json: String) = checkNotNull(browser) { "the panel shows no page" }.post(json)

    private fun show(content: JComponent) {
        component.removeAll()
        component.add(content, BorderLayout.CENTER)
        component.revalidate()
        component.repaint()
    }

    private fun message(text: String, retry: Boolean = false): JComponent = JPanel(GridBagLayout()).apply {
        border = JBUI.Borders.empty(12)
        val constraints = java.awt.GridBagConstraints().apply { gridx = 0 }
        add(JBLabel(text).apply { setAllowAutoWrapping(true) }, constraints)
        if (retry) add(ActionLink(TRY_AGAIN) { connect(again = true) }, constraints)
    }

    // Children go first, so the caller must be gone before them.
    override fun beforeTreeDispose() {
        disposed = true
    }

    override fun dispose() {}
}
