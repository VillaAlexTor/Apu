package app.apu.familia.location

import android.annotation.SuppressLint
import android.app.*
import android.content.Intent
import android.content.pm.ServiceInfo
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.os.*
import app.apu.familia.ApuApplication
import app.apu.familia.MainActivity
import app.apu.familia.R

class SharingService : Service(), LocationListener {
    private val sharing get() = (application as ApuApplication).sharing
    private val manager by lazy { getSystemService(LocationManager::class.java) }
    private val handler = Handler(Looper.getMainLooper())
    private val heartbeat = object : Runnable {
        override fun run() {
            if (getSystemService(NotificationManager::class.java).activeNotifications.none { it.id == 1 }) {
                sharing.stop("Se cerró la notificación de ubicación.")
                return
            }
            sharing.heartbeat()
            handler.postDelayed(this, 60_000L)
        }
    }

    override fun onBind(intent: Intent?) = null

    @SuppressLint("MissingPermission") // Both location and notification permission are checked by ready().
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == STOP || !sharing.ready()) {
            sharing.stop()
            stopSelf()
            return START_NOT_STICKY
        }
        try {
            val notification = notification()
            if (Build.VERSION.SDK_INT >= 29) {
                startForeground(1, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION)
            } else {
                startForeground(1, notification)
            }
            val providers = manager.getProviders(true).filter {
                it == LocationManager.GPS_PROVIDER || it == LocationManager.NETWORK_PROVIDER
            }
            check(providers.isNotEmpty())
            for (provider in providers) {
                manager.requestLocationUpdates(provider, 60_000, 0f, this, mainLooper)
            }
            handler.removeCallbacks(heartbeat)
            handler.postDelayed(heartbeat, 60_000)
        } catch (_: Exception) {
            sharing.stop("Activa la ubicación y las notificaciones del sistema antes de compartir.")
            stopSelf()
        }
        return START_NOT_STICKY
    }

    override fun onLocationChanged(location: Location) = sharing.record(location)

    override fun onProviderDisabled(provider: String) {
        if (manager.getProviders(true).none { it == LocationManager.NETWORK_PROVIDER || it == LocationManager.GPS_PROVIDER }) {
            sharing.stop("Se desactivó la ubicación del sistema.")
        }
    }

    override fun onProviderEnabled(provider: String) = Unit
    @Deprecated("Android 8 compatibility")
    override fun onStatusChanged(provider: String?, status: Int, extras: Bundle?) = Unit

    override fun onDestroy() {
        handler.removeCallbacks(heartbeat)
        manager.removeUpdates(this)
        stopForeground(STOP_FOREGROUND_REMOVE)
        sharing.stop()
        super.onDestroy()
    }

    private fun notification(): Notification {
        val channel = NotificationChannel(CHANNEL, "Ubicación compartida", NotificationManager.IMPORTANCE_LOW)
        getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        val stop = PendingIntent.getService(
            this, 1, Intent(this, SharingService::class.java).setAction(STOP), PendingIntent.FLAG_IMMUTABLE,
        )
        val open = PendingIntent.getActivity(
            this, 2, Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE,
        )
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_sharing)
            .setContentTitle("APU comparte tu ubicación")
            .setContentText("Toca para revisar el permiso o detener el envío.")
            .setContentIntent(open)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setVisibility(Notification.VISIBILITY_PUBLIC)
            .addAction(Notification.Action.Builder(null, "Detener", stop).build())
            .apply { if (Build.VERSION.SDK_INT >= 31) setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE) }
            .build()
    }

    companion object {
        private const val STOP = "app.apu.familia.STOP_LOCATION"
    }
}
