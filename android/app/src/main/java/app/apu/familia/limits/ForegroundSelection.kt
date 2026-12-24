package app.apu.familia.limits

import java.time.Instant

// UsageStats can publish a transition after the query that covered its
// timestamp. Re-read a short tail without retaining an event log.
internal const val USAGE_RECHECK_MS = 6_000L

// Only a selected package can be retained. A transition to an unselected
// package clears the previous one without keeping an app history.
internal class ForegroundSelection(private val selected: Set<String>, start: Long) {
    var since = start
        private set
    private var focused: String? = null
    private var lastEvent = start
    private var firstTransition = true
    val queryStart get() = maxOf(
        if (firstTransition) lastEvent - 2_000L else lastEvent,
        since - USAGE_RECHECK_MS,
    )

    // Android 9 can timestamp the switch slightly before the service clock.
    // Only APU leaving the foreground can establish an earlier starting point.
    fun hostPaused(at: Long) {
        if (firstTransition && at in queryStart until lastEvent) lastEvent = at
        paused(null, at)
    }

    fun reset(now: Long) {
        focused = null
        since = now
        lastEvent = now
        firstTransition = false
    }

    fun resumed(target: String?, at: Long) {
        if (at < lastEvent) return
        firstTransition = false
        lastEvent = at
        focused = target?.takeIf { it in selected }
    }

    fun paused(target: String?, at: Long) {
        if (at < lastEvent) return
        firstTransition = false
        lastEvent = at
        if (target == null || target == focused) focused = null
    }

    fun finish(until: Long, active: Set<String>): String? {
        if (until < since) reset(until)
        since = until
        return focused?.takeIf { it in active }
    }
}

internal fun pauseExplanation(target: String, rules: List<AppLimit>, time: Instant): String {
    val rest = rules.filter { it.enabled && (it.target.isEmpty() || it.target == target) }
        .filter { it.rule.status(time, null).resting }
        .mapNotNull { it.rule.rest }.distinct()
    return when (rest.size) {
        0 -> "Agotaste los minutos de hoy. El tiempo se renueva a medianoche en Bolivia."
        1 -> "Estás en un descanso hasta las ${clockText(rest.single().end)}, hora de Bolivia. Después se aplican tus otros límites."
        else -> "Coinciden varios descansos. La pausa termina cuando todos tus límites lo permiten."
    }
}
