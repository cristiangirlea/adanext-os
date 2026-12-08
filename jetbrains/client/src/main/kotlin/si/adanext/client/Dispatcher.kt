package si.adanext.client

import kotlinx.serialization.json.*
import java.net.SocketException
import java.nio.file.FileSystemException
import java.util.UUID

val editorMethods: Set<String> = setOf(
    "experience", "capabilities", "listProjects", "createTask", "listTasks", "getTask", "ready", "start", "cancel",
    "subscribe", "unsubscribe", "chooseFolder", "inspectFolder", "importFolder", "snapshot", "projectUntracked",
    "changes", "files", "checks", "checkLog", "findings", "addFinding", "accept", "refine", "decide", "listAccounts",
)

val desktopMethods: Set<String> = editorMethods + setOf(
    "createAccount", "updateAccount", "removeAccount", "issueEnrollmentCode", "recoverAccount",
    "listSessions", "revokeSession", "listener", "setListener", "installListenerCertificate", "installDnsToken",
    "removeDnsToken", "importRoots", "browseRoot", "inspectInRoot", "importFromRoot", "allImportRoots",
    "addImportRoot", "removeImportRoot", "grantImportRoot", "revokeImportRoot", "members", "setMember",
    "removeMember", "setDefaultMode", "stopCounts", "stop", "finishQuit",
)

interface Caller {
    val id: String
    fun push(subId: String, message: JsonObject)
    fun alive(): Boolean
}

const val checkLogLimit = 1 shl 20
private const val changesLimit = 32 shl 20
private const val filesLimit = 4 shl 20
private const val maxFinding = 16 shl 10
private const val maxCommitPath = 4096
private const val maxSelected = 1000
private const val maxSecretAcks = 1000
private const val maxSecretReason = 1 shl 10
private const val folderTtlMs = 15 * 60 * 1000L
private const val maxSafeInteger = 9_007_199_254_740_991L

private val idPattern = Regex("[A-Za-z0-9_-]{1,128}")
private val commitPattern = Regex("(?:[0-9a-f]{40}|[0-9a-f]{64})")
private val secretFindingPattern = Regex("[A-Za-z0-9_-]{1,64}")
private val timeoutPattern = Regex("[0-9a-z.]{1,32}")
private val drivePath = Regex("^[A-Za-z]:[/\\\\]")
private val modes = setOf("readonly", "auto", "yolo")
private val decisions = setOf("allow", "deny")

internal fun isLocalFolder(value: String, os: String): Boolean =
    '\u0000' !in value && if (os == "win32") drivePath.containsMatchIn(value) else value.startsWith('/')

