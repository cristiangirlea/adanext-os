package si.adanext.client

import kotlinx.serialization.json.*
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.TestFactory
import org.junit.jupiter.api.io.TempDir
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.attribute.PosixFilePermissions
import java.util.HexFormat
import java.util.Locale
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

private val requestHeaders = listOf("Accept", "Content-Type", "If-Match", "Idempotency-Key")

class ContractTest {
    @TempDir
    internal lateinit var scratch: Path

    @TestFactory
    fun editorContract(): List<DynamicTest> {
        val path = Path.of(System.getProperty("adanext.editorContract"))
        val contract = fields(Json.parseToJsonElement(Files.readString(path)), setOf("editorMethods", "scenarios"))
        val methods = strings(contract["editorMethods"])
        val scenarios = contract.getValue("scenarios").jsonArray.map(::scenario)
        return listOf(DynamicTest.dynamicTest("lists the editor methods exactly once") {
            assertEquals(editorMethods.sorted(), methods.sorted())
        }) + scenarios.map { fixture ->
            DynamicTest.dynamicTest(fixture.getValue("name").jsonPrimitive.content) { runScenario(fixture) }
        }
    }

    private fun scenario(value: JsonElement): JsonObject {
        val scenario = fields(value, setOf("name", "steps"), setOf("distinct"))
        string(scenario["name"])
        scenario["distinct"]?.let(::strings)
        val steps = scenario.getValue("steps").jsonArray
        assertTrue(steps.isNotEmpty())
        steps.forEach(::validateStep)
        return scenario
    }

    private fun validateStep(value: JsonElement) {
        val local = "local" in value.jsonObject
        val required = setOf("caller", "method", "args") + if (local) setOf("local") else setOf("request", "response", "result")
        val step = fields(value, required, setOf("chooseFolder", "advanceMs", "stream"))
        string(step["caller"])
        step["chooseFolder"]?.takeUnless { it is JsonNull }?.let(::string)
        step["advanceMs"]?.let { assertTrue(integer(it) in 0..9_007_199_254_740_991L) }
        step["stream"]?.let {
            val stream = fields(it, setOf("opened", "closed"))
            strings(stream["opened"])
            strings(stream["closed"])
        }
        if (local) {
            bridgeResult(step["local"])
        } else {
            val request = fields(step["request"], setOf("method", "path", "headers"), setOf("body", "bodyText"))
            string(request["method"])
            request["bodyText"]?.let(::string)
            fields(request["headers"], requestHeaders.toSet())
            val text = "text" in step.getValue("response").jsonObject
            val response = fields(step["response"], setOf("status", "headers", if (text) "text" else "json"))
            assertTrue(integer(response["status"]) in 200..599)
            response.getValue("headers").jsonObject.values.forEach(::string)
            if (text) string(response["text"])
            bridgeResult(step["result"])
        }
    }

    private fun bridgeResult(value: JsonElement?) {
        if (value?.jsonObject?.get("ok") == JsonPrimitive(true)) {
            fields(value, setOf("ok", "value"))
        } else {
            val result = fields(value, setOf("ok", "error"))
            assertEquals(JsonPrimitive(false), result["ok"])
            val error = fields(result["error"], setOf("code", "status", "message"), setOf("request_id", "details"))
            string(error["code"])
            string(error["message"])
            integer(error["status"])
            error["request_id"]?.let(::string)
            if ("details" in error) assertInstanceOf(JsonObject::class.java, error["details"])
        }
    }

