import Foundation
import Testing
@testable import ClaudeUsageBarCore

/// Fixed clock — `Date()` in a test would make the reset-window cases flaky.
private let now = Date(timeIntervalSince1970: 1_893_456_000)
private let horizon: TimeInterval = 2 * 3600

private func usage(_ five: Double?, _ seven: Double?, resetsIn: TimeInterval? = nil) -> BorrowPolicy.Usage {
    BorrowPolicy.Usage(
        fivePct: five,
        sevenPct: seven,
        fiveResetsAt: resetsIn.map { now.addingTimeInterval($0) }
    )
}

/// Defaults to an online lender so each case states only what it is about.
private func canBorrow(_ lender: BorrowPolicy.Usage, activity: TeamActivity = .active) -> Bool {
    BorrowPolicy.canBorrow(lender: lender, lenderActivity: activity, horizon: horizon, now: now)
}

@Suite("BorrowPolicy.capacity")
struct BorrowPolicyCapacityTests {
    @Test("capacity is bounded by whichever window binds first")
    func bindingWindow() {
        #expect(BorrowPolicy.capacity(usage(10, 60), horizon: horizon, now: now) == 40)
        #expect(BorrowPolicy.capacity(usage(90, 10), horizon: horizon, now: now) == 10)
    }

    @Test("a 5-hour window that rolls over inside the horizon is worth its full allowance")
    func resetInsideHorizon() {
        #expect(BorrowPolicy.capacity(usage(90, 20, resetsIn: 600), horizon: horizon, now: now) == 80)
    }

    @Test("a 5-hour window that rolls over after the horizon is worth its current reading")
    func resetOutsideHorizon() {
        #expect(BorrowPolicy.capacity(usage(90, 20, resetsIn: 4 * 3600), horizon: horizon, now: now) == 10)
    }

    @Test("an unknown weekly figure does not bind")
    func unknownWeekly() {
        #expect(BorrowPolicy.capacity(usage(30, nil), horizon: horizon, now: now) == 70)
    }

    @Test("a missing 5-hour figure yields no capacity at all")
    func unknownFiveHour() {
        #expect(BorrowPolicy.capacity(usage(nil, 30), horizon: horizon, now: now) == nil)
    }

    @Test("utilization above 100 does not produce negative capacity")
    func clampsOverflow() {
        #expect(BorrowPolicy.capacity(usage(140, 10), horizon: horizon, now: now) == 0)
        #expect(BorrowPolicy.capacity(usage(10, 140), horizon: horizon, now: now) == 0)
    }
}

@Suite("BorrowPolicy.canBorrow")
struct BorrowPolicyCanBorrowTests {
    // The rule change: the asker's own usage is not an input at all. A borrow
    // spends the lender's quota, so a fresh asker may still ask a depleted
    // teammate — only the teammate can judge whether to give up what's left.
    @Test("a lender with less headroom than the asker is still askable")
    func lenderWorseThanAskerIsStillAskable() {
        // Asker at 30% / lender at 90% — the case that used to be hidden.
        #expect(canBorrow(usage(90, 10)))
        // And the reverse, which was always allowed.
        #expect(canBorrow(usage(10, 20)))
    }

    @Test("a marginal difference no longer suppresses the ask")
    func marginalGainStillAskable() {
        // Capacities 45 vs 50 — a 5-point gap used to fall under minimumGain.
        #expect(canBorrow(usage(50, 50)))
    }

    @Test("a lender with headroom on both windows is askable")
    func headroomOnBothWindows() {
        #expect(canBorrow(usage(20, 30)))
    }

    // Capacity still weighs the weekly window, so the weekly-limit gate survives
    // the rule change: a fresh 5-hour window is worthless behind a spent week.
    @Test("a lender out of weekly quota is not askable even with a fresh hour")
    func weeklyExhausted() {
        #expect(!canBorrow(usage(0, 100)))
        #expect(!canBorrow(usage(10, 140)))
    }

    @Test("a lender out of 5-hour quota is not askable")
    func fiveHourExhausted() {
        #expect(!canBorrow(usage(100, 10)))
    }

    @Test("a lender whose 5-hour window resets inside the horizon is askable")
    func lenderWindowResetsSoon() {
        // 100% now, but it rolls over in 10 minutes — worth its full allowance.
        #expect(canBorrow(usage(100, 20, resetsIn: 600)))
    }

    @Test("a lender who has never posted 5-hour usage is not askable")
    func missingFiveHour() {
        #expect(!canBorrow(usage(nil, 30)))
    }

    @Test("a missing weekly figure never blocks an ask")
    func missingWeeklyDoesNotBlock() {
        #expect(canBorrow(usage(20, nil)))
    }

    // A borrow needs the lender's app running to approve it and seal the
    // credential — an offline teammate would just leave the request hanging.
    @Test("only an online lender is askable")
    func onlyOnlineIsAskable() {
        let plenty = usage(5, 5)
        #expect(canBorrow(plenty, activity: .active))
        #expect(!canBorrow(plenty, activity: .idle))
        #expect(!canBorrow(plenty, activity: .stale))
        #expect(!canBorrow(plenty, activity: .neverPosted))
    }

    @Test("being offline outranks having headroom")
    func offlineWithHeadroom() {
        #expect(!canBorrow(usage(0, 0), activity: .stale))
    }
}

@Suite("BorrowPolicy.availableToLend")
struct BorrowPolicyAvailableToLendTests {
    @Test("headroom on both windows advertises lending")
    func bothUnderHeadroom() {
        #expect(BorrowPolicy.availableToLend(fiveHourPct: 10, sevenDayPct: 20))
    }

    @Test("a spent weekly window withdraws the lending offer")
    func weeklySpent() {
        #expect(!BorrowPolicy.availableToLend(fiveHourPct: 10, sevenDayPct: 80))
    }

    @Test("a spent 5-hour window withdraws the lending offer")
    func fiveHourSpent() {
        #expect(!BorrowPolicy.availableToLend(fiveHourPct: 70, sevenDayPct: 5))
    }

    @Test("the headroom bound is exclusive")
    func boundIsExclusive() {
        #expect(!BorrowPolicy.availableToLend(fiveHourPct: 50, sevenDayPct: 5))
        #expect(!BorrowPolicy.availableToLend(fiveHourPct: 5, sevenDayPct: 50))
    }
}
