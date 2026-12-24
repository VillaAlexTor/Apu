package app.apu.familia.limits

import android.app.NotificationManager
import android.app.admin.DevicePolicyManager
import android.content.ComponentName
import android.content.pm.ApplicationInfo
import android.graphics.Bitmap
import android.os.Build
import android.os.ParcelFileDescriptor
import androidx.activity.ComponentActivity
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.data.PhoneInstallation
import app.apu.familia.ui.ApuTheme
import app.apu.familia.ui.LimitScreen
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

private const val TARGET = "app.apu.lab.reading"
private val app get() = InstrumentationRegistry.getInstrumentation().targetContext.applicationContext as ApuApplication

private fun requireLab(owner: Boolean = true) {
    assumeTrue(InstrumentationRegistry.getArguments().getString("apuManaged") == "yes")
    assumeTrue(BuildConfig.DEBUG && app.packageName == "app.apu.familia.managed")
    assumeTrue(Build.VERSION.SDK_INT >= 28 && Build.HARDWARE in setOf("ranchu", "goldfish"))
    check(PhoneInstallation(app).id() == null && app.canNotifyLimits())
    check(app.blocking.installed && app.blocking.available() == owner)
    check(!suspended())
}

@Suppress("DEPRECATION")
private fun suspended() = app.packageManager.getApplicationInfo(TARGET, 0).flags and ApplicationInfo.FLAG_SUSPENDED != 0

private fun rest(target: String, duration: Int = 15): AppLimit {
    val now = LocalTime.now(reportingZone).toSecondOfDay() / 60
    return AppLimit(target, Rule(null, EVERY_DAY, Rest((now + 1435) % 1440, (now + duration) % 1440)))
}

private fun selected(limit: AppLimit) = runBlocking {
    app.blocking.choices(app, listOf(limit)).keys.single { it.target == TARGET }
}

private fun awaitState(timeout: Long = 30_000, ready: () -> Boolean) {
    runBlocking { withTimeout(timeout) { while (!ready()) delay(350) } }
}

@RunWith(AndroidJUnit4::class)
class ManagedLimitsTest {
    @Test fun unavailableBeforeEnrollment() {
        requireLab(owner = false)
        assertTrue(runBlocking { app.blocking.choices(app, listOf(rest(""))) }.isEmpty())
        assertThrows(IllegalStateException::class.java) {
            app.startLimits("lab", setOf(ApprovedApp(TARGET, 1L)))
        }
        assertFalse(suspended())
    }

    @Test fun respectsPriorSuspensionsAndRecoversOwnJournal() {
        requireLab()
        val policy = checkNotNull(platformPolicy(app))
        val owner = ComponentName(app, "app.apu.familia.limits.LabAdmin")
        val dpm = app.getSystemService(DevicePolicyManager::class.java)
        val general = rest("")
        val chosen = selected(general)
        val protected = setOf("com.android.settings", app.packageName, "app.apu.familia.debug")
        assertTrue(policy.eligible(protected).isEmpty())
        val session = BlockingController(policy)
        val rules = listOf(general)
        try {
            check(dpm.setPackagesSuspended(owner, arrayOf(TARGET), true).isEmpty())
            assertTrue(suspended())
            session.begin(setOf(chosen))
            session.update(rules, Reading(Instant.now()))
            session.release()
            assertTrue(policy.load().isEmpty())
            assertTrue(suspended())
        } finally {
            dpm.setPackagesSuspended(owner, arrayOf(TARGET), false)
        }
        try {
            session.begin(setOf(chosen))
            session.update(rules, Reading(Instant.now()))
            assertTrue(suspended())
            assertEquals(setOf(chosen), policy.load())
            // The new controller only knows about the durable journal.
            BlockingController(platformPolicy(app)).release()
            assertFalse(suspended())
            assertTrue(policy.load().isEmpty())
        } finally { session.release() }
    }

    @Test fun clearingTheLinkReleasesImmediatelyAndRemovesRules() {
        requireLab()
        val install = PhoneInstallation(app)
        val id = UUID.randomUUID().toString()
        val limit = rest(TARGET)
        val chosen = selected(limit)
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            install.save(id)
            try {
                runBlocking { app.limits.change(id, null, limit) }
                scenario.onActivity { it.startLimits(id, setOf(chosen)) }
                awaitState { suspended() }
                install.clear()
                awaitState { !app.limits.monitoring.value && !suspended() }
                assertNull(install.id())
                assertEquals(BlockStatus(), app.blocking.status.value)
                assertTrue(checkNotNull(platformPolicy(app)).load().isEmpty())
                install.save(id)
                assertTrue(runBlocking { app.limits.read(id) }.isEmpty())
            } finally { install.clear() }
        }
    }

    @Test fun releasesWhenClockLeavesRest() {
        requireLab()
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            val id = UUID.randomUUID().toString()
            val install = PhoneInstallation(app)
            val limit = rest(TARGET, 2)
            val chosen = selected(limit)
            install.save(id)
            try {
                runBlocking { app.limits.change(id, null, limit) }
                scenario.onActivity { it.startLimits(id, setOf(chosen)) }
                awaitState { suspended() }
                awaitState(165_000) { !suspended() }
                assertFalse(limit.rule.status(Instant.now(), null).resting)
                assertTrue(app.blocking.status.value.running)
            } finally {
                install.clear()
                awaitState { !app.limits.monitoring.value && !suspended() }
            }
        }
    }

    @Test fun foregroundMinuteSuspendsAndNotificationReleases() {
        requireLab()
        check(app.usageAllowed())
        val notifications = app.getSystemService(NotificationManager::class.java)
        ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
            val id = UUID.randomUUID().toString()
            val install = PhoneInstallation(app)
            install.save(id)
            try {
                val probe = AppLimit(TARGET, Rule(1, EVERY_DAY, null))
                val before = runBlocking { LimitReader().read(app, listOf(probe)) }
                val budget = checkNotNull(before.minutes[TARGET]) + 1
                val limit = AppLimit(TARGET, Rule(budget, EVERY_DAY, null))
                val chosen = selected(limit)
                runBlocking { app.limits.change(id, null, limit) }
                scenario.onActivity { it.startLimits(id, setOf(chosen)) }
                awaitState { app.limits.monitoring.value }
                assertFalse(suspended())
                scenario.onActivity { it.startActivity(checkNotNull(it.packageManager.getLaunchIntentForPackage(TARGET))) }
                awaitState(150_000) { suspended() }
                val after = runBlocking { LimitReader().read(app, listOf(limit)) }
                assertTrue(limit.rule.status(after.time, after.minutes[TARGET]).reached)
                awaitState { notifications.activeNotifications.any { it.id == ALERT_ID } }
                val running = notifications.activeNotifications.single { it.id == SESSION_ID }.notification
                running.actions.single { it.title == "Detener y liberar" }.actionIntent.send()
                awaitState { !app.limits.monitoring.value && !suspended() }
                assertFalse(app.blocking.status.value.pendingRelease)
            } finally { install.clear() }
        }
    }
}

