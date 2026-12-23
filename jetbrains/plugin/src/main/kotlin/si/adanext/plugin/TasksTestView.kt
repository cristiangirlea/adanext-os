package si.adanext.plugin

import com.intellij.diff.contents.DocumentContent
import com.intellij.diff.contents.FileContent
import com.intellij.diff.requests.SimpleDiffRequest
import com.intellij.openapi.actionSystem.ActionManager
import com.intellij.openapi.actionSystem.ActionUiKind
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.actionSystem.ex.ActionUtil
import com.intellij.openapi.actionSystem.impl.SimpleDataContext
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.application.ModalityState
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.service
import com.intellij.openapi.editor.EditorFactory
import com.intellij.openapi.editor.EditorKind
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.popup.JBPopup
import com.intellij.openapi.wm.StatusBarWidget
import com.intellij.openapi.wm.WindowManager
import com.intellij.ui.ComponentUtil
import com.intellij.ui.speedSearch.ListWithFilter
import com.intellij.util.ui.UIUtil
import java.awt.ActiveEvent
import java.awt.EventQueue
import java.awt.Toolkit
import java.awt.Window
import java.awt.event.InputMethodEvent
import java.awt.event.MouseEvent
import java.text.AttributedString
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.TimeUnit
import javax.swing.JButton
import javax.swing.JLabel
import javax.swing.JList
import javax.swing.RootPaneContainer
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// What the IDE tests see of the actions: the open popup, a dialog's buttons and the notices.
// It exists only while the IDE runs in its own integration-test mode.
internal class TasksTestView {
    private class Shown(val title: String, val labels: List<String>, val popup: JBPopup, val list: JList<*>)

    @Volatile private var open: Shown? = null
    @Volatile private var roots = "[]"
    private val answers = ConcurrentLinkedQueue<String>()
    private val notices = ConcurrentLinkedQueue<String>()

    @Volatile var diffs: List<SimpleDiffRequest> = emptyList()

    // The IDE's open diff editors: their text and whether they take edits.
    fun diffEditors(): String = buildJsonArray {
        for (editor in EditorFactory.getInstance().allEditors) if (editor.editorKind == EditorKind.DIFF) {
            add(buildJsonObject {
                put("text", editor.document.text)
                put("viewer", editor.isViewer)
            })
        }
    }.toString()

    fun diffs(): String = buildJsonArray {
        for (request in diffs) add(buildJsonObject {
            put("title", request.title.orEmpty())
            put("names", buildJsonArray { request.contentTitles.forEach { add(it.orEmpty()) } })
            put("texts", buildJsonArray { request.contents.forEach { add((it as? DocumentContent)?.document?.text) } })
            // Whether a side is held in a file on disk rather than in memory.
            put("disk", buildJsonArray {
                request.contents.forEach { add(((it as? FileContent)?.file ?: (it as? DocumentContent)?.highlightFile)?.isInLocalFileSystem == true) }
            })
        })
    }.toString()

    fun shown(title: String, labels: List<String>, popup: JBPopup, list: JList<*>) {
        open = Shown(title, labels, popup, list)
    }

    // The content roots the folder popup was chosen from, before any was left out.
    fun sawRoots(seen: List<ProjectRoot>) {
        roots = buildJsonArray {
            seen.forEach { add(buildJsonObject { put("name", it.name); put("protocol", it.protocol); put("path", it.path) }) }
        }.toString()
    }

    fun roots(): String = roots

    // What each closed popup answered: its title, and the label chosen or nothing.
    fun answered(title: String, label: String?) {
        answers += buildJsonObject { put("title", title); put("label", label) }.toString()
    }

    fun answer(): String = answers.poll().orEmpty()

    fun told(message: String) {
        notices += message
    }

    fun popup(): String {
        val shown = open?.takeIf { it.popup.isVisible } ?: return ""
        return buildJsonObject {
            put("title", shown.title)
            put("labels", buildJsonArray { shown.labels.forEach { add(it) } })
            put("selected", shown.list.selectedIndex)
        }.toString()
    }

    fun choose(index: Int) {
        val shown = checkNotNull(open)
        open = null
        if (index >= 0) shown.list.selectedIndex = index
        shown.popup.closeOk(null)
    }

