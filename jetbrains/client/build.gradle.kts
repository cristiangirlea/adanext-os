plugins {
    alias(libs.plugins.kotlin.jvm)
}

kotlin {
    jvmToolchain(21)
}

dependencies {
    implementation(libs.serialization.json)
    testImplementation(libs.junit.jupiter)
    testRuntimeOnly(libs.junit.launcher)
}

tasks.test {
    useJUnitPlatform()
    systemProperty("adanext.editorContract", rootProject.projectDir.resolve("../clients/editor-contract.json").absolutePath)
    // The tests run against binaries built fresh outside Gradle, so a cached result proves nothing.
    outputs.upToDateWhen { false }
}
