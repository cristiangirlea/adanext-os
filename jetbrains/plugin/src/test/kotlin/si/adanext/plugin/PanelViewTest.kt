package si.adanext.plugin

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class PanelViewTest {
    private val tooltip = { "adad was not found" }

    @Test
    fun `the page loads only when connected and the IDE has its browser`() {
        assertEquals(PanelView.Page, panelView(false, ConnectionStatus.CONNECTED, tooltip) { true })
        assertEquals(PanelView.Note(NO_BROWSER, retry = false), panelView(false, ConnectionStatus.CONNECTED, tooltip) { false })
    }

    @Test
    fun `an attempt that failed offers another, except in a remote IDE`() {
        for (status in listOf(ConnectionStatus.NOT_FOUND, ConnectionStatus.FAILED, ConnectionStatus.CHECKING, null))
            assertEquals(PanelView.Note("adad was not found", retry = true), panelView(false, status, tooltip) { true }, "$status")
        assertEquals(PanelView.Note("adad was not found", retry = false), panelView(false, ConnectionStatus.REMOTE, tooltip) { true })
    }

    @Test
    fun `a loaded page has a bar until it is connected, with another attempt unless one runs`() {
        assertNull(panelBar(ConnectionStatus.CONNECTED) { error("not read") })
        for (status in ConnectionStatus.entries - ConnectionStatus.CONNECTED) {
            val running = status == ConnectionStatus.CHECKING || status == ConnectionStatus.STARTING
            assertEquals(PanelView.Note("adad was not found", retry = !running), panelBar(status, tooltip), status.name)
        }
    }

    @Test
    fun `a panel closed while it connected shows nothing`() {
        for (status in listOf(ConnectionStatus.CONNECTED, ConnectionStatus.NOT_FOUND, null))
            assertNull(panelView(true, status, { error("not read") }) { error("not read") })
    }
}
