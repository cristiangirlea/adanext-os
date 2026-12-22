package si.adanext.plugin

import kotlinx.serialization.json.Json

// The built UI as the panel serves it, at one https origin: a secure context, on a reserved name
// that never resolves, so a load the plugin did not answer reaches no host.
internal const val PAGE_ORIGIN = "https://ada-panel.invalid"
internal const val PAGE_URL = "$PAGE_ORIGIN/index.html"

private val noncePattern = Regex("[A-Za-z0-9+/]{16,}={0,2}")
private val pathPattern = Regex("[A-Za-z0-9_-][A-Za-z0-9._-]*(?:/[A-Za-z0-9_-][A-Za-z0-9._-]*)*")
private val comments = Regex("<!--[\\s\\S]*?-->")
private val policyMeta = Regex("<meta\\s+http-equiv=\"Content-Security-Policy\"\\s+content=\"[^\"]*\"\\s*/?>")
private val scriptStart = Regex("<script\\b")
private const val CHARSET = "<meta charset=\"utf-8\" />"
private val types = mapOf(
    "html" to "text/html",
    "js" to "text/javascript",
    "css" to "text/css",
    "woff" to "font/woff",
    "woff2" to "font/woff2",
)

// VS Code's panel policy (vscode/src/page.ts), with this origin for the webview's.
internal fun policy(nonce: String): String {
    require(noncePattern.matches(nonce)) { "the nonce is not base64" }
    return listOf(
        "default-src 'none'",
        "script-src 'nonce-$nonce'",
        "style-src $PAGE_ORIGIN",
        "font-src $PAGE_ORIGIN",
        "img-src $PAGE_ORIGIN data:",
        "base-uri $PAGE_ORIGIN",
        "form-action 'none'",
        "object-src 'none'",
    ).joinToString("; ")
}

// probe is a script the IDE tests run before the page's own; never given outside them.
internal fun pageHtml(index: String, nonce: String, probe: String?): String {
    require(probe == null || !probe.contains("</script", ignoreCase = true)) { "the probe would end its script element" }
    val meta = "<meta http-equiv=\"Content-Security-Policy\" content=\"${policy(nonce)}\" />"
    // The built page's comments describe the browser's policy.
    val html = index.replace(comments, "")
    require(policyMeta.findAll(html).count() == 1) { "the built page does not carry exactly one policy" }
    require(html.split(CHARSET).size == 2) { "the built page does not start with its charset" }
    require(scriptStart.findAll(html).count() >= 2) { "the built page lacks its theme script or module" }
    val first = if (probe == null) "" else "\n    <script nonce=\"$nonce\">$probe</script>"
    return html.replace(policyMeta) { meta }
        .replace(scriptStart) { "<script nonce=\"$nonce\"" }
        .replace(CHARSET, CHARSET + first)
}

internal class PageAnswer(val type: String, val headers: Map<String, String>, val body: ByteArray)

internal class PanelPage(
    private val file: (String) -> ByteArray?,
    private val nonce: () -> String,
    private val probe: String? = null,
) {
    // null refuses the request: anything but a GET of one of the bundle's own files.
    fun answer(method: String?, url: String?): PageAnswer? {
        if (method != "GET" || url == null || !url.startsWith("$PAGE_ORIGIN/")) return null
        val path = url.removePrefix("$PAGE_ORIGIN/").takeIf(pathPattern::matches) ?: return null
        val type = types[path.substringAfterLast('.', "")] ?: return null
        val body = file(path) ?: return null
        val headers = mapOf("X-Content-Type-Options" to "nosniff", "Cache-Control" to "no-store")
        if (type != "text/html") return PageAnswer(type, headers, body)
        val once = nonce()
        return PageAnswer(type, headers + ("Content-Security-Policy" to policy(once)), pageHtml(body.decodeToString(), once, probe).encodeToByteArray())
    }
}

// Whether a frame holds the panel's page: the top document at its address, its fragment aside.
internal fun isPage(main: Boolean?, url: String?): Boolean = main == true && url?.substringBefore('#') == PAGE_URL

// The script that hands the page one message, as VS Code's webview does. The JSON goes in as a
// string that the page parses: a literal would give a "__proto__" key its meaning.
internal fun delivery(json: String): String {
    val text = Json.encodeToString(json).replace("\u2028", "\\u2028").replace("\u2029", "\\u2029")
    return "window.dispatchEvent(new MessageEvent(\"message\",{data:JSON.parse($text)}))"
}
