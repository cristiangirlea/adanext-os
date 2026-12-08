package si.adanext.client

import java.io.IOException
import java.net.ConnectException
import java.net.StandardProtocolFamily
import java.net.UnixDomainSocketAddress
import java.nio.ByteBuffer
import java.nio.channels.AsynchronousFileChannel
import java.nio.channels.SocketChannel
import java.nio.file.AccessDeniedException
import java.nio.file.FileSystemException
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.NoSuchFileException
import java.nio.file.Path
import java.nio.file.StandardOpenOption.READ
import java.nio.file.StandardOpenOption.WRITE
import java.util.concurrent.ExecutionException
import java.util.concurrent.Future
import java.util.concurrent.ScheduledThreadPoolExecutor
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

class RequestTimeout : IOException("adad did not answer in time") {
    val code = "ETIMEDOUT"
}

internal class AbsentEndpoint(cause: IOException) : IOException(cause.message, cause)

internal class Deadline private constructor(private val end: Long?) {
    fun remainingNanos(): Long? = end?.let { it - System.nanoTime() }

    fun check() {
        if ((remainingNanos() ?: 1L) <= 0) throw RequestTimeout()
    }

    companion object {
        val none = Deadline(null)

        fun after(ms: Long): Deadline {
            require(ms >= 0)
            // nanoTime subtraction is valid for intervals shorter than half its range.
            return Deadline(System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(ms).coerceAtMost(Long.MAX_VALUE / 2))
        }
    }
}

internal val timers = ScheduledThreadPoolExecutor(1) { task ->
    Thread.ofPlatform().daemon().name("adanext-deadline").unstarted(task)
}.apply { removeOnCancelPolicy = true }

internal interface Transport : AutoCloseable {
    fun write(data: ByteBuffer, deadline: Deadline)
    fun read(data: ByteBuffer, deadline: Deadline): Int
    override fun close()
}

internal fun connect(endpoint: Endpoint, deadline: Deadline): Transport {
    deadline.check()
    val path = Path.of(endpoint.address)
    return if (endpoint.windows) connectPipe(path, deadline) else UnixTransport.connect(path, deadline)
}

private fun connectPipe(path: Path, deadline: Deadline): Transport {
    requireNotNull(deadline.remainingNanos())
    val interval = TimeUnit.MILLISECONDS.toNanos(20)
    while (true) {
        try {
            return PipeTransport(AsynchronousFileChannel.open(path, READ, WRITE))
        } catch (error: NoSuchFileException) {
            throw AbsentEndpoint(error)
        } catch (error: AccessDeniedException) {
            throw error
        } catch (error: FileSystemException) {
            // JDK exposes a busy pipe as a FileSystemException with a localized reason.
            val remaining = requireNotNull(deadline.remainingNanos())
            if (remaining <= 0) throw error
            try {
                TimeUnit.NANOSECONDS.sleep(minOf(remaining, interval))
            } catch (interrupted: InterruptedException) {
                Thread.currentThread().interrupt()
                throw interrupted
            }
            if (requireNotNull(deadline.remainingNanos()) <= 0) throw error
        }
    }
}

private class PipeTransport(private val channel: AsynchronousFileChannel) : Transport {
    override fun write(data: ByteBuffer, deadline: Deadline) {
        while (data.hasRemaining()) await(deadline) { channel.write(data, 0) }
    }

    override fun read(data: ByteBuffer, deadline: Deadline): Int = await(deadline) { channel.read(data, 0) }

    private fun await(deadline: Deadline, start: () -> Future<Int>): Int {
        try {
            deadline.check()
            val operation = start()
            val remaining = deadline.remainingNanos()
            val count = if (remaining == null) operation.get()
                else operation.get(remaining.coerceAtLeast(0), TimeUnit.NANOSECONDS)
            deadline.check()
            return count
        } catch (error: TimeoutException) {
            throw RequestTimeout().also { timeout -> closeAfterFailure(this, timeout) }
        } catch (error: RequestTimeout) {
            closeAfterFailure(this, error)
            throw error
        } catch (error: ExecutionException) {
            throw error.cause ?: error
        } catch (error: InterruptedException) {
            Thread.currentThread().interrupt()
            throw error
        }
    }

    override fun close() = channel.close()
}

private class UnixTransport(private val channel: SocketChannel) : Transport {
    override fun write(data: ByteBuffer, deadline: Deadline) {
        withDeadline(deadline) {
            while (data.hasRemaining()) channel.write(data)
        }
    }

    override fun read(data: ByteBuffer, deadline: Deadline): Int = withDeadline(deadline) { channel.read(data) }

    private fun <T> withDeadline(deadline: Deadline, action: () -> T): T {
        val remaining = deadline.remainingNanos() ?: return action()
        val timer = timers.schedule({ channel.close() }, remaining, TimeUnit.NANOSECONDS)
        try {
            deadline.check()
            return action().also { deadline.check() }
        } catch (error: IOException) {
            if ((deadline.remainingNanos() ?: 1L) <= 0) {
                val timeout = if (error is RequestTimeout) error else RequestTimeout()
                closeAfterFailure(this, timeout)
                throw timeout
            }
            throw error
        } finally {
            timer.cancel(false)
        }
    }

    override fun close() = channel.close()

    companion object {
        fun connect(path: Path, deadline: Deadline): UnixTransport {
            val channel = SocketChannel.open(StandardProtocolFamily.UNIX)
            val transport = UnixTransport(channel)
            try {
                transport.withDeadline(deadline) { channel.connect(UnixDomainSocketAddress.of(path)) }
                return transport
            } catch (error: Exception) {
                closeAfterFailure(transport, error)
                if (error is IOException && absent(path, error)) throw AbsentEndpoint(error)
                throw error
            }
        }

        private fun absent(path: Path, error: IOException): Boolean {
            val reason = error.message?.removeSuffix(": $path")
            return when {
                error is NoSuchFileException -> true
                error is ConnectException ->
                    reason == "Connection refused" || reason != null && reason == localizedRefusal
                // JDK 21 reports ENOENT from connect as a generic socket exception.
                error.javaClass.simpleName == "SocketException" ->
                    reason == "No such file or directory" || Files.notExists(path, NOFOLLOW_LINKS)
                else -> false
            }
        }

        // JDK 21 uses ConnectException for multiple native errors and exposes the localized
        // reason only. Compare unfamiliar reasons with a socket we control that isn't listening.
        private val localizedRefusal: String? by lazy {
            try {
                val dir = Files.createTempDirectory("ada-")
                val path = dir.resolve("s")
                try {
                    val address = UnixDomainSocketAddress.of(path)
                    SocketChannel.open(StandardProtocolFamily.UNIX).use { bound ->
                        bound.bind(address)
                        val probe = UnixTransport(SocketChannel.open(StandardProtocolFamily.UNIX))
                        probe.use { it.withDeadline(Deadline.after(250)) { it.channel.connect(address) } }
                    }
                    null
                } catch (error: ConnectException) {
                    error.message?.removeSuffix(": $path")
                } finally {
                    Files.deleteIfExists(path)
                    Files.deleteIfExists(dir)
                }
            } catch (_: IOException) {
                null
            } catch (_: SecurityException) {
                null
            }
        }
    }
}

internal fun closeAfterFailure(resource: AutoCloseable, failure: Throwable) {
    try {
        resource.close()
    } catch (error: Exception) {
        failure.addSuppressed(error)
    }
}
