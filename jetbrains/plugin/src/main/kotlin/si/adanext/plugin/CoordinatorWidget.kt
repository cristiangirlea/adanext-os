package si.adanext.plugin

import com.intellij.openapi.components.service
import com.intellij.openapi.options.ShowSettingsUtil
import com.intellij.openapi.project.Project
import com.intellij.openapi.wm.StatusBarWidget
import com.intellij.openapi.wm.StatusBarWidgetFactory
import com.intellij.util.Consumer
import java.awt.Component
import java.awt.event.MouseEvent

class CoordinatorWidgetFactory : StatusBarWidgetFactory {
    override fun getId() = WIDGET_ID
    override fun getDisplayName() = "Ada"
    override fun createWidget(project: Project): StatusBarWidget = CoordinatorWidget(project)
}

private class CoordinatorWidget(private val project: Project) : StatusBarWidget, StatusBarWidget.TextPresentation {
    private val connection = service<CoordinatorConnection>().also {
        // The thin client's status bar can be created without running the project startup activity.
        if (it.status == ConnectionStatus.CHECKING) it.connect()
    }

    override fun ID() = WIDGET_ID
    override fun getPresentation() = this
    override fun getText() = connection.status.text
    override fun getTooltipText() = connection.tooltip()
    override fun getAlignment() = Component.CENTER_ALIGNMENT
    override fun getClickConsumer(): Consumer<MouseEvent> = Consumer {
        widgetClick(connection.status,
            retry = { connection.connect(retryWhenBusy = true) },
            openSettings = { ShowSettingsUtil.getInstance().showSettingsDialog(project, CoordinatorConfigurable::class.java) })
    }
}
