package si.adanext.plugin

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.put

// The IDE's actions apart from the platform, as VS Code's (vscode/src/workspace.ts): the root an
// import takes, and starting, cancelling and following a task. Everything here blocks its thread.

internal class PickItem<T>(val label: String, val detail: String?, val value: T)

internal interface ActionHost {
    fun call(method: String, vararg args: JsonElement): JsonObject
    // active is the item preselected, none when null; null answers a dismissed pick.
    fun <T : Any> pick(title: String, items: List<PickItem<T>>, active: Int? = null): T?
    fun trusted(): Boolean
    fun info(message: String)
    fun error(message: String)
    fun follow(taskId: String)
    // A modal question that goes ahead only on its button.
    fun confirm(message: String, button: String): Boolean
}

internal class ProjectRoot(val name: String, val protocol: String, val path: String)

private val hidden = Regex("[\\p{Cc}\\p{Cf}]")
private val markup = Regex("^\\s*<html", RegexOption.IGNORE_CASE)

// An agent's text as it is shown: a control or format character would hide what it really says, and
// Swing reads a label that starts with <html> as markup.
internal fun inert(text: String): String =
    hidden.replace(text) { "<U+%04X>".format(it.value.codePointAt(0)) }.replace(markup, "<U+003C>html")

internal fun JsonObject.string(name: String): String? = (this[name] as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull
internal fun JsonObject.child(name: String): JsonObject? = this[name] as? JsonObject
internal fun JsonObject.flag(name: String): Boolean = (this[name] as? JsonPrimitive)?.booleanOrNull == true
internal fun JsonObject.list(name: String): List<JsonObject> = (this[name] as? JsonArray).orEmpty().filterIsInstance<JsonObject>()

internal val JsonObject.accepted: Boolean get() = flag("ok")
internal val JsonObject.refusalText: String get() = inert(child("error")?.string("message") ?: "it gave no reason")

// A path enters only here: a root of this project on a disk of this computer. A share's path
// starts with two separators, WSL's among them.
internal fun chooseRoot(host: ActionHost, roots: List<ProjectRoot>): String? {
    val local = roots.filter { it.protocol == "file" && !it.path.replace('\\', '/').startsWith("//") }
    if (local.isEmpty()) {
        host.error(
            if (roots.isEmpty()) "This project has no content root: Ada imports a folder of the open project."
            else "Ada imports only folders on this computer's own disks: this project's are virtual, network or WSL folders.",
        )
        return null
    }
    return host.pick("Import a repository", local.map { PickItem(it.name, it.path, it.path) }, active = 0)
}

private val modes = linkedMapOf(
    "readonly" to "The agent reads and answers; it changes no file.",
    "auto" to "The agent edits in Ada's worktree and asks before anything else.",
    "yolo" to "No prompts and no read-only boundary: the agent runs any tool as you on this computer.",
)

private fun defaultBackend(matrix: JsonObject?): JsonObject? {
    val backends = matrix?.list("backends").orEmpty()
    return backends.firstOrNull { it.child("installed")?.flag("available") == true } ?: backends.firstOrNull()
}

internal fun modeChoices(matrix: JsonObject?): List<PickItem<String>> {
    val rows = defaultBackend(matrix)?.list("modes").orEmpty()
    return modes.filterKeys { mode -> rows.isEmpty() || rows.any { it.string("mode") == mode && it.flag("offered") } }
        .map { (mode, words) -> PickItem(mode, words, mode) }
}

internal fun taskItem(task: JsonObject) =
    PickItem(inert(task.string("objective").orEmpty()), task.string("state")?.replace('_', ' '), task)

internal fun ActionHost.tasks(): List<JsonObject>? {
    val listed = call("listTasks")
    if (listed.accepted) return listed.list("value")
    error("Ada could not list the tasks: ${listed.refusalText}")
    return null
}

private fun ActionHost.write(method: String, words: String, task: JsonObject, vararg more: JsonElement) {
    val answer = call(method, task["id"] ?: JsonNull, task["revision"] ?: JsonNull, *more)
    if (answer.accepted) follow(task.string("id").orEmpty())
    else error("Ada could not $words the task: ${answer.refusalText}")
}

internal fun startTask(host: ActionHost) {
    if (!host.trusted()) return host.error("This project is not trusted: trust it to start a task.")
    val ready = (host.tasks() ?: return).filter { it.string("state") == "ready" }
    if (ready.isEmpty()) return host.info("No task is ready to start: create one or mark it ready in Ada's tool window.")
    val task = host.pick("Start a task", ready.map(::taskItem)) ?: return
    val matrix = host.call("capabilities").takeIf { it.accepted }?.child("value")
    val choices = modeChoices(matrix)
    val title = "Start \"${inert(task.string("objective").orEmpty())}\""
    val mode = host.pick(title, choices, active = if (choices.firstOrNull()?.value == "readonly") 0 else null) ?: return
    // A pick can land on yolo by the keyboard alone.
    if (mode == "yolo" && !host.confirm("$title with yolo? ${modes.getValue(mode)}", "Start with yolo")) return
    host.write("start", "start", task, buildJsonObject {
        put("backend", defaultBackend(matrix)?.string("backend") ?: "claude")
        put("model", "")
        put("effort", "")
        put("mode", mode)
    })
}

internal fun cancelTask(host: ActionHost) {
    val running = (host.tasks() ?: return).filter {
        it.string("state") in setOf("running", "verifying") || it.child("attempt")?.string("state") == "pending"
    }
    if (running.isEmpty()) return host.info("No task is running or waiting to start.")
    host.write("cancel", "cancel", host.pick("Cancel a task", running.map(::taskItem)) ?: return)
}

internal fun followTask(host: ActionHost) {
    val all = host.tasks() ?: return
    if (all.isEmpty()) return host.info("There is no task yet: create one in Ada's tool window.")
    host.pick("Follow a task", all.map(::taskItem))?.string("id")?.let(host::follow)
}
