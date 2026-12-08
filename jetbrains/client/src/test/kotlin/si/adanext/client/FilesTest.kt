package si.adanext.client

import kotlinx.serialization.json.*
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import java.nio.file.Files
import java.nio.file.Path
import java.util.Base64
import java.util.concurrent.TimeUnit

class FilesTest {
    @TempDir
    internal lateinit var scratch: Path

    @Test
    fun `real adad reads a file with an encoded path from the attempt and its base`() {
        val fixture = Fixture(scratch)
        fixture.coordinator().use { peer ->
            val repo = Files.createDirectory(scratch.resolve("repo"))
            git(repo, "init", "-q", "-b", "main")
            git(repo, "config", "user.email", "fixture@example.invalid")
            git(repo, "config", "user.name", "Fixture")
            git(repo, "config", "core.autocrlf", "false")
            val source = Files.createDirectory(repo.resolve("src")).resolve("a b.txt")
            val text = "fixture source\n"
            Files.writeString(source, text)
            git(repo, "add", ".")
            git(repo, "commit", "-q", "-m", "fixture source")

            val client = fixture.client
            fun post(path: String, body: JsonObject? = null, revision: Long? = null): JsonObject =
                client.call(Call("POST", path, body, revision, idempotent = true))!!.jsonObject
            val project = post("/v1/projects", buildJsonObject {
                put("path", repo.toString())
                put("name", "File fixture")
            }).getValue("id").jsonPrimitive.content
            val snapshot = post("/v1/projects/$project/snapshots", buildJsonObject {
                put("untracked", JsonArray(emptyList()))
                put("include_sensitive", JsonArray(emptyList()))
            }).getValue("id").jsonPrimitive.content
            val draft = post("/v1/tasks", buildJsonObject {
                put("project", project)
                put("objective", "complete with files")
                put("snapshot", snapshot)
            })
            val task = "/v1/tasks/${draft.getValue("id").jsonPrimitive.content}"
            val ready = post("$task/ready", revision = draft.getValue("revision").jsonPrimitive.long)
            post("$task/start", buildJsonObject {
                put("backend", "codex")
                put("model", "")
                put("effort", "")
                put("mode", "auto")
            }, ready.getValue("revision").jsonPrimitive.long)
            val attempt = client.call(Call("GET", task))!!.jsonObject.getValue("attempt")
                .jsonObject.getValue("id").jsonPrimitive.content
            post("/v1/attempts/$attempt/decision", buildJsonObject { put("decision", "allow") })
            var info = JsonObject(emptyMap())
            eventually({ "$info\n${peer.output()}" }) {
                info = client.call(Call("GET", task))!!.jsonObject
                info["attempt"]?.jsonObject?.get("state") == JsonPrimitive("ended_ok")
            }
            val path = "$task/files?path=src%2Fa%20b.txt"
            for (route in listOf(path, "$path&at=base")) {
                val answer = client.call(Call("GET", route))!!.jsonObject
                val base64 = Base64.getEncoder().encodeToString(text.toByteArray())
                assertTrue(answer.values.any { it == JsonPrimitive(text) || it == JsonPrimitive(base64) }, answer.toString())
            }
        }
    }

    private fun git(repo: Path, vararg args: String) {
        val log = Files.createTempFile(scratch, "git-", ".log")
        val process = ProcessBuilder("git", *args).directory(repo.toFile())
            .redirectErrorStream(true).redirectOutput(log.toFile()).start()
        try {
            assertTrue(process.waitFor(10, TimeUnit.SECONDS), "git timed out")
            assertTrue(process.exitValue() == 0, Files.readString(log))
        } finally {
            if (process.isAlive) process.destroyForcibly()
        }
    }
}
