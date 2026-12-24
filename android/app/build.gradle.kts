import java.net.URI

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
    id("com.google.devtools.ksp")
    id("com.google.dagger.hilt.android")
}

val configuredApi = providers.environmentVariable("APU_ANDROID_API_BASE_URL").orNull?.trimEnd('/')
if (configuredApi != null) {
    val uri = URI(configuredApi)
    require(uri.scheme == "https" && uri.host != null && uri.userInfo == null &&
        uri.path == "/api/v1" && uri.query == null && uri.fragment == null) {
        "APU_ANDROID_API_BASE_URL debe tener el formato https://servidor/api/v1"
    }
}

android {
    namespace = "app.apu.familia"
    compileSdk = 36

    defaultConfig {
        applicationId = "app.apu.familia"
        minSdk = 26
        targetSdk = 36
        versionCode = 8
        versionName = "0.6.1"
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        buildConfigField("String", "API_URL", "\"${configuredApi ?: "https://api.example.invalid/api/v1"}/\"")
    }
    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
            if (configuredApi == null) {
                buildConfigField("String", "API_URL", "\"http://127.0.0.1:8081/api/v1/\"")
            }
        }
        create("managed") {
            initWith(getByName("debug"))
            matchingFallbacks += "debug"
            applicationIdSuffix = ".managed"
        }
        create("personal") {
            initWith(getByName("debug"))
            matchingFallbacks += "debug"
            applicationIdSuffix = ".personal"
        }
        release {
            isMinifyEnabled = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }
    testBuildType = when {
        providers.gradleProperty("apuPersonalTests").orNull == "true" -> "personal"
        providers.gradleProperty("apuManagedTests").orNull == "true" -> "managed"
        else -> "debug"
    }
    sourceSets {
        getByName("debug").java.srcDir("src/ordinary/java")
        getByName("release").java.srcDir("src/ordinary/java")
        for (variant in listOf("managed", "personal")) {
            getByName(variant).res.srcDir("src/debug/res")
            getByName(variant).java.srcDir("src/blocking/java")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    packaging.resources.excludes += "/META-INF/{AL2.0,LGPL2.1}"
}

kotlin { jvmToolchain(17) }

dependencies {
    val compose = platform("androidx.compose:compose-bom:2026.03.01")
    implementation(compose)
    androidTestImplementation(compose)
    implementation("androidx.activity:activity-compose:1.12.4")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.10.0")
    implementation("androidx.lifecycle:lifecycle-viewmodel-ktx:2.10.0")
    implementation("androidx.room:room-runtime:2.8.4")
    ksp("androidx.room:room-compiler:2.8.4")
    implementation("androidx.work:work-runtime-ktx:2.11.1")
    implementation("com.google.dagger:hilt-android:2.57.2")
    ksp("com.google.dagger:hilt-compiler:2.57.2")
    implementation("com.squareup.retrofit2:retrofit:3.0.0")
    implementation("com.squareup.retrofit2:converter-gson:3.0.0")
    implementation("com.google.code.gson:gson:2.13.2")
    implementation("com.squareup.okhttp3:okhttp:5.3.2")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.10.2")
    androidTestImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.10.2")
    androidTestImplementation("androidx.test.ext:junit:1.3.0")
    androidTestImplementation("androidx.test:runner:1.7.0")
    androidTestImplementation("androidx.compose.ui:ui-test-junit4")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
    add("managedImplementation", "androidx.compose.ui:ui-test-manifest")
    add("personalImplementation", "androidx.compose.ui:ui-test-manifest")
}
