package si.adanext.plugin

import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull
import java.util.Base64
import java.util.concurrent.CompletableFuture
import java.util.concurrent.Executor

// A task's changes as the IDE's diff entries, as VS Code's (vscode/src/changes.ts). Both sides are
// read from Ada's clone through adad, never from the checkout.

internal class DiffSide(val path: String, val bytes: ByteArray)

// null is the empty side of an added or deleted file.
internal class DiffEntry(val path: String, val left: DiffSide?, val right: DiffSide?)
internal data class Skipped(val path: String, val reason: String)
internal class DiffPlan(val entries: List<DiffEntry>, val skipped: List<Skipped>)

private const val PARALLEL_FILES = 4
private const val KEPT_BYTES = 64L shl 20

private const val NEWER = "the task has newer changes"

private class Unreadable(message: String) : Exception(message)

private fun ActionHost.files(vararg args: String): JsonObject =
    call("files", *args.map(::JsonPrimitive).toTypedArray<JsonElement>())

// The task moved on to another attempt: a diff never mixes two.
private fun viewAt(answer: JsonObject, commit: String): JsonObject {
    if (!answer.accepted) throw Unreadable(answer.refusalText)
    val view = answer.child("value") ?: throw Unreadable("adad gave no file")
    if (view.string("commit") != commit) throw Unreadable(NEWER)
    return view
}

private fun readSide(host: ActionHost, task: String, commit: String, path: String, base: Boolean): DiffSide {
    val answer = if (base) host.files(task, path, "base") else host.files(task, path)
    // A file a newer attempt removed is not found, and that answer names no commit: the root
    // folder's does.
    if (!base && (answer.child("error")?.get("status") as? JsonPrimitive)?.intOrNull == 404) viewAt(host.files(task, ""), commit)
    val view = viewAt(answer, commit)
    if (view.string("type") != "blob") throw Unreadable("not a file there")
    if (view.flag("truncated")) throw Unreadable("over the 1 MiB read limit")
    val content = view.string("content").orEmpty()
    return DiffSide(path, if (view.string("encoding") == "base64") Base64.getDecoder().decode(content) else content.encodeToByteArray())
}

// Why a file is named and not opened, before anything is read.
private fun notOpened(file: JsonObject): String? {
    val modes = listOf(file.string("old_mode"), file.string("new_mode"))
    return when {
        file.string("path_raw") != null || file.string("old_path_raw") != null -> "its name is not UTF-8"
        file.flag("binary") -> "binary"
        "120000" in modes -> "a symbolic link"
        "160000" in modes -> "a submodule"
        else -> null
    }
}

internal fun planDiffs(
    host: ActionHost, changes: JsonObject, pool: Executor, limit: Long = KEPT_BYTES, cancelled: () -> Boolean = { false },
): DiffPlan {
    val task = changes.string("task").orEmpty()
    fun plan(file: JsonObject): Any {
        val path = file.string("path").orEmpty()
        notOpened(file)?.let { return Skipped(path, it) }
        val kind = file.string("status")?.firstOrNull()
        val before = file.string("old_path")?.takeIf { it.isNotEmpty() } ?: path
        return try {
            DiffEntry(
                path,
                if (kind == 'A') null else readSide(host, task, changes.string("base").orEmpty(), before, base = true),
                if (kind == 'D') null else readSide(host, task, changes.string("commit").orEmpty(), path, base = false),
            )
        } catch (error: Exception) {
            Skipped(path, error.message ?: "it could not be read")
        }
    }
    val entries = mutableListOf<DiffEntry>()
    val skipped = mutableListOf<Skipped>()
    var total = 0L
    for (few in changes.list("files").chunked(PARALLEL_FILES)) {
        if (cancelled()) break
        if (total > limit) {
            few.mapTo(skipped) { Skipped(it.string("path").orEmpty(), "the changes are too large to open together") }
            continue
        }
        for (planned in few.map { CompletableFuture.supplyAsync({ plan(it) }, pool) }.map { it.join() }) {
            when (planned) {
                is DiffEntry -> {
                    entries += planned
                    total += listOfNotNull(planned.left, planned.right).sumOf { it.bytes.size.toLong() }
                }
                is Skipped -> skipped += planned
            }
        }
    }
    // Every attempt shares a deleted file's one side: only the root folder tells it is still current.
    val deleted = entries.filter { it.right == null }
    if (deleted.isNotEmpty() && !cancelled()) {
        try {
            viewAt(host.files(task, ""), changes.string("commit").orEmpty())
        } catch (error: Exception) {
            entries -= deleted.toSet()
            deleted.mapTo(skipped) { Skipped(it.path, error.message ?: "it could not be read") }
        }
    }
    // One side from a newer attempt leaves the rest from one the task has left: none of it opens.
    if (skipped.any { it.reason == NEWER }) return DiffPlan(emptyList(), entries.map { Skipped(it.path, NEWER) } + skipped)
    return DiffPlan(entries, skipped)
}

internal interface ChangesHost {
    val followed: String?
    // Runs work under a progress shown to the user; null when they cancelled it.
    fun <T : Any> progress(title: String, work: (cancelled: () -> Boolean) -> T): T?
    fun open(title: String, entries: List<DiffEntry>)
}

internal fun showChanges(host: ActionHost, view: ChangesHost, pool: Executor) {
    val changed = (host.tasks() ?: return).filter { !it.child("attempt")?.string("tested_commit").isNullOrEmpty() }
    if (changed.isEmpty()) return host.info("No task has changes yet.")
    val followed = changed.indexOfFirst { it.string("id") == view.followed }.takeIf { it >= 0 }
    val task = host.pick("Show a task's changes", changed.map(::taskItem), followed) ?: return
    val read = host.call("changes", JsonPrimitive(task.string("id")))
    val changes = read.takeIf { it.accepted }?.child("value")
        ?: return host.error("Ada could not read the changes: ${read.refusalText}")
    val name = "\"${inert(task.string("objective").orEmpty())}\""
    val files = changes.list("files").size
    if (files == 0) return host.info("$name changed no file.")
    val plan = view.progress("Reading the changes of $name") { planDiffs(host, changes, pool, cancelled = it) } ?: return
    if (plan.entries.isNotEmpty()) view.open("Ada: the changes of $name", plan.entries)
    val notes = mutableListOf<String>()
    if (plan.skipped.isNotEmpty()) {
        val more = plan.skipped.size - 10
        notes += "Not opened: " + plan.skipped.take(10).joinToString { "${inert(it.path)} (${inert(it.reason)})" } +
            (if (more > 0) " and $more more" else "") + "."
    }
    if (changes.flag("files_truncated")) {
        notes += "Ada lists $files of the ${(changes["total"] as? JsonPrimitive)?.intOrNull} changed files."
    }
    if (notes.isNotEmpty()) host.info(notes.joinToString(" "))
}
