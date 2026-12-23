package app.apu.familia.location

import app.apu.familia.data.wire.Batch
import app.apu.familia.data.wire.LocationApi
import app.apu.familia.data.wire.Proof
import app.apu.familia.data.wire.Sample
import app.apu.familia.pairing.Installation
import app.apu.familia.pairing.LocationAccess
import app.apu.familia.pairing.LocationPhase
import com.google.gson.Gson
import java.security.MessageDigest
import java.time.Clock
import java.time.Instant
import java.util.Base64
import java.util.UUID
import javax.inject.Inject
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import retrofit2.Response

private const val VERSION = "location-v1"
private const val MAX_POINTS = 100

fun permittedSample(
    access: LocationAccess, captured: Instant, now: Instant, lat: Double, lon: Double, accuracy: Float,
): Sample? {
    val since = access.grantedAt ?: return null
    if (access.phase != LocationPhase.Active || captured < since || captured > now.plusSeconds(300) ||
        captured <= now.minusSeconds(86400L * access.historyDays) ||
        lat !in -90.0..90.0 || lon !in -180.0..180.0 || accuracy !in 0f..100000f
    ) return null
    return Sample(UUID.randomUUID().toString(), captured.toString(), lat, lon, accuracy)
}

class Protocol @Inject constructor(
    private val installation: Installation,
    private val clock: Clock,
    private val api: LocationApi,
) {
    private val gson = Gson()

    private fun sign(id: String, consent: String, action: String): Proof {
        check(installation.id() == id)
        val now = clock.instant().epochSecond
        val nonce = UUID.randomUUID().toString()
        val fields = listOf("apu-device-v1", VERSION, consent, action, id, now.toString(), nonce)
        val sig = installation.sign(id, fields.joinToString("\n").encodeToByteArray())
        return Proof(now, nonce, Base64.getEncoder().encodeToString(sig))
    }

    suspend fun grant(access: LocationAccess, zones: Boolean = false): Int {
        require(access.phase == LocationPhase.Pending)
        val signed = sign(access.deviceId, access.consentId, if (zones) "grant-zones" else "grant")
        val proof = if (zones) Proof(signed.timestamp, signed.nonce, signed.signature, true) else signed
        return api.grant(access.deviceId, access.consentId, proof).status()
    }

    suspend fun withdraw(id: String, consent: String): Int {
        if (installation.id() != id) return 410
        return api.withdraw(id, consent, sign(id, consent, "withdraw")).status()
    }

    fun encode(samples: List<Sample>): ByteArray {
        require(samples.size in 1..MAX_POINTS)
        val bytes = gson.toJson(Batch(samples)).encodeToByteArray()
        require(bytes.size <= 65536)
        return bytes
    }

    suspend fun upload(id: String, consent: String, batch: String, bytes: ByteArray): Int {
        val hash = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        val proof = sign(id, consent, "upload\n$batch\n$hash")
        return api.upload(
            id, consent, batch, proof.timestamp, proof.nonce, proof.signature,
            bytes.toRequestBody("application/json".toMediaType()),
        ).status()
    }

    private fun Response<Unit>.status(): Int {
        errorBody()?.close()
        return code()
    }
}
