package app.apu.familia.location

import app.apu.familia.data.wire.LocationApi
import app.apu.familia.data.wire.Proof
import app.apu.familia.pairing.Installation
import app.apu.familia.pairing.LocationAccess
import app.apu.familia.pairing.LocationPhase
import java.security.MessageDigest
import java.time.Clock
import java.time.Instant
import java.time.ZoneOffset
import java.util.UUID
import kotlinx.coroutines.test.runTest
import okhttp3.RequestBody
import okio.Buffer
import org.junit.Assert.*
import org.junit.Test
import retrofit2.Response

class ProtocolTest {
    private val now = Instant.parse("2026-01-01T12:00:00Z")
    private val device = UUID.randomUUID().toString()
    private val grant = UUID.randomUUID().toString()
    private val active = LocationAccess(device, grant, LocationPhase.Active, 7, now.minusSeconds(3600))
    private val pending = LocationAccess(device, grant, LocationPhase.Pending, 7, null)

    @Test fun onlyLocalDebugCanSyncOverUsbWithoutAnInternetNetwork() {
        val local = "http://127.0.0.1:8081/api/v1/"
        assertFalse(requiresNetwork(true, local))
        assertTrue(requiresNetwork(false, local))
        assertTrue(requiresNetwork(true, "https://example.invalid/api/v1/"))
        assertTrue(requiresNetwork(false, "https://example.invalid/api/v1/"))
        assertTrue(requiresNetwork(true, local + "other/"))
    }

    @Test fun oneHourWithoutVerificationEndsLocalAccess() {
        assertTrue(authorizationFresh(1000L, 1000L))
        assertTrue(authorizationFresh(1000L, 3_600_999L))
        assertFalse(authorizationFresh(1000L, 3_601_000L))
        assertFalse(authorizationFresh(1000L, 999L))
    }

    @Test fun sampleNeedsValidTimePositionAndGrant() {
        val good = permittedSample(active, now, now, 0.0, 0.0, 15f)
        assertNotNull(good)
        assertNull(permittedSample(pending, now, now, 0.0, 0.0, 15f))
        assertNull(permittedSample(active, now.minusSeconds(3601), now, 0.0, 0.0, 15f))
        assertNull(permittedSample(active, now.plusSeconds(301), now, 0.0, 0.0, 15f))
        assertNull(permittedSample(active, now, now, 91.0, 0.0, 15f))
        assertNull(permittedSample(active, now, now, 0.0, Double.NaN, 15f))
        assertNull(permittedSample(active, now, now, 0.0, 0.0, -1f))
        assertNull(permittedSample(active, now, now, 0.0, 0.0, Float.NaN))
    }

    @Test fun proofCoversActionConsentInstallationBatchAndExactPayload() = runTest {
        val signatures = mutableListOf<String>()
        val phone = object : Installation {
            override fun id() = device
            override fun save(id: String) = error("not needed")
            override fun clear() = error("not needed")
            override fun createKey(id: String) = error("not needed")
            override fun deleteKey(id: String) = error("not needed")
            override fun sign(id: String, payload: ByteArray): ByteArray {
                assertEquals(device, id)
                signatures += payload.decodeToString()
                return byteArrayOf(1,2,3)
            }
        }
        val batchId = UUID.randomUUID().toString()
        val api = object : LocationApi {
            override suspend fun grant(id: String, consent: String, proof: Proof): Response<Unit> {
                val action = if (proof.geofences == true) "grant-zones" else "grant"
                assertTrue(signatures.last().startsWith("apu-device-v1\nlocation-v1\n$grant\n$action\n$device\n"))
                return Response.success(204, Unit)
            }
            override suspend fun withdraw(id: String, consent: String, proof: Proof): Response<Unit> {
                assertTrue(signatures.last().startsWith("apu-device-v1\nlocation-v1\n$grant\nwithdraw\n$device\n"))
                return Response.success(204, Unit)
            }
            override suspend fun upload(
                id: String, consent: String, batch: String, timestamp: Long, nonce: String, signature: String, body: RequestBody,
            ): Response<Unit> {
                val buf = Buffer()
                body.writeTo(buf)
                val bytes = buf.readByteArray()
                val digest = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
                assertEquals(batchId, batch)
                assertEquals("AQID", signature)
                assertEquals("application/json", body.contentType().toString())
                assertTrue(bytes.decodeToString().contains("\"accuracy_m\":25.0"))
                assertEquals(
                    "apu-device-v1\nlocation-v1\n$grant\nupload\n$batchId\n$digest\n$device\n${now.epochSecond}\n$nonce",
                    signatures.last(),
                )
                return Response.success(202, Unit)
            }
        }
        val protocol = Protocol(phone, Clock.fixed(now, ZoneOffset.UTC), api)
        val point = checkNotNull(permittedSample(active, now, now, 0.0, 0.0, 25f))
        assertTrue(runCatching { protocol.grant(active) }.isFailure)
        assertTrue(runCatching { protocol.encode(emptyList()) }.isFailure)
        assertTrue(runCatching { protocol.encode(List(101) { point }) }.isFailure)
        assertEquals(204, protocol.grant(pending))
        val body = protocol.encode(listOf(point))
        repeat(2) { assertEquals(202, protocol.upload(device, grant, batchId, body)) }
        assertNotEquals(signatures[1], signatures[2])
        assertEquals(204, protocol.withdraw(device, grant))
        assertEquals(410, protocol.withdraw("other", grant))
        assertEquals(4, signatures.size)
        assertEquals(204, protocol.grant(pending, true))
        assertTrue(signatures.last().contains("\ngrant-zones\n"))
    }
}
