package app.apu.familia.pairing

import app.apu.familia.BuildConfig
import app.apu.familia.data.PairingRepository
import app.apu.familia.data.wire.*
import java.io.IOException
import java.time.Clock
import java.time.Instant
import java.time.ZoneOffset
import java.util.UUID
import kotlinx.coroutines.test.runTest
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response

class PairingRepositoryTest {
    private val now = Instant.parse("2026-06-15T12:00:00Z")
    private val id = "be152b0a-4239-41cb-8e83-bc1666b1af67"
    private val code = "ABCD-EFGH-JKLM-NPQR"
    private val clock = Clock.fixed(now, ZoneOffset.UTC)
    private val phone = FakeInstallation()
    private val api = TestApi()
    private val repo = PairingRepository(api, phone, clock)

    private suspend fun expectFailure(problem: Problem, task: suspend () -> Unit) {
        try {
            task()
            fail("Expected $problem")
        } catch (failure: PairingFailure) {
            assertEquals(problem, failure.problem)
        }
    }

    @Test fun codeValidation() {
        assertEquals("ABCDEFGHJKLMNPQR", normalizeCode(" abcd EFGH-jklm-npqr "))
        listOf("", "INVALID", "ABCD-EFGH-1KLM-NPQR", "ABCD-EFGH-OKLM-NPQR", code + "X").forEach {
            assertNull(normalizeCode(it))
        }
        assertTrue(validAlias("Álbum familiar"))
        assertFalse(validAlias("X".repeat(81)))
        assertFalse(validAlias("Uno\nDos"))
        assertFalse(validAlias("  "))
    }

    @Test fun previewAndValidationCannotCreateKeys() = runTest {
        expectFailure(Problem.InvalidCode) { repo.preview("123") }
        assertEquals(0, api.previews)
        val offer = repo.preview(code.lowercase())
        assertEquals("Familia de prueba", offer.family)
        expectFailure(Problem.Consent) { repo.connect(offer, "Teléfono", false) }
        expectFailure(Problem.Alias) { repo.connect(offer, " X", true) }
        val expired = PairingRepository(api, phone, Clock.fixed(now.plusSeconds(300), ZoneOffset.UTC))
        expectFailure(Problem.Expired) { expired.connect(offer, "Teléfono", true) }
        assertNull(phone.id())
        assertFalse(phone.created)
        assertEquals(0, api.confirmations)
        api.version = "pairing-v2"
        expectFailure(Problem.Consent) { repo.preview(code) }
    }

    @Test fun confirmationUsesCanonicalFieldsAndNoReplay() = runTest {
        val offer = repo.preview(code)
        val result = repo.connect(offer, "Teléfono", true)
        assertEquals("Teléfono", result.alias)
        assertEquals("apu-pair-v1\n$id\nABCDEFGHJKLMNPQR\nTeléfono\n${BuildConfig.VERSION_NAME}\npairing-v1", phone.messages.single())
        assertEquals(id, phone.id())
        expectFailure(Problem.UnknownState) { repo.connect(offer, "Teléfono", true) }
        assertEquals(1, api.confirmations)
        assertNotNull(repo.status())
        val fields = phone.messages.last().split("\n")
        assertEquals(listOf("apu-device-v1", "status", id, now.epochSecond.toString()), fields.take(4))
        val nonce = UUID.fromString(fields[4])
        repo.disconnect()
        assertTrue(phone.messages.last().startsWith("apu-device-v1\ndisconnect\n$id\n"))
        assertNotEquals(nonce, UUID.fromString(phone.messages.last().substringAfterLast('\n')))
        assertNull(repo.status())
        assertFalse(phone.created)
    }