/** The JetBrains editor bridge. HTTP calls and folder picking run on the calling thread. */
class Dispatcher(
    private val client: AdaClient?,
    private val chooseFolder: ((Caller, String) -> String?)? = null,
    private val now: () -> Long = System::currentTimeMillis,
    private val openStream: ((String, (StreamMessage) -> Unit) -> EventStream)? = null,
    private val os: String = platform(),
) : AutoCloseable {
    private data class Folder(
        val path: String,
        val owner: String,
        val expires: Long,
        val project: String? = null,
        val snapshot: String? = null,
    )

    private class Subscription(val owner: String) {
        var stream: EventStream? = null
    }

    private val lock = Any()
    private val folders = mutableMapOf<String, Folder>()
    private val streams = mutableMapOf<String, Subscription>()
    @Volatile private var closed = false

    fun handle(caller: Caller, method: JsonElement?, args: JsonElement?): JsonObject {
        if (closed) return bridgeClosed()
        val name = method.stringValue()
        if (name == null || args !is JsonArray) {
            return refused("malformed_call", "a method name and an argument list are required")
        }
        if (name !in desktopMethods) return refused("malformed_call", "unknown method $name")
        if (name !in editorMethods) return refused("method_refused", "$name is not offered here")
        if (args.any { it is JsonObject && "path" in it }) {
            return refused("path_refused", "a folder enters only through the desktop's folder dialog")
        }
        return dispatch(caller, name, args) ?: refused("malformed_call", "malformed arguments for $name")
    }

    private fun dispatch(caller: Caller, name: String, args: JsonArray): JsonObject? {
        val first = args.getOrNull(0)
        val second = args.getOrNull(1)
        val third = args.getOrNull(2)
        return when (name) {
            "experience", "capabilities", "listAccounts", "listProjects", "listTasks" -> {
                if (args.isNotEmpty()) return null
                when (name) {
                    "listAccounts" -> forward(Call("GET", "/v1/accounts"))
                    "listProjects" -> forward(Call("GET", "/v1/projects", limit = listingLimit))
                    "listTasks" -> forward(Call("GET", "/v1/tasks", limit = listingLimit))
                    else -> forward(Call("GET", "/v1/$name"))
                }
            }
            "createTask" -> {
                if (args.size != 1 || first !is JsonObject || !isNewTask(first)) return null
                val result = forward(Call("POST", "/v1/tasks", first, idempotent = true))
                val snapshot = first["snapshot"]?.stringValue()
                if (result.succeeded() && snapshot != null) {
                    val owner = caller.id
                    synchronized(lock) {
                        folders.values.removeIf { it.owner == owner && it.snapshot == snapshot }
                    }
                }
                result
            }
            "chooseFolder" -> {
                if (args.isNotEmpty()) return null
                choose(caller)
            }
            "inspectFolder", "importFolder", "snapshot" -> {
                val handle = first.id() ?: return null
                when (name) {
                    "inspectFolder" -> {
                        if (args.size != 1) return null
                        val entry = folder(caller.id, handle) ?: return expired()
                        forward(Call("POST", "/v1/projects/inspect", buildJsonObject { put("path", entry.path) }, limit = changesLimit))
                    }
                    "importFolder" -> {
                        val label = second.stringValue() ?: return null
                        if (args.size != 2 || label.length > 200) return null
                        import(caller, handle, label)
                    }
                    else -> {
                        if (args.size != 2 || second !is JsonObject || !isSelection(second)) return null
                        snapshot(caller, handle, second)
                    }
                }
            }
            "projectUntracked" -> {
                val project = first.id() ?: return null
                if (args.size != 1) return null
                forward(Call("GET", "/v1/projects/$project/untracked", limit = changesLimit))
            }
            "getTask", "changes", "checks", "findings" -> {
                val task = first.id() ?: return null
                if (args.size != 1) return null
                if (name == "getTask") forward(Call("GET", "/v1/tasks/$task"))
                else forward(Call("GET", "/v1/tasks/$task/$name", limit = changesLimit))
            }
            "files" -> {
                val task = first.id() ?: return null
                val path = second.stringValue()?.takeIf(::isCommitPath) ?: return null
                if (args.size !in 2..3 || (args.size == 3 && third.stringValue() != "base")) return null
                if (!Charsets.UTF_8.newEncoder().canEncode(path)) return refused("internal", "URI malformed")
                val at = if (args.size == 3) "&at=base" else ""
                forward(Call("GET", "/v1/tasks/$task/files?path=${encodePathSegment(path)}$at", limit = filesLimit))
            }
            "checkLog" -> {
                val task = first.id() ?: return null
                val check = second.id() ?: return null
                if (args.size != 2) return null
                send { client ->
                    val log = client.callText("/v1/tasks/$task/checks/$check/log", checkLogLimit)
                    buildJsonObject {
                        put("text", log.text)
                        put("truncated", log.truncated)
                        put("partial", log.partial)
                    }
                }
            }
            "addFinding" -> {
                val task = first.id() ?: return null
                val body = second.stringValue() ?: return null
                if (args.size != 2 || body.length > maxFinding || body.all(::jsWhitespace)) return null
                forward(Call("POST", "/v1/tasks/$task/findings", buildJsonObject { put("body", body) }, idempotent = true))
            }
            "accept" -> {
                val task = first.id() ?: return null
                val revision = second.revision() ?: return null
                val commit = third.stringValue()?.takeIf(commitPattern::matches) ?: return null
                val generation = args.getOrNull(3)?.revision() ?: return null
                val secrets = args.getOrNull(4) as? JsonArray ?: return null
                if (args.size != 5 || !isSecretAcks(secrets)) return null
                val body = buildJsonObject {
                    put("commit", commit)
                    put("generation", generation)
                    put("secrets", secrets)
                }
                forward(Call("POST", "/v1/tasks/$task/accept", body, revision, idempotent = true))
            }
            "ready", "cancel", "start", "refine" -> {
                val task = first.id() ?: return null
                val revision = second.revision() ?: return null
                when (name) {
                    "ready", "cancel" -> if (args.size != 2) return null
                    "start" -> if (args.size != 3 || third !is JsonObject || !isPolicy(third)) return null
                    "refine" -> if (args.size != 3 || third !is JsonObject || !isRefine(third)) return null
                }
                forward(Call("POST", "/v1/tasks/$task/$name", third, revision, idempotent = true))
            }
            "decide" -> {
                val attempt = first.id() ?: return null
                val decision = second.stringValue() ?: return null
                if (args.size != 2 || decision !in decisions) return null
                val body = buildJsonObject { put("decision", decision) }
                forward(Call("POST", "/v1/attempts/$attempt/decision", body, idempotent = true))
            }
            "subscribe" -> {
                val subId = first.id() ?: return null
                val attempt = second.id() ?: return null
                if (args.size != 2) return null
                subscribe(caller, subId, attempt)
            }
            "unsubscribe" -> {
                val subId = first.id() ?: return null
                if (args.size != 1) return null
                unsubscribe(caller, subId)
            }
            else -> null
        }
    }

    private fun choose(caller: Caller): JsonObject {
        val picker = chooseFolder ?: return refused("malformed_call", "this shell has no folder dialog")
        val chosen = picker(caller, "Import a repository") ?: return ok(JsonNull)
        if (!isLocalFolder(chosen, os)) return refused("malformed_call", "the folder must be a local absolute path")
        val handle = UUID.randomUUID().toString()
        val owner = caller.id
        synchronized(lock) {
            if (closed) return bridgeClosed()
            val chosenAt = now()
            folders.values.removeIf { it.expires <= chosenAt }
            folders[handle] = Folder(chosen, owner, chosenAt + folderTtlMs)
        }
        return ok(buildJsonObject {
            put("handle", handle)
            put("path", chosen)
        })
    }

    private fun folder(owner: String, handle: String): Folder? = synchronized(lock) {
        val entry = folders[handle] ?: return null
        if (entry.expires <= now()) {
            folders.remove(handle)
            return null
        }
        entry.takeIf { it.owner == owner }
    }

    private fun import(caller: Caller, handle: String, label: String): JsonObject {
        val entry = folder(caller.id, handle) ?: return expired()
        val body = buildJsonObject {
            put("path", entry.path)
            put("name", label)
        }
        val result = forward(Call("POST", "/v1/projects", body, idempotent = true))
        val error = result["error"] as? JsonObject
        val project = if (result.succeeded()) result.valueId()
            else if (error?.get("code") == JsonPrimitive("already_imported")) (error["details"] as? JsonObject)?.get("project").id()
            else null
        if (project != null) synchronized(lock) {
            folders[handle]?.let { folders[handle] = it.copy(project = project) }
        }
        return result
    }

    private fun snapshot(caller: Caller, handle: String, selection: JsonObject): JsonObject {
        val entry = folder(caller.id, handle) ?: return expired()
        val project = entry.project ?: return refused("malformed_call", "import the folder before taking its snapshot")
        val result = forward(Call("POST", "/v1/projects/$project/snapshots", selection, idempotent = true))
        val snapshot = result.valueId()
        if (snapshot != null) synchronized(lock) {
            folders[handle]?.let { folders[handle] = it.copy(snapshot = snapshot) }
        }
        return result
    }

    private fun subscribe(caller: Caller, subId: String, attempt: String): JsonObject {
        val owner = caller.id
        val key = "$owner:$subId"
        val entry = Subscription(owner)
        val coordinator = synchronized(lock) {
            if (closed) return bridgeClosed()
            if (key in streams) return refused("malformed_call", "subscription $subId is already open")
            val client = client ?: return noEndpoint()
            streams[key] = entry
            client
        }
        // A push already past this check may land after unsubscribe returns; the page drops
        // events for a subscription it closed, and waiting here could deadlock on a callback.
        fun isCurrent() = synchronized(lock) { streams[key] === entry }
        val push: (StreamMessage) -> Unit = { message ->
            if (isCurrent() && caller.alive() && isCurrent()) caller.push(subId, message.toJson())
        }
        val stream = try {
            openStream?.invoke(attempt, push) ?: coordinator.openEventStream(StreamOptions(attempt, push))
        } catch (error: Throwable) {
            synchronized(lock) { streams.remove(key, entry) }
            throw error
        }
        val attached = synchronized(lock) {
            if (streams[key] !== entry) false
            else {
                entry.stream = stream
                true
            }
        }
        if (!attached) stream.close()
        return ok(JsonNull)
    }

    private fun unsubscribe(caller: Caller, subId: String): JsonObject {
        val key = "${caller.id}:$subId"
        val entry = synchronized(lock) { streams.remove(key) }
            ?: return refused("malformed_call", "no subscription $subId for this sender")
        entry.stream?.close()
        return ok(JsonNull)
    }

    fun drop(callerId: String) {
        val dropped = synchronized(lock) {
            streams.values.filter { it.owner == callerId }.also { streams.values.removeAll(it.toSet()) }
        }
        dropped.forEach { it.stream?.close() }
    }

    override fun close() {
        val dropped = synchronized(lock) {
            closed = true
            folders.clear()
            streams.values.toList().also { streams.clear() }
        }
        dropped.forEach { it.stream?.close() }
    }

    private fun forward(call: Call): JsonObject = send { it.call(call) }

    private fun send(request: (AdaClient) -> JsonElement?): JsonObject {
        val coordinator = client ?: return noEndpoint()
        return try {
            ok(request(coordinator) ?: JsonNull)
        } catch (error: Refusal) {
            refused(error.code, error.message.orEmpty(), error.status, error.requestId, error.details)
        } catch (error: BadResponse) {
            refused(error.code, error.message.orEmpty())
        } catch (error: InterruptedException) {
            Thread.currentThread().interrupt()
            throw error
        } catch (error: Exception) {
            when (error) {
                is AbsentEndpoint, is UnreachableEndpoint, is SocketException, is FileSystemException ->
                    refused("coordinator_unreachable", "adad is not reachable at ${coordinator.address}")
                else -> refused("internal", error.message ?: error.toString())
            }
        }
    }
}