    // Text input for the open popup, as the system sends it: empty when a popup takes the focus on Linux.
    fun input(text: String, handled: Runnable) {
        val list = checkNotNull(open).list
        Toolkit.getDefaultToolkit().systemEventQueue.postEvent(Input(list, text))
        EventQueue.invokeLater(handled)
    }

    // It reaches the popup's filter even when another window has the focus.
    private class Input(private val list: JList<*>, text: String) :
        InputMethodEvent(list, INPUT_METHOD_TEXT_CHANGED, text.ifEmpty { null }?.let { AttributedString(it).iterator }, text.length, null, null), ActiveEvent {
        override fun dispatch() = checkNotNull(ComponentUtil.getParentOfType(ListWithFilter::class.java, list)).processInputMethodEvent(this)
    }

    fun dismiss() {
        val shown = checkNotNull(open)
        open = null
        shown.popup.cancel()
    }

    fun notice(): String = notices.poll().orEmpty()

    // The buttons of the open modal, its default one first.
    private fun buttons(): List<JButton> {
        val dialog = Window.getWindows().filterIsInstance<java.awt.Dialog>().firstOrNull { it.isVisible && it.isModal } ?: return emptyList()
        val pressed = (dialog as? RootPaneContainer)?.rootPane?.defaultButton
        return UIUtil.findComponentsOfType((dialog as RootPaneContainer).rootPane, JButton::class.java).sortedBy { it !== pressed }
    }

    fun dialog(): String = buildJsonArray { buttons().forEach { add(JsonPrimitive(it.text)) } }.toString()
    fun press(button: String) = buttons().single { it.text == button }.doClick()
}

// The driver reaches a public service with plain names.
@Service(Service.Level.PROJECT)
class AdaTasksTest(private val project: Project) {
    private val view get() = checkNotNull(project.service<AdaTasks>().test) { "only the IDE's test mode has this view" }

    // Runs a registered action for this project, whatever window has the focus.
    fun invoke(action: String) {
        view
        ApplicationManager.getApplication().invokeLater {
            val event = AnActionEvent.createEvent(SimpleDataContext.getProjectContext(project), null, "AdaTest", ActionUiKind.NONE, null)
            ActionUtil.performAction(checkNotNull(ActionManager.getInstance().getAction(action)), event)
        }
    }

    fun popup(): String = onEdt { view.popup() }
    fun choose(index: Int) = later { choose(index) }
    fun input(text: String) {
        val handled = CompletableFuture<Unit>()
        onEdt { view.input(text) { handled.complete(Unit) } }
        handled.get(10, TimeUnit.SECONDS)
    }

    fun dismiss() = later { dismiss() }
    fun notice(): String = view.notice()
    fun roots(): String = view.roots()
    fun answer(): String = view.answer()
    fun dialog(): String = onEdt { view.dialog() }
    fun press(button: String) = later { press(button) }
    fun diffs(): String = onEdt { view.diffs() }
    fun diffEditors(): String = onEdt { view.diffEditors() }
    fun status(): String {
        view
        return project.service<AdaTasks>().status?.text.orEmpty()
    }

    // The coordinator widget, as a click on it finds it.
    private fun widget() = checkNotNull(WindowManager.getInstance().getStatusBar(project)?.getWidget(WIDGET_ID)).getPresentation() as StatusBarWidget.TextPresentation
    fun widgetText(): String {
        view
        return onEdt { widget().getText() }
    }

    fun clickWidget() {
        view
        ApplicationManager.getApplication().invokeLater({
            checkNotNull(widget().getClickConsumer()).consume(MouseEvent(JLabel(), MouseEvent.MOUSE_CLICKED, 0, 0, 0, 0, 1, false))
        }, ModalityState.any())
    }

    private fun <T> onEdt(read: () -> T): T {
        var result: T? = null
        ApplicationManager.getApplication().invokeAndWait({ result = read() }, ModalityState.any())
        @Suppress("UNCHECKED_CAST")
        return result as T
    }

    private fun later(act: TasksTestView.() -> Unit) {
        val target = view
        ApplicationManager.getApplication().invokeLater({ target.act() }, ModalityState.any())
    }
}