@RunWith(AndroidJUnit4::class)
@OptIn(ExperimentalTestApi::class)
class ManagedChoiceTest {
    @get:org.junit.Rule val compose = createComposeRule(effectContext = StandardTestDispatcher())

    private fun find(label: String): SemanticsNodeInteraction {
        compose.waitUntil(45_000) { compose.onAllNodesWithText(label).fetchSemanticsNodes().isNotEmpty() }
        return compose.onNodeWithText(label)
    }

    private fun press(label: String) {
        find(label).performScrollTo().assertIsDisplayed().assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
    }

    private fun capture(name: String, dialog: Boolean = false) {
        if (InstrumentationRegistry.getArguments().getString("apuCapture") != "yes") return
        compose.waitForIdle()
        val image = (if (dialog) compose.onNode(isDialog()) else compose.onRoot()).captureToImage()
        File(app.cacheDir, "managed-$name.png").outputStream().use {
            check(image.asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it))
        }
    }

    @Test fun losingUsageAccessDuringSelectionExplainsHowToRecover() {
        requireLab()
        check(app.usageAllowed())
        val id = UUID.randomUUID().toString()
        val install = PhoneInstallation(app)
        install.save(id)
        try {
            runBlocking { app.limits.change(id, null, AppLimit(TARGET, Rule(25, EVERY_DAY, null))) }
            compose.setContent { ApuTheme { LimitScreen(id) {} } }
            press("Elegir qué bloquear")
            press(TARGET)
            // Revoke only this test package's access while its dialog remains open.
            val command = "cmd appops set app.apu.familia.managed GET_USAGE_STATS deny"
            val pipe = InstrumentationRegistry.getInstrumentation().uiAutomation.executeShellCommand(command)
            ParcelFileDescriptor.AutoCloseInputStream(pipe).use { it.readBytes() }
            awaitState { !app.usageAllowed() }
            compose.onNodeWithText("Activar bloqueo").assertIsEnabled().performClick()
            find("Revisar permiso en Ajustes").performScrollTo().assertIsDisplayed().assertIsEnabled()
            compose.onNodeWithText("Se perdió el acceso de uso", substring = true).assertIsDisplayed()
            assertFalse(app.limits.monitoring.value)
            assertFalse(app.blocking.status.value.running)
            assertFalse(suspended())
            capture("permission")
        } finally { install.clear() }
    }

    @Test fun generalRestNeedsAnExplicitSelectionAndCanBeStopped() {
        requireLab()
        check(!app.usageAllowed())
        val id = UUID.randomUUID().toString()
        val install = PhoneInstallation(app)
        install.save(id)
        try {
            runBlocking { app.limits.change(id, null, rest("")) }
            compose.setContent { ApuTheme { LimitScreen(id) {} } }
            val choose = "Elegir qué bloquear"
            find(choose).performScrollTo().assertIsDisplayed()
            capture("options")
            press(choose)
            find(TARGET).performScrollTo().assertIsOff()
            compose.onNodeWithText("Activar bloqueo").assertIsNotEnabled()
            compose.onNodeWithText("com.android.settings").assertDoesNotExist()
            press(TARGET)
            compose.onNodeWithText("Cancelar").performClick()
            assertFalse(suspended())
            press(choose)
            find(TARGET).performScrollTo().assertIsOff()
            press(TARGET)
            capture("confirm", dialog = true)
            compose.onNodeWithText("Activar bloqueo").assertIsEnabled().performClick()
            compose.waitUntil(40_000) { suspended() && TARGET in app.blocking.status.value.paused }
            find("Detener y liberar").performScrollTo().assertIsDisplayed()
            compose.onNodeWithText("detendrá el bloqueo", substring = true).assertExists()
            capture("active")
            press("Detener y liberar")
            compose.waitUntil(30_000) { !app.limits.monitoring.value && !suspended() }
            assertFalse(app.blocking.status.value.pendingRelease)
            assertFalse(app.usageAllowed())
        } finally { install.clear() }
    }
}
