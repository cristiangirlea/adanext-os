package si.adanext.plugin

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTimeoutPreemptively
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.function.ThrowingSupplier
import java.time.Duration
import java.util.concurrent.CompletableFuture

class ShownTest {
    private val agent = "<b>x</b><img src=x onerror=alert(1)>&amp;"

    @Test
    fun `an agent's text shows as text in a notification, a dialog and a tooltip`() {
        assertEquals("&lt;b&gt;x&lt;/b&gt;&lt;img src=x onerror=alert(1)&gt;&amp;amp;", noticeContent(agent))
        for (html in listOf(dialogHtml(agent), tooltipHtml(agent))) {
            assertTrue(html.contains("&lt;b&gt;x&lt;/b&gt;&lt;img src=x onerror=alert(1)&gt;&amp;amp;"), html)
            assertFalse(html.contains("<b>") || html.contains("<img"), html)
        }
    }

    @Test
    fun `a step that throws still answers, so nothing waits forever`() {
        val thrown = mutableListOf<Throwable>()
        val later: (Runnable) -> Unit = { step -> Thread { runCatching { step.run() }.onFailure { thrown += it } }.apply { start(); join() } }
        val answer = assertTimeoutPreemptively(Duration.ofSeconds(5), ThrowingSupplier {
            answerOnEdt(later, false) { _: CompletableFuture<Boolean> -> throw IllegalStateException("no list") }
        })
        assertEquals(false, answer)
        assertEquals("no list", thrown.single().message)
        assertEquals(true, answerOnEdt(later, false) { it.complete(true) })
        val inline: (Runnable) -> Unit = { it.run() }
        assertThrows(IllegalStateException::class.java) { answerOnEdt(inline, false) { _: CompletableFuture<Boolean> -> throw IllegalStateException("thrown on") } }
    }
}
