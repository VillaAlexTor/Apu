plugins { id("com.android.application") }

// An inert launcher target for personal and managed screen-time tests.
android {
    namespace = "app.apu.lab.reading"
    compileSdk = 36
    defaultConfig {
        applicationId = "app.apu.lab.reading"
        minSdk = 28
        targetSdk = 36
        versionCode = 2
        versionName = "2"
    }
}
