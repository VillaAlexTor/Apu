package app.apu.familia.ui

import androidx.compose.runtime.collectAsState
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.apu.familia.pairing.*
import java.time.Instant
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class PairingScreenTest {
    @get:Rule val compose = createComposeRule()

    @Test fun deletingReportsIsIndependentOfSendingAndRequiresConfirmation() {
        val service = TestPairing().apply {
            link = Link("Organización", "Familia de prueba", "Teléfono",
                usage = UsageAccess("id", 3, available = false, hasReports = true))
        }
        lateinit var model: PairingViewModel
        compose.runOnUiThread { model = PairingViewModel(service) }
        compose.setContent { ApuTheme { PairingScreen(model.ui.collectAsState().value, model) } }
        compose.onNodeWithText("Tiempo de uso").performScrollTo().performClick()
        compose.onNodeWithText("El envío de informes está en pausa.").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Compartir este informe").assertDoesNotExist()
        compose.onNodeWithText("Borrar mis informes").performScrollTo().performClick()
        compose.onNodeWithText("Cancelar").performClick()
        compose.onNodeWithText("Volver al vínculo").performScrollTo().performClick()
        compose.onNodeWithText("Teléfono vinculado").assertIsDisplayed()
    }

    @Test fun requestExplainsSharingBeforeAnyPermissionPrompt() {
        val service = TestPairing().apply {
            link = Link("Organización", "Familia de prueba", "Teléfono",
                LocationAccess("device", "request", LocationPhase.Pending, 7, null))
        }
        lateinit var model: PairingViewModel
        compose.runOnUiThread { model = PairingViewModel(service) }
        compose.setContent { ApuTheme { PairingScreen(model.ui.collectAsState().value, model) } }
        compose.onNodeWithText("Solicitan tu ubicación").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("7 días", substring = true).performScrollTo().assertIsDisplayed()
        compose.onNode(isToggleable()).performScrollTo().assertIsOff()
        compose.onNodeWithText("Aceptar y compartir ubicación").performScrollTo().assertIsEnabled()
        compose.onNodeWithText("Rechazar solicitud").performScrollTo().assertIsEnabled()
        compose.onNodeWithText("Ubicación compartida").assertDoesNotExist()
    }

    @Test fun manualCodeRequiresConsentAndDisconnectRequiresConfirmation() {
        val service = TestPairing()
        lateinit var model: PairingViewModel
        compose.runOnUiThread { model = PairingViewModel(service) }
        compose.setContent {
            ApuTheme { PairingScreen(model.ui.collectAsState().value, model) }
        }
        val field = compose.onNode(hasSetTextAction())
        val review = compose.onNodeWithText("Revisar vínculo")
        review.assertIsNotEnabled()
        field.performTextInput("abcd-efgh-jklm-npqr")
        review.assertIsEnabled().performScrollTo().performClick()
        // The IME can still cover the review while the new step is laid out.
        val family = compose.onNodeWithText("Familia de prueba")
        val organization = compose.onNodeWithText("Organización local")
        compose.waitUntil(20_000) { family.isDisplayed() && organization.isDisplayed() }
        family.assertIsDisplayed()
        organization.assertIsDisplayed()
        val connect = compose.onNodeWithText("Vincular teléfono")
        connect.assertIsNotEnabled()
        field.performScrollTo().performTextInput("Prueba")
        connect.assertIsNotEnabled()
        compose.onNode(isToggleable()).assertIsOff().performScrollTo().performClick()
        connect.assertIsEnabled().performScrollTo().performClick()
        // The system keyboard can finish closing after Compose has gone idle.
        compose.waitUntil(15_000) { compose.onNodeWithText("Teléfono vinculado").isDisplayed() }
        compose.onNodeWithText("Teléfono vinculado").assertIsDisplayed()
        val remove = compose.onNodeWithText("Desvincular teléfono")
        remove.performScrollTo().performClick()
        compose.onNodeWithText("Cancelar").performClick()
        compose.runOnIdle { assertNotNull(service.link) }
        remove.performScrollTo().performClick()
        compose.onNodeWithText("Desvincular").performClick()
        review.assertIsNotEnabled()
        compose.runOnIdle { assertNull(service.link) }
    }

    private class TestPairing : Pairing {
        var link: Link? = null
        override suspend fun preview(input: String): Offer {
            check(input == "ABCDEFGHJKLMNPQR")
            return Offer("id", "Organización local", "Familia de prueba", Instant.MAX, input)
        }

        override suspend fun connect(offer: Offer, alias: String, accepted: Boolean): Link {
            check(accepted && alias == "Prueba")
            return Link(offer.organization, offer.family, alias).also { link = it }
        }

        override suspend fun status() = link
        override suspend fun disconnect() { link = null }
        override suspend fun forget() = error("Unexpected local deletion")
    }
}
