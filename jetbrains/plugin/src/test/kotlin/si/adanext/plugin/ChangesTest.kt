package si.adanext.plugin

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.Collections
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executor
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

class ChangesTest {
    private val base = "a".repeat(40)
    private val agent = "b".repeat(40)

    private inner class Host(
        val files: Map<String, String> = emptyMap(),
        val changed: String = "[]",
        val tasks: String = """[{"id":"t1","objective":"do it","state":"awaiting_review","attempt":{"id":"a1","tested_commit":"$agent"}}]""",
        val extra: String = "",
        override val followed: String? = null,
        val cancelled: Boolean = false,
        // The task's agent-changes commit now, which its root folder answers.
        val newest: String = agent,
    ) : ActionHost, ChangesHost {
        val reads: MutableList<String> = Collections.synchronizedList(mutableListOf())
        val notes = mutableListOf<String>()
        var active: Int? = null
        var picked = emptyList<String>()
        var opened: Pair<String, List<DiffEntry>>? = null

        fun changes() = Json.parseToJsonElement("""{"task":"t1","base":"$base","commit":"$agent","files":$changed$extra}""") as JsonObject

        override fun call(method: String, vararg args: JsonElement): JsonObject = Json.parseToJsonElement(when (method) {
            "listTasks" -> """{"ok":true,"value":$tasks}"""
            "changes" -> """{"ok":true,"value":${changes()}}"""
            else -> {
                val (path, side) = (args[1] as JsonPrimitive).content to if (args.size == 3) "base" else "agent"
                reads += "$side:$path"
                val commit = if (side == "base") base else newest
                (files["$side:$path"] ?: """"type":"tree"""".takeIf { path.isEmpty() })?.let { """{"ok":true,"value":{"commit":"$commit",$it}}""" }
                    ?: """{"ok":false,"error":{"code":"not_found","status":404,"message":"no such file"}}"""
            }
        }) as JsonObject

        override fun <T : Any> pick(title: String, items: List<PickItem<T>>, active: Int?): T? {
            this.active = active
            picked = items.map { it.label }
            return items.first().value
        }
        override fun trusted() = false
        override fun info(message: String) { notes += message }
        override fun error(message: String) { notes += "error: $message" }
        override fun follow(taskId: String) {}
        override fun confirm(message: String, button: String) = false
        override fun <T : Any> progress(title: String, work: (cancelled: () -> Boolean) -> T): T? =
            work { cancelled }.takeUnless { cancelled }
        override fun open(title: String, entries: List<DiffEntry>) { opened = title to entries }
    }

    private val direct = Executor { it.run() }
    private fun blob(text: String) = """"type":"blob","encoding":"utf-8","content":"$text""""
    private fun file(status: String, path: String, more: String = "") =
        """{"status":"$status","path":"$path","old_mode":"100644","new_mode":"100644"$more}"""

    @Test
    fun `each changed file pairs its sides`() {
        val host = Host(
            files = mapOf(
                "base:edit" to blob("old"), "agent:edit" to blob("new"),
                "base:before" to blob("b"), "agent:after" to blob("a"),
                "agent:added" to """"type":"blob","encoding":"base64","content":"AP8="""",
                "base:gone" to blob("g"),
            ),
            changed = "[${file("M", "edit")},${file("R090", "after", ""","old_path":"before"""")},${file("A", "added")},${file("D", "gone")}]",
        )
        val plan = planDiffs(host, host.changes(), direct)
        assertTrue(plan.skipped.isEmpty())
        assertEquals(listOf("edit" to "edit", "before" to "after", null to "added", "gone" to null), plan.entries.map { it.left?.path to it.right?.path })
        assertArrayEquals(byteArrayOf(0, -1), plan.entries[2].right!!.bytes)
        assertEquals("old" to "new", plan.entries[0].left!!.bytes.decodeToString() to plan.entries[0].right!!.bytes.decodeToString())
        // The root folder last, once: it says whether the deleted file's attempt is still the newest.
        assertEquals(setOf("base:edit", "agent:edit", "base:before", "agent:after", "agent:added", "base:gone"), host.reads.dropLast(1).toSet())
        assertEquals("agent:", host.reads.last())
        assertEquals(7, host.reads.size)
    }

    @Test
    fun `what the diff view cannot show is named with its reason, mostly without a read`() {
        val host = Host(
            files = mapOf(
                "base:big" to blob("x"), "agent:big" to """"type":"blob","truncated":true,"content":"x"""",
                "base:tree" to """"type":"tree"""", "agent:tree" to blob("x"),
            ),
            changed = "[" + listOf(
                file("M", "image", ""","binary":true"""),
                """{"status":"T","path":"link","old_mode":"100644","new_mode":"120000"}""",
                """{"status":"M","path":"module","old_mode":"160000","new_mode":"160000"}""",
                file("M", "caf\\ufffd", ""","path_raw":"Y2Fm6Q==""""),
                file("R100", "renamed", ""","old_path":"caf\\ufffd","old_path_raw":"Y2Fm6Q==""""),
                file("M", "big"), file("M", "tree"), file("M", "missing"),
            ).joinToString(",") + "]",
        )
        val plan = planDiffs(host, host.changes(), direct)
        assertTrue(plan.entries.isEmpty())
        assertEquals(
            listOf("binary", "a symbolic link", "a submodule", "its name is not UTF-8", "its name is not UTF-8", "over the 1 MiB read limit", "not a file there", "no such file"),
            plan.skipped.map { it.reason },
        )
        assertTrue(host.reads.all { it.substringAfter(':') in setOf("big", "tree", "missing") })
    }

    @Test
    fun `a side that answers another commit opens no mixed diff`() {
        // The base answers as asked; a refine moved the task on before the other side was read.
        val moved = """{"ok":true,"value":{"commit":"${"c".repeat(40)}",${blob("newer")}}}"""
        // A deleted file reads only its base, which both attempts share: it would still open alone.
        val host = Host(files = mapOf("base:edit" to blob("old"), "base:gone" to blob("g")), changed = "[${file("D", "gone")},${file("M", "edit")}]")
        val between = object : ActionHost by host {
            override fun call(method: String, vararg args: JsonElement) =
                if (method == "files" && args.size == 2) Json.parseToJsonElement(moved) as JsonObject else host.call(method, *args)
        }
        val plan = planDiffs(between, host.changes(), direct)
        assertTrue(plan.entries.isEmpty())
        assertEquals(setOf(Skipped("edit", "the task has newer changes"), Skipped("gone", "the task has newer changes")), plan.skipped.toSet())
    }

    @Test
    fun `a file a newer attempt removed opens no mixed diff`() {
        // Not found names no commit. The deleted file was read before, and would open alone.
        val host = Host(
            files = mapOf("base:gone" to blob("g"), "base:edit" to blob("old")),
            changed = "[${file("D", "gone")},${file("M", "edit")},${file("A", "added")}]",
            newest = "c".repeat(40),
        )
        val plan = planDiffs(host, host.changes(), direct)
        assertTrue(plan.entries.isEmpty())
        assertEquals(setOf("gone", "edit", "added").map { Skipped(it, "the task has newer changes") }.toSet(), plan.skipped.toSet())
    }

    @Test
    fun `deleted files alone open only while their attempt is the newest`() {
        // Every attempt answers the same base for them.
        val files = mapOf("base:a" to blob("a"), "base:b" to blob("b"), "agent:c" to blob("c"))
        val gone = "${file("D", "a")},${file("D", "b")}"
        val current = Host(files, "[$gone]")
        assertEquals(listOf("a", "b"), planDiffs(current, current.changes(), direct).entries.map { it.path })
        assertEquals(1, current.reads.count { it == "agent:" })
        val replaced = Host(files, "[$gone]", newest = "c".repeat(40))
        val plan = planDiffs(replaced, replaced.changes(), direct)
        assertTrue(plan.entries.isEmpty())
        assertEquals(listOf("a", "b").map { Skipped(it, "the task has newer changes") }, plan.skipped)
        // When the task cannot be read, only what names its own commit opens.
        val host = Host(files, "[$gone,${file("A", "c")}]")
        val unsure = planDiffs(busy(host), host.changes(), direct)
        assertEquals(listOf("c"), unsure.entries.map { it.path })
        assertEquals(listOf("a", "b").map { Skipped(it, "the store is busy") }, unsure.skipped)
    }

    // The task's root folder cannot be read, its files can.
    private fun busy(host: Host) = object : ActionHost by host {
        override fun call(method: String, vararg args: JsonElement) =
            if ((args[1] as JsonPrimitive).content.isNotEmpty()) host.call(method, *args)
            else Json.parseToJsonElement("""{"ok":false,"error":{"code":"busy","status":503,"message":"the store is busy"}}""") as JsonObject
    }

    @Test
    fun `a missing file is not taken for one a newer attempt removed`() {
        val host = Host(changed = "[${file("A", "added")}]")
        assertEquals(listOf(Skipped("added", "no such file")), planDiffs(host, host.changes(), direct).skipped)
        assertEquals(listOf("agent:added", "agent:"), host.reads)
        // Nor when the task cannot be read.
        assertEquals(listOf(Skipped("added", "the store is busy")), planDiffs(busy(host), host.changes(), direct).skipped)
    }

    @Test
    fun `changes past the limit in all are named, not kept in memory`() {
        val names = (1..9).map { "f$it" }
        val host = Host(names.associate { "agent:$it" to blob("0123456789") }, names.joinToString(",", "[", "]") { file("A", it) })
        val plan = planDiffs(host, host.changes(), direct, limit = 35)
        assertEquals(names.take(4), plan.entries.map { it.path })
        assertEquals(names.drop(4), plan.skipped.map { it.path })
        assertEquals(4, host.reads.size)
    }

    @Test
    fun `four files are read at a time`() {
        val names = (1..9).map { "f$it" }
        val host = Host(names.associate { "agent:$it" to blob("x") }, names.joinToString(",", "[", "]") { file("A", it) })
        val reading = AtomicInteger()
        val most = AtomicInteger()
        val four = CountDownLatch(4)
        val counted = object : ActionHost by host {
            override fun call(method: String, vararg args: JsonElement): JsonObject {
                most.accumulateAndGet(reading.incrementAndGet(), ::maxOf)
                four.countDown()
                // The first four wait for one another, so a sequential read never gets past them.
                four.await(5, TimeUnit.SECONDS)
                Thread.sleep(20)
                reading.decrementAndGet()
                return host.call(method, *args)
            }
        }
        val pool = Executors.newFixedThreadPool(8)
        try {
            val plan = planDiffs(counted, host.changes(), pool)
            assertEquals(names, plan.entries.map { it.path })
        } finally {
            pool.shutdown()
        }
        assertEquals(4, most.get())
    }

    @Test
    fun `a reading cancelled part-way reads nothing more`() {
        val names = (1..9).map { "f$it" }
        val host = Host(names.associate { "agent:$it" to blob("x") }, names.joinToString(",", "[", "]") { file("A", it) })
        val plan = planDiffs(host, host.changes(), direct, cancelled = { host.reads.size >= 4 })
        assertEquals(4, host.reads.size)
        assertEquals(names.take(4), plan.entries.map { it.path })
    }

    @Test
    fun `the tasks with changes are offered, the followed one preselected`() {
        fun task(id: String, commit: String) = """{"id":"$id","objective":"do $id","state":"accepted","attempt":{"id":"a","tested_commit":"$commit"}}"""
        val tasks = "[${task("t0", "")},${task("t1", agent)},${task("t2", agent)},{\"id\":\"t3\",\"objective\":\"do t3\",\"state\":\"ready\",\"attempt\":null}]"
        val host = Host(mapOf("agent:x" to blob("x")), "[${file("A", "x")}]", tasks, followed = "t2")
        showChanges(host, host, direct)
        assertEquals(listOf("do t1", "do t2"), host.picked)
        assertEquals(1, host.active)
        assertEquals("Ada: the changes of \"do t1\"", host.opened!!.first)
        assertTrue(host.notes.isEmpty())
        val other = Host(mapOf("agent:x" to blob("x")), "[${file("A", "x")}]", tasks, followed = "t9")
        showChanges(other, other, direct)
        assertNull(other.active)
    }

    @Test
    fun `an agent's names are inert and long lists are cut short`() {
        val names = listOf("<html><img src=x>", "a\\u202eb") + (1..10).map { "n$it" }
        val host = Host(changed = names.joinToString(",", "[", "]") { file("M", it, ""","binary":true""") }, extra = ""","files_truncated":true,"total":99""")
        showChanges(host, host, direct)
        assertNull(host.opened)
        val note = host.notes.single()
        assertTrue(note.startsWith("Not opened: <U+003C>html><img src=x> (binary), a<U+202E>b (binary), "), note)
        assertTrue(note.endsWith("n8 (binary) and 2 more. Ada lists 12 of the 99 changed files."), note)
    }

    @Test
    fun `nothing opens when there is nothing to show or the reading is cancelled`() {
        for ((host, note) in listOf(
            Host(tasks = "[]") to "No task has changes yet.",
            Host() to "\"do it\" changed no file.",
        )) {
            showChanges(host, host, direct)
            assertEquals(note, host.notes.single())
            assertNull(host.opened)
        }
        val cancelled = Host(changed = "[${file("A", "x")}]", cancelled = true)
        showChanges(cancelled, cancelled, direct)
        assertNull(cancelled.opened)
        assertFalse(cancelled.reads.isNotEmpty())
        assertTrue(cancelled.notes.isEmpty())
    }
}
