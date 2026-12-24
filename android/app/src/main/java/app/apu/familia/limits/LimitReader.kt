package app.apu.familia.limits

import android.app.usage.UsageEvents.Event
import android.app.usage.UsageStatsManager
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.UserManager
import app.apu.familia.usage.ReportingWindow
import app.apu.familia.usage.Signal
import app.apu.familia.usage.usageAllowed
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

internal data class LocalApp(val target: String, val name: String)

internal fun cleanName(label: CharSequence): String = label.toString()
    .filterNot { it.isISOControl() || it.category == CharCategory.FORMAT }
    .trim().take(80).ifBlank { "Aplicación sin nombre" }

@Suppress("DEPRECATION")
internal suspend fun Context.launchableApps(): List<LocalApp> = withContext(Dispatchers.IO) {
    val intent = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
    packageManager.queryIntentActivities(intent, 0).asSequence()
        .filter { it.activityInfo.exported && it.activityInfo.packageName != packageName }
        .distinctBy { it.activityInfo.packageName }
        .map { LocalApp(it.activityInfo.packageName, cleanName(it.activityInfo.applicationInfo.loadLabel(packageManager))) }
        .sortedBy { it.name.lowercase() }.toList()
}

@Suppress("DEPRECATION")
internal fun Context.labelFor(target: String): String {
    if (target.isEmpty()) return "Descanso general"
    return try {
        cleanName(packageManager.getApplicationInfo(target, 0).loadLabel(packageManager))
    } catch (_: Exception) {
        "Aplicación no disponible"
    }
}

internal data class Reading(
    val time: Instant,
    val minutes: Map<String, Int> = emptyMap(),
    val partial: Boolean = false,
)

internal class LimitReader {
    private var counter: LimitCounter? = null

    @Suppress("DEPRECATION")
    suspend fun read(context: Context, rules: List<AppLimit>): Reading = withContext(Dispatchers.IO) {
        val now = Instant.now()
        val selected = rules.filter { it.enabled && it.rule.minutes != null }.mapTo(mutableSetOf()) { it.target }
        if (selected.isEmpty() || Build.VERSION.SDK_INT < 28 || !context.usageAllowed() ||
            context.getSystemService(UserManager::class.java)?.isUserUnlocked != true
        ) {
            counter = null
            return@withContext Reading(now)
        }
        val window = ReportingWindow(now, false)
        val current = counter?.takeIf {
            it.targets == selected && it.midnight == window.start && it.cursor <= window.until
        } ?: LimitCounter(window.start, selected)
        counter = null
        val boundary = maxOf(current.cursor, window.until - USAGE_RECHECK_MS)
        var checkpoint: LimitCounter? = null
        val events = context.getSystemService(UsageStatsManager::class.java)
            ?.queryEvents(current.cursor, window.until) ?: return@withContext Reading(now)
        val event = Event()
        val job = currentCoroutineContext()
        while (events.hasNextEvent()) {
            job.ensureActive()
            if (!events.getNextEvent(event)) return@withContext Reading(now)
            val type = when (event.eventType) {
                Event.SCREEN_INTERACTIVE -> Signal.Interactive
                Event.SCREEN_NON_INTERACTIVE -> Signal.Idle
                Event.DEVICE_SHUTDOWN, Event.DEVICE_STARTUP -> Signal.Restart
                Event.MOVE_TO_FOREGROUND -> Signal.Resume
                Event.MOVE_TO_BACKGROUND -> Signal.Pause
                else -> continue
            }
            if (event.timeStamp >= window.until) continue
            if (checkpoint == null && event.timeStamp >= boundary) {
                current.through(boundary)
                checkpoint = current.snapshot()
            }
            current.event(event.timeStamp, type, event.packageName)
        }
        if (!context.usageAllowed()) {
            counter = null
            return@withContext Reading(now)
        }
        counter = checkpoint ?: current.snapshot().apply { through(boundary) }
        Reading(now, current.through(window.until), current.partial)
    }
}
