package app.apu.familia.usage

import android.app.AppOpsManager
import android.app.usage.UsageEvents.Event
import android.app.usage.UsageStatsManager
import android.content.Context
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.BatteryManager
import android.os.Build
import android.os.Process
import android.os.UserManager
import app.apu.familia.BuildConfig
import app.apu.familia.data.wire.DailyReport
import app.apu.familia.data.wire.DeviceSnapshot
import java.time.Instant
import java.time.temporal.ChronoUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

@Suppress("DEPRECATION")
internal fun Context.usageAllowed(): Boolean {
    if (!BuildConfig.DEBUG || Build.VERSION.SDK_INT < 28) return false
    val ops = getSystemService(AppOpsManager::class.java) ?: return false
    return try {
        val mode = if (Build.VERSION.SDK_INT in 29..35) {
            ops.unsafeCheckOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), packageName)
        } else {
            ops.checkOpNoThrow(AppOpsManager.OPSTR_GET_USAGE_STATS, Process.myUid(), packageName)
        }
        mode == AppOpsManager.MODE_ALLOWED
    } catch (_: SecurityException) {
        false
    }
}

// Invoked only by the preview button. The same user action chooses whether
// Android's visible app labels may be resolved for this preview.
@Suppress("DEPRECATION")
internal suspend fun Context.previewUsage(
    yesterday: Boolean, apps: Boolean, includeStatus: Boolean,
): DailyReport? = withContext(Dispatchers.IO) {
    if (Build.VERSION.SDK_INT < 28 || !usageAllowed() ||
        getSystemService(UserManager::class.java)?.isUserUnlocked != true
    ) return@withContext null
    val now = Instant.now()
    val window = ReportingWindow(now, yesterday)
    if (window.start >= window.until) return@withContext null
    val events = getSystemService(UsageStatsManager::class.java)
        ?.queryEvents(window.start, window.until) ?: return@withContext null
    val summary = ScreenSummary(window, apps)
    val event = Event()
    val job = currentCoroutineContext()
    while (events.hasNextEvent()) {
        job.ensureActive()
        if (!events.getNextEvent(event)) return@withContext null
        val signal = when (event.eventType) {
            Event.SCREEN_INTERACTIVE -> Signal.Interactive
            Event.SCREEN_NON_INTERACTIVE -> Signal.Idle
            Event.DEVICE_SHUTDOWN, Event.DEVICE_STARTUP -> Signal.Restart
            Event.MOVE_TO_FOREGROUND -> if (apps) Signal.Resume else continue
            Event.MOVE_TO_BACKGROUND -> if (apps) Signal.Pause else continue
            else -> continue
        }
        summary.add(event.timeStamp, signal, if (apps) event.packageName else null)
    }
    if (!usageAllowed()) return@withContext null
    val report = summary.finish { pkg ->
        try {
            packageManager.getApplicationLabel(packageManager.getApplicationInfo(pkg, 0)).toString()
        } catch (_: PackageManager.NameNotFoundException) {
            null
        } catch (_: SecurityException) {
            null
        }
    } ?: return@withContext null
    if (yesterday || !includeStatus) return@withContext report
    DailyReport(report.day, report.minutes, report.partial, report.apps, deviceSnapshot(now))
}

private fun Context.deviceSnapshot(now: Instant): DeviceSnapshot? {
    val battery = getSystemService(BatteryManager::class.java) ?: return null
    val connectivity = getSystemService(ConnectivityManager::class.java) ?: return null
    return try {
        val level = battery.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
        if (level !in 0..100) return null
        val network = connectivity.activeNetwork
        val internet = when {
            network == null -> "offline"
            connectivity.getNetworkCapabilities(network)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true -> "validated"
            else -> "unverified"
        }
        DeviceSnapshot(now.truncatedTo(ChronoUnit.MINUTES).toString(), level, battery.isCharging, internet)
    } catch (_: SecurityException) {
        null
    }
}
