package si.adanext.plugin

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import java.util.concurrent.Executor

// The dispatcher as one panel's page reaches it, with the panel's caller already bound.
internal interface PanelCalls {
    fun handle(method: JsonElement?, args: JsonElement?): JsonObject
    fun drop()
    fun close()
}

// The status bar's task, as a panel feeds it.
internal interface PanelTasks {
    fun follow(taskId: String)
    fun refresh()
}

private const val MAX_SAFE_INTEGER = 9_007_199_254_740_991L
private val pageName = Regex("[A-Za-z0-9-]{1,64}")
private val restrictedMethods = setOf("start", "refine", "chooseFolder", "inspectFolder", "importFolder", "snapshot")

private val taskIds = Regex("[A-Za-z0-9_-]{1,128}")
// The status bar follows a task the page starts, refines or cancels, and reads it again after the
// page's other writes, which add no event to its attempt's stream.
private val followedMethods = setOf("start", "refine", "cancel")
private val writes = setOf("ready", "accept", "decide", "addFinding")

private fun JsonElement?.text() = (this as? JsonPrimitive)?.takeIf { it.isString }?.content

// What a project the IDE has not trusted may not do: import, or start an engine run.
private fun restricted(method: String?, args: JsonElement?): Boolean =
    if (method == "decide") (args as? JsonArray)?.getOrNull(1).text() == "allow" else method in restrictedMethods

private fun refusal(code: String, message: String) = buildJsonObject {
    put("ok", false)
    put("error", buildJsonObject {
        put("code", code)
        put("status", 0)
        put("message", message)
    })
}

/**
 * One panel's side of the page's messages, as VS Code's (vscode/src/panel.ts). [receive] takes them in
 * the page's order on the browser's thread and never blocks it. [streams] must run one task at a time:
 * a subscription, its end and a reload's drop keep their order there. [closing] runs the close, which
 * must not wait behind the calls still queued.
 */
internal class PanelSession(
    private val calls: PanelCalls,
    private val tasks: PanelTasks,
    private val trusted: () -> Boolean,
    private val post: (JsonObject) -> Unit,
    private val streams: Executor,
    private val requests: Executor,
    private val closing: Executor,
) : AutoCloseable {
    private val lock = Any()
    private var closed = false
    // Each page numbers its calls from 1: an answer goes only to the page that asked.
    private var page = 0
    // The name the current page gave itself in "loaded": its answers carry it, and a page drops an
    // answer named for another, so one meant for the page before a reload never settles a call of
    // the next, whichever of the two the browser holds when it arrives.
    private var pageId: String? = null

    fun receive(text: String) {
        val message = runCatching { Json.parseToJsonElement(text) }.getOrNull() as? JsonObject ?: return
        when (message["type"].text()) {
            "loaded" -> {
                synchronized(lock) {
                    if (closed) return
                    page++
                    pageId = message["page"].text()?.takeIf(pageName::matches)
                }
                streams.execute { calls.drop() }
            }
            "opened" -> message["taskId"].text()?.takeIf { taskIds.matches(it) }?.let { tasks.follow(it) }
            "call" -> {
                val id = (message["id"] as? JsonPrimitive)?.takeUnless { it.isString }?.longOrNull ?: return
                if (id !in 1..MAX_SAFE_INTEGER) return
                val asked = synchronized(lock) { if (closed) return else page }
                val method = message["method"]
                val stream = method.text() == "subscribe" || method.text() == "unsubscribe"
                (if (stream) streams else requests).execute { call(asked, id, method, message["args"]) }
            }
        }
    }

    private fun current(asked: Int) = synchronized(lock) { !closed && asked == page }

    private fun call(asked: Int, id: Long, method: JsonElement?, args: JsonElement?) {
        val name = method.text()
        // Nothing reaches adad for a closed panel, and a stream the page is gone for would reach no one.
        if (synchronized(lock) { closed } || name == "subscribe" && !current(asked)) return
        val result = try {
            if (restricted(name, args) && !trusted()) {
                refusal("restricted_mode", "this project is not trusted: trust it to import or start work")
            } else {
                calls.handle(method, args)
            }
        } catch (_: Throwable) {
            // Settle the page's call without the exception's details.
            refusal("internal", "Ada could not process the panel call")
        }
        // An accepted write counts even when its page is gone.
        if (result.accepted) {
            val task = (args as? JsonArray)?.firstOrNull().text()
            if (name in followedMethods && task != null) tasks.follow(task) else if (name in writes) tasks.refresh()
        }
        val delivered = synchronized(lock) {
            if (closed || asked != page) false
            else {
                post(buildJsonObject {
                    put("type", "result")
                    put("id", id)
                    put("result", result)
                    pageId?.let { put("page", it) }
                })
                true
            }
        }
        if (!delivered && name == "subscribe" && args is JsonArray) {
            calls.handle(JsonPrimitive("unsubscribe"), JsonArray(args.take(1)))
        }
    }

    // Its streams close and answers still in flight are dropped.
    override fun close() {
        synchronized(lock) {
            if (closed) return
            closed = true
        }
        closing.execute {
            calls.drop()
            calls.close()
        }
    }
}
