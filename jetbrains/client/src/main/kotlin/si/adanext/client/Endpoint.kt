package si.adanext.client

import com.sun.security.auth.module.NTSystem
import com.sun.security.auth.module.UnixSystem
import java.io.IOException
import java.io.InputStream
import java.nio.ByteBuffer
import java.nio.channels.Channels
import java.nio.file.DirectoryStream
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.Path
import java.nio.file.SecureDirectoryStream
import java.nio.file.StandardOpenOption.READ
import java.nio.file.attribute.PosixFileAttributes
import java.nio.file.attribute.PosixFileAttributeView
import java.nio.file.attribute.PosixFilePermissions
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.HexFormat
import java.util.Locale
import java.util.concurrent.ExecutionException
import java.util.concurrent.FutureTask
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

data class CoordinatorLocation(val stateDir: String, val name: String)

class Endpoint internal constructor(val address: String, val stateDir: String, internal val windows: Boolean)

private val driveRoot = Regex("^[A-Za-z]:[/\\\\]")
private val drivePrefix = Regex("^[A-Za-z]:")
private val uncRoot = Regex("""^\\\\([^\\]+)\\+([^\\]+)""")
private val endpointName = Regex("[A-Za-z0-9_-]{1,64}")
private val windowsSid = Regex("S-1-[0-9]+(?:-[0-9]+)+")

internal fun platform(): String {
    val os = System.getProperty("os.name").lowercase(Locale.ROOT)
    return when {
        os.startsWith("windows") -> "win32"
        os.startsWith("mac") -> "darwin"
        else -> os
    }
}

fun coordinatorLocation(
    env: Map<String, String> = System.getenv(),
    home: String = System.getProperty("user.home"),
    os: String = platform(),
): CoordinatorLocation {
    val windows = os == "win32"
    val stateDir = env["ADANEXT_STATE_DIR"]?.takeIf(String::isNotEmpty) ?: if (windows) {
        val local = requireNotNull(env["LOCALAPPDATA"]?.takeIf(String::isNotEmpty)) { "LOCALAPPDATA is not set" }
        joinWindows(local, "AdaNext")
    } else {
        val xdg = env["XDG_STATE_HOME"]?.takeIf { it.startsWith('/') }
        joinUnix(xdg ?: joinUnix(home, ".local/state"), "adanext")
    }
    val absolute = if (windows) stateDir.startsWith('\\') || stateDir.startsWith('/') || driveRoot.containsMatchIn(stateDir)
        else stateDir.startsWith('/')
    require(absolute) { "the coordinator state directory must be absolute" }
    return CoordinatorLocation(stateDir, env["ADANEXT_NAME"]?.takeIf(String::isNotEmpty) ?: "adad")
}

fun endpoint(location: CoordinatorLocation, os: String = platform(), sid: String? = null): Endpoint {
    require(endpointName.matches(location.name)) { "invalid coordinator endpoint name" }
    val windows = os == "win32"
    val address = if (windows) {
        val user = sid ?: if (platform() == "win32") NTSystem().userSID else null
        require(user != null && windowsSid.matches(user)) { "a user SID is required" }
        "\\\\.\\pipe\\adanext-${location.name}-$user"
    } else {
        joinUnix(location.stateDir, "run/${location.name}.sock")
    }
    return Endpoint(address, location.stateDir, windows)
}

private fun joinUnix(base: String, child: String): String {
    val joined = if (base.isEmpty()) child else "$base/$child"
    val rest = normalizeSegments(joined, '/', joined.startsWith('/'))
    return (if (joined.startsWith('/')) "/" else "") + rest
}

private fun joinWindows(base: String, child: String): String {
    val input = base.replace('/', '\\') + "\\$child"
    val unc = uncRoot.find(input)
    if (unc != null) {
        val (_, server, share) = unc.groupValues
        return "\\\\$server\\$share\\" + normalizeSegments(input.drop(unc.value.length), '\\', absolute = true)
    }
    val drive = drivePrefix.find(input)?.value.orEmpty()
    val tail = input.drop(drive.length)
    val absolute = tail.startsWith('\\')
    return drive + (if (absolute) "\\" else "") + normalizeSegments(tail, '\\', absolute)
}

private fun normalizeSegments(path: String, separator: Char, absolute: Boolean): String {
    val segments = ArrayDeque<String>()
    for (part in path.split(separator)) {
        when (part) {
            "", "." -> Unit
            ".." -> if (segments.isNotEmpty() && segments.last() != "..") {
                segments.removeLast()
            } else if (!absolute) {
                segments.addLast(part)
            }
            else -> segments.addLast(part)
        }
    }
    return segments.joinToString(separator.toString())
}

// Keep a handshake timeout terminal for discovery and streams, distinct from an HTTP timeout.
class EndpointAuthenticationError(cause: Throwable? = null) : IOException(
    if (cause is RequestTimeout) "endpoint handshake timed out" else "endpoint authentication failed", cause,
) {
    val code = if (cause is RequestTimeout) "endpoint_handshake_timeout" else "endpoint_authentication_failed"
}

internal const val handshakeTimeoutMs = 5_000L
private val random = SecureRandom()
private val hex = HexFormat.of()
private val proofLine = Regex("[a-f0-9]{64}\n")
private val privateDir = PosixFilePermissions.fromString("rwx------")
private val privateFile = PosixFilePermissions.fromString("rw-------")
private const val dirMode = 0x1c0 // 0700
private const val fileMode = 0x180 // 0600

