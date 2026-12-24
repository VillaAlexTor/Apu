package app.apu.familia.limits

import android.app.NotificationManager
import android.app.UiAutomation
import android.app.admin.DevicePolicyManager
import android.content.Intent
import android.graphics.Bitmap
import android.os.Build
import android.os.ParcelFileDescriptor
import android.provider.Settings
import android.view.WindowManager
import android.view.inspector.WindowInspector
import androidx.activity.ComponentActivity
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.collectAsState
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.data.PhoneInstallation
import app.apu.familia.pairing.Link
import app.apu.familia.pairing.Offer
import app.apu.familia.pairing.Pairing
import app.apu.familia.pairing.PairingViewModel
import app.apu.familia.ui.ApuTheme
import app.apu.familia.ui.LimitScreen
import app.apu.familia.ui.PairingScreen
import app.apu.familia.usage.reportingZone
import app.apu.familia.usage.usageAllowed
import java.io.File
import java.time.Instant
import java.time.LocalTime
import java.util.UUID
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.withTimeout
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

// Only the disposable emulator is supported. Inspect APU's own Compose
// roots, including the separate window owned by its foreground service.
@RunWith(AndroidJUnit4::class)
@OptIn(ExperimentalTestApi::class)
class PersonalPauseTest {
    @get:org.junit.Rule val compose = createAndroidComposeRule<ComponentActivity>(effectContext = StandardTestDispatcher())
    private val instrumentation get() = InstrumentationRegistry.getInstrumentation()
    private val app get() = instrumentation.targetContext.applicationContext as ApuApplication
    private val automation: UiAutomation get() = instrumentation.uiAutomation
    private val target = "app.apu.lab.reading"
    private val id = UUID.randomUUID().toString()

    private fun lab(local: Boolean = false, notifications: Boolean = true, body: () -> Unit) {
        assumeTrue(InstrumentationRegistry.getArguments().getString("apuPersonal") == "yes")
        assumeTrue(BuildConfig.DEBUG && app.packageName == "app.apu.familia.personal")
        assumeTrue(Build.VERSION.SDK_INT >= 28 && Build.HARDWARE in setOf("ranchu", "goldfish"))
        // Match the app's MainActivity, including contrast on the system bars.
        compose.runOnUiThread { compose.activity.enableEdgeToEdge() }
        val policy = app.getSystemService(DevicePolicyManager::class.java)
        check(!policy.isDeviceOwnerApp(app.packageName) && !policy.isProfileOwnerApp(app.packageName))
        check(platformPolicy(app) == null && app.blocking.phone != null)
        val install = PhoneInstallation(app)
        check(install.id() == null && app.canNotifyLimits() == notifications)
        if (!local) install.save(id)
        try { body() } finally {
            app.stopLimits()
            install.clear()
            if (local) LimitStore.clear(app.noBackupFilesDir, local = true)
            await { !app.limits.monitoring.value }
        }
    }

    private fun rest(duration: Int = 20): AppLimit {
        val now = LocalTime.now(reportingZone).toSecondOfDay() / 60
        return AppLimit("", Rule(null, EVERY_DAY, Rest((now + 1435) % 1440, (now + duration) % 1440)))
    }

    private fun await(timeout: Long = 45_000, ready: () -> Boolean) {
        runBlocking { withTimeout(timeout) { while (!ready()) delay(450) } }
    }

    private fun displayed(label: String): SemanticsNodeInteraction {
        compose.waitUntil(50_000) { compose.onAllNodesWithText(label).fetchSemanticsNodes().isNotEmpty() }
        val node = compose.onNodeWithText(label)
        compose.waitUntil(20_000) { node.performScrollTo().isDisplayed() }
        return node.assertIsDisplayed()
    }

    private fun select(label: String) {
        displayed(label).assertIsEnabled().performSemanticsAction(SemanticsActions.OnClick)
    }

    private fun capture(name: String) {
        if (InstrumentationRegistry.getArguments().getString("apuCapture") != "yes") return
        // All windows belong to a disposable AVD populated with test data only.
        if (name != "rest" && name != "time") compose.waitForIdle()
        runBlocking { delay(1_000) }
        val image = checkNotNull(automation.takeScreenshot())
        File(app.cacheDir, "personal-$name.png").outputStream().use {
            check(image.compress(Bitmap.CompressFormat.PNG, 100, it))
        }
        image.recycle()
    }

