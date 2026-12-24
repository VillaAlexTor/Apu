plugins { id("com.android.application") }

// An inert launcher target for device-policy tests on disposable emulators.
android {
    namespace = "app.apu.lab.reading"
    compileSdk = 36
    defaultConfig {
        applicationId = "app.apu.lab.reading"
        minSdk = 28
        targetSdk = 36
        versionCode = 1
        versionName = "1"
    }
}
