package app.apu.familia.limits

import app.apu.familia.usage.Signal
import java.time.Instant
import org.junit.Assert.*
import org.junit.Test

class LimitTest {
    private val monday = Instant.parse("2026-12-21T04:00:00Z")
    private val night = Rule(45, 1, Rest(22 * 60, 6 * 60))
    private fun at(hour: Int, minute: Int = 0) = monday.plusSeconds((hour * 60L + minute) * 60)

    @Test fun weekdayAndWeekendRulesStayIndependent() {
        val school = AppLimit("books", night.copy(days = 31))
        val weekend = AppLimit("books", Rule(90, 96, null))
        val other = school.copy(target = "other")
        val rules = listOf(school, other).updated(null, weekend)
        assertEquals(listOf(school, weekend, other), rules)
        assertEquals(0, rules.freeDays("books"))
        assertEquals(31, rules.freeDays("books", school))
        assertEquals(96, rules.freeDays("other"))
        assertEquals(127, rules.freeDays("unused"))
        val saturday = at(5 * 24 + 3)
        assertTrue(school.rule.status(saturday, 50).resting)
        assertNull(school.rule.status(saturday, 50).budget)
        assertEquals(40, weekend.rule.status(saturday, 50).remaining)
        assertEquals(listOf(school, other), rules.updated(weekend, null))
    }

    @Test fun rejectConflictsEvenWhenPausedAndRequireCurrentState() {
        val paused = AppLimit("books", night, enabled = false)
        val next = AppLimit("books", night.copy(days = 2))
        val conflict = next.copy(rule = night.copy(days = 3))
        val rules = listOf(paused, next)
        assertThrows(IllegalArgumentException::class.java) { rules.updated(null, conflict) }
        assertThrows(IllegalArgumentException::class.java) { rules.updated(next, conflict) }
        assertThrows(IllegalArgumentException::class.java) { rules.updated(next, next.copy(target = "other")) }
        assertThrows(IllegalStateException::class.java) { rules.updated(paused.copy(enabled = true), null) }
        assertEquals(124, rules.freeDays("books"))
    }

    @Test fun changingAFullListDoesNotConsumeAnotherSlot() {
        val rules = List(MAX_RULES) { AppLimit("app$it", night) }
        val updated = rules.first().copy(rule = night.copy(days = 2))
        assertThrows(IllegalArgumentException::class.java) { rules.updated(null, updated) }
        assertEquals(updated, rules.updated(rules.first(), updated).first())
    }

    @Test fun onlyActiveMinuteBudgetsRequireUsageAccess() {
        val rest = AppLimit("", Rule(null, 127, Rest(10, 15)))
        val budget = AppLimit("example.app", night)
        assertFalse(listOf(rest).needsUsageAccess())
        assertFalse(listOf(rest, budget.copy(enabled = false)).needsUsageAccess())
        assertTrue(listOf(rest, budget).needsUsageAccess())
    }

    @Test fun overnightUsesTheStartDayAndHalfOpenEndpoints() {
        assertFalse(night.status(at(5), 45).resting)
        assertFalse(night.status(at(21, 59), 0).resting)
        assertTrue(night.status(at(22), 0).resting)
        assertTrue(night.status(at(29, 59), 0).resting)
        assertFalse(night.status(at(30), 0).resting)
        assertFalse(night.status(at(46), 0).resting)
    }

    @Test fun sundayCanCarryIntoMonday() {
        val weekend = Rule(null, 96, Rest(1380, 120))
        assertTrue(weekend.status(at(0), null).resting)
        assertFalse(weekend.status(at(2), null).resting)
        assertEquals("01:05", clockText(65))
    }

    @Test fun daytimeRangeAndMinuteLimitAreIndependent() {
        val rule = Rule(10, 31, Rest(540, 615))
        assertFalse(rule.status(at(8, 59), 0).resting)
        assertTrue(rule.status(at(9), 9).resting)
        assertFalse(rule.status(at(10, 15), 10).resting)
        assertEquals(1, rule.status(at(9), 9).remaining)
        assertTrue(rule.status(at(9), 10).reached)
        assertEquals(0, rule.status(at(18), 11).remaining)
        assertFalse(rule.status(at(9), null).reached)
        assertNull(rule.status(at(9), null).remaining)
    }

