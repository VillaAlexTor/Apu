package app.apu.familia.limits

import android.content.Context
import app.apu.familia.usage.Signal
import java.time.Instant
import org.junit.Assert.*
import org.junit.Test

class PersonalLimitsTest {
    private val book = ApprovedApp("example.book", 123)
    private val game = ApprovedApp("example.game", 456)
    private val both = setOf(book, game)
    private val names = setOf(book.target, game.target)
    private val focus = ForegroundSelection(names, 100L)
    private val noon = Instant.parse("2026-12-21T16:00:00Z")
    private val rest = AppLimit("", Rule(null, EVERY_DAY, Rest(720, 780)))

    @Test fun lateTransitionCanBeRecoveredWithoutRestoringAnOlderApp() {
        focus.finish(2_000, names)
        assertTrue(focus.queryStart <= 100L)
        focus.resumed(book.target, 1_800)
        assertEquals(book.target, focus.finish(3_000, names))
        focus.paused(book.target, 2_500)
        focus.resumed(book.target, 1_800)
        assertNull(focus.finish(4_000, names))
        focus.finish(16_000, names)
        assertEquals(10_000L, focus.queryStart)
        focus.reset(20_000)
        assertEquals(20_000L, focus.queryStart)
    }

    @Test fun onlyTheInitialSwitchAwayFromApuCanCorrectClockSkew() {
        val first = ForegroundSelection(names, 10_000)
        assertEquals(8_000L, first.queryStart)
        first.resumed(book.target, 9_700)
        assertNull(first.finish(10_100, names))
        first.hostPaused(8_900)
        first.resumed(book.target, 9_700)
        assertEquals(book.target, first.finish(10_300, names))
        first.paused(book.target, 10_250)
        first.hostPaused(9_500)
        first.resumed(book.target, 9_700)
        assertNull(first.finish(10_500, names))
        first.reset(13_000)
        first.hostPaused(12_700)
        first.resumed(book.target, 12_800)
        assertNull(first.finish(13_200, names))
    }

    @Test fun replayOfRecentUsageReplacesTheEstimateWithoutDoubleCounting() {
        val checkpoint = LimitCounter(0L, names)
        checkpoint.event(0L, Signal.Interactive)
        checkpoint.event(0L, Signal.Resume, book.target)
        checkpoint.through(55_000)
        val early = checkpoint.snapshot()
        assertEquals(1, early.through(60_000)[book.target])
        checkpoint.event(57_000, Signal.Pause, book.target)
        assertEquals(0, checkpoint.through(62_000)[book.target])
        checkpoint.event(62_000, Signal.Resume, book.target)
        assertEquals(1, checkpoint.through(65_000)[book.target])
        assertFalse(checkpoint.partial)
    }

    @Test fun anAppOpenedBeforeRestStillGetsAPause() {
        focus.resumed(book.target, 101)
        assertNull(focus.finish(102, emptySet()))
        assertEquals(book.target, focus.finish(106, names))
        assertNull(focus.finish(107, emptySet()))
    }

    @Test fun leavingTheAppDoesNotBlockTheNextOne() {
        focus.resumed(game.target, 101)
        focus.resumed("com.android.settings", 102)
        assertNull(focus.finish(103, names))
        focus.resumed(game.target, 104)
        focus.resumed(book.target, 105)
        focus.paused(game.target, 106)
        assertEquals(book.target, focus.finish(107, names))
        focus.paused(book.target, 108)
        assertNull(focus.finish(109, names))
    }

    @Test fun generalRuleNeverCoversAnUnapprovedTarget() {
        focus.resumed("example.other", 110)
        assertNull(focus.finish(120, names + "example.other"))
        focus.resumed(book.target, 121)
        assertNull(focus.finish(125, setOf(game.target)))
    }

    @Test fun screenOffClockResetAndStaleEventsClearTheDecision() {
        focus.resumed(book.target, 101)
        focus.paused(null, 103)
        focus.resumed(book.target, 102)
        assertNull(focus.finish(104, names))
        focus.resumed(book.target, 110)
        assertNull(focus.finish(60, names))
        assertEquals(60L, focus.since)
        focus.resumed(book.target, 61)
        focus.reset(120)
        assertNull(focus.finish(121, names))
    }

    @Test fun reasonUsesBolivianTimeAndOnlyTheApplicableRule() {
        val extra = AppLimit(game.target, Rule(null, EVERY_DAY, Rest(719, 775)))
        val rules = listOf(rest, extra)
        assertTrue(pauseExplanation(book.target, rules, noon).contains("13:00"))
        assertTrue(pauseExplanation(game.target, rules, noon).contains("varios descansos"))
        assertTrue(pauseExplanation(game.target, rules, noon.plusSeconds(3600)).contains("medianoche"))
        assertTrue(pauseExplanation(book.target, listOf(rest.copy(enabled = false)), noon).contains("minutos"))
    }

    private class FakePhone(var permitted: Set<ApprovedApp>) : PersonalMode {
        var canDraw = true
        override fun authorized() = canDraw
        override fun eligible(targets: Set<String>) = permitted.filterTo(mutableSetOf()) { it.target in targets }
        override fun session(context: Context, apps: Set<ApprovedApp>): PersonalSession = error("No Android session")
    }

    @Test fun personalSessionRequiresPermissionAndHasNoRecoveryJournal() {
        val mode = FakePhone(both)
        val controller = BlockingController(null, mode) { 0L }
        mode.canDraw = false
        assertThrows(IllegalStateException::class.java) { controller.begin(both) }
        mode.canDraw = true
        controller.begin(both)
        controller.update(listOf(rest), Reading(noon))
        assertEquals(names, controller.status.value.paused)
        mode.canDraw = false
        assertThrows(IllegalStateException::class.java) { controller.update(listOf(rest), Reading(noon)) }
        assertEquals(BlockStatus(), controller.status.value)
        mode.canDraw = true
        controller.update(listOf(rest), Reading(noon))
        assertFalse(controller.status.value.running)
    }

    @Test fun updateExcludesNewInstallationsAndRespectsCombinedLimits() {
        val mode = FakePhone(setOf(book.copy(installedAt = 124), game))
        val controller = BlockingController(null, mode) { 0L }
        val rules = listOf(rest, AppLimit(game.target, Rule(1, EVERY_DAY, null)))
        controller.begin(both)
        controller.update(rules, Reading(noon, mapOf(game.target to 1)))
        assertEquals(setOf(game.target), controller.status.value.paused)
        assertEquals(1, controller.status.value.rejected)
        controller.update(rules, Reading(noon.plusSeconds(3600)))
        assertEquals(setOf(game.target), controller.status.value.paused)
        controller.update(rules, Reading(noon.plusSeconds(43_200)))
        assertTrue(controller.status.value.paused.isEmpty())
        controller.release()
        assertEquals(BlockStatus(), controller.status.value)
    }
}
