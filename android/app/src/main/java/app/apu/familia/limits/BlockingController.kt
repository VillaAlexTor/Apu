package app.apu.familia.limits

import android.content.Context
import android.os.SystemClock
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.withContext

internal interface PersonalMode {
    fun authorized(): Boolean
    fun eligible(targets: Set<String>): Set<ApprovedApp>
    fun session(context: Context, apps: Set<ApprovedApp>): PersonalSession
}

internal interface PersonalSession {
    suspend fun refresh(active: Set<String>, rules: List<AppLimit>, time: Instant)
    fun close()
}

internal class BlockingController(
    private val policy: SuspensionPolicy?,
    val phone: PersonalMode? = null,
    private val elapsed: () -> Long = { SystemClock.elapsedRealtime() },
) {
    init { require(policy == null || phone == null) }
    private val ledger = policy?.let(::SuspensionLedger)
    private var lastTick = 0L
    private var schedule: BlockSchedule? = null
    private val mutableStatus = MutableStateFlow(BlockStatus())
    val status = mutableStatus.asStateFlow()
    val installed get() = policy != null || phone != null

    fun available() = runCatching { phone?.authorized() ?: (policy?.authorized() == true) }.getOrDefault(false)
    private fun eligible(names: Set<String>) = policy?.eligible(names) ?: phone?.eligible(names).orEmpty()

    suspend fun choices(context: Context, rules: List<AppLimit>): Map<ApprovedApp, String> = withContext(Dispatchers.IO) {
        val enabled = rules.filter { it.enabled }.mapTo(mutableSetOf()) { it.target }
        val candidates = context.launchableApps().filter { "" in enabled || it.target in enabled }
        val safe = eligible(candidates.mapTo(mutableSetOf()) { it.target })
            .associateBy { it.target }
        candidates.mapNotNull { app -> safe[app.target]?.let { it to app.name } }.toMap()
    }

    @Synchronized
    fun begin(apps: Set<ApprovedApp>) {
        check(available() && schedule == null && !status.value.pendingRelease)
        schedule = BlockSchedule(apps)
        lastTick = elapsed()
        mutableStatus.value = BlockStatus(running = true, selected = apps.size)
    }

    @Synchronized
    fun update(rules: List<AppLimit>, reading: Reading) {
        val active = schedule ?: return
        try {
            check(available())
            val due = active.due(reading.time, rules, reading.minutes)
            val state = if (phone == null) {
                checkNotNull(ledger).reconcile(due)
            } else {
                val safe = due.intersect(eligible(due.mapTo(mutableSetOf()) { it.target }))
                BlockStatus(paused = safe.mapTo(mutableSetOf()) { it.target }, rejected = due.size - safe.size)
            }
            check(!state.pendingRelease)
            lastTick = elapsed()
            mutableStatus.value = state.copy(running = true, selected = mutableStatus.value.selected)
        } catch (error: Exception) {
            release()
            throw error
        }
    }

    @Synchronized
    fun release() {
        schedule = null
        mutableStatus.value = try {
            ledger?.reconcile(emptySet()) ?: BlockStatus()
        } catch (_: Exception) {
            BlockStatus(pendingRelease = true)
        }
    }

    @Synchronized
    fun watchdog(): Boolean {
        val journal = ledger ?: return false
        journal.alarmDelivered()
        if (schedule != null && available() && elapsed() - lastTick < 90_000) {
            if (status.value.paused.isEmpty() || journal.rearm()) return false
        }
        val stopping = schedule != null
        release()
        return stopping
    }
}
