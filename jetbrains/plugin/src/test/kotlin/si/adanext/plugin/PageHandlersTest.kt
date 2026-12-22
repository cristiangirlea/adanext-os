package si.adanext.plugin

import org.cef.browser.CefFrame
import org.cef.callback.CefBeforeDownloadCallback
import org.cef.callback.CefQueryCallback
import org.cef.misc.BoolRef
import org.cef.misc.IntRef
import org.cef.misc.StringRef
import org.cef.network.CefPostData
import org.cef.network.CefRequest
import org.cef.network.CefResponse
import org.cef.handler.CefLoadHandler
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertInstanceOf
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.lang.reflect.Proxy

// The browser's handlers without a browser: what they refuse holds even if the page's policy did not.
class PageHandlersTest {
    private val built = """
        <!doctype html>
        <html lang="en">
          <head>
            <meta charset="utf-8" />
            <meta http-equiv="Content-Security-Policy" content="default-src 'none'" />
            <script src="./theme-boot.js"></script>
            <script type="module" crossorigin src="./assets/index-abc.js"></script>
          </head>
          <body><div id="root"></div></body>
        </html>
    """.trimIndent()
    private val nonce = "bm9uY2Vub25jZW5vbmNlbm9u"
    private val files = mapOf("index.html" to built.toByteArray(), "theme-boot.js" to "boot".toByteArray())
    private val page = PanelPage({ files[it] }, { nonce })

    private fun frame(main: Boolean, url: String?): CefFrame = Proxy.newProxyInstance(
        CefFrame::class.java.classLoader, arrayOf(CefFrame::class.java),
    ) { _, method, _ ->
        when (method.name) {
            "isMain" -> main
            "getURL" -> url
            "isValid" -> true
            else -> null
        }
    } as CefFrame

    private class Request(
        private val url: String,
        private val method: String = "GET",
        private val type: ResourceType = ResourceType.RT_SUB_RESOURCE,
    ) : CefRequest() {
        override fun dispose() {}
        override fun getIdentifier() = 1L
        override fun isReadOnly() = true
        override fun getURL() = url
        override fun setURL(url: String?) {}
        override fun getMethod() = method
        override fun setMethod(method: String?) {}
        override fun setReferrer(url: String?, policy: ReferrerPolicy?) {}
        override fun getReferrerURL(): String? = null
        override fun getReferrerPolicy(): ReferrerPolicy? = null
        override fun getPostData(): CefPostData? = null
        override fun setPostData(data: CefPostData?) {}
        override fun getHeaderByName(name: String?): String? = null
        override fun setHeaderByName(name: String?, value: String?, overwrite: Boolean) {}
        override fun getHeaderMap(map: MutableMap<String, String>?) {}
        override fun setHeaderMap(map: MutableMap<String, String>?) {}
        override fun set(url: String?, method: String?, data: CefPostData?, headers: MutableMap<String, String>?) {}
        override fun getFlags() = 0
        override fun setFlags(flags: Int) {}
        override fun getFirstPartyForCookies(): String? = null
        override fun setFirstPartyForCookies(url: String?) {}
        override fun getResourceType() = type
        override fun getTransitionType(): TransitionType? = null
    }

    private class Response : CefResponse() {
        var code = 0
        var mime: String? = null
        val headers = mutableMapOf<String, String>()
        override fun dispose() {}
        override fun isReadOnly() = false
        override fun getError(): CefLoadHandler.ErrorCode? = null
        override fun setError(error: CefLoadHandler.ErrorCode?) {}
        override fun getStatus() = code
        override fun setStatus(status: Int) { code = status }
        override fun getStatusText(): String? = null
        override fun setStatusText(text: String?) {}
        override fun getMimeType() = mime
        override fun setMimeType(type: String?) { mime = type }
        override fun getHeaderByName(name: String?) = headers[name]
        override fun setHeaderByName(name: String, value: String, overwrite: Boolean) { headers[name] = value }
        override fun getHeaderMap(map: MutableMap<String, String>?) { map?.putAll(headers) }
        override fun setHeaderMap(map: MutableMap<String, String>?) {}
    }

    @Test
    fun `the top document holds the page alone`() {
        val requests = PageRequests(page)
        assertFalse(requests.onBeforeBrowse(null, frame(true, PAGE_URL), Request(PAGE_URL), false, false))
        assertFalse(requests.onBeforeBrowse(null, frame(true, PAGE_URL), Request("$PAGE_URL#top"), true, false))
        for (url in listOf("http://127.0.0.1:9/", "$PAGE_ORIGIN/other.html", "https://ada-panel.invalid.example/index.html", "about:blank", "data:text/html,x"))
            assertTrue(requests.onBeforeBrowse(null, frame(true, PAGE_URL), Request(url), true, false), url)
        assertTrue(requests.onBeforeBrowse(null, frame(false, PAGE_URL), Request(PAGE_URL), true, false), "a frame holding the page")
        assertTrue(requests.onOpenURLFromTab(null, frame(true, PAGE_URL), PAGE_URL, true))
    }

