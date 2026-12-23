package app.apu.familia.usage

import app.apu.familia.data.wire.AppMinutes
import app.apu.familia.data.wire.DailyReport
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

internal val reportingZone: ZoneId = ZoneId.of("America/La_Paz")
private const val MINUTE = 60_000L

internal class ReportingWindow(now: Instant, yesterday: Boolean) {
    val day: LocalDate = now.atZone(reportingZone).toLocalDate().minusDays(if (yesterday) 1 else 0)
    val start = day.atStartOfDay(reportingZone).toInstant().toEpochMilli()
    val until = minOf(day.plusDays(1).atStartOfDay(reportingZone).toInstant(), now).toEpochMilli()
}

internal enum class Signal { Interactive, Idle, Resume, Pause, Restart }

// Consume the stream once. Never retain activity class names or an event log.
// Only intervals observed with the screen interactive contribute to app time.
// Multi-window sessions can overlap, so their sum need not match screen time.
internal class ScreenSummary(private val window: ReportingWindow, private val includeApps: Boolean) {
    private var last = window.start
    private var interactive: Boolean? = null
    private var partial = false
    private var observed = false
    private var screen = 0L
    private val active = mutableSetOf<String>()
    private val totals = mutableMapOf<String, Long>()

    private fun advance(to: Long) {
        val elapsed = to - last
        if (interactive == true && elapsed > 0) {
            screen += elapsed
            for (app in active) totals[app] = totals.getOrDefault(app, 0L) + elapsed
        }
        last = to
    }

    fun add(at: Long, type: Signal, app: String? = null) {
        if (at < window.start || at >= window.until) return
        if (at < last) {
            partial = true
            return
        }
        advance(at)
        when (type) {
            Signal.Interactive -> {
                if (interactive == true) partial = true
                interactive = true
                observed = true
            }
            Signal.Idle -> {
                // An unmatched off event may belong to the previous day.
                if (interactive != true) partial = true
                interactive = false
                active.clear()
            }
            Signal.Restart -> {
                interactive = null
                active.clear()
                partial = true
            }
            Signal.Resume -> if (includeApps && !app.isNullOrBlank()) active.add(app)
            Signal.Pause -> active.remove(app)
        }
    }

    fun finish(label: (String) -> String?): DailyReport? {
        if (!observed) return null
        advance(window.until)
        val apps = mutableListOf<AppMinutes>()
        for ((pkg, time) in totals.entries.sortedByDescending { it.value }) {
            if (apps.size == 5 || time < MINUTE) break
            val name = label(pkg)?.trim() ?: continue
            if (name.isBlank() || name == pkg || name.codePointCount(0, name.length) > 60 ||
                name.any { it.isISOControl() || it.category in invalidCategories || it == '\uFFFD' } ||
                apps.any { it.name.equals(name, ignoreCase = true) }
            ) continue
            apps.add(AppMinutes(name, (time / MINUTE).toInt()))
        }
        return DailyReport(window.day.toString(), (screen / MINUTE).toInt(), partial, apps.toList())
    }

    private val invalidCategories = setOf(
        CharCategory.FORMAT, CharCategory.LINE_SEPARATOR, CharCategory.PARAGRAPH_SEPARATOR,
        CharCategory.PRIVATE_USE, CharCategory.UNASSIGNED, CharCategory.SURROGATE,
    )
}
