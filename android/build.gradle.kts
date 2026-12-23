buildscript {
    dependencies {
        // the Android plugin brings an older Kotlin; Compose needs both to match
        classpath("org.jetbrains.kotlin:kotlin-gradle-plugin:2.4.21")
    }
}

plugins {
    id("com.android.application") version "9.4.1" apply false
    id("org.jetbrains.kotlin.plugin.compose") version "2.4.21" apply false
}

// The build folder can live outside the project (a synchronised folder makes builds slow).
System.getenv("MAPLE_BUILD")?.let { out ->
    allprojects { layout.buildDirectory.set(file("$out/android/${project.name}")) }
}
