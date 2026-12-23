package app.apu.familia.data.wire

import okhttp3.RequestBody
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.Header
import retrofit2.http.POST
import retrofit2.http.Path

interface LocationApi {
    @POST("devices/{id}/location-consents/{consent}/grant")
    suspend fun grant(
        @Path("id") id: String, @Path("consent") consent: String, @Body proof: Proof,
    ): Response<Unit>

    @POST("devices/{id}/location-consents/{consent}/withdraw")
    suspend fun withdraw(
        @Path("id") id: String, @Path("consent") consent: String, @Body proof: Proof,
    ): Response<Unit>

    @POST("devices/{id}/locations")
    suspend fun upload(
        @Path("id") id: String,
        @Header("X-APU-Consent") consent: String,
        @Header("Idempotency-Key") batch: String,
        @Header("X-APU-Timestamp") timestamp: Long,
        @Header("X-APU-Nonce") nonce: String,
        @Header("X-APU-Signature") signature: String,
        @Body body: RequestBody,
    ): Response<Unit>
}

class Sample(
    val event_id: String,
    val captured_at: String,
    val latitude: Double,
    val longitude: Double,
    val accuracy_m: Float,
)

class Batch(val samples: List<Sample>)
