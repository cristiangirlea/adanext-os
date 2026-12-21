import java.util.zip.ZipFile
import java.util.zip.ZipInputStream
import org.jetbrains.intellij.platform.gradle.tasks.BuildPluginTask
import org.jetbrains.intellij.platform.gradle.tasks.ComposedJarTask
import org.jetbrains.intellij.platform.gradle.TestFrameworkType
import org.jetbrains.intellij.platform.gradle.tasks.VerifyPluginTask

plugins {
    alias(libs.plugins.kotlin.jvm)
    id("org.jetbrains.intellij.platform")
}

version = "0.1.0"

val ideVersion = "2025.3.6.2"
val ideBuild = "253.33813.99"

kotlin {
    jvmToolchain(21)
}

dependencies {
    implementation(project(":client"))
    implementation(libs.serialization.json)
    testImplementation(libs.junit.jupiter)
    testRuntimeOnly(libs.junit.launcher)
    testRuntimeOnly("junit:junit:4.13.2")

    intellijPlatform {
        intellijIdea(ideVersion)
        pluginVerifier("1.409")
        testFramework(TestFrameworkType.Starter, ideBuild, "testUiImplementation")
    }
    "testUiImplementation"(project(":client"))
    "testUiImplementation"(libs.serialization.json)
    "testUiImplementation"(libs.junit.jupiter)
    "testUiImplementation"("org.jetbrains.kotlin:kotlin-stdlib:${libs.versions.kotlin.get()}")
    "testUiRuntimeOnly"("org.jetbrains.kotlin:kotlin-reflect:${libs.versions.kotlin.get()}")
    "testUiImplementation"("org.kodein.di:kodein-di-jvm:7.26.1")
    "testUiRuntimeOnly"(libs.junit.launcher)
    "testUiRuntimeOnly"("junit:junit:4.13.2")
}

intellijPlatform {
    projectName = "adanext"
    buildSearchableOptions = false
    instrumentCode = false
    pluginConfiguration {
        ideaVersion {
            sinceBuild = "253"
            untilBuild = provider { null }
        }
    }
    pluginVerification {
        ides { current() }
        failureLevel = listOf(
            VerifyPluginTask.FailureLevel.COMPATIBILITY_PROBLEMS,
            VerifyPluginTask.FailureLevel.INTERNAL_API_USAGES,
            VerifyPluginTask.FailureLevel.OVERRIDE_ONLY_API_USAGES,
            VerifyPluginTask.FailureLevel.INVALID_PLUGIN,
        )
    }
}

// The shared UI as built by `npm run build` in ui/, which the panel serves.
val uiBundle = rootProject.projectDir.resolve("../ui/dist")
tasks.processResources {
    doFirst { check(uiBundle.resolve("index.html").isFile) { "ui/dist/index.html is missing: build ui first" } }
    from(uiBundle) { into("adanext-ui") }
}

tasks.test {
    useJUnitPlatform()
}

tasks.named<VerifyPluginTask>("verifyPlugin") {
    maxHeapSize = "768m"
    offline = true
    systemProperty("plugin.verifier.home.dir", gradle.gradleUserHomeDir.resolve("caches/adanext-verifier"))
}

tasks.named<Test>("testUi") {
    // Expose only the fixture's structured failure line, never the IDE's output or exception details.
    val diagnostic = Regex(
        "Ada IDE stage=(PROJECTS|REQUESTS|LAUNCHER|RELEASE|READY|STOPPED|REMOTE_TOOLTIP|STARTING|CONNECTED|NOT_FOUND|LOCAL_ONLY) " +
            "outcome=(open-failed|open-declined|open-cancelled|observation-failed|timeout) " +
            "request=[012] observed=[0-9]{1,10} expected=[12] launcher=(true|false) released=(true|false)" +
            "( tooltip=(Looking for adad|Connected to adad|Starting adad|redacted|unavailable|" +
            "Set Ada coordinator path in Settings to the absolute path of adad[.]|" +
            "Ada is unavailable in remote development[.]|Ada could not connect to adad[.]|" +
            "endpoint handshake timed out|endpoint authentication failed|adad did not answer in time))?"
    )
    systemProperty("adanext.ideDiagnosticPattern", diagnostic.pattern)
    addTestOutputListener { descriptor, event ->
        if (descriptor.className in setOf("si.adanext.plugin.CoordinatorIdeTest", "si.adanext.plugin.PanelIdeTest")) {
            val line = event.message.trim()
            if (diagnostic.matches(line)) logger.lifecycle(line)
        }
    }
    systemProperty("adanext.starterOutput", layout.buildDirectory.dir("starter").get().asFile)
    systemProperty("allure.results.directory", layout.buildDirectory.dir("allure-results").get().asFile)
    maxParallelForks = 1
    maxHeapSize = "512m"
    outputs.upToDateWhen { false }
    systemProperty("agent.persistent.cache",
        providers.environmentVariable("ADANEXT_IDE_STARTER_CACHE")
            .orElse(layout.buildDirectory.dir("starter-cache").map { it.asFile.absolutePath }).get())
    val platform = intellijPlatform
    jvmArgumentProviders.add(CommandLineArgumentProvider { listOf("-Dadanext.ideHome=${platform.platformPath}") })
}

