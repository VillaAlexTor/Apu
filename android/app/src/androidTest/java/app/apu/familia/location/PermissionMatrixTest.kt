package app.apu.familia.location

import android.Manifest
import android.app.NotificationManager
import android.content.pm.PackageManager
import android.os.Build
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.pairing.LocationAccess
import app.apu.familia.pairing.LocationPhase
import app.apu.familia.usage.usageAllowed
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class PermissionMatrixTest {
    @Test fun foregroundSharingRespectsActualSystemPermissions() {
        val mode = InstrumentationRegistry.getArguments().getString("apuPermissions")
        assumeTrue(mode in setOf("denied", "coarse", "silent", "precise"))
        assumeTrue(BuildConfig.DEBUG && Build.HARDWARE in setOf("ranchu", "goldfish"))
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val app = instrumentation.targetContext.applicationContext as ApuApplication
        val notifications = app.getSystemService(NotificationManager::class.java)
        val canShare = mode == "coarse" || mode == "precise"
        assertEquals(mode != "silent", notifications.areNotificationsEnabled())
        assertEquals(mode == "precise", app.checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED)
        assertEquals(mode != "denied", app.checkSelfPermission(Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED)
        assertFalse(app.usageAllowed())
        assertEquals(canShare, app.locationAllowed())
        assertFalse(app.sharing.ui.value.running)
        if (!canShare) {
            val pending = LocationAccess("synthetic", "synthetic", LocationPhase.Pending, 7, null)
            instrumentation.runOnMainSync { app.sharing.start(pending) }
            assertFalse(app.sharing.ui.value.running)
            assertTrue(app.sharing.ui.value.message.contains("permiso"))
            assertTrue(notifications.activeNotifications.none { it.id == 1 })
        }
    }
}
