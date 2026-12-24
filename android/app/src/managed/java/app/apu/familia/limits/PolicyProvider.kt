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
import android.provider.Settings
import android.provider.Telephony
import android.telecom.TelecomManager
import android.util.AtomicFile
import androidx.core.net.toUri
import app.apu.familia.ApuApplication
import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.File

internal fun platformPolicy(context: Context): SuspensionPolicy = OwnerPolicy(context.applicationContext)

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

    override fun eligible(targets: Set<String>): Set<ApprovedApp> {
        if (targets.isEmpty() || !authorized()) return emptySet()
        val protected = mutableSetOf<String>()
        protected.add(context.packageName)
        dpm.activeAdmins.orEmpty().forEach { protected.add(it.packageName) }
        context.getSystemService(TelecomManager::class.java)?.defaultDialerPackage?.let(protected::add)
        Telephony.Sms.getDefaultSmsPackage(context)?.let(protected::add)
        Settings.Secure.getString(context.contentResolver, Settings.Secure.DEFAULT_INPUT_METHOD)
            ?.substringBefore('/')?.let(protected::add)
        for (intent in listOf(
            Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME),
            Intent(Intent.ACTION_DIAL),
            Intent(Intent.ACTION_SENDTO, "smsto:".toUri()),
        )) pm.queryIntentActivities(intent, 0).forEach { protected.add(it.activityInfo.packageName) }
        for (action in listOf("android.view.InputMethod", "android.telecom.InCallService",
            "android.accessibilityservice.AccessibilityService")) {
            pm.queryIntentServices(Intent(action), 0).forEach { protected.add(it.serviceInfo.packageName) }
        }
        return (targets - protected).mapNotNullTo(mutableSetOf()) { name ->
            if (name.startsWith("app.apu.familia") || pm.getLaunchIntentForPackage(name) == null) return@mapNotNullTo null
            val info = try { pm.getPackageInfo(name, 0) } catch (_: PackageManager.NameNotFoundException) {
                return@mapNotNullTo null
            }
            val app = info.applicationInfo ?: return@mapNotNullTo null
            val protectedFlags = ApplicationInfo.FLAG_SYSTEM or ApplicationInfo.FLAG_UPDATED_SYSTEM_APP
            if (app.flags and protectedFlags != 0 || !app.enabled || info.sharedUserId != null ||
                app.uid == context.applicationInfo.uid) return@mapNotNullTo null
            ApprovedApp(name, info.firstInstallTime)
        }
    }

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