val pluginZip = tasks.named<BuildPluginTask>("buildPlugin").flatMap { it.archiveFile }
val pluginJar = tasks.named<ComposedJarTask>("composedJar").flatMap { it.archiveFileName }
val clientJar = project(":client").tasks.named<Jar>("jar").flatMap { it.archiveFileName }
val pluginClasses = sourceSets.main.get().output.classesDirs
val clientClasses = project(":client").extensions.getByType<SourceSetContainer>().getByName("main").output.classesDirs
tasks.register("checkPluginZip") {
    dependsOn("buildPlugin")
    inputs.file(pluginZip)
    inputs.files(pluginClasses, clientClasses)
    inputs.dir(uiBundle)
    doLast {
        ZipFile(pluginZip.get().asFile).use { zip ->
            val files = zip.entries().asSequence().filterNot { it.isDirectory }.toList()
            val libraryPrefix = "adanext/lib/"
            check(files.isNotEmpty())
            check(files.all { it.name.startsWith(libraryPrefix) && it.name.endsWith(".jar") }) {
                "Unexpected file in plugin distribution"
            }
            val libraries = files.map { it.name.removePrefix(libraryPrefix) }
            val allowed = Regex("(adanext-[0-9.]+|plugin-[0-9.]+|client|kotlinx-serialization-(core|json)-jvm-[0-9.]+)[.]jar")
            check(libraries.all(allowed::matches)) { "Unexpected plugin libraries: $libraries" }
            val entries = files.associate { library ->
                ZipInputStream(zip.getInputStream(library)).use { jar ->
                    library.name.removePrefix(libraryPrefix) to generateSequence { jar.nextEntry }.map { it.name }.toList()
                }
            }
            for ((jar, outputs) in listOf(pluginJar.get() to pluginClasses, clientJar.get() to clientClasses)) {
                val expected = outputs.files.flatMap { root ->
                    root.walkTopDown().filter { it.isFile && it.extension == "class" }
                        .map { it.relativeTo(root).invariantSeparatorsPath }.toList()
                }.toSet()
                val actual = checkNotNull(entries[jar]) { "Missing library $jar" }.filter { it.endsWith(".class") }
                check(expected.isNotEmpty() && actual.size == expected.size && actual.toSet() == expected) {
                    "Classes in $jar differ from main output: extra ${actual.toSet() - expected}, missing ${expected - actual.toSet()}"
                }
            }
            check("META-INF/plugin.xml" in entries.getValue(pluginJar.get())) { "Missing plugin descriptor" }
            val bundled = uiBundle.walkTopDown().filter { it.isFile }
                .map { "adanext-ui/" + it.relativeTo(uiBundle).invariantSeparatorsPath }.toSet()
            val packed = entries.getValue(pluginJar.get()).filter { it.startsWith("adanext-ui/") && !it.endsWith("/") }.toSet()
            check("adanext-ui/index.html" in packed && packed == bundled) {
                "The plugin's UI differs from ui/dist: extra ${packed - bundled}, missing ${bundled - packed}"
            }
            check(entries.values.flatten().none {
                it.substringAfterLast('/') == "adad.token" ||
                    it.startsWith("com/intellij/ide/starter/") || it.startsWith("com/intellij/driver/")
            }) { "Plugin contains a token or test code" }
        }
    }
}
