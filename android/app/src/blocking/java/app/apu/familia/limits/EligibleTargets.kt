package app.apu.familia.limits

import android.app.admin.DevicePolicyManager
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.provider.Settings
import android.provider.Telephony
import android.telecom.TelecomManager
import androidx.core.net.toUri

// Shared by both lab variants. An active rule alone is never sufficient.
@Suppress("DEPRECATION")
internal fun Context.eligibleTargets(targets: Set<String>): Set<ApprovedApp> {
    val context = this
    val pm = packageManager
    val dpm = getSystemService(DevicePolicyManager::class.java)
    if (targets.isEmpty()) return emptySet()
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
