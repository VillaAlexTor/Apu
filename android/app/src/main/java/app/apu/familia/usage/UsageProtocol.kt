package app.apu.familia.usage

import app.apu.familia.data.wire.DailyReport
import app.apu.familia.data.wire.Proof
import app.apu.familia.data.wire.UsageApi
import app.apu.familia.limits.RuleCode
import app.apu.familia.pairing.Installation
import app.apu.familia.pairing.UsageAccess
import com.google.gson.Gson
import java.security.MessageDigest
import java.time.Clock
import java.time.Instant
import java.util.Base64
import java.util.UUID
import javax.inject.Inject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import retrofit2.Response

class UsageProtocol @Inject constructor(
    private val installation: Installation,
    private val clock: Clock,
    private val api: UsageApi,
) {
    private fun sign(id: String, action: String): Proof {
        check(installation.id() == id)
        val now = clock.instant().epochSecond
        val nonce = UUID.randomUUID().toString()
        val fields = listOf("apu-device-v1", "usage-v1", action, id, now.toString(), nonce)
        val signature = installation.sign(id, fields.joinToString("\n").encodeToByteArray())
        return Proof(now, nonce, Base64.getEncoder().encodeToString(signature))
    }

    internal suspend fun proposal(id: String): String? = withContext(Dispatchers.IO) {
        val response = api.proposal(id, sign(id, "proposal"))
        response.errorBody()?.close()
        check(response.isSuccessful && installation.id() == id)
        val data = checkNotNull(response.body())
        check(data.revision > 0)
        val code = data.code ?: return@withContext null
        check(RuleCode.read(code) != null && Instant.parse(checkNotNull(data.expiresAt)) > clock.instant())
        code
    }

    suspend fun erase(access: UsageAccess): Int = withContext(Dispatchers.IO) {
        val proof = sign(access.id, "erase\n${access.revision}")
        api.erase(access.id, access.revision, proof).status()
    }

    suspend fun share(access: UsageAccess, report: DailyReport): Int = withContext(Dispatchers.IO) {
        require(access.available)
        val bytes = Gson().toJson(report).encodeToByteArray()
        require(bytes.size <= 8192)
        val hash = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        val rid = UUID.randomUUID().toString()
        val proof = sign(access.id, "share\n${access.revision}\n$rid\n$hash")
        api.share(
            access.id, access.revision, rid, proof.timestamp, proof.nonce, proof.signature,
            bytes.toRequestBody("application/json".toMediaType()),
        ).status()
    }

    private fun Response<Unit>.status(): Int {
        errorBody()?.close()
        return code()
    }
}
