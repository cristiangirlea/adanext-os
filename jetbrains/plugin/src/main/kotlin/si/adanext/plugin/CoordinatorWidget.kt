package si.adanext.plugin

import com.intellij.openapi.components.service
import com.intellij.openapi.options.ShowSettingsUtil
import com.intellij.openapi.project.Project
import com.intellij.openapi.wm.StatusBar
import com.intellij.openapi.wm.StatusBarWidget
import com.intellij.openapi.wm.StatusBarWidgetFactory
import com.intellij.util.Consumer
import com.intellij.util.concurrency.EdtExecutorService
import java.awt.Component
import java.awt.event.MouseEvent
import java.util.concurrent.TimeUnit

class CoordinatorWidgetFactory : StatusBarWidgetFactory {
    override fun getId() = WIDGET_ID
    override fun getDisplayName() = "Ada"
    override fun createWidget(project: Project): StatusBarWidget = CoordinatorWidget(project)
}

private class CoordinatorWidget(private val project: Project) : StatusBarWidget, StatusBarWidget.TextPresentation {
    private val connection = service<CoordinatorConnection>().also { widgetOpened(it.status) { it.connect() } }

    @Volatile
    private var disposed = false

    override fun ID() = WIDGET_ID
    // The IDE can install a widget it has already disposed, so nothing here may be registered under it.
    override fun install(statusBar: StatusBar) = refreshOnceAdded(this, statusBar, { disposed }) {
        EdtExecutorService.getScheduledExecutorInstance().schedule(it, 100, TimeUnit.MILLISECONDS)
    }
    override fun dispose() {
        disposed = true
    }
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

// The IDE reads a new widget's text before it registers the widget, and drops updates made in between.
internal fun refreshOnceAdded(
    widget: StatusBarWidget, statusBar: StatusBar, disposed: () -> Boolean, later: (Runnable) -> Unit,
) {
    later(Runnable {
        when {
            disposed() -> Unit
            statusBar.getWidget(widget.ID()) != null -> statusBar.updateWidget(widget.ID())
            else -> refreshOnceAdded(widget, statusBar, disposed, later)
        }
    })
}
