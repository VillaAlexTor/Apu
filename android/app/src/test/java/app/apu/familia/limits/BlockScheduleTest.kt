package app.apu.familia.limits

import java.time.Instant
import org.junit.Assert.*
import org.junit.Test

class BlockScheduleTest {
    private val books = ApprovedApp("example.books", 1L)
    private val games = ApprovedApp("example.games", 2L)
    private val monday = Instant.parse("2026-12-21T04:00:00Z")
    private fun at(hours: Int, minutes: Int = 0) = monday.plusSeconds((hours * 60L + minutes) * 60)
    private val day = AppLimit(books.target, Rule(45, 1, Rest(1320, 360)))
    private val general = AppLimit("", Rule(null, 127, Rest(720, 765)))
    private val both = setOf(books, games)

    @Test fun budgetExpiresAtBolivianMidnightEvenWhileAsleep() {
        val schedule = BlockSchedule(both)
        val rules = listOf(day.copy(rule = day.rule.copy(rest = null)))
        fun next(time: Instant, minutes: Int? = null) = schedule.due(time, rules,
            minutes?.let { mapOf(books.target to it) }.orEmpty())
        assertTrue(next(at(9)).isEmpty())
        assertTrue(next(at(10), 44).isEmpty())
        assertEquals(setOf(books), next(at(10, 1), 45))
        assertEquals(setOf(books), next(at(23, 59)))
        assertTrue(next(at(24)).isEmpty())
        assertTrue(next(at(25), 120).isEmpty())
    }

    @Test fun overnightCombinesWithNextDaysBudget() {
        val schedule = BlockSchedule(both)
        val rules = listOf(day, AppLimit(books.target, Rule(60, 2, null)))
        assertTrue(schedule.due(at(21, 59), rules, emptyMap()).isEmpty())
        assertEquals(setOf(books), schedule.due(at(22), rules, emptyMap()))
        assertEquals(setOf(books), schedule.due(at(29, 59), rules, emptyMap()))
        assertTrue(schedule.due(at(30), rules, emptyMap()).isEmpty())
        assertEquals(setOf(books), schedule.due(at(31), rules, mapOf(books.target to 60)))
        assertTrue(schedule.due(at(48), rules, emptyMap()).isEmpty())
    }

    @Test fun generalBreakOnlyIncludesApprovedTargetsAndDoesNotResetBudgets() {
        val schedule = BlockSchedule(both)
        val rules = listOf(day, general, AppLimit("example.unselected", Rule(1, 127, null)))
        assertEquals(both, schedule.due(at(12), rules, mapOf(books.target to 53, "example.unselected" to 42)))
        assertEquals(setOf(books), schedule.due(at(12, 45), rules, emptyMap()))
        assertTrue(schedule.due(at(13), listOf(day.copy(enabled = false)), emptyMap()).isEmpty())
        assertEquals(setOf(games), BlockSchedule(setOf(games)).due(at(12), rules, emptyMap()))
        assertTrue(BlockSchedule(both).due(at(12), listOf(general.copy(enabled = false)), emptyMap()).isEmpty())
    }

    @Test fun refusesEmptyOrAmbiguousApproval() {
        assertThrows(IllegalArgumentException::class.java) { BlockSchedule(emptySet()) }
        assertThrows(IllegalArgumentException::class.java) { BlockSchedule(setOf(books, books.copy(installedAt = 3))) }
        assertThrows(IllegalArgumentException::class.java) {
            BlockSchedule((1..33).mapTo(mutableSetOf()) { ApprovedApp("example.a$it", 10) })
        }
    }

    private class FakePolicy(var safe: Set<ApprovedApp>) : SuspensionPolicy {
        var journal = emptySet<ApprovedApp>()
        val system = mutableSetOf<ApprovedApp>()
        val changes = mutableListOf<Pair<String, Boolean>>()
        var cannotWrite = false
        var cannotSuspend = false
        var cannotRelease = false
        var failAfterApplying = false
        var alarm = false
        var alarmUnavailable = false
        var authorized = true
        override fun authorized() = authorized
        override fun eligible(targets: Set<String>) = safe.filterTo(mutableSetOf()) { it.target in targets }
        override fun suspended(app: ApprovedApp) = app in system
        override fun apply(app: ApprovedApp, suspend: Boolean): Boolean {
            check(app in journal)
            if (suspend) check(alarm)
            changes.add(app.target to suspend)
            if (suspend && cannotSuspend || !suspend && cannotRelease) return false
            if (suspend) system.add(app) else system.remove(app)
            check(!failAfterApplying)
            return true
        }
        override fun load() = journal
        override fun save(owned: Set<ApprovedApp>) {
            check(!cannotWrite)
            journal = owned
        }
        override fun scheduleRecovery() {
            check(!alarmUnavailable)
            alarm = true
        }
        override fun cancelRecovery() { alarm = false }
    }

    @Test fun journalAndReconciliationDoNotTouchOtherPolicies() {
        val policy = FakePolicy(both)
        policy.system.add(games)
        val manager = SuspensionLedger(policy)
        val first = manager.reconcile(both)
        assertEquals(setOf(books.target), first.paused)
        assertEquals(1, first.rejected)
        assertEquals(first, manager.reconcile(both))
        assertEquals(setOf(books), policy.journal)
        manager.reconcile(emptySet())
        assertEquals(setOf(games), policy.system)
        assertEquals(listOf(books.target to true, books.target to false), policy.changes)
        assertTrue(policy.journal.isEmpty())
        assertFalse(policy.alarm)
    }

