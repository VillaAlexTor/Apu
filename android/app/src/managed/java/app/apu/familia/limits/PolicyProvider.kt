package app.apu.familia.limits

import android.app.AlarmManager
import android.app.PendingIntent
import android.app.admin.DeviceAdminReceiver
import android.app.admin.DevicePolicyManager
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.os.Build
import android.os.SystemClock
import android.util.AtomicFile
import app.apu.familia.ApuApplication
import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.File

internal fun platformPolicy(context: Context): SuspensionPolicy = OwnerPolicy(context.applicationContext)
internal fun platformPhone(@Suppress("UNUSED_PARAMETER") context: Context): PersonalMode? = null

class LabAdmin : DeviceAdminReceiver()

class ReleaseReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val controller = (context.applicationContext as ApuApplication).blocking
        when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> controller.release()
            RECOVER -> if (controller.watchdog()) context.stopLimits()
        }
    }
}

private const val RECOVER = "app.apu.familia.managed.RELEASE_EXPIRED"

@Suppress("DEPRECATION")
private class OwnerPolicy(private val context: Context) : SuspensionPolicy {
    private val pm = context.packageManager
    private val admin = ComponentName(context, LabAdmin::class.java)
    private val dpm = context.getSystemService(DevicePolicyManager::class.java)
    private val alarms = context.getSystemService(AlarmManager::class.java)
    private val journal = AtomicFile(File(context.noBackupFilesDir, "pending-release"))
    private val receiver get() = PendingIntent.getBroadcast(
        context, 81, Intent(context, ReleaseReceiver::class.java).setAction(RECOVER),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    override fun authorized(): Boolean = Build.VERSION.SDK_INT >= 28 && dpm.isAdminActive(admin) &&
        (dpm.isDeviceOwnerApp(context.packageName) || dpm.isProfileOwnerApp(context.packageName))

    override fun eligible(targets: Set<String>) =
        if (authorized()) context.eligibleTargets(targets) else emptySet()

    override fun suspended(app: ApprovedApp): Boolean = dpm.isPackageSuspended(admin, app.target)

    override fun apply(app: ApprovedApp, suspend: Boolean): Boolean {
        val info = try { pm.getPackageInfo(app.target, 0) }
            catch (_: PackageManager.NameNotFoundException) { return !suspend }
        if (info.firstInstallTime != app.installedAt) return !suspend
        // Android can clear its own restrictions when ownership is removed.
        // Only forget a pending release if the package is actually usable.
        if (!authorized()) {
            val flags = info.applicationInfo?.flags ?: return false
            return !suspend && flags and ApplicationInfo.FLAG_SUSPENDED == 0
        }
        return app.target !in dpm.setPackagesSuspended(admin, arrayOf(app.target), suspend)
    }

    override fun load(): Set<ApprovedApp> {
        val input = try { journal.openRead() } catch (_: java.io.FileNotFoundException) {
            check(!journal.baseFile.exists())
            return emptySet()
        }
        return DataInputStream(input).use { stream ->
            val count = stream.readInt()
            check(count in 0..MAX_RULES)
            val result = List(count) { ApprovedApp(stream.readUTF(), stream.readLong()) }.toSet()
            check(result.size == count && stream.read() == -1)
            result
        }
    }

    override fun save(owned: Set<ApprovedApp>) {
        check(owned.size <= MAX_RULES)
        if (owned.isEmpty()) {
            journal.delete()
        } else {
            val raw = journal.startWrite()
            try {
                val stream = DataOutputStream(raw)
                stream.writeInt(owned.size)
                for (app in owned) {
                    stream.writeUTF(app.target)
                    stream.writeLong(app.installedAt)
                }
                stream.flush()
                journal.finishWrite(raw)
            } catch (e: Exception) {
                journal.failWrite(raw)
                throw e
            }
        }
        check(load() == owned)
    }

    override fun scheduleRecovery() {
        alarms.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME,
            SystemClock.elapsedRealtime() + 120_000, receiver)
    }

    override fun cancelRecovery() = alarms.cancel(receiver)
}
