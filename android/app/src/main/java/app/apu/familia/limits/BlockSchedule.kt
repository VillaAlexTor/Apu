package app.apu.familia.limits

import app.apu.familia.usage.reportingZone
import java.time.Instant
import java.time.LocalDate

internal data class ApprovedApp(val target: String, val installedAt: Long)

// One rule may end on a day with a different minute budget. A target stays
// suspended until every applicable reason has ended.
internal class BlockSchedule(private val approved: Set<ApprovedApp>) {
    private var date: LocalDate? = null
    private val exhausted = mutableSetOf<String>()

    init {
        require(approved.isNotEmpty() && approved.size <= MAX_RULES)
        require(approved.distinctBy { it.target }.size == approved.size)
    }

    fun due(now: Instant, rules: List<AppLimit>, minutes: Map<String, Int>): Set<ApprovedApp> {
        val day = now.atZone(reportingZone).toLocalDate()
        if (date != day) {
            date = day
            exhausted.clear()
        }
        val rests = mutableSetOf<String>()
        val budgets = mutableSetOf<String>()
        for (item in rules) {
            if (!item.enabled) continue
            val status = item.rule.status(now, minutes[item.target])
            if (status.resting) rests.add(item.target)
            if (status.budget != null) budgets.add(item.target)
            if (status.reached) exhausted.add(item.target)
        }
        exhausted.retainAll(budgets)
        return approved.filterTo(mutableSetOf()) {
            "" in rests || it.target in rests || it.target in exhausted
        }
    }
}

internal data class BlockStatus(
    val running: Boolean = false,
    val selected: Int = 0,
    val paused: Set<String> = emptySet(),
    val rejected: Int = 0,
    val pendingRelease: Boolean = false,
)

internal interface SuspensionPolicy {
    fun authorized(): Boolean
    fun eligible(targets: Set<String>): Set<ApprovedApp>
    fun suspended(app: ApprovedApp): Boolean
    fun apply(app: ApprovedApp, suspend: Boolean): Boolean
    fun load(): Set<ApprovedApp>
    fun save(owned: Set<ApprovedApp>)
    fun scheduleRecovery()
    fun cancelRecovery()
}

// A failed or interrupted transaction may leave an outstanding entry. Never
// suspend before writing it. Never remove it before Android accepts release.
internal class SuspensionLedger(private val policy: SuspensionPolicy) {
    private var armed = false

    fun reconcile(due: Set<ApprovedApp>): BlockStatus {
        val owned = policy.load().toMutableSet()
        val eligible = if (due.isEmpty()) emptySet() else policy.eligible(due.mapTo(mutableSetOf()) { it.target })
        val wanted = due.intersect(eligible)
        if (owned.isNotEmpty() || wanted.isNotEmpty()) {
            if (!armed) {
                // An unavailable watchdog must not prevent releasing past suspensions.
                armed = runCatching { policy.scheduleRecovery() }.isSuccess
            }
        }
        val beforeRelease = owned.size
        for (app in owned.toList()) {
            if (app in wanted && armed) continue
            if (runCatching { policy.apply(app, false) }.getOrDefault(false)) {
                owned.remove(app)
            }
        }
        // The old journal is safe to replay if interrupted during this batch.
        if (owned.size != beforeRelease) policy.save(owned.toSet())
        val pending = owned.any { it !in wanted || !armed }
        val paused = mutableSetOf<String>()
        if (armed && !pending) {
            for (app in wanted) {
                if (app in owned) {
                    if (policy.suspended(app)) paused.add(app.target)
                    else {
                        owned.remove(app)
                        policy.save(owned.toSet())
                    }
                    continue
                }
                if (policy.suspended(app)) continue // Pre-existing external restriction.
                policy.save(owned + app)
                if (policy.apply(app, true)) {
                    owned.add(app)
                    paused.add(app.target)
                } else {
                    policy.save(owned.toSet())
                }
            }
        }
        if (owned.isEmpty() && armed) {
            policy.cancelRecovery()
            armed = false
        }
        return BlockStatus(paused = paused, rejected = due.size - paused.size, pendingRelease = pending)
    }

    fun alarmDelivered() { armed = false }
    fun rearm(): Boolean {
        armed = runCatching { policy.scheduleRecovery() }.isSuccess
        return armed
    }
}
