package si.adanext.client

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.nio.file.Files
import java.nio.file.Path

class LocationTest {
    @Test
    fun `state defaults and overrides are platform specific`() {
        assertEquals(
            CoordinatorLocation("C:\\Users\\ada\\AppData\\Local\\AdaNext", "adad"),
            coordinatorLocation(mapOf("LOCALAPPDATA" to "C:/Users/ada/AppData/Local"), "C:/Users/ada", "win32"),
        )
        assertEquals(
            CoordinatorLocation("C:\\AdaNext", "adad"),
            coordinatorLocation(mapOf("LOCALAPPDATA" to "C:"), "", "win32"),
        )
        assertEquals(
            CoordinatorLocation("\\\\server\\share\\AdaNext", "adad"),
            coordinatorLocation(mapOf("LOCALAPPDATA" to "//server/share"), "", "win32"),
        )
        assertEquals(
            CoordinatorLocation("/state/adanext", "adad"),
            coordinatorLocation(mapOf("XDG_STATE_HOME" to "/state"), "/home/ada", "linux"),
        )
        assertEquals(
            CoordinatorLocation("/home/ada/.local/state/adanext", "adad"),
            coordinatorLocation(mapOf("XDG_STATE_HOME" to "relative"), "/home/ada", "darwin"),
        )
        for ((os, dir) in listOf("win32" to "D:\\state", "linux" to "/state", "darwin" to "/state")) {
            val env = mapOf("ADANEXT_STATE_DIR" to dir, "ADANEXT_NAME" to "editor_1")
            assertEquals(CoordinatorLocation(dir, "editor_1"), coordinatorLocation(env, "", os))
            assertThrows(IllegalArgumentException::class.java) {
                coordinatorLocation(env + ("ADANEXT_STATE_DIR" to "relative"), "", os)
            }
        }
        assertThrows(IllegalArgumentException::class.java) { coordinatorLocation(emptyMap(), "", "win32") }
    }

    @Test
    fun `endpoint checks names and SIDs and joins Unix paths`() {
        val location = CoordinatorLocation("/state/../ada", "editor_1")
        assertEquals("/ada/run/editor_1.sock", endpoint(location, "linux").address)
        assertEquals("\\\\.\\pipe\\adanext-editor_1-S-1-5-21-7", endpoint(location, "win32", "S-1-5-21-7").address)
        for (invalid in listOf("", "S-1-5", "S-1-5-21\n", "s-1-5-21")) {
            assertThrows(IllegalArgumentException::class.java) { endpoint(location, "win32", invalid) }
        }
        for (invalid in listOf("", "../bad", "a".repeat(65), "name\n")) {
            assertThrows(IllegalArgumentException::class.java) { endpoint(location.copy(name = invalid), "darwin") }
        }
    }

    @Test
    fun `main sources contain no TCP networking APIs`() {
        Files.walk(Path.of("src/main")).use { paths ->
            paths.filter { Files.isRegularFile(it) }.forEach { path ->
                assertFalse(usesTcp(Files.readString(path)), path.toString())
            }
        }
    }

    @Test
    fun `the networking scan catches implicit TCP and permits Unix channels`() {
        for (source in listOf(
            "SocketChannel.open()", "SocketChannel . open (peer)",
            "ServerSocketChannel.open()", "AsynchronousSocketChannel.open()",
            "DatagramChannel.open()", "AsynchronousServerSocketChannel.open()",
            "address.openConnection()", "address.toURL()",
        )) {
            assertTrue(usesTcp(source), source)
        }
        assertFalse(usesTcp("SocketChannel.open(\n    StandardProtocolFamily.UNIX\n)"))
    }

    private fun usesTcp(source: String): Boolean {
        val forbidden = Regex(
            """\b(?:java\.net\.http|Socket|ServerSocket|InetSocketAddress|InetAddress|URL|HttpURLConnection|DatagramSocket|ServerSocketChannel|AsynchronousSocketChannel|DatagramChannel|AsynchronousServerSocketChannel|openConnection|toURL)\b|\bStandardProtocolFamily\s*\.\s*INET\w*""",
        )
        val nonUnixSocket = Regex(
            """\bSocketChannel\s*\.\s*open\s*\((?!\s*(?:java\.net\.)?StandardProtocolFamily\s*\.\s*UNIX\s*,?\s*\))""",
        )
        return forbidden.containsMatchIn(source) || nonUnixSocket.containsMatchIn(source)
    }
}
