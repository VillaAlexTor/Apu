package app.apu.familia.limits

import android.content.Context
import android.util.AtomicFile
import app.apu.familia.BuildConfig
import app.apu.familia.pairing.Installation
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.File
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext

// This key can never be a UUID or an installation accepted by the API.
internal const val LOCAL_LIMITS = "personal-offline"

@Singleton
class LimitStore @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val installation: Installation,
) {
    private fun verifyScope(id: String) {
        if (id == LOCAL_LIMITS) {
            check(BuildConfig.BUILD_TYPE == "personal" && installation.id() == null)
        } else check(installation.id() == id)
    }
    private val active = MutableStateFlow(false)
    internal val monitoring = active.asStateFlow()
    internal fun setMonitoring(value: Boolean) { active.value = value }

    internal suspend fun read(id: String): List<AppLimit> = withContext(Dispatchers.IO) {
        synchronized(lock) { load(id) }
    }

    private fun load(id: String): List<AppLimit> {
        verifyScope(id)
        val input = storage(context.noBackupFilesDir, id == LOCAL_LIMITS)
        if (!input.baseFile.exists()) return emptyList()
        return DataInputStream(input.openRead()).use { stream ->
            val version = stream.readInt()
            check(version in 1..2)
            if (stream.readUTF() != id) return emptyList()
            val count = stream.readInt()
            check(count in 1..MAX_RULES)
            val items = List(count) {
                val target = stream.readUTF()
                val enabled = stream.readBoolean()
                val days = stream.readInt()
                val minutes = stream.readInt().takeUnless { it == 0 }
                val rest = if (stream.readBoolean()) Rest(stream.readInt(), stream.readInt()) else null
                AppLimit(target, Rule(minutes, days, rest), enabled)
            }
            if (version == 1) check(items.distinctBy { it.target }.size == items.size)
            for ((index, item) in items.withIndex()) {
                check(items.subList(0, index).freeDays(item.target) and item.rule.days == item.rule.days)
            }
            check(stream.read() == -1)
            items
        }
    }

    internal suspend fun change(id: String, previous: AppLimit?, value: AppLimit?) = withContext(Dispatchers.IO) {
        synchronized(lock) {
            val items = load(id).updated(previous, value)
            verifyScope(id)
            if (items.isEmpty()) clear(context.noBackupFilesDir, id == LOCAL_LIMITS) else {
                val output = storage(context.noBackupFilesDir, id == LOCAL_LIMITS)
                val raw = output.startWrite()
                try {
                    val stream = DataOutputStream(raw)
                    stream.writeInt(2)
                    stream.writeUTF(id)
                    stream.writeInt(items.size)
                    for (item in items) {
                        stream.writeUTF(item.target)
                        stream.writeBoolean(item.enabled)
                        stream.writeInt(item.rule.days)
                        stream.writeInt(item.rule.minutes ?: 0)
                        stream.writeBoolean(item.rule.rest != null)
                        item.rule.rest?.let { stream.writeInt(it.start); stream.writeInt(it.end) }
                    }
                    stream.flush()
                    output.finishWrite(raw)
                } catch (e: IOException) {
                    output.failWrite(raw)
                    throw e
                }
            }
            check(load(id) == items)
            items
        }
    }

    companion object {
        private val lock = Any()
        private fun storage(dir: File, local: Boolean) =
            AtomicFile(File(dir, if (local) "personal-limits" else "app-limits"))
        internal fun clear(dir: File, local: Boolean = false) = synchronized(lock) {
            val file = storage(dir, local)
            file.delete()
            if (file.baseFile.exists()) throw IOException("Could not clear limits")
        }
    }
}