    private fun runScenario(scenario: JsonObject) {
        val os = platform()
        val bindings = Bindings(if (os == "win32") """C:\work\repo""" else "/work/repo")
        val state = Files.createTempDirectory(scratch, "wire-")
        val token = ByteArray(32) { it.toByte() }
        val tokenFile = Files.write(state.resolve("adad.token"), token)
        if (os != "win32") Files.setPosixFilePermissions(tokenFile, PosixFilePermissions.fromString("rw-------"))
        var reply: Reply? = null
        var wireCalls = 0
        val connections = mutableListOf<ContractTransport>()
        val client = AdaClient(Endpoint("contract-fixture", state.toString(), os == "win32")) { _, _ ->
            wireCalls++
            val scripted = requireNotNull(reply) { "unexpected connection" }
            ContractTransport(token, scripted.bytes()).also(connections::add)
        }
        var now = 0L
        var pick: String? = null
        val picks = mutableListOf<Pair<String, String>>()
        val opened = mutableListOf<String>()
        val closed = mutableListOf<String>()
        Dispatcher(client, chooseFolder = { caller, title ->
            picks += caller.id to title
            pick
        }, now = { now }, openStream = { attemptId, _ ->
            opened += attemptId
            object : EventStream {
                override fun close() { closed += attemptId }
            }
        }, os = os).use { dispatcher ->
            scenario.getValue("steps").jsonArray.forEachIndexed { index, item ->
                val step = item.jsonObject
                try {
                    now += step["advanceMs"]?.let(::integer) ?: 0L
                    pick = bindings.resolve(step["chooseFolder"] ?: JsonNull).takeUnless { it is JsonNull }?.let(::string)
                    wireCalls = 0
                    connections.clear()
                    picks.clear()
                    opened.clear()
                    closed.clear()
                    reply = step["response"]?.jsonObject?.let { response ->
                        Reply(integer(response["status"]).toInt(),
                            response.getValue("headers").jsonObject.mapValues { (_, value) -> string(value) },
                            response["text"]?.let(::string) ?: bindings.resolve(response.getValue("json")).toString())
                    }
                    val caller = object : Caller {
                        override val id = string(step["caller"])
                        override fun alive() = true
                        override fun push(subId: String, message: JsonObject) = Unit
                    }
                    val actual = dispatcher.handle(caller, step["method"], bindings.resolve(step.getValue("args")))
                    if ("local" in step) {
                        assertEquals(0, wireCalls)
                        bindings.compare(actual, step.getValue("local"))
                    } else {
                        assertEquals(1, wireCalls)
                        val connection = connections.single()
                        assertTrue(connection.closed, "the HTTP connection must close")
                        val expected = step.getValue("request").jsonObject
                        val (request, bodyText) = requestFrom(connection.written())
                        expected["bodyText"]?.let { assertEquals(string(it), bodyText) }
                        bindings.compare(request, JsonObject(expected - "bodyText"))
                        bindings.compare(actual, step.getValue("result"))
                    }
                    val expectedPicks = if ("chooseFolder" in step) listOf(caller.id to "Import a repository") else emptyList()
                    assertEquals(expectedPicks, picks)
                    val stream = step["stream"]?.jsonObject
                    assertEquals(stream?.get("opened")?.let(::strings) ?: emptyList<String>(), opened)
                    assertEquals(stream?.get("closed")?.let(::strings) ?: emptyList<String>(), closed)
                } catch (error: AssertionError) {
                    throw AssertionError("step ${index + 1} (${step["caller"]}: ${step["method"]})", error)
                } catch (error: Exception) {
                    throw AssertionError("step ${index + 1} (${step["caller"]}: ${step["method"]})", error)
                }
            }
            bindings.distinct(scenario["distinct"]?.let(::strings) ?: emptyList())
        }
    }

    private data class Reply(val status: Int, val headers: Map<String, String>, val body: String) {
        fun bytes(): ByteArray {
            val output = ByteArrayOutputStream()
            fun line(value: String) = output.writeBytes("$value\r\n".toByteArray(Charsets.ISO_8859_1))
            val content = body.toByteArray(Charsets.UTF_8)
            val chunked = headers.entries.any { it.key.equals("Transfer-Encoding", ignoreCase = true) && it.value == "chunked" }
            line("HTTP/1.1 $status Scripted")
            headers.forEach { (name, value) -> line("$name: $value") }
            if (!chunked) line("Content-Length: ${content.size}")
            line("")
            if (chunked) {
                for (offset in content.indices step 4) {
                    val size = minOf(4, content.size - offset)
                    line(size.toString(16))
                    output.write(content, offset, size)
                    line("")
                }
                line("0")
                line("")
            } else {
                output.writeBytes(content)
            }
            return output.toByteArray()
        }
    }
}

private fun requestFrom(bytes: ByteArray): Pair<JsonObject, String> {
    val wire = bytes.toString(Charsets.ISO_8859_1)
    val headEnd = wire.indexOf("\r\n\r\n")
    assertTrue(headEnd >= 0, "HTTP request headers must be terminated")
    val lines = wire.substring(0, headEnd).split("\r\n")
    val start = lines.first().split(" ")
    assertEquals(3, start.size)
    assertEquals("HTTP/1.1", start[2])
    val headers = mutableMapOf<String, String>()
    for (line in lines.drop(1)) {
        assertTrue(':' in line, "malformed request header $line")
        val key = line.substringBefore(':').lowercase(Locale.ROOT)
        assertNull(headers.put(key, line.substringAfter(':').trim()), "duplicate request header $key")
    }
    val body = bytes.copyOfRange(headEnd + 4, bytes.size)
    assertEquals(if (body.isEmpty()) null else body.size.toString(), headers["content-length"])
    val text = body.toString(Charsets.UTF_8)
    return buildJsonObject {
        put("method", start[0])
        put("path", start[1])
        putJsonObject("headers") {
            for (name in requestHeaders) put(name, headers[name.lowercase(Locale.ROOT)]?.let(::JsonPrimitive) ?: JsonNull)
        }
        if (text.isNotEmpty()) put("body", requireNotNull(parseJson(text)) { "request body is not JSON" })
    } to text
}

