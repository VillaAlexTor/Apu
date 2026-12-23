package app.apu.familia.limits

import app.apu.familia.usage.reportingZone
import java.time.DayOfWeek
import java.time.Instant
import java.time.LocalDate
import java.util.Locale

internal const val EVERY_DAY = 127
internal const val MAX_RULES = 32

internal fun dayBit(day: DayOfWeek): Int = 1 shl (day.value - 1)
internal fun clockText(minute: Int) = String.format(Locale.ROOT, "%02d:%02d", minute / 60, minute % 60)

internal data class Rest(val start: Int, val end: Int) {
    init {
        require(start in 0..1439 && end in 0..1439 && start != end)
    }

    // An overnight interval belongs to the weekday on which it begins.
    fun startedOn(day: LocalDate, minute: Int): LocalDate? = when {
        start < end -> day.takeIf { minute in start until end }
        minute >= start -> day
        minute < end -> day.minusDays(1)
        else -> null
    }
}

internal data class Rule(val minutes: Int?, val days: Int, val rest: Rest?) {
    init {
        require(days in 1..EVERY_DAY)
        require(minutes != null || rest != null)
        require(minutes == null || minutes in 1..1440)
    }

    private fun applies(date: LocalDate) = days and dayBit(date.dayOfWeek) != 0

    fun status(now: Instant, used: Int?): LimitStatus {
        val local = now.atZone(reportingZone)
        val today = local.toLocalDate()
        val started = rest?.startedOn(today, local.hour * 60 + local.minute)?.takeIf(::applies)
        val budget = minutes?.takeIf { applies(today) }
        val remaining = if (budget != null && used != null) (budget - used).coerceAtLeast(0) else null
        return LimitStatus(today, budget, remaining, started)
    }
}

internal data class LimitStatus(
    val today: LocalDate,
    val budget: Int?,
    val remaining: Int?,
    val restStarted: LocalDate?,
) {
    val reached get() = remaining == 0
    val resting get() = restStarted != null
}

internal data class AppLimit(val target: String, val rule: Rule, val enabled: Boolean = true) {
    init {
        // Empty target is a phone-wide quiet interval, never an app quota.
        require(if (target.isEmpty()) rule.minutes == null else target.length <= 255 && validPackage.matches(target))
    }
    companion object {
        private val validPackage = Regex("[a-zA-Z][a-zA-Z0-9_]*(?:\\.[a-zA-Z][a-zA-Z0-9_]*)*")
    }
}

internal fun List<AppLimit>.needsUsageAccess() = any { it.enabled && it.rule.minutes != null }

// Pausing keeps the selected weekdays reserved so resuming can never create
// two daily budgets for one app. Overnight breaks belong to their start day.
internal fun List<AppLimit>.freeDays(target: String, editing: AppLimit? = null): Int {
    var free = EVERY_DAY
    for (item in this) {
        if (item.target == target && item != editing) free = free and item.rule.days.inv()
    }
    return free
}

internal fun List<AppLimit>.updated(previous: AppLimit?, value: AppLimit?): List<AppLimit> {
    require(previous != null || value != null)
    val index = previous?.let { indexOf(it).also { i -> check(i >= 0) } }
    val result = toMutableList()
    if (index != null) result.removeAt(index)
    if (value != null) {
        require(previous == null || previous.target == value.target)
        require(result.size < MAX_RULES && result.freeDays(value.target) and value.rule.days == value.rule.days)
        val after = result.indexOfLast { it.target == value.target }
        result.add(index ?: if (after < 0) result.size else after + 1, value)
    }
    return result
}

// Keep only a date per threshold and selected target during this visible session.
// Re-entering an app after the warning must not generate a storm of notifications.
internal class LimitAlerts {
    private val seen = mutableMapOf<Pair<AppLimit, Boolean>, LocalDate>()
    fun check(limit: AppLimit, status: LimitStatus): Boolean {
        if (!limit.enabled) return false
        fun first(rest: Boolean, day: LocalDate) = seen.put(limit to rest, day) != day
        val began = status.restStarted?.let { first(true, it) } == true
        val reached = status.reached && first(false, status.today)
        return began || reached
    }
}
