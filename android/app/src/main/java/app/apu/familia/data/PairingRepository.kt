package app.apu.familia.data

import app.apu.familia.BuildConfig
import app.apu.familia.data.wire.Confirmation
import app.apu.familia.data.wire.Device
import app.apu.familia.data.wire.PairingApi
import app.apu.familia.data.wire.PreviewRequest
import app.apu.familia.data.wire.Proof
import app.apu.familia.pairing.CONSENT
import app.apu.familia.pairing.Installation
import app.apu.familia.pairing.Link
import app.apu.familia.pairing.LocationAccess
import app.apu.familia.pairing.LocationPhase
import app.apu.familia.pairing.Offer
import app.apu.familia.pairing.Pairing
import app.apu.familia.pairing.PairingFailure
import app.apu.familia.pairing.Problem
import app.apu.familia.pairing.UsageAccess
import app.apu.familia.pairing.normalizeCode
import app.apu.familia.pairing.validAlias
import java.time.Clock
import java.time.Instant
import java.util.Base64
import java.util.UUID
import javax.inject.Inject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import retrofit2.Response

class PairingRepository @Inject constructor(
    private val api: PairingApi,
    private val installation: Installation,
    private val clock: Clock,
) : Pairing {
    private val mutex = Mutex()

    private suspend fun <T> serial(block: suspend () -> T): T =
        withContext(Dispatchers.IO) { mutex.withLock { block() } }

    override suspend fun preview(input: String): Offer = serial {
        if (installation.id() != null) fail(Problem.UnknownState)
        val code = normalizeCode(input) ?: fail(Problem.InvalidCode)
        val preview = api.preview(PreviewRequest(code)).checked()
        if (preview.consentVersion != CONSENT) fail(Problem.Consent)
        val id = preview.pairingId ?: fail(Problem.Service)
        if (runCatching { UUID.fromString(id).toString() }.getOrNull() != id) fail(Problem.Service)
        val expires = runCatching { Instant.parse(preview.expiresAt) }.getOrNull() ?: fail(Problem.Service)
        if (!expires.isAfter(clock.instant())) fail(Problem.Expired)
        Offer(id, required(preview.tenantName), required(preview.familyName), expires, code)
    }

    override suspend fun connect(offer: Offer, alias: String, accepted: Boolean): Link = serial {
        if (!accepted) fail(Problem.Consent)
        if (!validAlias(alias)) fail(Problem.Alias)
        if (!offer.expiresAt.isAfter(clock.instant())) fail(Problem.Expired)
        if (installation.id() != null) fail(Problem.UnknownState)

        val id = offer.id
        val request = try {
            val publicKey = installation.createKey(id)
            val version = BuildConfig.VERSION_NAME
            val signature = sign(id, "apu-pair-v1", id, offer.code, alias, version, CONSENT)
            installation.save(id)
            Confirmation(id, offer.code, alias, version, CONSENT, accepted, publicKey.base64(), signature)
        } catch (e: Exception) {
            installation.deleteKey(id)
            throw e
        }

        // After a timeout the server may already have committed. Never send the
        // code again. A signed status request can recover that exact link.
        val response = api.confirm(request)
        if (response.code() in setOf(400, 403, 409, 429)) erase(id)
        response.checked().toLink(id)
    }

    override suspend fun status(): Link? = serial {
        val id = installation.id() ?: return@serial null
        api.status(id, proof(id, "status")).checked().toLink(id)
    }

    override suspend fun disconnect() = serial {
        val id = installation.id() ?: return@serial
        val response = api.disconnect(id, proof(id, "disconnect"))
        if (response.code() != 204) reject(response)
        erase(id)
    }

    override suspend fun forget() = serial {
        installation.id()?.let(::erase)
        Unit
    }

    private fun erase(id: String) {
        installation.deleteKey(id)
        installation.clear()
    }

    private fun proof(id: String, action: String): Proof {
        val timestamp = clock.instant().epochSecond
        val nonce = UUID.randomUUID().toString()
        val signature = sign(id, "apu-device-v1", action, id, timestamp.toString(), nonce)
        return Proof(timestamp, nonce, signature)
    }

    private fun sign(id: String, vararg fields: String): String =
        installation.sign(id, fields.joinToString("\n").encodeToByteArray()).base64()

    private fun ByteArray.base64(): String = Base64.getEncoder().encodeToString(this)

    private fun Device.toLink(expectedId: String): Link {
        if (id != expectedId || modules == null) fail(Problem.Service)
        val grant = location?.let {
            if (it.version != "location-v1") fail(Problem.Service)
            val phase = when (it.state) {
                "off" -> return@let null
                "paused" -> if (it.id == null) return@let null else LocationPhase.Paused
                "pending" -> LocationPhase.Pending
                "active" -> LocationPhase.Active
                else -> fail(Problem.Service)
            }
            val consent = it.id ?: fail(Problem.Service)
            if (runCatching { UUID.fromString(consent).toString() }.getOrNull() != consent) fail(Problem.Service)
            val days = it.historyDays ?: 0
            if (phase != LocationPhase.Paused && days !in 1..90) fail(Problem.Service)
            val since = it.grantedAt?.let { value -> runCatching { Instant.parse(value) }.getOrNull() ?: fail(Problem.Service) }
            if (phase == LocationPhase.Active && since == null) fail(Problem.Service)
            if (phase == LocationPhase.Pending && (it.geofences || since != null)) fail(Problem.Service)
            LocationAccess(expectedId, consent, phase, days, since, it.geofences)
        }
        if (modules != (if (grant?.phase == LocationPhase.Active) listOf("location") else emptyList())) fail(Problem.Service)
        val access = usage?.takeIf { it.revision > 0 }?.let {
            UsageAccess(expectedId, it.revision, BuildConfig.DEBUG && it.available, it.hasReports)
        }
        return Link(required(tenantName), required(familyName), required(alias), grant, access)
    }

    private fun required(value: String?): String = value?.takeIf { it.isNotBlank() } ?: fail(Problem.Service)

    private fun <T> Response<T>.checked(): T {
        if (!isSuccessful) reject(this)
        return body() ?: fail(Problem.Service)
    }

    private fun reject(response: Response<*>): Nothing {
        response.errorBody()?.close()
        val problem = when (response.code()) {
            400 -> Problem.InvalidCode
            401 -> Problem.Denied
            403 -> Problem.Unavailable
            409 -> Problem.Limit
            429 -> Problem.Wait
            else -> Problem.Service
        }
        throw PairingFailure(problem, response.code() == 429 || response.code() in 500..599)
    }

    private fun fail(problem: Problem): Nothing = throw PairingFailure(problem)
}
