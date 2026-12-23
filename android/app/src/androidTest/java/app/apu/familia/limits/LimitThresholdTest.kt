package app.apu.familia.limits

import android.app.NotificationManager
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.data.PhoneInstallation
import app.apu.familia.usage.usageAllowed
import java.util.UUID
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Real UsageEvents from the emulator's Settings app. No clock or usage mock. */
@RunWith(AndroidJUnit4::class)
class LimitThresholdTest {
    @Test fun foregroundMinutesTriggerAVisibleReminder() {
        assumeTrue(InstrumentationRegistry.getArguments().getString("apuThreshold") == "yes")
        assumeTrue(BuildConfig.DEBUG && Build.VERSION.SDK_INT >= 28 && Build.HARDWARE in setOf("ranchu", "goldfish"))
        val app = InstrumentationRegistry.getInstrumentation().targetContext.applicationContext as ApuApplication
        val notifications = app.getSystemService(NotificationManager::class.java)
        val install = PhoneInstallation(app)
        check(install.id() == null && app.usageAllowed() && app.canNotifyLimits())
        val id = UUID.randomUUID().toString()
        val target = "com.android.settings"
        val probe = AppLimit(target, Rule(1, EVERY_DAY, null))
        fun alert() = notifications.activeNotifications.firstOrNull { it.id == ALERT_ID }
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            install.save(id)
            try {
                val before = runBlocking { LimitReader().read(app, listOf(probe)) }
                val budget = checkNotNull(before.minutes[target]) + 1
                val limit = AppLimit(target, Rule(budget, EVERY_DAY, null))
                runBlocking { app.limits.change(id, null, limit) }
                scenario.onActivity { it.startLimits(id) }
                runBlocking { withTimeout(30_000) { while (!app.limits.monitoring.value) delay(200) } }
                assertNull(alert())
                scenario.onActivity { it.startActivity(Intent(Settings.ACTION_SETTINGS).setPackage(target)) }
                runBlocking {
                    withTimeout(150_000) { while (alert() == null) delay(1_000) }
                    val after = LimitReader().read(app, listOf(limit))
                    assertTrue(limit.rule.status(after.time, after.minutes[target]).reached)
                }
                val reminder = checkNotNull(alert())
                assertEquals(android.app.Notification.VISIBILITY_SECRET, reminder.notification.visibility)
                reminder.notification.actions.single { it.title == "Detener avisos" }.actionIntent.send()
                runBlocking { withTimeout(30_000) { while (app.limits.monitoring.value || alert() != null) delay(300) } }
            } finally {
                app.stopLimits()
                install.clear()
            }
        }
    }
}
