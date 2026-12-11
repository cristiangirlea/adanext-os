package si.adanext.client

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.IOException
import java.nio.file.Path

class LaunchTest {
    @Test
    fun `a running coordinator never launches`() {
        findOrStart(Path.of("state"), { true }, { error("unexpected launch") })
    }

    @Test
    fun `authentication failure never launches`() {
        assertThrows(EndpointAuthenticationError::class.java) {
            findOrStart(Path.of("state"), { throw EndpointAuthenticationError() }, { error("unexpected launch") })
        }
    }

    @Test
    fun `the serving timeout starts at launcher exit and tolerates a slow answer`() {
        var now = 0L
        findOrStart(Path.of("state"), {
            when (now) {
                60_000L -> throw RequestTimeout()
                60_100L -> true
                else -> false
            }
        }, { { if (now >= 60_000) LauncherExit(0, 60_000) else null } }, 500, { now }, { now += it })
        assertEquals(60_100L, now)
    }

    @Test
    fun `the endpoint can answer before the launcher exits`() {
        var now = 0L
        findOrStart(Path.of("state"), { now == 100L }, { { null } }, 500, { now }, { now += it })
        assertEquals(100L, now)
    }

    @Test
    fun `an exit observed after the launch deadline is ignored`() {
        var now = 0L
        val error = assertThrows(IOException::class.java) {
            findOrStart(Path.of("state"), { false }, {
                now = 75_001
                { LauncherExit(3, now) }
            }, now = { now }, sleep = { now += it })
        }
        assertTrue(error.message!!.contains("timed out waiting for adad's launcher to finish"))
        assertTrue(error.message!!.contains("startup.log"))
    }

    @Test
    fun `reports distinct launcher and serving failures with the startup log`() {
        fun fail(probe: (Long) -> Boolean, exit: (Long) -> LauncherExit?): IOException {
            var now = 0L
            return assertThrows(IOException::class.java) {
                findOrStart(Path.of("state"), probe, { { exit(now) } }, 500, { now }, { now += it })
            }.also { assertTrue(it.message!!.contains("startup.log")) }
        }
        assertTrue(fail({ false }, { null }).message!!.contains("launcher to finish"))
        assertTrue(fail({ false }, { LauncherExit(3, 0) }).message!!.contains("exit code 3"))
        assertTrue(fail({ false }, { LauncherExit(0, 0) }).message!!.contains("adad to start"))
        var initial = true
        val error = fail({
            if (!initial) throw RequestTimeout()
            initial = false
            false
        }, { LauncherExit(0, 0) })
        assertTrue(error.cause is RequestTimeout)
    }
}
