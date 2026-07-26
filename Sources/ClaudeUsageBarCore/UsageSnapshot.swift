import Foundation

/// The usage shape returned by `GET /api/oauth/usage`, and a small on-disk cache
/// of the last successful read.
///
/// These live in Core (rather than beside the AppKit UI) so the cache's
/// freshness rules are unit-testable: deciding whether a stored reading is still
/// worth showing is exactly the kind of logic that should not require launching a
/// menu-bar app to verify.

/// One rolling usage window. `resetsAt` is absent on plans that don't expose it.
public struct UsageWindow: Codable, Equatable, Sendable {
    public let utilization: Double
    public let resetsAt: Date?

    public init(utilization: Double, resetsAt: Date?) {
        self.utilization = utilization
        self.resetsAt = resetsAt
    }

    enum CodingKeys: String, CodingKey {
        case utilization
        case resetsAt = "resets_at"
    }
}

/// Pay-as-you-go credit usage beyond the subscription windows.
public struct ExtraUsage: Codable, Equatable, Sendable {
    public let isEnabled: Bool
    public let monthlyLimit: Int?
    public let usedCredits: Double?
    public let utilization: Double?
    public let currency: String?

    public init(
        isEnabled: Bool,
        monthlyLimit: Int? = nil,
        usedCredits: Double? = nil,
        utilization: Double? = nil,
        currency: String? = nil
    ) {
        self.isEnabled = isEnabled
        self.monthlyLimit = monthlyLimit
        self.usedCredits = usedCredits
        self.utilization = utilization
        self.currency = currency
    }

    enum CodingKeys: String, CodingKey {
        case isEnabled = "is_enabled"
        case monthlyLimit = "monthly_limit"
        case usedCredits = "used_credits"
        case utilization
        case currency
    }
}

/// The full `GET /api/oauth/usage` body. Every window is optional — which ones a
/// plan reports varies.
public struct UsageResponse: Codable, Equatable, Sendable {
    public let fiveHour: UsageWindow?
    public let sevenDay: UsageWindow?
    public let sevenDaySonnet: UsageWindow?
    public let sevenDayOpus: UsageWindow?
    public let sevenDayOAuthApps: UsageWindow?
    public let extraUsage: ExtraUsage?

    public init(
        fiveHour: UsageWindow? = nil,
        sevenDay: UsageWindow? = nil,
        sevenDaySonnet: UsageWindow? = nil,
        sevenDayOpus: UsageWindow? = nil,
        sevenDayOAuthApps: UsageWindow? = nil,
        extraUsage: ExtraUsage? = nil
    ) {
        self.fiveHour = fiveHour
        self.sevenDay = sevenDay
        self.sevenDaySonnet = sevenDaySonnet
        self.sevenDayOpus = sevenDayOpus
        self.sevenDayOAuthApps = sevenDayOAuthApps
        self.extraUsage = extraUsage
    }

    enum CodingKeys: String, CodingKey {
        case fiveHour = "five_hour"
        case sevenDay = "seven_day"
        case sevenDaySonnet = "seven_day_sonnet"
        case sevenDayOpus = "seven_day_opus"
        case sevenDayOAuthApps = "seven_day_oauth_apps"
        case extraUsage = "extra_usage"
    }
}

/// One usage read, tagged with the account it came from and when it was taken.
public struct UsageSnapshot: Codable, Equatable, Sendable {
    public let accountEmail: String?
    public let orgUUID: String
    public let fetchedAt: Date
    public let usage: UsageResponse

    public init(accountEmail: String?, orgUUID: String, fetchedAt: Date, usage: UsageResponse) {
        self.accountEmail = accountEmail
        self.orgUUID = orgUUID
        self.fetchedAt = fetchedAt
        self.usage = usage
    }
}

/// Persists the last successful usage fetch so a cold start has something to show
/// before the first network round trip lands — and, more importantly, when that
/// round trip fails.
///
/// Without this the app's `snapshot` starts nil and is only ever set by a success,
/// so a launch that runs straight into an HTTP 429 leaves the panel completely
/// empty ("Waiting for data", no numbers) for the whole ten-minute backoff. A
/// slightly old reading, clearly labelled with its age, is far more useful than
/// nothing at all.
///
/// Deliberately holds no credentials: only the account email, org id, timestamp,
/// and utilization percentages the usage endpoint already returned.
public enum UsageSnapshotCache {
    /// Beyond this a cached reading is worse than useless — the 5-hour window it
    /// describes has almost certainly rolled over, so a stored 95% could really be
    /// 0%. Older caches are ignored (the panel falls back to "Waiting for data")
    /// rather than shown with a reassuring-looking age.
    public static let maxAge: TimeInterval = 5 * 60 * 60

    /// Directory is injectable so tests don't touch the user's Application Support.
    public static func defaultDirectory() -> URL? {
        guard let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first else {
            return nil
        }
        let directory = base.appendingPathComponent("Claudeometer", isDirectory: true)
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        return directory
    }

    private static let fileName = "last-usage.json"

    /// The cached snapshot, or nil when it is absent, unreadable, or not worth
    /// trusting. Every rejection is silent by design: a bad cache must never be
    /// louder than the live reading it is standing in for.
    public static func load(directory: URL? = defaultDirectory(), now: Date = Date()) -> UsageSnapshot? {
        guard let directory else { return nil }
        guard let data = try? Data(contentsOf: directory.appendingPathComponent(fileName)) else { return nil }
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        guard let snapshot = try? decoder.decode(UsageSnapshot.self, from: data) else { return nil }
        return isFresh(snapshot, now: now) ? snapshot : nil
    }

    /// Whether a snapshot is recent enough to display. A stamp in the future means
    /// the clock moved (or the file was tampered with); treat that as unusable
    /// rather than rendering a negative age.
    public static func isFresh(_ snapshot: UsageSnapshot, now: Date) -> Bool {
        let age = now.timeIntervalSince(snapshot.fetchedAt)
        return age >= 0 && age <= maxAge
    }

    public static func save(_ snapshot: UsageSnapshot, directory: URL? = defaultDirectory()) {
        guard let directory else { return }
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        guard let data = try? encoder.encode(snapshot) else { return }
        try? data.write(to: directory.appendingPathComponent(fileName), options: .atomic)
    }
}
