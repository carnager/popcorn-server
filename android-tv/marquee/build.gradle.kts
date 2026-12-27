plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

// Compile the same player and transport sources in both applications. Keep
// activity, navigation, focus and presentation entirely local to Marquee.
val sharedSources = tasks.register<Sync>("syncSharedSources") {
    from("../app/src/main/java/dev/popcorn/tv") {
        include("Mpv*.kt", "Playback*.kt", "Player*.kt", "TvCore.kt",
            "Api.kt", "Models.kt", "Credits.kt", "Discover.kt", "LibraryBrowser.kt")
    }
    into(layout.buildDirectory.dir("generated/shared"))
}

android {
    namespace = "dev.popcorn.tv"
    compileSdk = 36
    defaultConfig {
        applicationId = "dev.popcorn.marquee"
        buildConfigField("boolean", "MODERN_LAYOUT", "false")
        minSdk = 26
        targetSdk = 36
        versionCode = 1
        versionName = "1.0"
        ndk { abiFilters += listOf("armeabi-v7a", "arm64-v8a", "x86_64") }
    }
    sourceSets["main"].apply {
        java.srcDir(layout.buildDirectory.dir("generated/shared"))
        res.srcDir("../app/src/main/res")
    }
    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "../app/proguard-rules.pro")
        }
        // ART rejects D8 debug output for PlayerScreen on Android 15. Use the same
        // optimized bytecode as release, signed locally for sideloading.
        debug {
            initWith(getByName("release"))
            isDebuggable = false
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += listOf("release")
        }
    }
    buildFeatures { compose = true; buildConfig = true }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}
kotlin { compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17) } }
dependencies {
    implementation(project(":api"))
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation(platform("androidx.compose:compose-bom:2025.05.00"))
    implementation("androidx.core:core-ktx:1.16.0")
    implementation("androidx.activity:activity-compose:1.11.0")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material:material-icons-extended")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.media3:media3-exoplayer:1.5.1")
    implementation("androidx.media3:media3-exoplayer-hls:1.5.1")
    implementation("androidx.media3:media3-ui:1.5.1")
    implementation("dev.jdtech.mpv:libmpv:1.0.0")
    implementation("io.coil-kt:coil-compose:2.7.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.1")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20250517")
}
tasks.named("preBuild") { dependsOn(sharedSources) }
