package app.apu.familia.limits

import android.app.KeyguardManager
import android.app.usage.UsageEvents.Event
import android.app.usage.UsageStatsManager
import android.content.Context
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import app.apu.familia.ApuApplication
import app.apu.familia.usage.usageAllowed
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal fun platformPolicy(@Suppress("UNUSED_PARAMETER") context: Context): SuspensionPolicy? = null
internal fun platformPhone(context: Context): PersonalMode = PhoneMode(context.applicationContext)

private class PhoneMode(private val app: Context) : PersonalMode {
    override fun authorized() = Build.VERSION.SDK_INT >= 28 &&
        Settings.canDrawOverlays(app) && app.usageAllowed()

    override fun eligible(targets: Set<String>) =
        if (authorized()) app.eligibleTargets(targets) else emptySet()

    override fun session(context: Context, apps: Set<ApprovedApp>): PersonalSession =
        PhoneSession(context, apps, this)
}

// No receiver, background launch, event log or persistent permission grant.
// The screen can only exist while the explicitly started service is alive.
private class PhoneSession(
    private val context: Context,
    apps: Set<ApprovedApp>,
    private val mode: PhoneMode,
) : PersonalSession {
    private val app = context.applicationContext as ApuApplication
    private val power = context.getSystemService(PowerManager::class.java)
    private val keyguard = context.getSystemService(KeyguardManager::class.java)
    private val usage = context.getSystemService(UsageStatsManager::class.java)
    private val approved = apps.associateBy { it.target }
    private val foreground = ForegroundSelection(approved.keys, System.currentTimeMillis())
    private val window = PauseWindow(context)
    private fun unlocked() = power.isInteractive && !keyguard.isKeyguardLocked

    @Suppress("DEPRECATION")
    private fun target(active: Set<String>, now: Long): String? {
        if (now < foreground.since || now - foreground.since > 30_000L) {
            foreground.reset(now)
            return null
        }
        if (now == foreground.since) return foreground.finish(now, active)
        val from = foreground.queryStart
        val stream = usage.queryEvents(from, now) ?: error("No usage data")
        val event = Event()
        while (stream.hasNextEvent()) {
            check(stream.getNextEvent(event))
            if (event.timeStamp !in from until now) continue
            when (event.eventType) {
                Event.MOVE_TO_FOREGROUND -> foreground.resumed(event.packageName, event.timeStamp)
                Event.MOVE_TO_BACKGROUND -> if (event.packageName == context.packageName) {
                    foreground.hostPaused(event.timeStamp)
                } else foreground.paused(event.packageName, event.timeStamp)
                Event.SCREEN_NON_INTERACTIVE, Event.KEYGUARD_SHOWN,
                Event.DEVICE_SHUTDOWN, Event.DEVICE_STARTUP -> foreground.paused(null, event.timeStamp)
            }
        }
        return foreground.finish(now, active)
    }

    override suspend fun refresh(active: Set<String>, rules: List<AppLimit>, time: Instant) {
        if (!unlocked()) {
            foreground.reset(time.toEpochMilli())
            window.hide()
            return
        }
        val target = withContext(Dispatchers.IO) {
            val visible = target(active, time.toEpochMilli()) ?: return@withContext null
            // Revalidate the exact installation before showing a screen.
            if (window.target != visible && approved.getValue(visible) !in mode.eligible(setOf(visible))) {
                return@withContext null
            }
            visible
        }
        if (target == null || !app.blocking.status.value.running || !unlocked() ||
            !mode.authorized() || !context.canNotifyLimits()) {
            window.hide()
            return
        }
        window.display(target, pauseExplanation(target, rules, time))
    }

    override fun close() = window.hide()
}