    private fun visible(): Boolean {
        // After dismissal the service has no Compose root. Inspect the actual
        // attached windows instead of waiting for another recomposition.
        if (Build.VERSION.SDK_INT >= 29) {
            var attached = false
            instrumentation.runOnMainSync {
                attached = WindowInspector.getGlobalWindowViews().any {
                    val params = it.layoutParams as? WindowManager.LayoutParams
                    it.isAttachedToWindow && it.isShown &&
                        params?.type == WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY &&
                        params.title == "APU Personal · Pausa"
                }
            }
            return attached
        }
        return compose.onAllNodesWithText("Aplicación en pausa")
            .fetchSemanticsNodes(atLeastOneRootRequired = false).isNotEmpty()
    }

    private fun tapPause(text: String) {
        compose.waitUntil(20_000) { compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText(text).performScrollTo().assertIsDisplayed().performTouchInput { click() }
    }

    private fun openReading() {
        val launch = checkNotNull(app.packageManager.getLaunchIntentForPackage(target))
        app.startActivity(launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }

    private fun emulatorCommand(command: String) {
        val pipe = automation.executeShellCommand(command)
        ParcelFileDescriptor.AutoCloseInputStream(pipe).use { it.readBytes() }
    }

    private fun showRules(limit: AppLimit) {
        runBlocking { app.limits.change(id, null, limit) }
        compose.setContent { ApuTheme { LimitScreen(id) {} } }
    }

    private fun start(limit: AppLimit) {
        val options = runBlocking { app.blocking.choices(app, listOf(limit)) }
        assertFalse(options.keys.any { it.target == "com.android.settings" || it.target.startsWith("app.apu.familia") })
        val chosen = options.keys.single { it.target == target }
        showRules(limit)
        app.startLimits(id, setOf(chosen))
        await { app.limits.monitoring.value && app.blocking.status.value.running }
    }

    @Test fun offlineRulesAreIsolatedFromLinkAndCanStartAPause() = lab(local = true) {
        val install = PhoneInstallation(app)
        val pairing = object : Pairing {
            override suspend fun status(): Link? = null
            override suspend fun preview(input: String): Offer = error("Offline")
            override suspend fun connect(offer: Offer, alias: String, accepted: Boolean): Link = error("Offline")
            override suspend fun disconnect() = error("Offline")
            override suspend fun forget() = error("Offline")
        }
        lateinit var model: PairingViewModel
        compose.runOnUiThread { model = PairingViewModel(pairing) }
        compose.setContent { ApuTheme { PairingScreen(model.ui.collectAsState().value, model) } }
        displayed("Usar límites sin vincular")
        capture("entry")
        select("Usar límites sin vincular")
        select("Añadir descanso general")
        select("Usar código de horario")
        compose.onNodeWithText("Consultar propuesta familiar").assertDoesNotExist()
        select("Volver a límites")
        select("Volver al inicio de APU")
        val limit = rest()
        runBlocking { app.limits.change(LOCAL_LIMITS, null, limit) }
        select("Usar límites sin vincular")
        displayed("Elegir qué bloquear")
        select("Elegir qué bloquear")
        select(target)
        compose.onNodeWithText("Activar bloqueo").performClick()
        await { target in app.blocking.status.value.paused }
        assertNull(install.id())
        openReading()
        await { visible() }
        install.save(id)
        await { !app.limits.monitoring.value && !visible() }
        assertTrue(runBlocking { app.limits.read(id) }.isEmpty())
        assertThrows(IllegalStateException::class.java) { runBlocking { app.limits.read(LOCAL_LIMITS) } }
        install.clear()
        assertEquals(listOf(limit), runBlocking { app.limits.read(LOCAL_LIMITS) })
    }

    @Test fun deniedPermissionOnlyAllowsNotices() = lab {
        check(!app.blocking.available())
        val limit = rest()
        showRules(limit)
        val action = if (!app.usageAllowed()) "Permitir acceso de uso" else "Revisar permiso de pantalla"
        displayed(action)
        capture(if (app.usageAllowed()) "screen-access" else "usage-access")
        compose.onNodeWithText("Elegir qué bloquear").assertDoesNotExist()
        assertTrue(runBlocking { app.blocking.choices(app, listOf(limit)) }.isEmpty())
        assertThrows(IllegalStateException::class.java) {
            app.startLimits(id, setOf(ApprovedApp(target, 1L)))
        }
        select("Activar avisos")
        await { app.limits.monitoring.value }
        assertFalse(app.blocking.status.value.running)
        select("Detener avisos")
    }

    @Test fun deniedNotificationsPreventStartingEvenWithBothAccesses() = lab(notifications = false) {
        check(Build.VERSION.SDK_INT >= 33 && app.blocking.available())
        showRules(rest())
        displayed("Permitir notificaciones")
        compose.onNodeWithText("Elegir qué bloquear").assertDoesNotExist()
        assertThrows(IllegalStateException::class.java) {
            app.startLimits(id, setOf(ApprovedApp(target, 1L)))
        }
        assertFalse(app.limits.monitoring.value)
        assertEquals(BlockStatus(), app.blocking.status.value)
    }

    @Test fun explicitChoiceCoversOnlySelectedAppAndIsReversible() = lab {
        check(app.usageAllowed() && Settings.canDrawOverlays(app))
        showRules(rest())
        displayed("Elegir qué bloquear")
        capture("options")
        select("Elegir qué bloquear")
        displayed(target).assertIsOff()
        compose.onNodeWithText("Activar bloqueo").assertIsNotEnabled()
        select(target)
        compose.onNodeWithText("Cancelar").performClick()
        assertFalse(app.limits.monitoring.value)
        select("Elegir qué bloquear")
        displayed(target).assertIsOff()
        select(target)
        capture("confirm")
        compose.onNodeWithText("Activar bloqueo").assertIsEnabled().performClick()
        await { target in app.blocking.status.value.paused }
        displayed("Detener y liberar")
        capture("active")
        assertFalse(visible())
        openReading()
        await { visible() }
        displayed("Lectura de prueba")
        val screen = app.resources.configuration
        if (screen.screenWidthDp >= 600 && screen.screenHeightDp in 320..479 && screen.fontScale <= 1.3f) {
            // Check the initial viewport before tapPause scrolls to either action.
            compose.onNodeWithText("Volver al inicio").assertIsDisplayed()
            compose.onNodeWithText("Detener y liberar").assertIsDisplayed()
        }
        capture("rest")
        tapPause("Volver al inicio")
        await { !visible() }
        assertTrue(app.blocking.status.value.running)
        openReading()
        await { visible() }
        tapPause("Detener y liberar")
        await { !app.limits.monitoring.value && !visible() }
        assertEquals(BlockStatus(), app.blocking.status.value)
    }

    @Test fun endingRestRemovesScreenWhileKeepingSession() = lab {
        val limit = rest(2)
        start(limit)
        openReading()
        await { visible() }
        await(180_000) { !visible() && app.blocking.status.value.paused.isEmpty() }
        assertFalse(limit.rule.status(Instant.now(), null).resting)
        assertTrue(app.limits.monitoring.value)
    }

    @Test fun sleepAndSystemSettingsAreNeverCovered() = lab {
        start(rest())
        openReading()
        await { visible() }
        try {
            emulatorCommand("input keyevent KEYCODE_SLEEP")
            await { !visible() }
        } finally {
            emulatorCommand("input keyevent KEYCODE_WAKEUP")
            emulatorCommand("input keyevent 82")
        }
        emulatorCommand("am start -W -a android.settings.SETTINGS")
        await { !visible() && automation.rootInActiveWindow?.packageName == "com.android.settings" }
        assertTrue(app.blocking.status.value.running)
        openReading()
        await { visible() }
        tapPause("Detener y liberar")
        await { !app.limits.monitoring.value && !visible() }
    }

    @Test fun realMinuteTriggersPauseAndNotificationReleases() = lab {
        val probe = AppLimit(target, Rule(1, EVERY_DAY, null))
        val before = runBlocking { LimitReader().read(app, listOf(probe)) }
        val budget = checkNotNull(before.minutes[target]) + 1
        val limit = AppLimit(target, Rule(budget, EVERY_DAY, null))
        start(limit)
        assertFalse(visible())
        openReading()
        await(165_000) { visible() }
        capture("time")
        val after = runBlocking { LimitReader().read(app, listOf(limit)) }
        assertTrue(limit.rule.status(after.time, after.minutes[target]).reached)
        val notifications = app.getSystemService(NotificationManager::class.java)
        val running = notifications.activeNotifications.single { it.id == SESSION_ID }.notification
        running.actions.single { it.title == "Detener y liberar" }.actionIntent.send()
        await { !app.limits.monitoring.value && !visible() }
    }

    @Test fun losingUsagePermissionEndsVisiblePause() = lab {
        start(rest())
        openReading()
        await { visible() }
        emulatorCommand("cmd appops set app.apu.familia.personal GET_USAGE_STATS deny")
        await { !app.limits.monitoring.value && !visible() }
        assertFalse(app.usageAllowed())
        assertEquals(BlockStatus(), app.blocking.status.value)
    }

    @Test fun unlinkClearsPauseAndRules() = lab {
        start(rest())
        openReading()
        await { visible() }
        val install = PhoneInstallation(app)
        install.clear()
        await { !app.limits.monitoring.value && !visible() }
        assertNull(install.id())
        assertEquals(BlockStatus(), app.blocking.status.value)
        install.save(id)
        assertTrue(runBlocking { app.limits.read(id) }.isEmpty())
    }
}
