package app.apu.familia.location

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import androidx.room.Dao
import androidx.room.Database
import androidx.room.Entity
import androidx.room.Insert
import androidx.room.PrimaryKey
import androidx.room.Query
import androidx.room.Room
import androidx.room.RoomDatabase
import androidx.room.Transaction
import dagger.hilt.android.qualifiers.ApplicationContext
import java.security.KeyStore
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.inject.Inject
import javax.inject.Singleton

@Entity(tableName = "outbox")
class PendingBatch(
    @PrimaryKey val batch: String,
    val consent: String,
    val created: Long,
    val ciphertext: ByteArray,
)

@Dao
interface Outbox {
    @Insert suspend fun insert(row: PendingBatch)
    @Query("DELETE FROM outbox WHERE batch=:id") suspend fun remove(id: String)
    @Query("DELETE FROM outbox WHERE consent=:consent") suspend fun clear(consent: String)
    @Query("DELETE FROM outbox WHERE consent<>:consent OR created<=:expiry OR created>:now")
    suspend fun expire(consent: String, expiry: Long, now: Long)

    @Query("DELETE FROM outbox WHERE batch IN (SELECT batch FROM outbox ORDER BY created DESC LIMIT -1 OFFSET 120)")
    suspend fun trim()

    @Query("SELECT * FROM outbox WHERE consent=:consent ORDER BY created, batch LIMIT 1")
    suspend fun next(consent: String): PendingBatch?

    @Transaction
    suspend fun append(row: PendingBatch) {
        expire(row.consent, row.created - MAX_OFFLINE_MS, row.created)
        insert(row)
        trim()
    }
}

@Database(entities = [PendingBatch::class], version = 1, exportSchema = false)
abstract class PendingDatabase : RoomDatabase() {
    abstract fun rows(): Outbox
}

// Only encrypted request bodies reach Room, including its write-ahead log.
// Each sharing session has a distinct key, discarded when that session ends.
@Singleton
class Queue @Inject constructor(@ApplicationContext context: Context) {
    private val rows by lazy { Room.databaseBuilder(context, PendingDatabase::class.java, "apu-outbox.db").build().rows() }
    private val keys by lazy { KeyStore.getInstance("AndroidKeyStore").apply { load(null) } }
    private fun alias(consent: String) = "apu.outbox.$consent"

    private fun key(consent: String): SecretKey {
        val name = alias(consent)
        (keys.getKey(name, null) as? SecretKey)?.let { return it }
        val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        generator.init(
            KeyGenParameterSpec.Builder(name, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .build(),
        )
        return generator.generateKey()
    }

    suspend fun append(consent: String, created: Long, bytes: ByteArray) {
        val id = UUID.randomUUID().toString()
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key(consent))
        cipher.updateAAD((consent + id).encodeToByteArray())
        check(cipher.iv.size == 12)
        rows.append(PendingBatch(id, consent, created, cipher.iv + cipher.doFinal(bytes)))
    }

    suspend fun next(consent: String, now: Long): Pair<String, ByteArray>? {
        rows.expire(consent, now - MAX_OFFLINE_MS, now)
        val row = rows.next(consent) ?: return null
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        val data = row.ciphertext
        cipher.init(Cipher.DECRYPT_MODE, key(consent), GCMParameterSpec(128, data, 0, 12))
        cipher.updateAAD((consent + row.batch).encodeToByteArray())
        return row.batch to cipher.doFinal(data, 12, data.size - 12)
    }

    suspend fun remove(batch: String) = rows.remove(batch)

    suspend fun erase(consent: String) {
        keys.deleteEntry(alias(consent))
        rows.clear(consent)
    }
}
