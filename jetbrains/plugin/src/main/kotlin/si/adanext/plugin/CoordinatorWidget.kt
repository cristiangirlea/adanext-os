package si.adanext.plugin

import com.intellij.openapi.components.service
import com.intellij.openapi.options.ShowSettingsUtil
import com.intellij.openapi.project.Project
import com.intellij.openapi.wm.StatusBarWidget
import com.intellij.openapi.wm.StatusBarWidgetFactory
import com.intellij.openapi.wm.ToolWindowManager
import com.intellij.util.Consumer
import java.awt.Component
import java.awt.event.MouseEvent

class CoordinatorWidgetFactory : StatusBarWidgetFactory {
    override fun getId() = WIDGET_ID
    override fun getDisplayName() = "Ada"
    override fun createWidget(project: Project): StatusBarWidget = CoordinatorWidget(project)
}

private class CoordinatorWidget(private val project: Project) : StatusBarWidget, StatusBarWidget.TextPresentation {
    private val connection = service<CoordinatorConnection>().also { widgetOpened(it.status) { it.connect() } }

    override fun ID() = WIDGET_ID
    override fun getPresentation() = this
    // The followed task, once there is one; a lost connection shows first.
    private fun task() = project.service<AdaTasks>().status.takeIf { connection.status == ConnectionStatus.CONNECTED }
    override fun getText() = task()?.text ?: connection.status.text
    // A tooltip may render HTML, and the task's title is an agent's text.
    override fun getTooltipText() = task()?.let { tooltipHtml(it.tooltip) } ?: connection.tooltip()
    override fun getAlignment() = Component.CENTER_ALIGNMENT
    override fun getClickConsumer(): Consumer<MouseEvent> = Consumer {
        if (task() != null) ToolWindowManager.getInstance(project).getToolWindow(TOOL_WINDOW_ID)?.activate(null)
        else widgetClick(connection.status,
            retry = { connection.connect(retryWhenBusy = true) },
            openSettings = { ShowSettingsUtil.getInstance().showSettingsDialog(project, CoordinatorConfigurable::class.java) })
    }
}
