package app.apu.familia.data.wire

import okhttp3.RequestBody
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.Header
import retrofit2.http.POST
import retrofit2.http.Path

interface UsageApi {
    @POST("devices/{id}/usage/proposal")
    suspend fun proposal(@Path("id") id: String, @Body proof: Proof): Response<TimingProposal>

    @POST("devices/{id}/usage")
    suspend fun share(
        @Path("id") id: String,
        @Header("X-APU-Revision") revision: Long,
        @Header("Idempotency-Key") report: String,
        @Header("X-APU-Timestamp") timestamp: Long,
        @Header("X-APU-Nonce") nonce: String,
        @Header("X-APU-Signature") signature: String,
        @Body body: RequestBody,
    ): Response<Unit>

    @POST("devices/{id}/usage/erase")
    suspend fun erase(
        @Path("id") id: String,
        @Header("X-APU-Revision") revision: Long,
        @Body proof: Proof,
    ): Response<Unit>
}

class TimingProposal(val revision: Long, val code: String?, val expiresAt: String?)
class UsageInfo(val available: Boolean, val revision: Long, val hasReports: Boolean = false)
class AppMinutes(val name: String, val minutes: Int)
class DeviceSnapshot(val observedAt: String, val batteryPercent: Int, val charging: Boolean, val internet: String)
class DailyReport(
    val day: String,
    val minutes: Int,
    val partial: Boolean,
    val apps: List<AppMinutes>,
    val snapshot: DeviceSnapshot? = null,
)