private class ContractTransport(private val token: ByteArray, private val response: ByteArray) : Transport {
    private val request = ByteArrayOutputStream()
    private var input: ByteArrayInputStream? = null
    var closed = false
        private set

    fun written(): ByteArray = request.toByteArray()

    override fun write(data: ByteBuffer, deadline: Deadline) {
        val bytes = ByteArray(data.remaining()).also(data::get)
        if (input != null) {
            request.writeBytes(bytes)
            return
        }
        val greeting = bytes.toString(Charsets.US_ASCII)
        assertTrue(Regex("ADANEXT1 [a-f0-9]{64}\n").matches(greeting))
        val hex = HexFormat.of()
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(token, "HmacSHA256"))
        mac.update("adanext-endpoint-v1".toByteArray(Charsets.US_ASCII))
        val proof = hex.formatHex(mac.doFinal(hex.parseHex(greeting.substringAfter(' ').trimEnd('\n'))))
        input = ByteArrayInputStream(("$proof\n").toByteArray(Charsets.US_ASCII))
    }

    override fun read(data: ByteBuffer, deadline: Deadline): Int {
        val source = if (request.size() == 0) requireNotNull(input) else responseInput
        val part = source.readNBytes(minOf(19, data.remaining()))
        if (part.isEmpty()) return -1
        data.put(part)
        return part.size
    }

    private val responseInput = ByteArrayInputStream(response)

    override fun close() { closed = true }
}

private val uuid = Regex("[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")

private class Bindings(private val folder: String) {
    private val values = mutableMapOf<String, String>()

    fun resolve(value: JsonElement, match: Boolean = false): JsonElement = when (value) {
        is JsonArray -> JsonArray(value.map { resolve(it, match) })
        is JsonObject -> when {
            "\$ref" in value -> {
                fields(value, setOf("\$ref"))
                JsonPrimitive(get(string(value["\$ref"])))
            }
            "\$match" in value -> {
                assertTrue(match, "match directives belong in expectations")
                fields(value, setOf("\$match", "bind"))
                assertEquals("uuid", string(value["\$match"]))
                string(value["bind"])
                value
            }
            else -> JsonObject(value.mapValues { (_, item) -> resolve(item, match) })
        }
        else -> if (value == JsonPrimitive("<folder>")) JsonPrimitive(folder) else value
    }

    fun compare(actual: JsonElement, expected: JsonElement) = compareResolved(actual, resolve(expected, match = true))

    private fun compareResolved(actual: JsonElement, expected: JsonElement) {
        when (expected) {
            is JsonObject -> if ("\$match" in expected) {
                val value = string(actual)
                assertTrue(uuid.matches(value), "expected a UUID, got $value")
                val name = string(expected["bind"])
                assertNull(values.putIfAbsent(name, value), "duplicate binding $name")
            } else {
                val objectValue = fields(actual, expected.keys)
                for ((key, item) in expected) compareResolved(objectValue.getValue(key), item)
            }
            is JsonArray -> {
                val items = assertInstanceOf(JsonArray::class.java, actual)
                assertEquals(expected.size, items.size)
                expected.forEachIndexed { index, item -> compareResolved(items[index], item) }
            }
            else -> {
                val expectedNumber = number(expected)
                val actualNumber = number(actual)
                if (expectedNumber != null && actualNumber != null) {
                    assertTrue(expectedNumber == actualNumber, "expected $expected, got $actual")
                } else {
                    assertEquals(expected, actual)
                }
            }
        }
    }

    fun distinct(names: List<String>) = assertEquals(names.size, names.map(::get).toSet().size, "bindings must be distinct")

    private fun get(name: String): String = values[name] ?: error("unbound name $name")
}

private fun fields(value: JsonElement?, required: Set<String>, optional: Set<String> = emptySet()): JsonObject {
    val obj = assertInstanceOf(JsonObject::class.java, value)
    assertTrue(obj.keys.containsAll(required), "missing fields ${required - obj.keys}")
    assertTrue(obj.keys.all { it in required || it in optional }, "unknown fields ${obj.keys - required - optional}")
    return obj
}

private fun strings(value: JsonElement?): List<String> = assertInstanceOf(JsonArray::class.java, value).map(::string)

private fun string(value: JsonElement?): String {
    val primitive = assertInstanceOf(JsonPrimitive::class.java, value)
    assertTrue(primitive.isString, "expected a string, got $primitive")
    return primitive.content
}

private fun number(value: JsonElement?): Double? = (value as? JsonPrimitive)?.takeUnless { it.isString }?.doubleOrNull

private fun integer(value: JsonElement?): Long {
    val number = requireNotNull(number(value)) { "expected an integer, got $value" }
    val integer = number.toLong()
    assertTrue(integer.toDouble() == number, "expected an integer, got $value")
    return integer
}
