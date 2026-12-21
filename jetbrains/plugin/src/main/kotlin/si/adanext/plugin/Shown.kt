package si.adanext.plugin

import com.intellij.openapi.util.text.HtmlBuilder
import com.intellij.openapi.util.text.StringUtil
import java.util.concurrent.CompletableFuture

// Notifications, dialogs and tooltips render HTML, and what they show may be an agent's text.
internal fun noticeContent(message: String): String = StringUtil.escapeXmlEntities(message)
internal fun dialogHtml(message: String): String = HtmlBuilder().append(message).wrapWithHtmlBody().toString()
internal fun tooltipHtml(text: String): String = HtmlBuilder().append(text).wrapWithHtmlBody().toString()

/**
 * Runs [step] by [later] and waits for the answer it gives. A step that throws answers [failed]
 * first, so the waiting thread is never left waiting.
 */
internal fun <T> answerOnEdt(later: (Runnable) -> Unit, failed: T, step: (CompletableFuture<T>) -> Unit): T {
    val answer = CompletableFuture<T>()
    later(Runnable {
        try {
            step(answer)
        } catch (error: Throwable) {
            answer.complete(failed)
            throw error
        }
    })
    return answer.join()
}
