package app.apu.familia.location

import android.Manifest
import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.location.Location
import android.os.SystemClock
import androidx.work.*
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.pairing.*
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.IOException
import java.time.Clock
import java.time.Instant
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

internal const val CHANNEL = "location-sharing"
internal const val MAX_OFFLINE_MS = 3_600_000L

internal fun authorizationFresh(verifiedAt: Long, now: Long): Boolean =
    now - verifiedAt in 0 until MAX_OFFLINE_MS

// adb reverse serves the local test API even when Android has no validated
// Internet connection. Remote servers still require a connected network.
internal fun requiresNetwork(debug: Boolean, endpoint: String): Boolean =
    !debug || endpoint != "http://127.0.0.1:8081/api/v1/"

internal fun Context.locationAllowed(): Boolean {
    val notifications = getSystemService(NotificationManager::class.java)
    return notifications.areNotificationsEnabled() &&
        notifications.getNotificationChannel(CHANNEL)?.importance != NotificationManager.IMPORTANCE_NONE &&
        (checkSelfPermission(Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED ||
            checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED)
}

data class SharingState(
    val running: Boolean = false,
    val message: String = "",
    val stopping: Boolean = false,
)

@Singleton
class Sharing @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val pairing: Pairing,
    private val protocol: Protocol,
    private val queue: Queue,
    private val clock: Clock,
) {
    private val state = MutableStateFlow(SharingState())
    val ui = state.asStateFlow()
    private val scope = CoroutineScope(Dispatchers.Main.immediate + SupervisorJob())
    private val disk = Mutex()
    private val network = Mutex()
    private val storage = context.getSharedPreferences("location-removal", Context.MODE_PRIVATE)
    @Volatile private var session: LocationAccess? = null
    @Volatile private var serviceStarted = false
    @Volatile private var verifiedAt = 0L
    private var lastReading = 0L
    private var job: Job? = null

    // A process restart must never resume sensing. Finish interrupted withdrawals.
    fun recover() {
        if (storage.all.isNotEmpty()) {
            state.value = SharingState(message = "El envío está detenido. Falta confirmar el cierre con el servidor.", stopping = true)
        }
        for ((consent, device) in storage.all) {
            if (device is String) scheduleWithdrawal(device, consent)
        }
    }

    fun start(request: LocationAccess, zones: Boolean = false) {
        if (session != null || state.value.stopping || storage.contains(request.consentId)) return
        if (!context.locationAllowed() || request.phase == LocationPhase.Paused) {
            state.value = SharingState(message = "Activa el permiso de ubicación y las notificaciones para compartir.")
            return
        }
        state.value = SharingState(running = true, message = "Comprobando la autorización…")
        session = request
        lastReading = 0
        job = scope.launch {
            try {
                val active = withContext(Dispatchers.IO) {
                    // Refuse a superseded request or a disclosure that changed during the permission dialog.
                    val current = pairing.status()?.location
                    check(current?.consentId == request.consentId && current.deviceId == request.deviceId &&
                        current.phase == request.phase && current.historyDays == request.historyDays)
                    check(storage.edit().putString(request.consentId, request.deviceId).commit())
                    if (request.phase == LocationPhase.Pending) check(protocol.grant(request, zones) == 204)
                    val next = pairing.status()?.location
                    check(next?.consentId == request.consentId && next.phase == LocationPhase.Active &&
                        next.deviceId == request.deviceId && next.historyDays == request.historyDays &&
                        next.geofences == zones)
                    next
                }
                if (session !== request) return@launch
                session = active
                verifiedAt = SystemClock.elapsedRealtime()
                check(context.locationAllowed())
                context.startForegroundService(Intent(context, SharingService::class.java))
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                stop("No se pudo iniciar la ubicación. Comprueba el vínculo y los permisos.")
            }
        }
    }

    internal fun ready(): Boolean {
        if (session?.phase != LocationPhase.Active || !context.locationAllowed()) return false
        serviceStarted = true
        state.value = SharingState(true, "Esperando una ubicación del teléfono.")
        return true
    }

    internal fun record(fix: Location) {
        val active = session ?: return
        if (!checkFresh()) return
        if (!serviceStarted || !context.locationAllowed()) return stop("Se retiró el permiso de ubicación.")
        // Exclude stale fixes from before the grant, including a duplicate
        // delivered by the other provider within the same sampling interval.
        if (!fix.hasAccuracy() || fix.elapsedRealtimeNanos <= lastReading ||
            (lastReading != 0L && fix.elapsedRealtimeNanos - lastReading < 30_000_000_000L) ||
            SystemClock.elapsedRealtimeNanos() - fix.elapsedRealtimeNanos !in 0..120_000_000_000L
        ) return
        val sample = permittedSample(active, Instant.ofEpochMilli(fix.time), clock.instant(),
            fix.latitude, fix.longitude, fix.accuracy) ?: return
        lastReading = fix.elapsedRealtimeNanos
        scope.launch {
            try {
                withContext(Dispatchers.IO) {
                    disk.withLock {
                        if (session !== active) return@withContext
                        queue.append(active.consentId, clock.millis(), protocol.encode(listOf(sample)))
                    }
                }
                if (session === active) scheduleSync(active.consentId)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                if (session === active) stop("No se pudo guardar la ubicación de forma segura.")
            }
        }
    }

    internal fun heartbeat() {
        val active = session ?: return
        if (!checkFresh()) return
        if (!context.locationAllowed()) return stop("Se retiró un permiso necesario.")
        if (serviceStarted) scheduleSync(active.consentId)
    }

    private fun checkFresh(): Boolean {
        if (authorizationFresh(verifiedAt, SystemClock.elapsedRealtime())) return true
        stop("Pasó una hora sin confirmar el permiso. Se detuvo el envío.")
        return false
    }

    private fun scheduleSync(consent: String) {
        val work = OneTimeWorkRequestBuilder<SyncWorker>()
            .setInputData(workDataOf("consent" to consent))
            .apply {
                if (requiresNetwork(BuildConfig.DEBUG, BuildConfig.API_URL)) {
                    setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                }
            }
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork("sync-$consent", ExistingWorkPolicy.KEEP, work)
    }

    private fun current(active: LocationAccess): Boolean =
        session === active && serviceStarted && context.locationAllowed() &&
            authorizationFresh(verifiedAt, SystemClock.elapsedRealtime())

    internal suspend fun sync(consent: String): Boolean = withContext(Dispatchers.IO) {
        val active = session ?: return@withContext true
        if (active.consentId != consent || !current(active)) return@withContext true
        try {
            network.withLock {
                if (!current(active)) return@withContext true
                val verified = pairing.status()?.location
                if (verified?.consentId != consent || verified.phase != LocationPhase.Active ||
                    verified.deviceId != active.deviceId || verified.historyDays != active.historyDays ||
                    verified.geofences != active.geofences
                ) throw PairingFailure(Problem.Unavailable)
                if (!current(active)) return@withContext true
                verifiedAt = SystemClock.elapsedRealtime()
                var sent = false
                repeat(20) {
                    if (!current(active)) return@withContext true
                    val row = disk.withLock { queue.next(consent, clock.millis()) } ?: run {
                        if (sent && session === active) state.value = SharingState(true, "Última ubicación enviada.")
                        return@withContext true
                    }
                    if (!current(active)) return@withContext true
                    when (protocol.upload(active.deviceId, consent, row.first, row.second)) {
                        202 -> {
                            disk.withLock { queue.remove(row.first) }
                            sent = true
                        }
                        429, in 500..599 -> throw IOException()
                        else -> throw PairingFailure(Problem.Unavailable)
                    }
                }
                false
            }
        } catch (e: CancellationException) {
            throw e
        } catch (failure: Exception) {
            val retry = failure is IOException || (failure is PairingFailure && failure.retryable)
            withContext(Dispatchers.Main) {
                if (session === active) {
                    if (retry) state.value = SharingState(true, "No se confirmó el envío. APU volverá a intentarlo.")
                    else stop("La autorización cambió o no se pudo verificar. El envío se detuvo.")
                }
            }
            !retry
        }
    }

    fun decline(request: LocationAccess) {
        if (session != null || state.value.stopping) return
        withdraw(request, "Se solicitó cancelar la autorización.")
    }

    fun stop(message: String = "Se detuvo la ubicación en este teléfono.") {
        val active = session ?: return
        session = null
        serviceStarted = false
        job?.cancel()
        context.stopService(Intent(context, SharingService::class.java))
        WorkManager.getInstance(context).cancelUniqueWork("sync-${active.consentId}")
        withdraw(active, message)
    }

    private fun withdraw(access: LocationAccess, message: String) {
        state.value = SharingState(message = "$message Pendiente de confirmación del servidor.", stopping = true)
        storage.edit().putString(access.consentId, access.deviceId).apply()
        scheduleWithdrawal(access.deviceId, access.consentId)
    }

    private fun scheduleWithdrawal(device: String, consent: String) {
        val task = OneTimeWorkRequestBuilder<WithdrawalWorker>()
            .setInputData(workDataOf("device" to device, "consent" to consent))
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 15, TimeUnit.SECONDS)
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork("stop-$consent", ExistingWorkPolicy.KEEP, task)
    }

    internal suspend fun finishWithdrawal(device: String, consent: String): Boolean = withContext(Dispatchers.IO) {
        if (session?.consentId == consent) return@withContext false
        disk.withLock { queue.erase(consent) }
        val result = network.withLock { protocol.withdraw(device, consent) }
        if (result !in setOf(204, 403, 410)) return@withContext false
        if (!storage.edit().remove(consent).commit()) return@withContext false
        withContext(Dispatchers.Main) {
            if (session == null && storage.all.isEmpty()) {
                state.value = SharingState(message = "El teléfono ya no comparte su ubicación.")
            }
        }
        true
    }
}

class SyncWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val consent = inputData.getString("consent") ?: return Result.failure()
        val sharing = (applicationContext as ApuApplication).sharing
        return if (sharing.sync(consent)) Result.success() else Result.retry()
    }
}

class WithdrawalWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val id = inputData.getString("device") ?: return Result.failure()
        val consent = inputData.getString("consent") ?: return Result.failure()
        val sharing = (applicationContext as ApuApplication).sharing
        return try {
            if (sharing.finishWithdrawal(id, consent)) Result.success() else Result.retry()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            Result.retry()
        }
    }
}