private fun bridgeClosed() = refused("internal", "the bridge is closed")
private fun noEndpoint() = refused("coordinator_unreachable", "the shell was not told adad's pipe or socket")
private fun expired() = refused("folder_expired", "choose the folder again: this choice has expired or belongs to another window")

private fun ok(value: JsonElement) = buildJsonObject {
    put("ok", true)
    put("value", value)
}

private fun refused(
    code: String,
    message: String,
    status: Int = 0,
    requestId: String? = null,
    details: Map<String, JsonElement>? = null,
) = buildJsonObject {
    put("ok", false)
    put("error", buildJsonObject {
        put("code", code)
        put("status", status)
        put("message", message)
        requestId?.let { put("request_id", it) }
        details?.let { put("details", JsonObject(it)) }
    })
}

private fun JsonObject.succeeded() = this["ok"] == JsonPrimitive(true)
private fun JsonObject.valueId() = (this["value"] as? JsonObject)?.get("id").id()
private fun JsonElement?.stringValue() = (this as? JsonPrimitive)?.takeIf { it.isString }?.content
private fun JsonElement?.id() = stringValue()?.takeIf(idPattern::matches)
private fun JsonElement?.isBoolean() = this == JsonPrimitive(true) || this == JsonPrimitive(false)

private fun JsonElement?.safeInteger(): Long? {
    val number = (this as? JsonPrimitive)?.takeUnless { it.isString }?.doubleOrNull ?: return null
    if (number !in -maxSafeInteger.toDouble()..maxSafeInteger.toDouble()) return null
    val integer = number.toLong()
    return integer.takeIf { it.toDouble() == number }
}

