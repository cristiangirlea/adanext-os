package si.adanext.plugin

import com.intellij.openapi.components.RoamingType
import com.intellij.openapi.components.State
import com.intellij.openapi.diagnostic.DefaultLogger
import com.intellij.openapi.progress.ProcessCanceledException
import com.intellij.openapi.wm.StatusBar
import com.intellij.openapi.wm.StatusBarWidget
import com.intellij.platform.runtime.product.ProductMode
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import si.adanext.client.EndpointAuthenticationError
import java.lang.reflect.Proxy
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

class DiscoveryTest {
    @Test
    fun `a failed connection warns once with its cause and keeps its tooltip until a successful retry`() {
        val cause = java.io.IOException("no answer")
        val failure = IllegalStateException("coordinator unavailable", cause)
        val warnings = mutableListOf<Throwable?>()
        val log = object : DefaultLogger("test") {
            override fun warn(message: String, t: Throwable?) {
                warnings += t
            }
        }
        var online = false
        val connector = Connector(
            { it.run() }, { ProductMode.MONOLITH },
            probe = { if (!online) throw failure else true },
            binary = { null }, start = {}, refresh = {}, logger = log,
        )
        assertEquals(ConnectionStatus.FAILED, connector.connect().join())
        assertEquals(failure.message, connector.tooltip())
        assertEquals(listOf(failure), warnings)
        assertEquals(cause, warnings.single()?.cause)
        online = true
        assertEquals(ConnectionStatus.CONNECTED, connector.connect().join())
        assertEquals(ConnectionStatus.CONNECTED.tooltip, connector.tooltip())
        assertEquals(1, warnings.size)
    }

    @Test
    fun `only absolute paths count and an invalid setting shadows the environment`() {
        for (path in listOf("adad", "C:adad.exe", "\\adad.exe", "\\\\host\\share\\adad.exe", "\\\\?\\C:\\adad.exe")) {
            assertNull(resolveBinary(path, "D:/adad.exe", windows = true))
            assertNull(resolveBinary(null, path, windows = true))
        }
        assertNull(resolveBinary(null, null, windows = true))
        assertNull(resolveBinary(null, "", windows = true))
        assertNull(resolveBinary(null, "", windows = false))
        assertNull(resolveBinary(" C:/adad.exe ", "D:/adad.exe", windows = true))
        assertNull(resolveBinary(null, " C:/adad.exe ", windows = true))
        assertNull(resolveBinary(null, "C:/adad.exe ", windows = true))
        assertNull(resolveBinary(null, "/opt/adad ", windows = false))
        assertNull(resolveBinary(null, "//?/C:/adad.exe", windows = true))
        assertNull(resolveBinary("//?/C:/adad.exe", "D:/adad.exe", windows = true))
        assertEquals("D:/adad.exe", resolveBinary("", "D:/adad.exe", windows = true))
        assertNull(resolveBinary("bin/adad", "/bin/adad", windows = false))
        assertEquals("/bin/adad", resolveBinary(null, "/bin/adad", windows = false))
        assertEquals("C:/adad.exe", resolveBinary("C:/adad.exe", "D:/adad.exe", windows = true))
    }

    @Test
    fun `the application setting does not roam`() {
        val state = CoordinatorSettings::class.java.getAnnotation(State::class.java)
        assertEquals(RoamingType.DISABLED, state.storages.single().roamingType)
    }

    @Test
    fun `interruption restores the flag and cancellation escapes without a warning`() {
        val interruption = InterruptedException()
        val reported = mutableListOf<Throwable>()
        try {
            assertEquals(ConnectionStatus.FAILED, connectionResult({ reported += it }) { throw interruption })
            assertEquals(true, Thread.currentThread().isInterrupted)
        } finally {
            Thread.interrupted()
        }
        assertThrows(java.util.concurrent.CancellationException::class.java) {
            connectionResult({ reported += it }) { throw java.util.concurrent.CancellationException() }
        }
        assertEquals(listOf(interruption), reported)
    }

    @Test
    fun `linkage failures report failed and cancellation propagates`() {
        var failure: String? = null
        val status = connectionResult({ failure = it.message }) { throw LinkageError("mode unavailable") }
        assertEquals(ConnectionStatus.FAILED, status)
        assertEquals("mode unavailable", failure)
        assertThrows(ProcessCanceledException::class.java) {
            connectionResult({ error("cancellation was reported as a failure") }) { throw ProcessCanceledException() }
        }
    }

    @Test
    fun `a completed attempt can retry until connected`() {
        val discovery = FirstConnection { it.run() }
        assertEquals(ConnectionStatus.NOT_FOUND, discovery.run { ConnectionStatus.NOT_FOUND }.join())
        assertEquals(ConnectionStatus.FAILED, discovery.run { ConnectionStatus.FAILED }.join())
        assertEquals(ConnectionStatus.CONNECTED, discovery.run { ConnectionStatus.CONNECTED }.join())
        assertEquals(ConnectionStatus.CONNECTED, discovery.run { error("already connected") }.join())
    }

    @Test
    fun `a running coordinator is used without consulting the setting`() {
        assertEquals(ConnectionStatus.CONNECTED, discover(true, { true }, { error("setting read") }, { error("launch") }, {}))
    }

    @Test
    fun `both remote roles are blocked before any probe or launch`() {
        for (role in listOf(ProductMode.BACKEND, ProductMode.FRONTEND)) {
            assertEquals(ConnectionStatus.REMOTE, discover(isLocalMode(role), { error("probe") },
                { error("setting read") }, { error("launch") }, {}))
        }
    }

    @Test
    fun `an authentication failure is reported without launching`() {
        assertThrows(EndpointAuthenticationError::class.java) {
            discover(true, { throw EndpointAuthenticationError() }, { error("setting read") }, { error("launch") }, {})
        }
    }

