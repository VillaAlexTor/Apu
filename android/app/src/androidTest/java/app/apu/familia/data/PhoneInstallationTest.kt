package app.apu.familia.data

import android.content.ContextWrapper
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import app.apu.familia.pairing.PairingFailure
import app.apu.familia.usage.DailyGoals
import app.apu.familia.limits.*
import kotlinx.coroutines.runBlocking
import app.apu.familia.pairing.Problem
import java.io.File
import java.security.KeyFactory
import java.security.KeyStore
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.util.UUID
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class PhoneInstallationTest {
    @Test fun keySurvivesReopenAndIsRemovedOnDisconnect() {
        val target = InstrumentationRegistry.getInstrumentation().targetContext
        val id = UUID.randomUUID().toString()
        val directory = File(target.cacheDir, "installation-test-$id")
        check(directory.mkdir())
        val isolated = object : ContextWrapper(target) {
            override fun getNoBackupFilesDir(): File = directory
        }
        val phone = PhoneInstallation(isolated)
        try {
            assertNull(phone.id())
            val publicKey = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(phone.createKey(id)))
            phone.save(id)
            val keyStore = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            val privateKey = keyStore.getKey("apu.installation.$id", null)
            assertNotNull(privateKey)
            assertNull(privateKey.encoded)

            val reopened = PhoneInstallation(isolated)
            assertEquals(id, reopened.id())
            val goals = DailyGoals(isolated, reopened)
            runBlocking {
                assertNull(goals.read(id))
                goals.save(id, 80)
                assertEquals(80, DailyGoals(isolated, phone).read(id))
                assertNull(goals.read(UUID.randomUUID().toString()))
                goals.save(id, null)
                assertNull(goals.read(id))
                goals.save(id, 90)
                val limits = LimitStore(isolated, reopened)
                val rule = AppLimit("test.reading", Rule(40, 31, Rest(1320, 360)))
                assertEquals(listOf(rule), limits.change(id, null, rule))
                assertEquals(listOf(rule), LimitStore(isolated, phone).read(id))
                val paused = rule.copy(enabled = false)
                assertEquals(listOf(paused), limits.change(id, rule, paused))
                assertTrue(limits.change(id, paused, null).isEmpty())
                limits.change(id, null, rule)
                val weekend = AppLimit(rule.target, Rule(90, 96, null))
                limits.change(id, null, weekend)
                assertTrue(runCatching { limits.change(id, null, rule) }.isFailure)
                assertEquals(listOf(rule, weekend), LimitStore(isolated, phone).read(id))
                assertEquals(listOf(weekend), limits.change(id, rule, null))
                assertTrue(runCatching { limits.read(UUID.randomUUID().toString()) }.isFailure)
            }
            val payload = "APU test".encodeToByteArray()
            val signature = reopened.sign(id, payload)
            val verifier = Signature.getInstance("SHA256withECDSA")
            verifier.initVerify(publicKey)
            verifier.update(payload)
            assertTrue(verifier.verify(signature))

            reopened.deleteKey(id)
            reopened.clear()
            assertNull(phone.id())
            assertFalse(File(directory, "daily-goal").exists())
            assertFalse(File(directory, "app-limits").exists())
            val error = assertThrows(PairingFailure::class.java) { phone.sign(id, payload) }
            assertEquals(Problem.MissingKey, error.problem)
        } finally {
            phone.deleteKey(id)
            phone.clear()
            directory.delete()
        }
    }
}
