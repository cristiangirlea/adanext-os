package si.adanext.plugin

import com.intellij.openapi.components.BaseState
import com.intellij.openapi.components.RoamingType
import com.intellij.openapi.components.Service
import com.intellij.openapi.components.SimplePersistentStateComponent
import com.intellij.openapi.components.State
import com.intellij.openapi.components.Storage
import com.intellij.openapi.components.service
import com.intellij.openapi.options.SearchableConfigurable
import com.intellij.ui.dsl.builder.bindText
import com.intellij.ui.dsl.builder.panel

internal const val SETTINGS_ID = "si.adanext.coordinator"

@Service(Service.Level.APP)
@State(name = "AdaCoordinatorSettings", storages = [Storage("adanext.xml", roamingType = RoamingType.DISABLED)])
class CoordinatorSettings : SimplePersistentStateComponent<CoordinatorSettings.Options>(Options()) {
    class Options : BaseState() {
        var coordinatorPath by string()
    }

    var coordinatorPath: String?
        get() = state.coordinatorPath
        set(value) {
            if (state.coordinatorPath != value) {
                state.coordinatorPath = value
                service<CoordinatorConnection>().connect(retryWhenBusy = true)
            }
        }
}

class CoordinatorConfigurable : SearchableConfigurable {
    private val settings get() = service<CoordinatorSettings>()
    private var form: com.intellij.openapi.ui.DialogPanel? = null

    override fun getId() = SETTINGS_ID
    override fun getDisplayName() = "Ada"
    override fun createComponent() = panel {
        row("Ada coordinator path") {
            textField().bindText(
                { settings.coordinatorPath.orEmpty() },
                { settings.coordinatorPath = it.ifEmpty { null } },
            ).comment("Use the absolute path to adad. Applying a change retries the connection if Ada is disconnected.")
        }
    }.also { form = it }

    override fun isModified() = form?.isModified() ?: false
    override fun apply() { form?.apply() }
    override fun reset() { form?.reset() }
    override fun disposeUIResources() { form = null }
}
