package si.adanext.plugin

import com.intellij.diff.DiffContentFactory
import com.intellij.diff.DiffDialogHints
import com.intellij.diff.DiffManager
import com.intellij.diff.chains.SimpleDiffRequestChain
import com.intellij.diff.contents.DiffContent
import com.intellij.diff.requests.SimpleDiffRequest
import com.intellij.diff.util.DiffUserDataKeys
import com.intellij.openapi.application.ApplicationManager
import com.intellij.ide.highlighter.ArchiveFileType
import com.intellij.openapi.fileTypes.BinaryFileTypeDecompilers
import com.intellij.openapi.fileTypes.FileTypeManager
import com.intellij.openapi.fileTypes.UnknownFileType
import com.intellij.openapi.progress.ProgressIndicator
import com.intellij.openapi.progress.ProgressManager
import com.intellij.openapi.progress.Task
import com.intellij.openapi.project.Project
import java.util.concurrent.CompletableFuture

/** The IDE's own diff view over sides read from Ada's clone. */
internal class ChangesView(
    private val project: Project, private val followedTask: () -> String?, private val test: TasksTestView? = null,
) : ChangesHost {
    override val followed: String? get() = followedTask()

    override fun <T : Any> progress(title: String, work: (cancelled: () -> Boolean) -> T): T? {
        val answer = CompletableFuture<T?>()
        ProgressManager.getInstance().run(object : Task.Backgroundable(project, title, true) {
            override fun run(indicator: ProgressIndicator) {
                val result = work { indicator.isCanceled }
                indicator.checkCanceled()
                answer.complete(result)
            }
            override fun onThrowable(error: Throwable) {
                answer.completeExceptionally(error)
            }
            override fun onFinished() {
                answer.complete(null)
            }
        })
        return answer.join()
    }

    // The sides' documents are built on the caller's thread, which is not the IDE's event thread;
    // only the view opens there.
    override fun open(title: String, entries: List<DiffEntry>) {
        val requests = entries.map { entry ->
            SimpleDiffRequest(
                "$title: ${inert(entry.path)}", content(entry.left), content(entry.right),
                entry.left?.let { "Base: ${inert(it.path)}" } ?: "Not in the base",
                entry.right?.let { "Agent: ${inert(it.path)}" } ?: "Deleted by the agent",
            ).apply { putUserData(DiffUserDataKeys.FORCE_READ_ONLY, true) }
        }
        ApplicationManager.getApplication().invokeLater({
            DiffManager.getInstance().showDiff(project, SimpleDiffRequestChain(requests), DiffDialogHints.DEFAULT)
            test?.diffs = requests
        }, project.disposed)
    }

    // Only the name gives the type and the bytes the content: no file on disk is read or written.
    private fun content(side: DiffSide?): DiffContent {
        val factory = DiffContentFactory.getInstance()
        if (side == null) return factory.createEmpty()
        val name = side.path.substringAfterLast('/')
        var type = FileTypeManager.getInstance().getFileTypeByFileName(name)
        // The IDE opens an archive or a decompiled type from a temporary copy on disk: such bytes
        // show as of an unknown type, in memory.
        if (type is ArchiveFileType || BinaryFileTypeDecompilers.getInstance().forFileType(type) != null) type = UnknownFileType.INSTANCE
        return factory.createFromBytes(project, side.bytes, type, inert(name))
    }
}
