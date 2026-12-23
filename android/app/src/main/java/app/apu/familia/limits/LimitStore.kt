package app.apu.familia.limits

import android.content.Context
import android.util.AtomicFile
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

@Singleton
class LimitStore @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val installation: Installation,
) {
    private val file get() = storage(context.noBackupFilesDir)
    private val active = MutableStateFlow(false)
    internal val monitoring = active.asStateFlow()
    internal fun setMonitoring(value: Boolean) { active.value = value }

    internal suspend fun read(id: String): List<AppLimit> = withContext(Dispatchers.IO) {
        synchronized(lock) { load(id) }
    }

    private fun load(id: String): List<AppLimit> {
        check(installation.id() == id)
        val input = file
        if (!input.baseFile.exists()) return emptyList()
        return DataInputStream(input.openRead()).use { stream ->
            check(stream.readInt() == 1)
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
            check(items.distinctBy { it.target }.size == items.size && stream.read() == -1)
            items
        }
    }

    internal suspend fun change(id: String, target: String, value: AppLimit?) = withContext(Dispatchers.IO) {
        synchronized(lock) {
            require(value == null || value.target == target)
            val items = load(id).associateBy { it.target }.toMutableMap()
            if (value == null) items.remove(target) else items[target] = value
            check(items.size <= MAX_RULES && installation.id() == id)
            if (items.isEmpty()) clear(context.noBackupFilesDir) else {
                val output = file
                val raw = output.startWrite()
                try {
                    val stream = DataOutputStream(raw)
                    stream.writeInt(1)
                    stream.writeUTF(id)
                    stream.writeInt(items.size)
                    for (item in items.values) {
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
            check(load(id) == items.values.toList())
            items.values.toList()
        }
    }

    companion object {
        private val lock = Any()
        private fun storage(dir: File) = AtomicFile(File(dir, "app-limits"))
        internal fun clear(dir: File) = synchronized(lock) {
            val file = storage(dir)
            file.delete()
            if (file.baseFile.exists()) throw IOException("Could not clear limits")
        }
    }
}
