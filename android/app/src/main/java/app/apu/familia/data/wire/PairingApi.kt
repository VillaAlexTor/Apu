package app.apu.familia.data.wire

import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.POST
import retrofit2.http.Path

interface PairingApi {
    @POST("pairing/preview")
    suspend fun preview(@Body request: PreviewRequest): Response<Preview>

    @POST("pairing/confirm")
    suspend fun confirm(@Body request: Confirmation): Response<Device>

    @POST("devices/{id}/status")
    suspend fun status(@Path("id") id: String, @Body proof: Proof): Response<Device>

    @POST("devices/{id}/disconnect")
    suspend fun disconnect(@Path("id") id: String, @Body proof: Proof): Response<Unit>
}

class PreviewRequest(val code: String)

class Preview(
    val pairingId: String?,
    val tenantName: String?,
    val familyName: String?,
    val consentVersion: String?,
    val expiresAt: String?,
)

class Confirmation(
    val pairingId: String,
    val code: String,
    val alias: String,
    val appVersion: String,
    val consentVersion: String,
    val accepted: Boolean,
    val publicKey: String,
    val signature: String,
)

class Proof(val timestamp: Long, val nonce: String, val signature: String, val geofences: Boolean? = null)

class Device(
    val id: String?,
    val familyName: String?,
    val tenantName: String?,
    val alias: String?,
    val modules: List<String>?,
    val location: LocationInfo? = null,
    val usage: UsageInfo? = null,
)

class LocationInfo(
    val id: String?,
    val version: String?,
    val state: String?,
    val historyDays: Int?,
    val grantedAt: String?,
    val geofences: Boolean = false,
)
