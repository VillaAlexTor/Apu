package app.apu.familia.limits

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.PowerManager
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.MainActivity
import app.apu.familia.R
import app.apu.familia.usage.usageAllowed
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

internal const val SESSION_ID = 21
internal const val ALERT_ID = 22
private const val SESSION = "apu.local.limits"
private const val ALERTS = "apu.local.breaks"
private const val STOP = "app.apu.familia.STOP_LIMITS"
private const val LINK = "link"

internal fun Context.canNotifyLimits(): Boolean {
    if (!BuildConfig.DEBUG || Build.VERSION.SDK_INT < 28) return false
    val manager = getSystemService(NotificationManager::class.java)
    return manager.areNotificationsEnabled() &&
        (Build.VERSION.SDK_INT < 33 ||
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED) &&
        listOf(SESSION, ALERTS).none {
            manager.getNotificationChannel(it)?.importance == NotificationManager.IMPORTANCE_NONE
        }
}

internal fun Context.startLimits(id: String) {
    check(canNotifyLimits())
    checkNotNull(startForegroundService(Intent(this, LimitService::class.java).putExtra(LINK, id)))
}

internal fun Context.stopLimits() {
    stopService(Intent(this, LimitService::class.java))
}

// Only the debug manifest declares this service. No receiver, boot start,
// network client, automatic restart, overlay or device administration.
class LimitService : Service() {
    private val limits get() = (application as ApuApplication).limits
    private val manager get() = getSystemService(NotificationManager::class.java)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var session: Job? = null

    override fun onBind(intent: Intent?) = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val id = intent?.getStringExtra(LINK)
        if (intent?.action == STOP || id.isNullOrEmpty() || !canNotifyLimits()) {
            stopSelf()
            return START_NOT_STICKY
        }
        if (session?.isActive == true) return START_NOT_STICKY
        try {
            manager.createNotificationChannels(listOf(
                NotificationChannel(SESSION, "Avisos activos", NotificationManager.IMPORTANCE_LOW),
                NotificationChannel(ALERTS, "Límites y descansos", NotificationManager.IMPORTANCE_DEFAULT),
            ))
            check(canNotifyLimits())
            val running = notification(SESSION, "Avisos de tiempo activos", "APU comprueba los límites en este teléfono.")
            if (Build.VERSION.SDK_INT >= 34) {
                startForeground(SESSION_ID, running, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
            } else {
                startForeground(SESSION_ID, running)
            }
            limits.setMonitoring(true)
            session = scope.launch {
                try {
                    monitor(id)
                } catch (cancel: CancellationException) {
                    throw cancel
                } catch (_: Exception) {
                    // Lost access, unreadable preferences or a removed link end the session.
                } finally {
                    stopSelf()
                }
            }
        } catch (_: Exception) {
            stopSelf()
        }
        return START_NOT_STICKY
    }

    private suspend fun monitor(id: String) {
        val reader = LimitReader()
        val power = getSystemService(PowerManager::class.java)
        val warnings = LimitAlerts()
        while (canNotifyLimits()) {
            val rules = limits.read(id).filter { it.enabled }
            if (rules.isEmpty() || (rules.needsUsageAccess() && !usageAllowed())) return
            val awake = power.isInteractive
            if (awake) {
                val reading = reader.read(this, rules)
                if (!canNotifyLimits() || (rules.needsUsageAccess() && !usageAllowed()) ||
                    limits.read(id).filter { it.enabled } != rules) return
                val alerts = rules.mapNotNull { item ->
                    val status = item.rule.status(reading.time, reading.minutes[item.target])
                    if (!warnings.check(item, status)) return@mapNotNull null
                    val title = labelFor(item.target)
                    when {
                        status.resting -> "$title · Descanso hasta las " + clockText(checkNotNull(item.rule.rest).end)
                        else -> "$title · Límite de ${item.rule.minutes} min alcanzado"
                    }
                }
                if (alerts.isNotEmpty()) {
                    manager.notify(ALERT_ID, notification(ALERTS, "Es hora de una pausa", alerts.joinToString("\n")))
                }
            }
            // No wake lock. After sleep the next sample also covers the missed interval.
            delay(if (awake) 15_000 else 30_000)
        }
    }

    private fun notification(channel: String, title: String, text: String): Notification {
        val stop = PendingIntent.getService(
            this, SESSION_ID, Intent(this, LimitService::class.java).setAction(STOP), PendingIntent.FLAG_IMMUTABLE,
        )
        val open = PendingIntent.getActivity(
            this, ALERT_ID, Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE,
        )
        return Notification.Builder(this, channel)
            .setSmallIcon(R.drawable.ic_limits)
            .setContentTitle(title)
            .setContentText(text)
            .setStyle(Notification.BigTextStyle().bigText(text))
            .setContentIntent(open)
            .setVisibility(Notification.VISIBILITY_SECRET)
            .setOngoing(channel == SESSION)
            .setAutoCancel(channel != SESSION)
            .addAction(Notification.Action.Builder(null, "Detener avisos", stop).build())
            .apply {
                if (Build.VERSION.SDK_INT >= 31) setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
            }
            .build()
    }

    override fun onDestroy() {
        scope.cancel()
        limits.setMonitoring(false)
        manager.cancel(ALERT_ID)
        stopForeground(STOP_FOREGROUND_REMOVE)
        super.onDestroy()
    }
}
