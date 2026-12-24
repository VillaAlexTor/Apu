package app.apu.familia.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import app.apu.familia.pairing.Installation
import app.apu.familia.pairing.PairingFailure
import app.apu.familia.pairing.Problem
import app.apu.familia.usage.DailyGoals
import app.apu.familia.limits.LimitStore
import app.apu.familia.limits.stopLimits
import app.apu.familia.ApuApplication
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.File
import java.io.IOException
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.UUID
import javax.inject.Inject

class PhoneInstallation @Inject constructor(@ApplicationContext context: Context) : Installation {
    private val app = context as? ApuApplication
    private val file = AtomicFile(File(context.noBackupFilesDir, "installation"))
    private val keys by lazy { KeyStore.getInstance("AndroidKeyStore").apply { load(null) } }

    override fun id(): String? {
        if (!file.baseFile.exists()) return null
        val value = file.readFully().decodeToString()
        if (runCatching { UUID.fromString(value).toString() }.getOrNull() != value) {
            throw IOException("Invalid installation identifier")
        }
        return value
    }

    override fun save(id: String) {
        if (app?.blocking?.phone != null && app.limits.monitoring.value) app.stopLimits()
        val stream = file.startWrite()
        try {
            stream.write(id.encodeToByteArray())
            file.finishWrite(stream)
        } catch (error: IOException) {
            file.failWrite(stream)
            throw error
        }
        if (id() != id) throw IOException("Could not persist installation")
    }

    override fun clear() {
        file.delete()
        if (app != null && (app.limits.monitoring.value || app.blocking.installed)) app.stopLimits()
        val directory = checkNotNull(file.baseFile.parentFile)
        try {
            LimitStore.clear(directory)
        } finally {
            DailyGoals.clear(directory)
        }
        if (file.baseFile.exists()) throw IOException("Could not clear installation")
    }

    private fun keyName(id: String) = "apu.installation.$id"

    override fun createKey(id: String): ByteArray {
        val spec = KeyGenParameterSpec.Builder(keyName(id), KeyProperties.PURPOSE_SIGN)
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256)
            .build()
        val generator = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore")
        generator.initialize(spec)
        return generator.generateKeyPair().public.encoded
    }

    override fun sign(id: String, payload: ByteArray): ByteArray {
        val privateKey = keys.getKey(keyName(id), null) as? PrivateKey ?: throw PairingFailure(Problem.MissingKey)
        return Signature.getInstance("SHA256withECDSA").run {
            initSign(privateKey)
            update(payload)
            sign()
        }
    }

    override fun deleteKey(id: String) = keys.deleteEntry(keyName(id))
}