internal fun authenticate(endpoint: Endpoint, connection: Transport, deadline: Deadline) {
    try {
        val key = readTokenBefore(endpoint, deadline)
        val nonce = ByteArray(32).also(random::nextBytes)
        val greeting = "ADANEXT1 ${hex.formatHex(nonce)}\n".toByteArray(Charsets.US_ASCII)
        connection.write(ByteBuffer.wrap(greeting), deadline)

        val proof = ByteBuffer.allocate(65)
        var newline = -1
        while (proof.hasRemaining() && newline < 0) {
            val start = proof.position()
            if (connection.read(proof, deadline) < 0) break
            for (index in start until proof.position()) {
                if (proof[index] == '\n'.code.toByte()) {
                    newline = index
                    break
                }
            }
        }
        val line = String(proof.array(), 0, proof.position(), Charsets.US_ASCII)
        if (newline != 64 || !proofLine.matches(line)) throw EndpointAuthenticationError()
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(key, "HmacSHA256"))
        mac.update("adanext-endpoint-v1".toByteArray(Charsets.US_ASCII))
        if (!MessageDigest.isEqual(hex.parseHex(line, 0, 64), mac.doFinal(nonce))) {
            throw EndpointAuthenticationError()
        }
        deadline.check()
    } catch (error: EndpointAuthenticationError) {
        throw error
    } catch (error: InterruptedException) {
        Thread.currentThread().interrupt()
        throw error
    } catch (error: Exception) {
        throw EndpointAuthenticationError(error)
    }
}

private fun readTokenBefore(endpoint: Endpoint, deadline: Deadline): ByteArray {
    deadline.check()
    // Filesystem I/O is outside the channel. Bound it separately so it can't hold the connection open.
    val read = FutureTask { readToken(endpoint) }
    Thread.ofVirtual().name("adanext-token").start(read)
    try {
        return read.get(requireNotNull(deadline.remainingNanos()).coerceAtLeast(0), TimeUnit.NANOSECONDS)
    } catch (error: ExecutionException) {
        throw error.cause ?: error
    } catch (_: TimeoutException) {
        throw RequestTimeout()
    } catch (error: InterruptedException) {
        Thread.currentThread().interrupt()
        throw error
    } finally {
        read.cancel(true)
    }
}

private fun readToken(endpoint: Endpoint): ByteArray {
    val dir = Path.of(endpoint.stateDir)
    if (endpoint.windows) return Files.newInputStream(dir.resolve("adad.token"), READ).use(::readKey)
    return readUnixToken(dir)
}

internal fun readUnixToken(dir: Path, openDirectory: (Path) -> DirectoryStream<Path> = Files::newDirectoryStream): ByteArray {
    // jdk.security.auth supplies getuid without launching a process or inspecting auxiliary files.
    val uid = UnixSystem().uid
    val state = Files.readAttributes(dir, PosixFileAttributes::class.java, NOFOLLOW_LINKS)
    if (!state.isDirectory || state.permissions() != privateDir || !hasOwnerAndMode(dir, state, uid, dirMode)) {
        throw EndpointAuthenticationError()
    }
    val name = dir.fileSystem.getPath("adad.token")
    val token = dir.resolve(name)
    openDirectory(dir).use { directory ->
        if (directory is SecureDirectoryStream<Path>) {
            val opened = directory.getFileAttributeView(PosixFileAttributeView::class.java).readAttributes()
            if (opened.fileKey() != state.fileKey() || !opened.isDirectory ||
                opened.owner() != state.owner() || opened.permissions() != privateDir) {
                throw EndpointAuthenticationError()
            }
            val attributes = directory.getFileAttributeView(name, PosixFileAttributeView::class.java, NOFOLLOW_LINKS)
            val before = tokenIdentity(token, uid, attributes.readAttributes())
            directory.newByteChannel(name, setOf(READ, NOFOLLOW_LINKS)).use { channel ->
                val key = readKey(Channels.newInputStream(channel))
                if (before != tokenIdentity(token, uid, attributes.readAttributes())) throw EndpointAuthenticationError()
                return key
            }
        }
    }

    // Providers without SecureDirectoryStream (such as macOS) only expose path-based checks.
    val before = tokenIdentity(token, uid, Files.readAttributes(token, PosixFileAttributes::class.java, NOFOLLOW_LINKS))
    return Files.newInputStream(token, READ, NOFOLLOW_LINKS).use { input ->
        val key = readKey(input)
        val after = Files.readAttributes(token, PosixFileAttributes::class.java, NOFOLLOW_LINKS)
        if (before != tokenIdentity(token, uid, after)) throw EndpointAuthenticationError()
        key
    }
}

private fun readKey(input: InputStream): ByteArray =
    input.readNBytes(33).also { if (it.size != 32) throw EndpointAuthenticationError() }

private fun tokenIdentity(token: Path, uid: Long, info: PosixFileAttributes): Any {
    // The Unix view supplies exact mode bits. It must describe the same inode as the POSIX view.
    if (!info.isRegularFile || info.permissions() != privateFile || !hasOwnerAndMode(token, info, uid, fileMode)) {
        throw EndpointAuthenticationError()
    }
    return info.fileKey() ?: throw EndpointAuthenticationError()
}

private fun hasOwnerAndMode(path: Path, stat: PosixFileAttributes, uid: Long, mode: Int): Boolean {
    val info = Files.readAttributes(path, "unix:uid,mode,fileKey", NOFOLLOW_LINKS)
    return stat.fileKey() != null && stat.fileKey() == info["fileKey"] &&
        (info["uid"] as Int).toUInt().toLong() == uid && (info["mode"] as Int) and 0xfff == mode
}
