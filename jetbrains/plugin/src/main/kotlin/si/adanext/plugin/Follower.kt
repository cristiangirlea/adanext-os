package si.adanext.plugin

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull
import java.util.concurrent.Executor

internal data class TaskStatus(val text: String, val tooltip: String)

private val passing = setOf(408, 429, 500, 502, 503, 504)
private val activeStates = setOf("preparing", "running", "verifying", "cancel_requested")

private fun waiting(task: JsonObject) = task.child("attempt")?.takeIf { it.string("state") == "pending" }

internal fun taskStatus(task: JsonObject): TaskStatus {
    val pending = waiting(task)
    val decision = pending?.child("decision")
    val place = (pending?.get("queue_position") as? JsonPrimitive)?.intOrNull
    val words = when {
        decision != null && decision.flag("required") && !decision.flag("allowed") && !decision.flag("denied") -> "waiting for a decision"
        place != null -> "queued ($place)"
        else -> task.string("state").orEmpty().replace('_', ' ')
    }
    val objective = inert(task.string("objective").orEmpty()).let { if (it.length > 80) it.take(79) + "…" else it }
    return TaskStatus("Ada: $words", "$objective: $words. Click to open Ada.")
}

/**
 * The status bar's task, as VS Code's (vscode/src/follow.ts). Each event of its attempt, and each
 * reconnection, reads it again, a burst costing one more read. An active task is also read on its
 * own, by [later], since its last change may follow its last event.
 */
internal class Follower(
    private val read: (taskId: String) -> JsonObject,
    // Opens the attempt's event stream; the answer closes it.
    private val subscribe: (attemptId: String, push: (JsonObject) -> Unit) -> (() -> Unit),
    private val show: (TaskStatus) -> Unit,
    private val executor: Executor,
    // Runs once after the poll's delay; the answer cancels it.
    private val later: (() -> Unit) -> (() -> Unit),
) : AutoCloseable {
    private class Following(val taskId: String) {
        var attempt: String? = null
        var close: (() -> Unit)? = null
        var cancelTimer: (() -> Unit)? = null
        var reading = false
        var again = false
        var retriedUnclear = false
    }

    private val lock = Any()
    private var current: Following? = null

    val followed: String? get() = synchronized(lock) { current?.taskId }

    fun follow(taskId: String) {
        val next = Following(taskId)
        replace(next)
        refresh(next)
    }

    fun refresh() {
        refresh(synchronized(lock) { current } ?: return)
    }

    override fun close() = replace(null)

    private fun replace(next: Following?) {
        val closing = synchronized(lock) {
            val before = current
            before?.cancelTimer?.invoke()
            current = next
            before?.close
        }
        // Not on the caller's thread: closing a stream reaches adad, and the panel's messages
        // arrive on a thread that must not wait.
        closing?.let { executor.execute(it) }
    }

    private fun refresh(following: Following) {
        synchronized(lock) {
            if (current !== following) return
            if (following.reading) {
                following.again = true
                return
            }
            following.reading = true
        }
        executor.execute {
            do {
                synchronized(lock) { following.again = false }
                readOnce(following)
            } while (synchronized(lock) {
                    (following.again && current === following).also { following.reading = it }
                })
        }
    }

    private fun readOnce(following: Following) {
        synchronized(lock) {
            following.cancelTimer?.invoke()
            following.cancelTimer = null
        }
        val answer = read(following.taskId)
        val attempt = synchronized(lock) {
            if (current !== following) return
            val task = answer.takeIf { it.accepted }?.child("value")
            if (task == null) return unavailable(following, answer)
            following.retriedUnclear = false
            show(taskStatus(task))
            if (task.string("state") in activeStates || waiting(task) != null) readLater(following)
            task.child("attempt")?.string("id")?.takeIf { it != following.attempt } ?: return
        }
        val before = synchronized(lock) { following.close.also { following.close = null; following.attempt = attempt } }
        before?.invoke()
        val close = subscribe(attempt) { message ->
            val type = message.string("type")
            if (type == "event" || (type == "status" && message.string("status") == "connected")) refresh(following)
        }
        val kept = synchronized(lock) { (current === following).also { if (it) following.close = close } }
        if (!kept) close()
    }

    private fun readLater(following: Following) {
        following.cancelTimer = later { refresh(following) }
    }

    private fun unavailable(following: Following, answer: JsonObject) {
        show(TaskStatus("Ada: task unavailable", "${answer.refusalText}. Click to open Ada."))
        val error = answer.child("error")
        val status = (error?.get("status") as? JsonPrimitive)?.intOrNull ?: 0
        val code = error?.string("code")
        // The dispatcher gives these two codes to failures that pass and to ones that last: try once.
        val unclear = status == 0 && code in setOf("internal", "bad_response")
        if ((status == 0 && code == "coordinator_unreachable") || status in passing) {
            following.retriedUnclear = false
            readLater(following)
        } else if (unclear && !following.retriedUnclear) {
            following.retriedUnclear = true
            readLater(following)
        }
    }
}