    @Test
    fun `every load but the bundle's own files is cancelled before it leaves, and none goes to the network`() {
        val requests = PageRequests(page)
        val refused = listOf(
            Triple(true, Request("ws://127.0.0.1:9/ws"), false),
            Triple(true, Request("http://127.0.0.1:9/fetch"), false),
            Triple(true, Request("https://example.invalid/x.js"), false),
            Triple(true, Request("$PAGE_ORIGIN/missing.png", type = CefRequest.ResourceType.RT_IMAGE), false),
            Triple(true, Request("$PAGE_ORIGIN/secret.txt"), false),
            Triple(true, Request("$PAGE_ORIGIN/index.html", method = "POST"), false),
            Triple(true, Request("data:text/javascript,1"), false),
            Triple(true, Request("$PAGE_ORIGIN/index.html"), true),
            Triple(false, Request("$PAGE_ORIGIN/index.html", type = CefRequest.ResourceType.RT_SUB_FRAME), false),
        )
        for ((main, request, download) in refused) {
            val network = BoolRef(false)
            val load = requests.getResourceRequestHandler(null, frame(main, PAGE_URL), request, false, download, null, network)
            val what = "${request.url} main=$main download=$download"
            assertTrue(network.get(), what)
            assertInstanceOf(PageLoad::class.java, load, what)
            assertTrue(load!!.onBeforeResourceLoad(null, null, request), what)
            assertNull(load.getResourceHandler(null, null, request), what)
            val allow = BoolRef(true)
            load.onProtocolExecution(null, null, request, allow)
            assertFalse(allow.get(), what)
        }
        // The page's own file is answered here, never fetched.
        val network = BoolRef(false)
        val load = requests.getResourceRequestHandler(null, frame(true, PAGE_URL), Request("$PAGE_ORIGIN/theme-boot.js"), false, false, null, network)
        assertTrue(network.get())
        assertFalse(load!!.onBeforeResourceLoad(null, null, null))
        assertInstanceOf(PageBody::class.java, load.getResourceHandler(null, null, null))
        // An image the page carries in itself is read in place.
        val image = Request("data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==", type = CefRequest.ResourceType.RT_IMAGE)
        assertNull(requests.getResourceRequestHandler(null, frame(true, PAGE_URL), image, false, false, null, BoolRef(false)))
    }

    @Test
    fun `the page is sent with its policy as a header, in the browser's chunks`() {
        val answer = checkNotNull(page.answer("GET", PAGE_URL))
        val body = PageBody(answer)
        assertTrue(body.processRequest(null, null))
        val response = Response()
        val length = IntRef()
        body.getResponseHeaders(response, length, StringRef())
        assertEquals(200, response.code)
        assertEquals("text/html", response.mime)
        assertEquals(policy(nonce), response.headers["Content-Security-Policy"])
        assertEquals("nosniff", response.headers["X-Content-Type-Options"])
        assertEquals(answer.body.size, length.get())
        val read = IntRef()
        val sent = java.io.ByteArrayOutputStream()
        val chunk = ByteArray(64)
        while (body.readResponse(chunk, chunk.size, read, null)) sent.write(chunk, 0, read.get())
        assertEquals(0, read.get())
        assertArrayEquals(answer.body, sent.toByteArray())
    }

    @Test
    fun `only the page's top document is heard`() {
        val heard = mutableListOf<String>()
        val messages = PageMessages { heard += it }
        var settled = 0
        val callback = Proxy.newProxyInstance(
            CefQueryCallback::class.java.classLoader, arrayOf(CefQueryCallback::class.java),
        ) { _, _, _ -> settled++; null } as CefQueryCallback
        assertTrue(messages.onQuery(null, frame(true, "$PAGE_URL#x"), 1, "{\"type\":\"loaded\"}", false, callback))
        assertEquals(1, settled)
        assertFalse(messages.onQuery(null, frame(true, PAGE_URL), 2, "{}", true, callback), "a persistent query")
        assertFalse(messages.onQuery(null, frame(false, PAGE_URL), 3, "{}", false, callback), "a frame")
        assertFalse(messages.onQuery(null, frame(true, "about:blank"), 4, "{}", false, callback), "another document")
        assertFalse(messages.onQuery(null, null, 5, "{}", false, callback), "no frame")
        assertFalse(messages.onQuery(null, frame(true, PAGE_URL), 6, null, false, callback), "no request")
        assertEquals(listOf("{\"type\":\"loaded\"}"), heard)
        assertEquals(1, settled)
    }

    @Test
    fun `a download is handled and never continued, so it never begins`() {
        var refused = 0
        val continued = mutableListOf<Any?>()
        val callback = Proxy.newProxyInstance(
            CefBeforeDownloadCallback::class.java.classLoader, arrayOf(CefBeforeDownloadCallback::class.java),
        ) { _, method, args -> if (method.name == "Continue") continued += args?.toList(); null } as CefBeforeDownloadCallback
        val handled = PageDownloads { refused++ }.onBeforeDownload(null, null, "notes.txt", callback)
        assertTrue(handled)
        assertEquals(1, refused)
        assertTrue(continued.isEmpty(), continued.toString())
    }
}
