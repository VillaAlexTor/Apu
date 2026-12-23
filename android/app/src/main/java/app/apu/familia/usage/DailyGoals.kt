package app.apu.familia.usage

import android.content.Context
import android.util.AtomicFile
import app.apu.familia.pairing.Installation
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.File
import java.io.IOException
import javax.inject.Inject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal fun goalMinutes(value: String): Int? = value.toIntOrNull()?.takeIf { it in 1..1440 }

// This is a voluntary preference for the current link. It never enters the
// wire model, requests usage access, schedules a job or blocks another app.
class DailyGoals @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val installation: Installation,
) {
    private val preference get() = file(context.noBackupFilesDir)

    suspend fun read(id: String): Int? = withContext(Dispatchers.IO) {
        synchronized(lock) {
            val file = preference
            if (!file.baseFile.exists()) return@synchronized null
            val pair = file.readFully().decodeToString().split('\n')
            if (pair.size == 2 && pair.first() == id && installation.id() == id) goalMinutes(pair.last()) else null
        }
    }

    suspend fun save(id: String, minutes: Int?) = withContext(Dispatchers.IO) {
        synchronized(lock) {
            check(installation.id() == id)
            if (minutes == null) return@synchronized clear(context.noBackupFilesDir)
            require(minutes in 1..1440)
            val file = preference
            val value = "$id\n$minutes".encodeToByteArray()
            val output = file.startWrite()
            try {
                output.write(value)
                file.finishWrite(output)
            } catch (error: IOException) {
                file.failWrite(output)
                throw error
            }
            if (!file.readFully().contentEquals(value)) throw IOException("Could not save preference")
        }
    }

    companion object {
        private val lock = Any()
        private fun file(dir: File) = AtomicFile(File(dir, "daily-goal"))

        internal fun clear(dir: File) {
            synchronized(lock) {
                val goal = file(dir)
                goal.delete()
                if (goal.baseFile.exists()) throw IOException("Could not clear preference")
            }
        }
    }
}
