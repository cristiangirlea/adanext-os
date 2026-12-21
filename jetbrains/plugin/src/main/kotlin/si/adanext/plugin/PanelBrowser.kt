package si.adanext.plugin

import com.intellij.openapi.Disposable
import com.intellij.openapi.util.Disposer
import com.intellij.ui.jcef.JBCefApp
import com.intellij.ui.jcef.JBCefBrowser
import org.cef.browser.CefBrowser
import org.cef.browser.CefFrame
import org.cef.browser.CefMessageRouter
import org.cef.callback.CefBeforeDownloadCallback
import org.cef.callback.CefCallback
import org.cef.callback.CefDownloadItem
import org.cef.callback.CefQueryCallback
import org.cef.handler.CefDownloadHandlerAdapter
import org.cef.handler.CefLifeSpanHandlerAdapter
import org.cef.handler.CefMessageRouterHandlerAdapter
import org.cef.handler.CefRequestHandlerAdapter
import org.cef.handler.CefResourceHandler
import org.cef.handler.CefResourceHandlerAdapter
import org.cef.handler.CefResourceRequestHandler
import org.cef.handler.CefResourceRequestHandlerAdapter
import org.cef.misc.BoolRef
import org.cef.misc.IntRef
import org.cef.misc.StringRef
import org.cef.network.CefRequest
import org.cef.network.CefResponse
import javax.swing.JComponent

/**
 * The embedded browser holding Ada's page and nothing else: every load but the bundle's own files is
 * refused, and so are navigation, pop-ups and downloads. [receive] gets the page's messages, in order,
 * and [refused] hears of each download that reached the download step, where it is refused too.
 */
internal class PanelBrowser(
    page: PanelPage,
    receive: (String) -> Unit,
    private val refused: () -> Unit,
) : Disposable {
    private val client = JBCefApp.getInstance().createClient()
    // The page's side is ui/src/client/adapters/webview.ts.
    private val router = JBCefApp.getInstance().createMessageRouter(
        CefMessageRouter.CefMessageRouterConfig("adanextQuery", "adanextQueryCancel"),
    )
    private val browser: JBCefBrowser

    val component: JComponent get() = browser.component

    init {
        Disposer.register(this, client)
        // The router precedes the browser: a page only has the functions of the routers it started with.
        router.addHandler(PageMessages(receive), true)
        client.cefClient.addMessageRouter(router)
        browser = JBCefBrowser.createBuilder().setClient(client).setEnableOpenDevToolsMenuItem(false).build()
        Disposer.register(this, browser)
        client.addRequestHandler(PageRequests(page), browser.cefBrowser)
        client.addLifeSpanHandler(object : CefLifeSpanHandlerAdapter() {
            override fun onBeforePopup(browser: CefBrowser?, frame: CefFrame?, url: String?, name: String?) = true
        }, browser.cefBrowser)
        client.addDownloadHandler(PageDownloads(refused), browser.cefBrowser)
    }

    fun load() = browser.loadURL(PAGE_URL)

    fun post(json: String) {
        if (!browser.isDisposed) browser.cefBrowser.executeJavaScript(delivery(json), PAGE_URL, 0)
    }

    override fun dispose() {
        client.cefClient.removeMessageRouter(router)
        router.dispose()
    }
}

// The query function is in every frame the browser holds, so the sender is checked each time.
internal class PageMessages(private val receive: (String) -> Unit) : CefMessageRouterHandlerAdapter() {
    override fun onQuery(
        browser: CefBrowser?, frame: CefFrame?, id: Long, request: String?, persistent: Boolean, callback: CefQueryCallback?,
    ): Boolean {
        if (request == null || persistent || !isPage(frame?.isMain, frame?.url)) return false
        receive(request)
        callback?.success("")
        return true
    }
}

// Every load of the browser holding the page, before it starts. true cancels: only the page itself
// ever loads in the top document, and nothing in a frame.
/** Every download is handled here and never continued, so none begins. */
internal class PageDownloads(private val refused: () -> Unit) : CefDownloadHandlerAdapter() {
    override fun onBeforeDownload(
        browser: CefBrowser?, item: CefDownloadItem?, name: String?, callback: CefBeforeDownloadCallback?,
    ): Boolean {
        refused()
        return true
    }
}

internal class PageRequests(private val page: PanelPage) : CefRequestHandlerAdapter() {
    override fun onBeforeBrowse(
        browser: CefBrowser?, frame: CefFrame?, request: CefRequest?, gesture: Boolean, redirect: Boolean,
    ) = !isPage(frame?.isMain, request?.url)

    override fun onOpenURLFromTab(browser: CefBrowser?, frame: CefFrame?, url: String?, gesture: Boolean) = true

    override fun getResourceRequestHandler(
        browser: CefBrowser?, frame: CefFrame?, request: CefRequest?,
        navigation: Boolean, download: Boolean, initiator: String?, disableDefault: BoolRef?,
    ): CefResourceRequestHandler? {
        // An image the page carries itself, which its policy allows; the browser reads it in place.
        if (request?.resourceType == CefRequest.ResourceType.RT_IMAGE && request.url.startsWith("data:")) return null
        // Nothing the plugin did not answer goes on to the network.
        disableDefault?.set(true)
        val answer = if (download || frame?.isMain == false) null else page.answer(request?.method, request?.url)
        return PageLoad(answer)
    }
}

internal class PageLoad(private val answer: PageAnswer?) : CefResourceRequestHandlerAdapter() {
    override fun onBeforeResourceLoad(browser: CefBrowser?, frame: CefFrame?, request: CefRequest?) = answer == null
    override fun getResourceHandler(browser: CefBrowser?, frame: CefFrame?, request: CefRequest?): CefResourceHandler? =
        answer?.let(::PageBody)
    override fun onProtocolExecution(browser: CefBrowser?, frame: CefFrame?, request: CefRequest?, allow: BoolRef?) {
        allow?.set(false)
    }
}

internal class PageBody(private val answer: PageAnswer) : CefResourceHandlerAdapter() {
    private var sent = 0

    override fun processRequest(request: CefRequest?, callback: CefCallback?): Boolean {
        callback?.Continue()
        return true
    }

    override fun getResponseHeaders(response: CefResponse?, length: IntRef?, redirect: StringRef?) {
        response?.status = 200
        response?.mimeType = answer.type
        for ((name, value) in answer.headers) response?.setHeaderByName(name, value, true)
        length?.set(answer.body.size)
    }

    override fun readResponse(out: ByteArray?, wanted: Int, read: IntRef?, callback: CefCallback?): Boolean {
        if (out == null || read == null || sent >= answer.body.size) {
            read?.set(0)
            return false
        }
        val count = minOf(wanted, out.size, answer.body.size - sent)
        answer.body.copyInto(out, 0, sent, sent + count)
        sent += count
        read.set(count)
        return true
    }
}