private fun JsonElement?.revision() = safeInteger()?.takeIf { it >= 0 }

private fun JsonObject.hasKeys(required: Set<String>, optional: Set<String> = emptySet()) =
    keys.containsAll(required) && keys.all { it in required || it in optional }

private fun isStrings(value: JsonElement?, max: Int) =
    value is JsonArray && value.size <= max && value.all { it.stringValue() != null }

private fun isCheck(value: JsonElement): Boolean =
    value is JsonObject &&
        value.hasKeys(setOf("argv"), setOf("name", "workdir", "timeout", "max_output_bytes", "env")) &&
        isStrings(value["argv"], 256) && (value["argv"] as JsonArray).isNotEmpty() &&
        listOf("name", "workdir", "timeout").all { it !in value || value[it].stringValue() != null } &&
        ("max_output_bytes" !in value || value["max_output_bytes"].safeInteger() != null) &&
        ("env" !in value || isStrings(value["env"], 64))

private fun isNewTask(value: JsonObject): Boolean {
    val checks = value["checks"]
    return value.hasKeys(setOf("project", "objective"), setOf("criteria", "snapshot", "checks")) &&
        !value["project"].stringValue().isNullOrEmpty() &&
        !value["objective"].stringValue().isNullOrEmpty() &&
        ("criteria" !in value || value["criteria"].stringValue() != null) &&
        ("snapshot" !in value || value["snapshot"].id() != null) &&
        (checks == null || (checks is JsonArray && checks.size <= 16 && checks.all(::isCheck)))
}

