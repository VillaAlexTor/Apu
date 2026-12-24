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
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal const val SESSION_ID = 21
internal const val ALERT_ID = 22
private const val SESSION = "apu.local.limits"
private const val ALERTS = "apu.local.breaks"
private const val STOP = "app.apu.familia.STOP_LIMITS"
private const val LINK = "link"
private const val TARGETS = "approved_apps"
private const val INSTALLS = "approved_installs"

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

internal fun Context.startLimits(id: String, approved: Set<ApprovedApp> = emptySet()) {
    check(canNotifyLimits())
    val request = Intent(this, LimitService::class.java).putExtra(LINK, id)
    if (approved.isNotEmpty()) {
        check((applicationContext as ApuApplication).blocking.available())
        request.putExtra(TARGETS, approved.map { it.target }.toTypedArray())
        request.putExtra(INSTALLS, approved.map { it.installedAt }.toLongArray())
    }
    checkNotNull(startForegroundService(request))
}

internal fun Context.stopLimits() {
    (applicationContext as? ApuApplication)?.blocking?.release()
    stopService(Intent(this, LimitService::class.java))
}

// The user starts each visible session locally. Only the managed variant
// can suspend packages. A personal pause never changes device policy.
class LimitService : Service() {
    private val limits get() = (application as ApuApplication).limits
    private val blocking get() = (application as ApuApplication).blocking
    private val manager get() = getSystemService(NotificationManager::class.java)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var session: Job? = null
    private var enforcing = false
    private var personal: PersonalSession? = null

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
            val apps = intent.getStringArrayExtra(TARGETS).orEmpty()
            enforcing = apps.isNotEmpty()
            val running = if (enforcing) {
                val installed = checkNotNull(intent.getLongArrayExtra(INSTALLS))
                check(apps.size == installed.size && apps.size <= MAX_RULES)
                val selected = apps.indices.mapTo(mutableSetOf()) { ApprovedApp(apps[it], installed[it]) }
                blocking.begin(selected)
                personal = blocking.phone?.session(this, selected)
                notification(SESSION, "Bloqueo de aplicaciones activo", "Detén la sesión para liberar las aplicaciones.")
            } else notification(SESSION, "Avisos de tiempo activos", "APU comprueba los límites en este teléfono.")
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
        var lastStatus: BlockStatus? = null
        val rules = limits.read(id).filter { it.enabled }
        while (canNotifyLimits()) {
            if (rules.isEmpty() || (rules.needsUsageAccess() && !usageAllowed())) return
            val awake = power.isInteractive
            if (awake || enforcing) {
                val reading = if (awake) reader.read(this, rules) else Reading(Instant.now())
                if (!canNotifyLimits() || (rules.needsUsageAccess() && !usageAllowed()) ||
                    limits.read(id).filter { it.enabled } != rules) return
                if (enforcing) {
                    withContext(Dispatchers.IO) { blocking.update(rules, reading) }
                    val current = blocking.status.value
                    if (!current.running) return
                    if (current != lastStatus) {
                        val state = if (current.rejected > 0) "Algunas aplicaciones no se pudieron bloquear."
                            else if (personal != null) "Pausas personales activas · ${current.paused.size} de ${current.selected}"
                            else "Aplicaciones suspendidas · ${current.paused.size}"
                        manager.notify(SESSION_ID, notification(SESSION, "Bloqueo de aplicaciones activo", state))
                        lastStatus = current
                    }
                }
                if (!awake) {
                    personal?.refresh(emptySet(), rules, reading.time)
                    delay(if (personal == null) 30_000 else 3_000)
                    continue
                }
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
            val pause = personal
            if (pause == null) {
                // No wake lock. The next sample covers the missed interval.
                delay(if (awake) 15_000 else 30_000)
            } else {
                // Expensive rule and minute queries run once per cycle. The
                // foreground probe only reads new transitions during this session.
                for (tick in 0 until 5) {
                    val current = blocking.status.value
                    if (!current.running || !canNotifyLimits() || !blocking.available()) return
                    pause.refresh(current.paused, rules, Instant.now())
                    if (!power.isInteractive) break
                    delay(1_000)
                }
            }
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
            .setOnlyAlertOnce(channel == SESSION)
            .addAction(Notification.Action.Builder(null,
                if (enforcing) "Detener y liberar" else "Detener avisos", stop).build())
            .apply {
                if (Build.VERSION.SDK_INT >= 31) setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
            }
            .build()
    }

    override fun onDestroy() {
        scope.cancel()
        personal?.close()
        personal = null
        blocking.release()
        limits.setMonitoring(false)
        manager.cancel(ALERT_ID)
        stopForeground(STOP_FOREGROUND_REMOVE)
        super.onDestroy()
    }
}
