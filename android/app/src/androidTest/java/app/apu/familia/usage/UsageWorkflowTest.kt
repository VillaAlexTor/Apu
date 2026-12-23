package app.apu.familia.usage

import android.os.Build
import androidx.compose.runtime.collectAsState
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.ApuApplication
import app.apu.familia.BuildConfig
import app.apu.familia.PairingModule
import app.apu.familia.data.PairingRepository
import app.apu.familia.data.PhoneInstallation
import app.apu.familia.pairing.PairingViewModel
import app.apu.familia.ui.ApuTheme
import app.apu.familia.ui.PairingScreen
import java.time.Clock
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.StandardTestDispatcher
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
@OptIn(ExperimentalTestApi::class)
class UsageWorkflowTest {
    @get:Rule val compose = createComposeRule(effectContext = StandardTestDispatcher())

    private fun waitFor(label: String) {
        compose.waitUntil(45_000) {
            compose.onAllNodesWithText(label).fetchSemanticsNodes().isNotEmpty()
        }
    }

    private fun press(label: String) {
        waitFor(label)
        compose.onNodeWithText(label).performScrollTo().assertIsEnabled().performClick()
    }

    @Test fun previewAndEraseThroughTheActualPhoneControls() {
        assumeTrue(InstrumentationRegistry.getArguments().getString("apuUsageFixture") == "yes")
        assumeTrue(BuildConfig.DEBUG && BuildConfig.API_URL == "http://127.0.0.1:8081/api/v1/")
        assumeTrue(Build.HARDWARE in setOf("ranchu", "goldfish"))
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val installation = PhoneInstallation(context)
        check(installation.id() == null && context.usageAllowed()) { "Needs a fresh, authorized disposable emulator" }
        val http = OkHttpClient.Builder().followRedirects(false).build()
        fun fixture(step: String, expected: Int = 204): String {
            val request = Request.Builder().url("http://127.0.0.1:8081/fixture/$step").post("".toRequestBody()).build()
            http.newCall(request).execute().use {
                check(it.code == expected) { "Unexpected response for $step: ${it.code}" }
                return it.body.string()
            }
        }
        val repo = PairingRepository(PairingModule.api(PairingModule.retrofit()), installation, Clock.systemUTC())
        runBlocking {
            val offer = repo.preview(fixture("begin", 200))
            assertEquals("Emulador temporal", offer.family)
            repo.connect(offer, "Prueba de pantalla", true)
        }
        try {
            lateinit var model: PairingViewModel
            compose.runOnUiThread { model = PairingViewModel(repo) }
            compose.setContent { ApuTheme { PairingScreen(model.ui.collectAsState().value, model) } }
            press("Tiempo de uso")
            press("Límites y horarios")
            press("Elegir aplicación")
            compose.onNodeWithText("Buscar aplicación").performTextInput("android.settings")
            press("com.android.settings")
            press("Usar código de horario")
            press("Consultar propuesta familiar")
            waitFor("No hay ninguna propuesta pendiente.")
            fixture("propose")
            press("Consultar propuesta familiar")
            waitFor("Propuesta recibida. Revisa los valores antes de guardar.")
            press("Revisar propuesta")
            waitFor("Comprueba los días y las horas antes de guardar.")
            val limits = (context.applicationContext as ApuApplication).limits
            val id = checkNotNull(installation.id())
            runBlocking { assertTrue(limits.read(id).isEmpty()) }
            compose.onNodeWithText("Minutos al día").assertTextContains("45")
            press("Guardar en este teléfono")
            waitFor("Límite guardado.")
            runBlocking { assertEquals(45, limits.read(id).single().rule.minutes) }
            fixture("erased")
            press("Volver a tiempo de uso")
            press("Definir una meta diaria")
            compose.onNodeWithText("Guardar meta").assertIsNotEnabled()
            compose.onNode(hasSetTextAction()).performScrollTo().performTextInput("90")
            press("Guardar meta")
            waitFor("Meta guardada en este teléfono.")
            compose.onAllNodes(isToggleable())[0].assertIsOff()
            compose.onAllNodes(isToggleable())[1].performScrollTo().assertIsOff().performClick()
            press("Ver en este teléfono")
            waitFor("Compartir este informe")
            compose.onNodeWithText("Solo lo ves tú.", substring = true).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText("Batería al", substring = true).performScrollTo().assertIsDisplayed()
            fixture("erased") // No disclosure just by previewing.
            press("Compartir este informe")
            waitFor("Informe compartido una vez.")
            fixture("reviewed")
            press("Borrar mis informes")
            compose.onNodeWithText("Cancelar").performClick()
            fixture("reviewed")
            press("Borrar mis informes")
            compose.onNodeWithText("Borrar").assertIsEnabled().performClick()
            waitFor("Informes borrados.")
            fixture("erased")
            compose.waitUntil(30_000) {
                compose.onAllNodesWithText("Borrar mis informes").fetchSemanticsNodes().isEmpty()
            }
        } finally {
            runBlocking { repo.disconnect() }
            fixture("finish")
        }
    }
}