    @Test
    fun `a launch reports starting before connecting`() {
        val statuses = mutableListOf<ConnectionStatus>()
        val result = discover(true, { false }, { "/adad" },
            { assertEquals(listOf(ConnectionStatus.STARTING), statuses) }, { statuses.add(it) })
        assertEquals(ConnectionStatus.CONNECTED, result)
        assertEquals(ConnectionStatus.NOT_FOUND, discover(true, { false }, { null }, { error("launch") }, {}))
    }

    @Test
    fun `concurrent project requests share one discovery attempt`() {
        val worker = Executors.newSingleThreadExecutor()
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        try {
            val discovery = FirstConnection { work -> worker.execute(work) }
            val first = discovery.run {
                entered.countDown()
                check(release.await(5, TimeUnit.SECONDS))
                ConnectionStatus.CONNECTED
            }
            check(entered.await(5, TimeUnit.SECONDS))
            val second = discovery.run { error("second connection") }
            release.countDown()
            assertEquals(first, second)
            assertEquals(ConnectionStatus.CONNECTED, second.get(5, TimeUnit.SECONDS))
        } finally {
            release.countDown()
            worker.shutdown()
        }
    }

    @Test
    fun `an applied setting during a check is retried once the original check finishes`() {
        val work = mutableListOf<Runnable>()
        val discovery = FirstConnection { work.add(it) }
        var attempts = 0
        val first = discovery.run {
            if (++attempts == 1) ConnectionStatus.NOT_FOUND else ConnectionStatus.CONNECTED
        }
        repeat(2) {
            assertEquals(first, discovery.run(retryWhenBusy = true) { error("concurrent connection") })
        }
        work.single().run()
        assertEquals(ConnectionStatus.CONNECTED, first.join())
        assertEquals(2, attempts)
    }

    @Test
    fun `the connection reads the product mode and a remote role never probes or launches`() {
        for (mode in listOf(ProductMode.BACKEND, ProductMode.FRONTEND)) {
            val calls = mutableListOf<String>()
            val connector = Connector(
                { it.run() }, { mode },
                probe = { calls += "probe"; true }, binary = { calls += "binary"; "/bin/adad" },
                start = { calls += "start" }, refresh = {},
            )
            assertEquals(ConnectionStatus.REMOTE, connector.connect().join(), mode.toString())
            assertEquals(ConnectionStatus.REMOTE, connector.status, mode.toString())
            assertEquals(emptyList<String>(), calls, mode.toString())
        }
        val calls = mutableListOf<String>()
        val local = Connector(
            { it.run() }, { ProductMode.MONOLITH },
            probe = { calls += "probe"; true }, binary = { calls += "binary"; null },
            start = { calls += "start" }, refresh = {},
        )
        assertEquals(ConnectionStatus.CONNECTED, local.connect().join())
        assertEquals(listOf("probe"), calls)
    }

    @Test
    fun `an opened widget connects only while the status is unchecked`() {
        for (status in ConnectionStatus.entries) {
            var connects = 0
            widgetOpened(status) { connects++ }
            assertEquals(if (status == ConnectionStatus.CHECKING) 1 else 0, connects, status.name)
        }
    }

    @Test
    fun `an opened project asks nothing of a connection that holds`() {
        for (status in ConnectionStatus.entries) {
            var looks = 0
            projectOpened(status) { looks++ }
            assertEquals(if (status == ConnectionStatus.CONNECTED) 0 else 1, looks, status.name)
        }
    }

    private class RecordingStatusBar {
        val registered = mutableMapOf<String, StatusBarWidget>()
        val updates = mutableListOf<String>()
        val bar = Proxy.newProxyInstance(javaClass.classLoader, arrayOf(StatusBar::class.java)) { _, method, arguments ->
            when (method.name) {
                "getWidget" -> registered[arguments.single() as String]
                "updateWidget" -> updates.add(arguments.single() as String).let { null }
                else -> error("unexpected call ${method.name}")
            }
        } as StatusBar
    }

    private fun widget(id: String) = object : StatusBarWidget {
        override fun ID() = id
    }

    @Test
    fun `a widget refreshes once when the status bar has registered it`() {
        val statusBar = RecordingStatusBar()
        val waiting = ArrayDeque<Runnable>()
        val ours = widget(WIDGET_ID)
        refreshOnceAdded(ours, statusBar.bar, { false }) { waiting += it }

        statusBar.registered["another"] = widget("another")
        waiting.removeFirst().run()
        assertEquals(emptyList<String>(), statusBar.updates)

        statusBar.registered[WIDGET_ID] = ours
        waiting.removeFirst().run()
        assertEquals(listOf(WIDGET_ID), statusBar.updates)
        assertEquals(0, waiting.size)
    }

    @Test
    fun `a disposed widget stops waiting for the status bar`() {
        val statusBar = RecordingStatusBar()
        val waiting = ArrayDeque<Runnable>()
        var disposed = false
        refreshOnceAdded(widget(WIDGET_ID), statusBar.bar, { disposed }) { waiting += it }
        waiting.removeFirst().run()
        assertEquals(1, waiting.size)

        disposed = true
        waiting.removeFirst().run()
        assertEquals(0, waiting.size)
        assertEquals(emptyList<String>(), statusBar.updates)
    }

    @Test
    fun `a widget click retries a failed or lost connection and otherwise opens settings`() {
        for (status in ConnectionStatus.entries) {
            val actions = mutableListOf<String>()
            widgetClick(status, retry = { actions += "retry" }, openSettings = { actions += "settings" })
            val retries = status == ConnectionStatus.FAILED || status == ConnectionStatus.LOST
            assertEquals(listOf(if (retries) "retry" else "settings"), actions, status.name)
        }
    }
}
