package app.apu.familia.limits

import app.apu.familia.usage.Signal

// For local limits only. Retain running totals for selected packages, not
// activity names, labels, event lists or usage of unrelated applications.
internal class LimitCounter(val midnight: Long, val targets: Set<String>) {
    var cursor = midnight - 24 * 60 * 60_000L
        private set
    private var screen: Boolean? = null
    private val visible = mutableSetOf<String>()
    private val elapsed = mutableMapOf<String, Long>()
    private var observed = false
    var partial = false
        private set

    // The recent part of the reading is provisional. Keep an independent
    // checkpoint so late Android events can be folded in exactly once.
    fun snapshot() = LimitCounter(midnight, targets).also { next ->
        next.cursor = cursor
        next.screen = screen
        next.visible.addAll(visible)
        next.elapsed.putAll(elapsed)
        next.observed = observed
        next.partial = partial
    }

    private fun advance(until: Long) {
        val delta = until - maxOf(cursor, midnight)
        if (delta > 0 && screen == true) {
            observed = true
            for (pkg in visible) elapsed[pkg] = (elapsed[pkg] ?: 0L) + delta
        }
        cursor = until
    }

    fun event(at: Long, type: Signal, pkg: String? = null) {
        if (at < cursor) {
            if (at >= midnight) partial = true
            return
        }
        advance(at)
        when (type) {
            Signal.Interactive -> {
                if (at >= midnight && screen == true) partial = true
                screen = true
            }
            Signal.Idle, Signal.Restart -> {
                if (at >= midnight && (screen == null || type == Signal.Restart)) partial = true
                screen = false
                visible.clear()
            }
            Signal.Resume -> if (pkg != null && pkg in targets) {
                if (screen == null) {
                    // Some manufacturers do not retain the matching wake event.
                    screen = true
                    if (at >= midnight) partial = true
                }
                visible.add(pkg)
            }
            Signal.Pause -> visible.remove(pkg)
        }
    }

    fun through(until: Long): Map<String, Int> {
        require(until >= cursor)
        advance(until)
        return if (observed) targets.associateWith { ((elapsed[it] ?: 0L) / 60_000).toInt() } else emptyMap()
    }
}
