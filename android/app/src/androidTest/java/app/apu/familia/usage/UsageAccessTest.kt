package app.apu.familia.usage

import android.os.Build
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.lifecycle.Lifecycle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.BuildConfig
import app.apu.familia.pairing.Link
import app.apu.familia.pairing.UsageAccess
import app.apu.familia.ui.ApuTheme
import app.apu.familia.ui.UsageScreen
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class UsageAccessTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    // Use only in an empty disposable emulator with an explicitly configured AppOp.
    @Test fun accessControlsPreviewButDoesNotShare() {
        val args = InstrumentationRegistry.getArguments().getString("apuUsage")
        assumeTrue(args == "allow" || args == "deny" || args == "unsupported")
        assumeTrue(BuildConfig.DEBUG)
        assertEquals(Build.VERSION.SDK_INT < 28, args == "unsupported")
        assumeTrue(Build.HARDWARE in setOf("ranchu", "goldfish"))
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        assertEquals(args == "allow", context.usageAllowed())
        val access = UsageAccess("id", 1, available = true, hasReports = false)
        val link = Link("Organización de prueba", "Familia de prueba", "Teléfono", usage = access)
        compose.setContent { ApuTheme { UsageScreen(link, access, false, { error("Unexpected write") }, {}) } }
        compose.onNodeWithText("Compartir este informe").assertDoesNotExist()
        if (args == "unsupported") {
            compose.onNodeWithText("necesitas Android 9", substring = true).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText("Abrir ajustes de acceso").assertDoesNotExist()
            compose.onNodeWithText("Ver en este teléfono").assertDoesNotExist()
            return
        }
        if (args == "deny") {
            compose.onNodeWithText("Abrir ajustes de acceso").performScrollTo().assertIsDisplayed()
            compose.onNodeWithText("Ver en este teléfono").assertDoesNotExist()
            return
        }
        compose.onAllNodes(isToggleable()).assertCountEquals(2)
        compose.onAllNodes(isToggleable())[0].performScrollTo().assertIsOff()
        compose.onAllNodes(isToggleable())[1].performScrollTo().assertIsOff()
        compose.onNodeWithText("Ver en este teléfono").performScrollTo().performClick()
        compose.waitUntil(30_000) {
            compose.onAllNodesWithText("Descartar vista previa").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Solo se enviará el total del día.").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Compartir este informe").performScrollTo().assertIsEnabled()
        compose.onNodeWithText("Descartar vista previa").performScrollTo().performClick()
        compose.onNodeWithText("Compartir este informe").assertDoesNotExist()
        compose.onAllNodes(isToggleable())[0].performScrollTo().performClick()
        compose.onAllNodes(isToggleable())[1].performScrollTo().performClick()
        compose.onNodeWithText("Ver en este teléfono").performScrollTo().performClick()
        compose.waitUntil(30_000) {
            compose.onAllNodesWithText("Descartar vista previa").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("Batería al", substring = true).performScrollTo().assertIsDisplayed()
        // Returning from another activity must not expose or reuse a private report.
        compose.activityRule.scenario.moveToState(Lifecycle.State.STARTED)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.onNodeWithText("Batería al", substring = true).assertDoesNotExist()
        compose.onNodeWithText("Compartir este informe").assertDoesNotExist()
        compose.onAllNodes(isToggleable())[0].performScrollTo().assertIsOff()
        compose.onAllNodes(isToggleable())[1].performScrollTo().assertIsOff()
        compose.onNodeWithText("Ayer").performScrollTo().performClick()
        compose.onNodeWithText("Incluir batería y conexión actuales").assertDoesNotExist()
    }
}
