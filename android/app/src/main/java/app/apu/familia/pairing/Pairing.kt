package app.apu.familia.pairing

import java.time.Instant

const val CONSENT = "pairing-v1"
const val CODE_LENGTH = 16

private val validCode = Regex("[A-HJ-NP-Za-hj-np-z2-9]{16}")

fun normalizeCode(input: String): String? {
    val compact = input.trim().replace("-", "").replace(" ", "")
    return compact.takeIf(validCode::matches)?.uppercase()
}

fun validAlias(alias: String): Boolean = alias.isNotBlank() && alias == alias.trim() &&
    alias.codePointCount(0, alias.length) <= 80 &&
    alias.none { it.isISOControl() || it.category == CharCategory.FORMAT }

// Codes and private keys never enter saved UI state or the logs.
class Offer(
    val id: String,
    val organization: String,
    val family: String,
    val expiresAt: Instant,
    internal val code: String,
)

class Link(
    val organization: String,
    val family: String,
    val alias: String,
    val location: LocationAccess? = null,
    val usage: UsageAccess? = null,
)

class UsageAccess(val id: String, val revision: Long, val available: Boolean, val hasReports: Boolean)

enum class LocationPhase { Pending, Active, Paused }

class LocationAccess(
    val deviceId: String,
    val consentId: String,
    val phase: LocationPhase,
    val historyDays: Int,
    val grantedAt: Instant?,
    val geofences: Boolean = false,
)

enum class Problem {
    InvalidCode, Expired, Consent, Alias, Limit, Wait, Offline, UnknownState, MissingKey, Denied, Unavailable, Service,
}

class PairingFailure(val problem: Problem, val retryable: Boolean = false) : Exception()

interface Pairing {
    suspend fun preview(input: String): Offer
    suspend fun connect(offer: Offer, alias: String, accepted: Boolean): Link
    suspend fun status(): Link?
    suspend fun disconnect()
    suspend fun forget()
}

interface Installation {
    fun id(): String?
    fun save(id: String)
    fun clear()
    fun createKey(id: String): ByteArray
    fun sign(id: String, payload: ByteArray): ByteArray
    fun deleteKey(id: String)
}
