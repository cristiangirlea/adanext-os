package si.adanext.plugin

import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class PageTest {
    private val built = """
        <!doctype html>
        <html lang="en">
          <head>
            <meta charset="utf-8" />
            <!--
              a comment about the browser's policy
            -->
            <meta
              http-equiv="Content-Security-Policy"
              content="default-src 'none'; script-src 'self'; connect-src 'self'"
            />
            <script src="./theme-boot.js"></script>
            <script type="module" crossorigin src="./assets/index-abc.js"></script>
          </head>
          <body><div id="root"></div></body>
        </html>
    """.trimIndent()
    private val nonce = "bm9uY2Vub25jZW5vbmNlbm9u"
    private val files = mapOf(
        "index.html" to built.toByteArray(),
        "theme-boot.js" to "boot".toByteArray(),
        "assets/index-abc.css" to "css".toByteArray(),
        "assets/font.woff2" to byteArrayOf(1, 2),
        "secret.txt" to "no type is served for it".toByteArray(),
    )
    private val page = PanelPage({ files[it] }, { nonce })

    @Test
    fun `the policy allows scripts by nonce, the page's own files and no network`() {
        assertEquals(
            "default-src 'none'; script-src 'nonce-$nonce'; style-src $PAGE_ORIGIN; font-src $PAGE_ORIGIN; " +
                "img-src $PAGE_ORIGIN data:; base-uri $PAGE_ORIGIN; form-action 'none'; object-src 'none'",
            policy(nonce),
        )
        assertThrows(IllegalArgumentException::class.java) { policy("a'b") }
    }

    @Test
    fun `the page replaces the built policy and puts every script under the nonce, a probe first`() {
        val html = pageHtml(built, nonce, null)
        assertEquals(1, Regex("Content-Security-Policy").findAll(html).count())
        assertTrue(html.contains("""content="${policy(nonce)}""""))
        assertFalse(html.contains("connect-src"))
        assertFalse(html.contains("<!--"))
        val scripts = Regex("<script\\b[^>]*>").findAll(html).map { it.value }.toList()
        assertEquals(2, scripts.size)
        assertTrue(scripts.all { " nonce=\"$nonce\"" in it })

        val probe = "var a = '\$1 \\\\ \$&';"
        val probed = pageHtml(built, nonce, probe)
        assertTrue(probed.indexOf("<script nonce=\"$nonce\">$probe</script>") in 1 until probed.indexOf("theme-boot.js"))
        assertThrows(IllegalArgumentException::class.java) { pageHtml(built, nonce, "</script><script>") }
    }

    @Test
    fun `a built page it cannot rewrite is refused`() {
        for (broken in listOf(
            built.replace(Regex("<meta\\s+http-equiv[\\s\\S]*?/>"), ""),
            built.replace("<meta charset=\"utf-8\" />", ""),
            built.replace("<script", "<div"),
        )) assertThrows(IllegalArgumentException::class.java) { pageHtml(broken, nonce, null) }
    }

    @Test
    fun `the bundle's files are served with their types and the page with its policy`() {
        val index = checkNotNull(page.answer("GET", PAGE_URL))
        assertEquals("text/html", index.type)
        assertEquals(policy(nonce), index.headers["Content-Security-Policy"])
        assertEquals(pageHtml(built, nonce, null), index.body.decodeToString())
        val font = checkNotNull(page.answer("GET", "$PAGE_ORIGIN/assets/font.woff2"))
        assertEquals("font/woff2", font.type)
        assertArrayEquals(byteArrayOf(1, 2), font.body)
        assertEquals("text/css", page.answer("GET", "$PAGE_ORIGIN/assets/index-abc.css")?.type)
        assertEquals("text/javascript", page.answer("GET", "$PAGE_ORIGIN/theme-boot.js")?.type)
        assertEquals("nosniff", font.headers["X-Content-Type-Options"])
    }

    @Test
    fun `another origin, scheme, method or path is refused`() {
        for (url in listOf(
            "https://example.com/index.html",
            "http://ada-panel.invalid/index.html",
            "$PAGE_ORIGIN.example.com/index.html",
            "$PAGE_ORIGIN:444/index.html",
            "https://user@ada-panel.invalid/index.html",
            "file:///C:/index.html", "ws://ada-panel.invalid/index.html", "blob:$PAGE_URL", "about:blank",
            "data:text/html,x", "chrome://version", "", PAGE_ORIGIN, "$PAGE_ORIGIN/",
            "$PAGE_ORIGIN/missing.js", "$PAGE_ORIGIN/secret.txt", "$PAGE_ORIGIN/assets",
            "$PAGE_ORIGIN/../index.html", "$PAGE_ORIGIN/assets/../index.html", "$PAGE_ORIGIN/assets/%2e%2e/index.html",
            "$PAGE_ORIGIN/assets\\..\\index.html", "$PAGE_ORIGIN//index.html", "$PAGE_ORIGIN/./index.html",
            "$PAGE_URL?x=1", "$PAGE_ORIGIN/index.html%00",
        )) assertNull(page.answer("GET", url), url)
        assertNull(page.answer("POST", PAGE_URL))
        assertNull(page.answer(null, PAGE_URL))
        assertNull(page.answer("GET", null))
    }

    @Test
    fun `only the top document at the page's address is Ada's page`() {
        assertTrue(isPage(main = true, PAGE_URL))
        assertTrue(isPage(main = true, "$PAGE_URL#task"))
        for (url in listOf(null, "", "about:blank", "$PAGE_ORIGIN/", "$PAGE_ORIGIN/theme-boot.js", "https://example.com/index.html", "$PAGE_URL.evil"))
            assertFalse(isPage(main = true, url), url)
        assertFalse(isPage(main = false, PAGE_URL))
        assertFalse(isPage(main = null, PAGE_URL))
    }

    @Test
    fun `a message is delivered as data that no task text can break out of`() {
        val text = "{\"__proto__\":{\"x\":1},\"t\":\"</script>\\\"'`\u2028\\\\\"}"
        val script = delivery(text)
        assertTrue(script.startsWith("window.dispatchEvent(new MessageEvent(\"message\",{data:JSON.parse(\""), script)
        assertTrue(script.endsWith("\")}))"), script)
        val literal = script.substringAfter("JSON.parse(").removeSuffix(")}))")
        assertEquals(text, kotlinx.serialization.json.Json.decodeFromString<String>(literal))
        assertFalse('\u2028' in script)
    }
}