    @Test fun lostConfirmationSurvivesRestartAndFailedDisconnectCanRetry() = runTest {
        api.interrupted = true
        val offer = repo.preview(code)
        assertTrue(runCatching { repo.connect(offer, "Teléfono", true) }.exceptionOrNull() is IOException)
        val restarted = PairingRepository(api, phone, clock)
        assertEquals("Familia de prueba", restarted.status()?.family)
        assertEquals(1, api.confirmations)
        assertTrue(runCatching { restarted.disconnect() }.exceptionOrNull() is IOException)
        assertEquals(id, phone.id())
        assertTrue(phone.created)
        api.interrupted = false
        restarted.disconnect()
        assertFalse(phone.created)
        assertNull(phone.id())
    }

    @Test fun serverRefusalRemovesProvisionalKeyButClockRejectionKeepsEstablishedKey() = runTest {
        api.refuse = true
        val offer = repo.preview(code)
        expectFailure(Problem.Limit) { repo.connect(offer, "Teléfono", true) }
        assertFalse(phone.created)
        assertNull(phone.id())
        api.refuse = false
        repo.connect(repo.preview(code), "Teléfono", true)
        api.refuse = true
        expectFailure(Problem.Denied) { repo.status() }
        assertTrue(phone.created)
        repo.forget()
        assertFalse(phone.created)
        assertNull(phone.id())
    }

    @Test fun statusRequiresConsistentGrantAndModuleVersion() = runTest {
        repo.connect(repo.preview(code), "Teléfono", true)
        val cid = UUID.randomUUID().toString()
        fun report(state: String, modules: List<String>, version: String = "location-v1") {
            api.device = Device(id, "Familia de prueba", "Organización", "Teléfono", modules,
                LocationInfo(cid, version, state, 7, if (state == "active") now.toString() else null))
        }
        report("pending", emptyList())
        assertEquals(LocationPhase.Pending, repo.status()?.location?.phase)
        report("active", listOf("location"))
        assertEquals(cid, repo.status()?.location?.consentId)
        report("active", emptyList())
        expectFailure(Problem.Service) { repo.status() }
        report("pending", listOf("location"))
        expectFailure(Problem.Service) { repo.status() }
        report("pending", emptyList(), "location-v2")
        expectFailure(Problem.Service) { repo.status() }
        report("paused", emptyList())
        assertEquals(LocationPhase.Paused, repo.status()?.location?.phase)
    }

    private class FakeInstallation : Installation {
        var created = false
        var saved: String? = null
        val messages = mutableListOf<String>()
        override fun id() = saved
        override fun save(id: String) { saved = id }
        override fun clear() { saved = null }
        override fun createKey(id: String): ByteArray {
            check(!created)
            created = true
            return byteArrayOf(1, 2, 3)
        }
        override fun sign(id: String, payload: ByteArray): ByteArray {
            check(created)
            messages.add(payload.decodeToString())
            return byteArrayOf(4, 5, 6)
        }
        override fun deleteKey(id: String) { created = false }
    }

    private inner class TestApi : PairingApi {
        var previews = 0
        var confirmations = 0
        var interrupted = false
        var refuse = false
        var version = CONSENT
        var device = Device(id, "Familia de prueba", "Organización", "Teléfono", emptyList())

        override suspend fun preview(request: PreviewRequest): Response<Preview> {
            previews++
            assertEquals("ABCDEFGHJKLMNPQR", request.code)
            return Response.success(Preview(id, "Organización", "Familia de prueba", version, now.plusSeconds(300).toString()))
        }

        override suspend fun confirm(request: Confirmation): Response<Device> {
            confirmations++
            assertEquals(id, phone.id())
            assertEquals(CONSENT, request.consentVersion)
            assertTrue(request.accepted)
            assertEquals("AQID", request.publicKey)
            assertEquals("BAUG", request.signature)
            if (interrupted) throw IOException()
            if (refuse) return Response.error(409, "{}".toResponseBody())
            return Response.success(201, device)
        }

        override suspend fun status(id: String, proof: Proof): Response<Device> {
            if (refuse) return Response.error(401, "{}".toResponseBody())
            return Response.success(device)
        }

        override suspend fun disconnect(id: String, proof: Proof): Response<Unit> {
            if (interrupted) throw IOException()
            return Response.success(204, Unit)
        }
    }
}
