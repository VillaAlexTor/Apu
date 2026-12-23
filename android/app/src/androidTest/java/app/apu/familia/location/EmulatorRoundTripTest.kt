package app.apu.familia.location

import android.app.NotificationManager
import android.location.Location
import android.os.Build
import android.os.SystemClock
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.MainActivity
import app.apu.familia.PairingModule
import app.apu.familia.data.PairingRepository
import app.apu.familia.data.PhoneInstallation
import app.apu.familia.data.wire.AppMinutes
import app.apu.familia.data.wire.DailyReport
import app.apu.familia.usage.reportingZone
import java.time.LocalDate
import app.apu.familia.pairing.LocationPhase
import java.time.Clock
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class EmulatorRoundTripTest {
    @Test fun phoneSharesSyntheticFixAndStopsFromNotification() = runBlocking {
        assumeTrue(InstrumentationRegistry.getArguments().getString("apuFixture") == "yes")
        assumeTrue(BuildConfig.DEBUG && BuildConfig.API_URL == "http://127.0.0.1:8081/api/v1/")
        assumeTrue(Build.HARDWARE in setOf("ranchu", "goldfish"))
        val app = InstrumentationRegistry.getInstrumentation().targetContext.applicationContext as ApuApplication
        val installation = PhoneInstallation(app)
        check(installation.id() == null) { "Requires an empty emulator installation" }
        val repo = PairingRepository(PairingModule.api(PairingModule.retrofit()), installation, Clock.systemUTC())
        val http = OkHttpClient.Builder().followRedirects(false).build()
        fun fixture(step: String, expected: Int = 204): String {
            val request = Request.Builder().url("http://127.0.0.1:8081/fixture/$step").post("".toRequestBody()).build()
            http.newCall(request).execute().use {
                if (step == "check" && it.code == 202) return "waiting"
                check(it.code == expected) { "Unexpected response for $step: ${it.code}" }
                return it.body.string()
            }
        }
        val offer = repo.preview(fixture("begin", 200))
        assertEquals("Emulador temporal", offer.family)
        val linked = repo.connect(offer, "Prueba Android", true)
        val access = checkNotNull(linked.usage)
        assertTrue(access.available)
        assertFalse(access.hasReports)
        val day = LocalDate.now(reportingZone).minusDays(1).toString()
        val report = DailyReport(day, 95, true, listOf(AppMinutes("Lectura", 23)))
        assertEquals(204, app.usage.share(access, report))
        fixture("shared")
        val stored = checkNotNull(repo.status()?.usage)
        assertTrue(stored.hasReports)
        assertEquals(204, app.usage.erase(stored))
        assertEquals(409, app.usage.share(access, report))
        fixture("erased")
        assertFalse(checkNotNull(repo.status()?.usage).hasReports)
        fixture("request")
        val request = checkNotNull(repo.status()?.location)
        assertEquals(LocationPhase.Pending, request.phase)
        val notifications = app.getSystemService(NotificationManager::class.java)
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            scenario.onActivity { app.sharing.start(request, zones = true) }
            withTimeout(90_000) {
                while (notifications.activeNotifications.none { it.id == 1 }) delay(500)
            }
            assertTrue(checkNotNull(repo.status()?.location).geofences)
            scenario.onActivity {
                app.sharing.record(Location("synthetic").apply {
                    latitude = 0.0
                    longitude = 0.0
                    accuracy = 33f
                    time = System.currentTimeMillis()
                    elapsedRealtimeNanos = SystemClock.elapsedRealtimeNanos()
                })
            }
            withTimeout(180_000) { while (fixture("check") == "waiting") delay(1500) }
            val notification = notifications.activeNotifications.single { it.id == 1 }
            notification.notification.actions.single { it.title == "Detener" }.actionIntent.send()
            withTimeout(15_000) {
                while (app.sharing.ui.value.running || notifications.activeNotifications.any { it.id == 1 }) delay(250)
            }
            assertTrue(app.sharing.ui.value.stopping)
            withTimeout(90_000) {
                while (app.sharing.ui.value.running || app.sharing.ui.value.stopping) delay(350)
            }
            fixture("closed")
            assertNull(repo.status()?.location)
            repo.disconnect()
            fixture("finish")
            Unit
        }
    }
}
