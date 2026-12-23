package app.apu.familia.pairing

import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class PairingViewModelTest {
    private val pairing = TestPairing()
    private lateinit var model: PairingViewModel
    private val ui get() = model.ui.value

    @Before fun start() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        model = PairingViewModel(pairing)
        assertEquals(Stage.Code, ui.stage)
    }

    @After fun finish() { Dispatchers.resetMain() }

    private fun review() {
        model.changeCode("abcd-efgh jklm-npqr")
        model.preview()
        assertEquals(Stage.Review, ui.stage)
        assertEquals("", ui.code)
        assertFalse(ui.accepted)
    }

    @Test fun badCodesStayLocalAndLeavingReviewClearsConsent() {
        model.changeCode("0000-1111-2222-3333")
        model.preview()
        assertEquals(Problem.InvalidCode, ui.problem)
        assertEquals(0, pairing.previews)
        review()
        model.editAlias("Primero")
        model.consent(true)
        model.back()
        assertNull(ui.offer)
        assertEquals("", ui.alias)
        review()
        model.connect()
        model.editAlias("Segundo")
        model.connect()
        assertEquals(0, pairing.confirmations)
    }

    @Test fun doubleTapWhileWaitingCannotSendTwoConfirmationsOrEditInput() {
        review()
        model.editAlias("  Mi teléfono  ")
        model.consent(true)
        val gate = CompletableDeferred<Unit>()
        pairing.gate = gate
        model.connect()
        assertTrue(ui.busy)
        model.connect()
        model.consent(false)
        model.editAlias("Cambio")
        model.back()
        assertEquals(Stage.Review, ui.stage)
        assertTrue(ui.accepted)
        assertEquals("  Mi teléfono  ", ui.alias)
        gate.complete(Unit)
        assertEquals(1, pairing.confirmations)
        assertEquals("Mi teléfono", ui.link?.alias)
        assertNull(ui.offer)
        assertFalse(ui.busy)
        model.disconnect()
        assertEquals(Stage.Code, ui.stage)
    }

    @Test fun missingConfirmationChecksStatusBeforeRetryOrForget() {
        review()
        model.editAlias("Mi teléfono")
        model.consent(true)
        pairing.interrupt = true
        model.connect()
        assertEquals(Stage.Unverified, ui.stage)
        assertEquals(Problem.Offline, ui.problem)
        assertFalse(ui.canForget)
        model.forget()
        model.connect()
        assertEquals(0, pairing.forgotten)
        pairing.interrupt = false
        model.refresh()
        assertEquals(Stage.Linked, ui.stage)
        assertEquals(1, pairing.confirmations)
        pairing.rejected = true
        model.refresh()
        assertTrue(ui.canForget)
        model.forget()
        assertEquals(1, pairing.forgotten)
        assertEquals(Stage.Code, ui.stage)
    }

    @Test fun rejectedConfirmationRequiresNewConsent() {
        review()
        model.editAlias("Mi teléfono")
        model.consent(true)
        pairing.rejected = true
        model.connect()
        assertEquals(Problem.Expired, ui.problem)
        assertEquals(Stage.Code, ui.stage)
        assertNull(ui.offer)
        assertFalse(ui.accepted)
    }

    private class TestPairing : Pairing {
        var gate: CompletableDeferred<Unit>? = null
        var previews = 0
        var confirmations = 0
        var forgotten = 0
        var interrupt = false
        var rejected = false
        var link: Link? = null

        override suspend fun preview(input: String): Offer {
            previews++
            assertEquals("ABCDEFGHJKLMNPQR", input)
            return Offer("id", "Organización", "Familia", Instant.MAX, input)
        }

        override suspend fun connect(offer: Offer, alias: String, accepted: Boolean): Link {
            confirmations++
            assertTrue(accepted)
            gate?.await()
            if (rejected) throw PairingFailure(Problem.Expired)
            val result = Link(offer.organization, offer.family, alias)
            link = result
            if (interrupt) throw IOException()
            return result
        }

        override suspend fun status(): Link? {
            if (rejected) throw PairingFailure(Problem.Denied)
            return link
        }

        override suspend fun disconnect() { link = null }
        override suspend fun forget() { forgotten++; link = null }
    }
}
