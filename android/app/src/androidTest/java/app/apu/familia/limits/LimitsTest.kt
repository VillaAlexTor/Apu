package app.apu.familia.limits

import android.app.NotificationManager
import android.graphics.Bitmap
import android.os.Build
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.data.PhoneInstallation
import app.apu.familia.pairing.Link
import app.apu.familia.pairing.UsageAccess
import app.apu.familia.ui.ApuTheme
import app.apu.familia.ui.UsageScreen
import app.apu.familia.usage.reportingZone
import app.apu.familia.usage.usageAllowed
import java.io.File
import java.time.LocalTime
import java.util.UUID
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.StandardTestDispatcher
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
@OptIn(ExperimentalTestApi::class)
class LimitsTest {
    // Returning from real storage or UsageStats must schedule the next test
    // frame on the UI thread instead of laying out from the I/O worker.
    @get:Rule val compose = createComposeRule(effectContext = StandardTestDispatcher())
    private val instrumentation get() = InstrumentationRegistry.getInstrumentation()
    private val context get() = instrumentation.targetContext.applicationContext as ApuApplication

    private fun waitFor(label: String) {
        compose.waitUntil(40_000) {
            compose.onAllNodesWithText(label).fetchSemanticsNodes().isNotEmpty()
        }
    }

    // The first reading can add a coverage warning and a progress bar while
    // scrolling. Recheck the target after layout, also on a slow emulator.
    private fun reveal(node: SemanticsNodeInteraction): SemanticsNodeInteraction {
        compose.waitUntil(20_000) { node.performScrollTo().isDisplayed() }
        return node.assertIsDisplayed()
    }

    private fun press(label: String) {
        waitFor(label)
        reveal(compose.onNodeWithText(label)).assertIsEnabled()
            .performSemanticsAction(SemanticsActions.OnClick)
    }

