import Foundation

/// Decides who may be asked for a borrow, and who has enough headroom to lend.
///
/// While a borrow is active the Claude Code item holds the *lender's* blob, so
/// every request spends the lender's 5-hour quota and the lender's weekly quota.
/// The borrower's own windows sit idle.
///
/// That asymmetry is the whole policy: because a borrow spends nothing of the
/// borrower's, **the borrower's own usage is irrelevant to whether they may
/// ask**. Anyone may ask anyone. Only the lender's side can disqualify a borrow,
/// and only for two reasons — no headroom left to give, or not being online to
/// give it.
public enum BorrowPolicy {
    /// Under this utilization on *both* windows there is comfortable headroom to
    /// lend, which is what `postUsage`'s `availableToLend` flag advertises.
    public static let lendHeadroom: Double = 50

    /// One side's posted usage. `sevenPct` is nil on rows written by clients that
    /// predate the weekly figure; `fiveResetsAt` is nil until a window has been
    /// reported. Only the 5-hour reset crosses the relay, so the weekly window is
    /// always valued at its current percentage.
    public struct Usage: Equatable, Sendable {
        public let fivePct: Double?
        public let sevenPct: Double?
        public let fiveResetsAt: Date?

        public init(fivePct: Double?, sevenPct: Double?, fiveResetsAt: Date? = nil) {
            self.fivePct = fivePct
            self.sevenPct = sevenPct
            self.fiveResetsAt = fiveResetsAt
        }
    }

    /// Work an account can still do over `horizon`, as a percentage of a full
    /// window. Both limits bind at once, so capacity is whichever window runs out
    /// first. A 5-hour window that rolls over inside `horizon` is worth its full
    /// allowance, not its current reading — a lender sitting at 90% with 10
    /// minutes left on the clock is a better bet over a 2-hour borrow than the
    /// raw number suggests.
    ///
    /// Returns nil when the 5-hour figure is missing: that side has never posted
    /// usage and nothing can be concluded. An unknown weekly figure is treated as
    /// unconstrained rather than exhausted, so it never binds.
    public static func capacity(_ usage: Usage, horizon: TimeInterval, now: Date) -> Double? {
        guard let fivePct = usage.fivePct else { return nil }
        let rollsOver = usage.fiveResetsAt.map { $0 <= now.addingTimeInterval(horizon) } ?? false
        let effectiveFive = rollsOver ? 0 : clampPercent(fivePct)
        let effectiveSeven = clampPercent(usage.sevenPct ?? 0)
        return min(100 - effectiveFive, 100 - effectiveSeven)
    }

    /// Whether `lender` may be asked for a borrow of `horizon`.
    ///
    /// Anyone may ask anyone — a borrow spends the lender's quota, never the
    /// asker's, so how much of their own week the asker has burned has no bearing
    /// on whether the ask is worthwhile. A teammate at 90% is still worth asking
    /// when you are at 30%: it is *their* remaining room you would be spending,
    /// and only they can judge whether they want to give it.
    ///
    /// Two things disqualify a lender:
    ///
    /// - **No headroom.** Nothing left over `horizon` means nothing to lend.
    ///   `capacity` weighs both windows, so a lender who is fresh on the hour but
    ///   out of weekly is correctly excluded — borrowing them would hit the same
    ///   weekly wall immediately.
    /// - **Not online.** A borrow needs their app running to approve the request
    ///   and seal the credential to us. A teammate who last posted hours ago
    ///   cannot complete the handshake, so offering the button would only produce
    ///   a request that hangs forever.
    ///
    /// Relational bars — already holding a borrow, an outstanding request to this
    /// lender, or a mutual swap — are not usage judgements and live at the call
    /// site, which is what knows about them.
    public static func canBorrow(
        lender: Usage,
        lenderActivity: TeamActivity,
        horizon: TimeInterval,
        now: Date
    ) -> Bool {
        guard lenderActivity.isOnline else { return false }
        guard let lenderCapacity = capacity(lender, horizon: horizon, now: now) else { return false }
        return lenderCapacity > 0
    }

    /// Heuristic for `postUsage`'s `availableToLend`: comfortably under half of
    /// both windows used means there is headroom to lend to a teammate.
    public static func availableToLend(fiveHourPct: Double, sevenDayPct: Double) -> Bool {
        fiveHourPct < lendHeadroom && sevenDayPct < lendHeadroom
    }

    /// Utilization arrives from the API and the relay, neither of which promises
    /// 0...100 — a percentage above 100 must not turn into negative capacity.
    private static func clampPercent(_ value: Double) -> Double {
        min(max(value, 0), 100)
    }
}