private fun isSelection(value: JsonObject) =
    value.hasKeys(setOf("untracked", "include_sensitive"), setOf("include_changes")) &&
        isStrings(value["untracked"], maxSelected) && isStrings(value["include_sensitive"], maxSelected) &&
        ("include_changes" !in value || value["include_changes"].isBoolean())

private fun isPolicy(value: JsonObject) =
    value.hasKeys(setOf("backend", "model", "effort", "mode"), setOf("timeout", "max_turns")) &&
        listOf("backend", "model", "effort").all { value[it].stringValue() != null } &&
        value["mode"].stringValue() in modes &&
        ("timeout" !in value || value["timeout"].stringValue()?.let(timeoutPattern::matches) == true) &&
        ("max_turns" !in value || (value["max_turns"].safeInteger() ?: 0) > 0)

private fun isRefine(value: JsonObject) =
    value["acknowledge_provider_changes"].isBoolean() && isPolicy(JsonObject(value - "acknowledge_provider_changes"))

private fun isSecretAcks(value: JsonArray) =
    value.size <= maxSecretAcks && value.all { ack ->
        ack is JsonObject &&
            ack.hasKeys(setOf("finding", "kind"), setOf("reason")) &&
            ack["finding"].stringValue()?.let(secretFindingPattern::matches) == true &&
            ack["kind"].stringValue() in setOf("test", "real") &&
            ("reason" !in ack || ack["reason"].stringValue()?.let { it.length <= maxSecretReason && '\u0000' !in it } == true)
    }

private fun isCommitPath(value: String) = value.length <= maxCommitPath && '\u0000' !in value

// ECMAScript trim also includes BOM and excludes JVM-only whitespace such as U+001C.
private fun jsWhitespace(char: Char) =
    char in "\t\n\u000B\u000C\r \u00A0\u1680\u2028\u2029\u202F\u205F\u3000\uFEFF" || char in '\u2000'..'\u200A'