    private fun capture(name: String) {
        if (InstrumentationRegistry.getArguments().getString("apuCapture") != "yes") return
        compose.waitForIdle()
        val image = compose.onRoot().captureToImage()
        File(context.cacheDir, "limit-$name.png").outputStream().use {
            check(image.asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it))
        }
    }

    @Test fun restIsIndependentFromUsageAccess() {
        assumeTrue(InstrumentationRegistry.getArguments().getString("apuRest") == "yes")
        assumeTrue(BuildConfig.DEBUG && Build.VERSION.SDK_INT >= 28 && Build.HARDWARE in setOf("ranchu", "goldfish"))
        check(!context.usageAllowed() && context.canNotifyLimits())
        val install = PhoneInstallation(context)
        check(install.id() == null) { "Requires a fresh disposable emulator" }
        val id = UUID.randomUUID().toString()
        val access = UsageAccess(id, 1, available = false, hasReports = false)
        val link = Link("Organización", "Familia", "Teléfono", usage = access)
        install.save(id)
        try {
            compose.setContent { ApuTheme { UsageScreen(link, access, false, { error("Unexpected network write") }, {}) } }
            press("Límites y horarios")
            press("Añadir descanso general")
            press("Guardar en este teléfono")
            waitFor("Límite guardado.")
            press("Activar avisos")
            compose.waitUntil(30_000) { context.limits.monitoring.value }
            press("Detener avisos")
            compose.waitUntil(30_000) { !context.limits.monitoring.value }
            press("Elegir aplicación")
            compose.onNodeWithText("Buscar aplicación").performTextInput("android.settings")
            press("com.android.settings")
            press("Guardar en este teléfono")
            waitFor("Límite guardado.")
            compose.onNodeWithText("Activar avisos").assertDoesNotExist()
            compose.onNodeWithText("Revisar acceso de uso").performScrollTo().assertIsDisplayed()
            assertFalse(context.usageAllowed())
        } finally {
            context.stopLimits()
            install.clear()
        }
    }

    @Test fun explicitLocalLimitsAndVisibleSession() {
        assumeTrue(InstrumentationRegistry.getArguments().getString("apuLimits") == "yes")
        assumeTrue(BuildConfig.DEBUG && Build.VERSION.SDK_INT >= 28 && Build.HARDWARE in setOf("ranchu", "goldfish"))
        check(context.usageAllowed() && context.canNotifyLimits())
        val install = PhoneInstallation(context)
        check(install.id() == null) { "Requires a fresh disposable emulator" }
        val id = UUID.randomUUID().toString()
        val access = UsageAccess(id, 1, available = true, hasReports = false)
        val link = Link("Organización", "Familia", "Teléfono", usage = access)
        val notifications = context.getSystemService(NotificationManager::class.java)
        install.save(id)
        try {
            compose.setContent { ApuTheme { UsageScreen(link, access, false, { error("Unexpected network write") }, {}) } }
            press("Límites y horarios")
            press("Elegir aplicación")
            compose.onNodeWithText("Buscar aplicación").performTextInput("android.settings")
            press("com.android.settings")
            compose.onNodeWithText("Minutos al día").performTextReplacement("0")
            compose.onNodeWithText("Guardar en este teléfono").assertIsNotEnabled()
            press("Usar código de horario")
            compose.onNodeWithText("Código de 9 caracteres").performTextInput("UYR-JK8-Y8A")
            compose.onNodeWithText("Revisar propuesta").assertIsNotEnabled()
            compose.onNodeWithText("Código de 9 caracteres").performTextReplacement("UYR-JK8-Y8U")
            compose.onNodeWithText("Revisar propuesta").performScrollTo().assertIsDisplayed()
            capture("import")
            press("Revisar propuesta")
            runBlocking { assertTrue(context.limits.read(id).isEmpty()) }
            compose.onNodeWithText("Lunes a viernes").performScrollTo().assertIsDisplayed()
            capture("editor")
            press("Guardar en este teléfono")
            waitFor("Límite guardado.")
            val proposed = AppLimit("com.android.settings", Rule(45, 31, Rest(1320, 360)))
            runBlocking { assertEquals(listOf(proposed), context.limits.read(id)) }
            capture("saved")
            reveal(compose.onNodeWithText("Pausar"))
            capture("actions")
            press("Pausar")
            waitFor("Regla en pausa.")
            compose.onNodeWithText("Activar avisos").assertIsNotEnabled()
            press("Reanudar")
            waitFor("Regla reanudada.")
            press("Editar")
            waitFor("Minutos al día")
            compose.onNodeWithText("Minutos al día").performTextReplacement("25")
            press("Guardar en este teléfono")
            waitFor("Límite guardado.")
            runBlocking { assertEquals(25, context.limits.read(id).single().rule.minutes) }
            press("Añadir otro horario")
            waitFor("Sábado y domingo")
            compose.onNodeWithText("Lun").assertIsNotEnabled()
            press("Usar código de horario")
            compose.onNodeWithText("Código de 9 caracteres").performTextInput("UYR-JK8-Y8U")
            press("Revisar propuesta")
            compose.onNodeWithText("Guardar en este teléfono").assertIsNotEnabled()
            compose.onNodeWithText("Usar los días libres").performScrollTo().assertIsDisplayed()
            capture("conflict")
            press("Usar los días libres")
            compose.onNodeWithText("Minutos al día").performTextReplacement("90")
            press("Guardar en este teléfono")
            waitFor("Límite guardado.")
            runBlocking {
                val both = context.limits.read(id)
                assertEquals(listOf(31, 96), both.map { it.rule.days })
                assertEquals(listOf(25, 90), both.map { it.rule.minutes })
            }
            reveal(compose.onAllNodesWithText("Eliminar")[1])
            capture("weekend")
            compose.onAllNodesWithText("Eliminar")[1].performSemanticsAction(SemanticsActions.OnClick)
            compose.onNodeWithText("Eliminar regla").performClick()
            waitFor("Regla eliminada.")
            runBlocking { assertEquals(31, context.limits.read(id).single().rule.days) }
            press("Eliminar")
            compose.onNodeWithText("Cancelar").performClick()
            runBlocking { assertEquals(1, context.limits.read(id).size) }
            press("Eliminar")
            compose.onNodeWithText("Eliminar regla").performClick()
            compose.waitUntil(30_000) { compose.onAllNodesWithText("Eliminar").fetchSemanticsNodes().isEmpty() }
            press("Añadir descanso general")
            compose.onNodeWithText("Minutos al día").assertDoesNotExist()
            press("Guardar en este teléfono")
            waitFor("Límite guardado.")
            // Force the clock into a synthetic rest without changing the system clock.
            val now = LocalTime.now(reportingZone).toSecondOfDay() / 60
            val range = Rest((now + 1430) % 1440, (now + 10) % 1440)
            runBlocking { context.limits.change(id, context.limits.read(id).single(), AppLimit("", Rule(null, EVERY_DAY, range))) }
            press("Activar avisos")
            compose.waitUntil(45_000) { notifications.activeNotifications.any { it.id == ALERT_ID } }
            val session = notifications.activeNotifications.single { it.id == SESSION_ID }
            assertTrue(context.limits.monitoring.value)
            session.notification.actions.single { it.title == "Detener avisos" }.actionIntent.send()
            compose.waitUntil(30_000) { !context.limits.monitoring.value &&
                notifications.activeNotifications.none { it.id == ALERT_ID || it.id == SESSION_ID } }
            press("Activar avisos")
            compose.waitUntil(30_000) { context.limits.monitoring.value }
            press("Detener avisos")
            compose.waitUntil(30_000) { !context.limits.monitoring.value }
            press("Volver a tiempo de uso")
            compose.onNodeWithText("Compartir este informe").assertDoesNotExist()
        } finally {
            context.stopLimits()
            install.clear()
        }
    }
}
