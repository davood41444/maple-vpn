import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

fun properties(path: String) = Properties().apply {
    rootProject.file(path).takeIf { it.exists() }?.inputStream()?.use { load(it) }
}

// One version for the engine, this app and the Windows app.
val release = properties("../version.properties")

// The signing key is not part of the repository. Every update must be signed with the same key, or Android refuses it.
val signing = properties("../signing/signing.properties")

android {
    namespace = "org.maplevpn.app"
    compileSdk = 37

    defaultConfig {
        applicationId = "org.maplevpn.app"
        minSdk = 24
        targetSdk = 36
        versionCode = release.getProperty("code").toInt()
        versionName = release.getProperty("version")
        buildConfigField("String", "SOURCE_URL", "\"${release.getProperty("source").orEmpty()}\"")
    }

    sourceSets["main"].assets.srcDir("../../words") // the texts, the same ones as in the Windows app

    buildFeatures {
        compose = true
        buildConfig = true
    }

    signingConfigs {
        if (signing.getProperty("storeFile") != null) {
            create("release") {
                storeFile = rootProject.file("../signing/" + signing.getProperty("storeFile"))
                storePassword = signing.getProperty("password")
                keyAlias = signing.getProperty("alias")
                keyPassword = signing.getProperty("password")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.findByName("release")
            vcsInfo.include = false
        }
    }

    // One small file per kind of phone. x86_64 is for the emulator.
    splits {
        abi {
            isEnable = true
            reset()
            include("arm64-v8a", "armeabi-v7a", "x86_64")
            isUniversalApk = false
        }
    }

    packaging {
        jniLibs {
            useLegacyPackaging = true // stored compressed: half the download
        }
        resources.excludes += setOf("META-INF/*.version", "META-INF/**/LICENSE.txt", "kotlin/**", "DebugProbesKt.bin")
    }

    dependenciesInfo {
        includeInApk = false
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation(files(System.getenv("MAPLE_BUILD")?.let { "$it/out/maple.aar" } ?: "libs/maple.aar")) // engine/build.sh android
    implementation(platform("androidx.compose:compose-bom:2026.06.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.13.0")
    implementation("androidx.core:core-ktx:1.19.1")
    implementation("androidx.camera:camera-camera2:1.7.0")
    implementation("androidx.camera:camera-lifecycle:1.7.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")
}
