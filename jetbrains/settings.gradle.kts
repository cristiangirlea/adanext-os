import org.jetbrains.intellij.platform.gradle.extensions.intellijPlatform

pluginManagement {
    repositories {
        gradlePluginPortal()
        mavenCentral()
    }
}

plugins {
    id("org.jetbrains.intellij.platform.settings") version "2.20.1"
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        mavenCentral()
        intellijPlatform {
            localPlatformArtifacts()
            jetbrainsIdeInstallers()
            releases()
            intellijDependencies()
            marketplace()
        }
    }
}

rootProject.name = "adanext-jetbrains"
include("client", "plugin")