    @Test fun budgetResetsAtMidnightEvenDuringAnOvernightRest() {
        assertTrue(night.status(at(23, 59), 60).reached)
        val next = night.status(at(24), 60)
        assertTrue(next.resting)
        assertNull(next.budget)
        assertFalse(next.reached)
        val every = Rule(20, 127, null)
        assertEquals(20, every.status(at(24), 0).remaining)
    }

    @Test fun invalidRulesFailClosed() {
        for (minutes in listOf(-1, 0, 1441)) assertThrows(IllegalArgumentException::class.java) { Rule(minutes, 1, null) }
        for (mask in listOf(-1, 0, 128)) assertThrows(IllegalArgumentException::class.java) { Rule(60, mask, null) }
        assertThrows(IllegalArgumentException::class.java) { Rest(5, 5) }
        assertThrows(IllegalArgumentException::class.java) { Rest(-1, 5) }
        assertThrows(IllegalArgumentException::class.java) { Rest(1440, 5) }
        assertThrows(IllegalArgumentException::class.java) { Rule(null, 127, null) }
        assertThrows(IllegalArgumentException::class.java) { AppLimit("", night) }
        assertThrows(IllegalArgumentException::class.java) { AppLimit("foo\nbar", night) }
    }

    @Test fun limitCounterAccountsOnlySelectedAppsAndOnlyWhileInteractive() {
        val counter = LimitCounter(0, setOf("one", "two"))
        counter.event(0, Signal.Interactive)
        counter.event(0, Signal.Resume, "other")
        counter.event(1000, Signal.Resume, "one")
        counter.event(61_000, Signal.Resume, "two")
        counter.event(121_000, Signal.Idle)
        counter.event(800_000, Signal.Interactive)
        counter.event(801_000, Signal.Resume, "one")
        assertEquals(mapOf("one" to 2, "two" to 1), counter.through(860_999))
        assertEquals(mapOf("one" to 3, "two" to 1), counter.through(861_000))
        assertFalse(counter.partial)
    }

    @Test fun counterTrimsPriorDayAndHandlesOutOfOrderEventsAndShutdown() {
        val counter = LimitCounter(0, setOf("one"))
        counter.event(-60_000, Signal.Interactive)
        counter.event(-50_000, Signal.Resume, "one")
        counter.event(120_000, Signal.Restart)
        counter.event(100_000, Signal.Resume, "one")
        assertEquals(2, counter.through(380_000)["one"])
        assertTrue(counter.partial)
    }

    @Test fun missingActivityIsDifferentFromMeasuredZero() {
        val counter = LimitCounter(0, setOf("one"))
        assertTrue(counter.through(60_000).isEmpty())
        counter.event(65_000, Signal.Interactive)
        assertEquals(0, counter.through(70_000)["one"])
        assertThrows(IllegalArgumentException::class.java) { counter.through(0) }
    }

    @Test fun alertOncePerThresholdAndDate() {
        val alerts = LimitAlerts()
        val entry = AppLimit("one", night)
        val reached = night.status(at(14), 45)
        assertFalse(alerts.check(entry.copy(enabled = false), reached))
        assertTrue(alerts.check(entry, reached))
        assertFalse(alerts.check(entry, reached))
        assertTrue(alerts.check(entry, night.status(at(22), 55)))
        assertFalse(alerts.check(entry, night.status(at(25), 0)))
        assertTrue(alerts.check(entry.copy(target = "two"), reached))
        assertTrue(alerts.check(entry, night.status(at(24 * 7 + 14), 45)))
    }

    @Test fun webProposalsDecodeWithoutNetworkOrAppIdentity() {
        assertEquals(Rule(45, 31, Rest(1320, 360)), RuleCode.read("uyr jk8-y8u"))
        assertEquals(Rule(30, 127, null), RuleCode.read("5B9-BY9-K7B"))
        assertEquals(Rule(null, 96, Rest(0, 1)), RuleCode.read("2MS-27Y-SDM"))
        assertEquals(Rule(1440, 127, Rest(1439, 0)), RuleCode.read("5EY-M64-ZAP"))
        assertEquals(Rule(1, 1, null), RuleCode.read("SC3-HUM-BCC"))
    }

    @Test fun invalidProposalsAreRejected() {
        for (code in listOf("", "AAAAAAAAA", "5B7-GK6-69T", "5B7-GK8-LBR", "5B9-BY9-K7A", "5B9-BY9-K7B0")) {
            assertNull(RuleCode.read(code))
        }
        val valid = "UYRJK8Y8U"
        for (i in valid.indices) {
            assertNull(RuleCode.read(valid.replaceRange(i, i + 1, "A")))
        }
    }
}