    @Test fun replacedOrNewlyProtectedPackagesCannotBeSuspended() {
        val policy = FakePolicy(setOf(books.copy(installedAt = 3)))
        val manager = SuspensionLedger(policy)
        assertEquals(2, manager.reconcile(both).rejected)
        assertTrue(policy.changes.isEmpty())
        policy.safe = both
        manager.reconcile(both)
        policy.safe = setOf(games)
        assertEquals(setOf(games.target), manager.reconcile(both).paused)
        assertEquals(setOf(games), policy.system)
    }

    @Test fun crashAfterAndroidAcceptedIsRecoverable() {
        val policy = FakePolicy(both)
        policy.failAfterApplying = true
        assertThrows(IllegalStateException::class.java) { SuspensionLedger(policy).reconcile(setOf(books)) }
        assertEquals(setOf(books), policy.system)
        assertEquals(setOf(books), policy.journal)
        policy.failAfterApplying = false
        SuspensionLedger(policy).reconcile(emptySet())
        assertTrue(policy.system.isEmpty())
        assertTrue(policy.journal.isEmpty())
    }

    @Test fun cannotStartWithoutJournalOrAlarm() {
        val policy = FakePolicy(both)
        policy.cannotWrite = true
        assertThrows(IllegalStateException::class.java) { SuspensionLedger(policy).reconcile(both) }
        policy.alarmUnavailable = true
        assertEquals(2, SuspensionLedger(policy).reconcile(both).rejected)
        assertTrue(policy.changes.isEmpty())
    }

    @Test fun unsuccessfulChangesNeverLookSuccessful() {
        val policy = FakePolicy(both)
        val manager = SuspensionLedger(policy)
        policy.cannotSuspend = true
        assertEquals(2, manager.reconcile(both).rejected)
        assertTrue(policy.journal.isEmpty())
        policy.cannotSuspend = false
        manager.reconcile(setOf(books))
        policy.cannotRelease = true
        val stopped = manager.reconcile(setOf(games))
        assertTrue(stopped.pendingRelease)
        assertEquals(setOf(books), policy.journal)
        assertEquals(setOf(books), policy.system)
        policy.cannotRelease = false
        assertFalse(manager.reconcile(emptySet()).pendingRelease)
        assertTrue(policy.system.isEmpty())
    }

    @Test fun ordinaryBuildAndMissingOwnerCannotStart() {
        val ordinary = BlockingController(null) { 0L }
        assertFalse(ordinary.installed)
        assertThrows(IllegalStateException::class.java) { ordinary.begin(both) }
        val policy = FakePolicy(both)
        policy.authorized = false
        val controller = BlockingController(policy) { 0L }
        assertFalse(controller.available())
        assertThrows(IllegalStateException::class.java) { controller.begin(both) }
        assertTrue(policy.changes.isEmpty())
    }

    @Test fun staleAlarmStopsSessionAndNeverRestartsIt() {
        val policy = FakePolicy(both)
        var uptime = 0L
        val controller = BlockingController(policy) { uptime }
        controller.begin(both)
        fun tick() = controller.update(listOf(general), Reading(at(12)))
        tick()
        assertEquals(2, controller.status.value.selected)
        assertThrows(IllegalStateException::class.java) { controller.begin(both) }
        uptime = 89_999L
        assertFalse(controller.watchdog())
        assertEquals(both, policy.system)
        tick()
        uptime += 90_000L
        assertTrue(controller.watchdog())
        assertEquals(BlockStatus(), controller.status.value)
        assertTrue(policy.system.isEmpty())
        tick()
        assertFalse(controller.watchdog())
        assertTrue(policy.system.isEmpty())
    }

    @Test fun failedRecoveryIsVisibleAndPreventsANewSessionUntilReleased() {
        val policy = FakePolicy(both)
        val controller = BlockingController(policy) { 0L }
        controller.begin(both)
        controller.update(listOf(general), Reading(at(12)))
        policy.cannotRelease = true
        policy.alarmUnavailable = true
        assertTrue(controller.watchdog())
        assertTrue(controller.status.value.pendingRelease)
        assertFalse(controller.status.value.running)
        assertThrows(IllegalStateException::class.java) { controller.begin(both) }
        policy.cannotRelease = false
        controller.release()
        assertTrue(policy.system.isEmpty())
        assertTrue(policy.journal.isEmpty())
        assertEquals(BlockStatus(), controller.status.value)
    }

    @Test fun interruptedOperationIsRolledBackBeforeReportingFailure() {
        val policy = FakePolicy(both)
        val controller = BlockingController(policy) { 0L }
        controller.begin(both)
        policy.failAfterApplying = true
        assertThrows(IllegalStateException::class.java) { controller.update(listOf(general), Reading(at(12))) }
        assertFalse(controller.status.value.running)
        assertTrue(controller.status.value.pendingRelease)
        assertTrue(policy.system.isEmpty())
        policy.failAfterApplying = false
        controller.release()
        assertEquals(BlockStatus(), controller.status.value)
        assertTrue(policy.journal.isEmpty())
    }
}
