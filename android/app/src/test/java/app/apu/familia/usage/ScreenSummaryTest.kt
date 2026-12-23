package app.apu.familia.usage

import java.time.Instant
import org.junit.Assert.*
import org.junit.Test

class ScreenSummaryTest {
    private val now = Instant.parse("2026-01-01T07:00:00Z")
    private val day = ReportingWindow(now, false)

    @Test fun localGoalMustFitOneDay() {
        for (bad in listOf("", "0", "-1", "1441", "2.5", "60 min", "9999999999999")) assertNull(goalMinutes(bad))
        assertEquals(1, goalMinutes("1"))
        assertEquals(1440, goalMinutes("1440"))
    }

    @Test fun calendarUsesBoliviaAcrossTheNewYear() {
        val previous = ReportingWindow(now, true)
        assertEquals("2025-12-31", previous.day.toString())
        assertEquals(86_400_000, previous.until - previous.start)
        assertEquals(previous.until, day.start)
        assertEquals(10_800_000, day.until - day.start)
        assertEquals("2025-12-31", ReportingWindow(Instant.parse("2026-01-01T03:59:59Z"), false).day.toString())
    }

    @Test fun unknownIsNotZeroAndLabelsAreNeverResolvedByDefault() {
        val s = ScreenSummary(day, false)
        s.add(day.start - 1, Signal.Interactive)
        s.add(day.start, Signal.Idle)
        s.add(day.until, Signal.Interactive)
        assertNull(s.finish { error("unexpected lookup") })
        s.add(day.until - 1000, Signal.Interactive)
        s.add(day.until - 500, Signal.Resume, "test")
        val short = checkNotNull(s.finish { error("unexpected lookup") })
        assertEquals(0, short.minutes)
        assertTrue(short.partial)
        val total = ScreenSummary(day, false)
        total.add(day.start, Signal.Interactive)
        total.add(day.start, Signal.Resume, "test")
        assertEquals(180, total.finish { error("unexpected lookup") }?.minutes)
    }

    @Test fun countOverlappingAppsWithoutDoubleCountingTheScreen() {
        val s = ScreenSummary(day, true)
        s.add(day.start, Signal.Interactive)
        s.add(day.start, Signal.Resume, "a")
        s.add(day.start + 1, Signal.Resume, "b")
        s.add(day.start + 1000, Signal.Resume, "a")
        s.add(day.start + 120_000, Signal.Pause, "a")
        s.add(day.start + 180_000, Signal.Idle)
        s.add(day.until - 60_000, Signal.Interactive)
        val report = checkNotNull(s.finish { "Label $it" })
        assertEquals(4, report.minutes)
        assertFalse(report.partial)
        assertEquals(listOf(2, 2), report.apps.map { it.minutes })
    }

    @Test fun ignoresDisorderedAndMissingSegmentsAndStopsAtRestart() {
        val s = ScreenSummary(day, false)
        s.add(day.start, Signal.Idle)
        s.add(day.start + 90_000, Signal.Interactive)
        s.add(day.start + 10_000, Signal.Idle)
        s.add(day.start + 150_000, Signal.Restart)
        val report = checkNotNull(s.finish { null })
        assertTrue(report.partial)
        assertEquals(1, report.minutes)
    }

    @Test fun reportKeepsOnlyVisibleSafeLabelsAndFiveLongestIntervals() {
        val s = ScreenSummary(day, true)
        s.add(day.start, Signal.Interactive)
        for (i in 0..12) s.add(day.start + 60_000L * i, Signal.Resume, "pkg$i")
        val report = checkNotNull(s.finish {
            when (it) {
                "pkg0" -> null
                "pkg1" -> it
                "pkg2" -> "   "
                "pkg3" -> "unsafe\u202e"
                "pkg4" -> "Imagen"
                "pkg5" -> "imagen"
                "pkg6" -> "A".repeat(61)
                else -> "Uso " + it.removePrefix("pkg")
            }
        })
        assertEquals(listOf("Imagen", "Uso 7", "Uso 8", "Uso 9", "Uso 10"), report.apps.map { it.name })
        assertEquals(listOf(176, 173, 172, 171, 170), report.apps.map { it.minutes })
    }
}
